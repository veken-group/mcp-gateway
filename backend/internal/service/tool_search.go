package service

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"sort"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/veken/veken-mcp-gateway/internal/model"
)

func cosine(a, b []float64) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return 0
	}
	dot, na, nb := 0.0, 0.0, 0.0
	for i, x := range a {
		dot += x * b[i]
		na += x * x
		nb += b[i] * b[i]
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / math.Sqrt(na*nb)
}

type searchRank struct {
	Index                    int
	Lexical, Semantic, Score float64
}

func (g *Gateway) SearchTools(ctx context.Context, scope, query string, limit int) (*model.ToolSearchResult, error) {
	return g.SearchToolsWithStrategy(ctx, scope, query, limit, "hybrid")
}

// Preview strategies allow comparing lexical and multilingual semantic retrieval.
// MCP keeps its existing three-tool contract and defaults to hybrid retrieval.
func (g *Gateway) SearchToolsWithStrategy(ctx context.Context, scope, query string, limit int, strategy string) (*model.ToolSearchResult, error) {
	return g.SearchToolsWithOptions(ctx, scope, query, limit, strategy, nil)
}
func (g *Gateway) SearchToolsWithOptions(ctx context.Context, scope, query string, limit int, strategy string, rerank *bool) (*model.ToolSearchResult, error) {
	if strategy == "" {
		strategy = "hybrid"
	}
	if strategy != "keyword" && strategy != "semantic" && strategy != "hybrid" {
		return nil, ValidationError{"检索方式须为 keyword、semantic 或 hybrid"}
	}
	query = strings.TrimSpace(query)
	if query == "" || len([]rune(query)) > 500 {
		return nil, ValidationError{"查询内容须为 1–500 字"}
	}
	if limit == 0 {
		limit = 5
	}
	if limit < 1 || limit > 10 {
		return nil, ValidationError{"候选数量须为 1–10"}
	}
	resolved, err := g.resolveSearchScope(ctx, scope, true)
	if err != nil {
		return nil, err
	}
	authorizedTools := make([]model.Tool, 0, len(resolved.Tools))
	for _, t := range resolved.Tools {
		ns, _, _ := strings.Cut(t.GatewayName, "__")
		if g.AuthorizeTool(ctx, scope, t.ServerId, ns, t.GatewayName, t.Name, parseToolAnnotations(t.Definition), "list") == nil {
			authorizedTools = append(authorizedTools, t)
		}
	}
	docs, err := g.searchDocuments(ctx, authorizedTools)
	if err != nil {
		return nil, err
	}
	out := &model.ToolSearchResult{Tools: []model.ToolSearchHit{}, Uncertain: true, Hint: "用 describe_tool 确认用途和参数后再执行；分数是排序依据，不代表正确概率。"}
	if len(docs) == 0 {
		out.Hint = "当前入口没有可用工具。"
		return out, nil
	}
	settings, err := g.SearchSettings(ctx)
	if err != nil {
		return nil, err
	}
	vectors := map[uint][]float64{}
	if strategy != "keyword" {
		vectors, err = g.searchVectors(ctx, docs, settings.Embedding)
		if err != nil {
			return nil, err
		}
	}
	var qv []float64
	if len(vectors) > 0 {
		emb, embedErr := g.embedSearch(ctx, settings, []string{query})
		if embedErr != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			out.Warning = "向量检索暂不可用，已降级为关键词检索。"
			if strategy == "semantic" {
				out.Warning = "向量检索暂不可用，本次没有语义候选。"
			}
		} else {
			qv = emb[0]
		}
	}
	if strategy != "keyword" && settings.Embedding.BaseURL != "" && len(vectors) < len(docs) {
		out.Warning += "部分工具尚无当前版本的向量索引，请管理员更新索引。"
	}
	lexical := g.lexicalIndex(scope, docs).scores(query)
	ranks := make([]searchRank, len(docs))
	for i, d := range docs {
		r := searchRank{Index: i}
		if strategy != "semantic" {
			r.Lexical = lexical[i]
		}
		if v, ok := vectors[d.Tool.Id]; ok && qv != nil {
			if len(v) != len(qv) {
				out.Warning = "向量维度不匹配，已跳过失效向量，请重建索引。"
			} else {
				r.Semantic = cosine(qv, v)
			}
		}
		ranks[i] = r
	}
	// Reciprocal rank fusion avoids pretending lexical and cosine scales match.
	lex := append([]searchRank{}, ranks...)
	sem := append([]searchRank{}, ranks...)
	sort.SliceStable(lex, func(i, j int) bool { return lex[i].Lexical > lex[j].Lexical })
	sort.SliceStable(sem, func(i, j int) bool { return sem[i].Semantic > sem[j].Semantic })
	for pos, r := range lex {
		if r.Lexical > 0 {
			ranks[r.Index].Score += 1 / float64(61+pos)
		}
	}
	for pos, r := range sem {
		if r.Semantic > 0 {
			ranks[r.Index].Score += 1 / float64(61+pos)
		}
	}
	for i := range ranks {
		if strategy == "keyword" {
			ranks[i].Score = ranks[i].Lexical
		}
		if strategy == "semantic" {
			ranks[i].Score = ranks[i].Semantic
		}
	}
	exactName := func(r searchRank) bool {
		tool := docs[r.Index].Tool
		return strings.EqualFold(query, tool.GatewayName) || strings.EqualFold(query, tool.Name)
	}
	sort.SliceStable(ranks, func(i, j int) bool {
		if exactName(ranks[i]) != exactName(ranks[j]) {
			return exactName(ranks[i])
		}
		if ranks[i].Score == ranks[j].Score {
			return docs[ranks[i].Index].Tool.GatewayName < docs[ranks[j].Index].Tool.GatewayName
		}
		return ranks[i].Score > ranks[j].Score
	})

	// A rank score is not a calibrated confidence. Preserve the compatibility
	// flag as a request to inspect definitions, never as a reason to expand top-K.
	best := ranks[0]
	exact := exactName(best)
	out.Uncertain = !exact
	out.Hint = "候选按相关性排序，分数不代表适用概率；请用 describe_tool 确认工具定义后再执行。"
	if strategy == "semantic" && qv == nil {
		if out.Warning == "" {
			out.Warning = "没有可用的语义索引，请先配置模型并更新索引。"
		}
	}
	useReranker := settings.SearchRerankEnabled && strategy == "hybrid"
	if rerank != nil {
		useReranker = *rerank
	}
	if useReranker && !exact {
		shortlisted := []searchRank{}
		for _, rank := range ranks {
			if rank.Score > 0 && len(shortlisted) < limit*3 {
				shortlisted = append(shortlisted, rank)
			}
		}
		if len(shortlisted) > 0 {
			refined, refineErr := g.rerankSearch(ctx, settings, scope, query, docs, shortlisted)
			if refineErr != nil {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				reason := ""
				var validation ValidationError
				if errors.As(refineErr, &validation) {
					reason = "（" + validation.Message + "）"
				}
				out.Warning += " 模型复核暂不可用" + reason + "，已返回基础检索候选。"
			} else {
				ranks = refined
				out.Reranked = true
			}
		}
	}
	matching := 0
	for _, r := range ranks {
		if r.Score <= 0 && !exactName(r) {
			continue
		}
		matching++
		if len(out.Tools) >= limit {
			continue
		}
		d := docs[r.Index]
		var def mcp.Tool
		_ = json.Unmarshal([]byte(d.Tool.Definition), &def)
		var readOnly *bool
		if def.Annotations != nil {
			v := def.Annotations.ReadOnlyHint
			readOnly = &v
		}
		out.Tools = append(out.Tools, model.ToolSearchHit{Name: d.Tool.GatewayName, Server: d.Server, Description: shortText(d.Description, 180), Score: math.Round(r.Score*100000) / 100000, ReadOnly: readOnly})
	}
	out.HasMore = matching > len(out.Tools)
	if len(out.Tools) == 0 {
		out.Hint = "未找到可靠候选。请使用业务对象、操作名称、来源服务或别名改写查询。"
	}
	return out, nil
}
