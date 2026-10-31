package service

import (
	"context"
	"math"
	"sort"
	"time"

	"github.com/veken/veken-mcp-gateway/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func vectorFingerprint(d searchDocument, p model.SearchProvider) string {
	return searchHash(p.BaseURL, p.Model, toolFingerprint(d.Tool), d.Text)
}
func (g *Gateway) searchVectors(ctx context.Context, docs []searchDocument, p model.SearchProvider) (map[uint][]float64, error) {
	out := map[uint][]float64{}
	if p.BaseURL == "" || len(docs) == 0 {
		return out, nil
	}
	for start := 0; start < len(docs); start += 400 {
		batch := docs[start:min(start+400, len(docs))]
		ids := []uint{}
		expected := map[uint]string{}
		for _, d := range batch {
			ids = append(ids, d.Tool.Id)
			expected[d.Tool.Id] = vectorFingerprint(d, p)
		}
		var rows []model.SearchVector
		if err := g.Repo.DB.WithContext(ctx).Where("tool_id IN ?", ids).Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, v := range rows {
			if v.Fingerprint == expected[v.ToolID] && validVector(v.Vector) {
				out[v.ToolID] = v.Vector
			}
		}
	}
	return out, nil
}
func validVector(v []float64) bool {
	if len(v) == 0 || len(v) > 16384 {
		return false
	}
	norm := 0.0
	for _, x := range v {
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return false
		}
		norm += x * x
	}
	return norm > 0 && !math.IsInf(norm, 0)
}
func (g *Gateway) embedSearch(ctx context.Context, settings *model.SearchSettings, texts []string) ([][]float64, error) {
	stored, err := g.Repo.SearchConfig(ctx)
	if err != nil {
		return nil, err
	}
	if stored.Version != settings.Version {
		return nil, ConflictError{"模型配置已变更，请重试"}
	}
	// Bound the entire operation, including multiple provider-sized requests.
	caller := ctx
	ctx, cancel := context.WithTimeout(ctx, searchProviderTimeout)
	defer cancel()
	out := make([][]float64, len(texts))
	dim := 0
	// Some compatible providers (including text-embedding-v4) accept at most
	// ten texts per request. Keep the index transaction batch independent.
	for start := 0; start < len(texts); start += 10 {
		end := min(start+10, len(texts))
		var response searchEmbeddingResponse
		if err := searchProviderPOST(ctx, settings.Embedding, stored.EmbeddingKey, "/embeddings", map[string]any{"model": settings.Embedding.Model, "input": texts[start:end], "encoding_format": "float"}, &response); err != nil {
			if caller.Err() == nil && ctx.Err() == context.DeadlineExceeded {
				return nil, ValidationError{"模型服务响应超时（30 秒），请检查模型服务状态"}
			}
			return nil, err
		}
		if len(response.Data) != end-start {
			return nil, ValidationError{"Embedding 返回数量不匹配"}
		}
		for _, v := range response.Data {
			if v.Index < 0 || v.Index >= end-start || out[start+v.Index] != nil || !validVector(v.Embedding) {
				return nil, ValidationError{"Embedding 向量或索引无效"}
			}
			if dim == 0 {
				dim = len(v.Embedding)
			}
			if len(v.Embedding) != dim {
				return nil, ValidationError{"Embedding 维度不一致"}
			}
			out[start+v.Index] = v.Embedding
		}
	}

	return out, nil
}

type SearchIndexResult struct {
	Processed    int `json:"processed"`
	Remaining    int `json:"remaining"`
	Total        int `json:"total"`
	NextCursor   int `json:"nextCursor"`
	IndexedCount int `json:"indexedCount"`
}

func (g *Gateway) IndexSearchTools(ctx context.Context, scope string, force ...bool) (*SearchIndexResult, error) {
	return g.IndexSearchToolsBatch(ctx, scope, len(force) > 0 && force[0], 0)
}

// Every request handles one cancellable batch. Forced rebuilds replace vectors
// only after success and use a cursor instead of deleting the entire index.
func (g *Gateway) IndexSearchToolsBatch(ctx context.Context, scope string, force bool, cursor int) (*SearchIndexResult, error) {
	resolved, err := g.resolveSearchScope(ctx, scope, false)
	if err != nil {
		return nil, err
	}
	sort.Slice(resolved.Tools, func(i, j int) bool { return resolved.Tools[i].Id < resolved.Tools[j].Id })
	docs, err := g.searchDocuments(ctx, resolved.Tools)
	if err != nil {
		return nil, err
	}
	settings, err := g.SearchSettings(ctx)
	if err != nil {
		return nil, err
	}
	if settings.Embedding.BaseURL == "" {
		return nil, ValidationError{"请先配置 Embedding 模型"}
	}
	if cursor < 0 || cursor > len(docs) || (!force && cursor != 0) {
		return nil, ValidationError{"索引批次位置无效，请重新开始"}
	}
	vectors, err := g.searchVectors(ctx, docs, settings.Embedding)
	if err != nil {
		return nil, err
	}
	missing := []searchDocument{}
	for _, d := range docs {
		if _, ok := vectors[d.Tool.Id]; !ok {
			missing = append(missing, d)
		}
	}
	out := &SearchIndexResult{Total: len(docs), Remaining: len(missing), IndexedCount: len(vectors)}
	batch := missing[:min(len(missing), 16)]
	if force {
		end := min(cursor+16, len(docs))
		batch = docs[cursor:end]
		out.NextCursor, out.Remaining = end, len(docs)-end
	}
	if len(batch) == 0 {
		return out, nil
	}
	texts := make([]string, len(batch))
	for i, d := range batch {
		texts[i] = d.Text
	}
	embeddings, err := g.embedSearch(ctx, settings, texts)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	fresh, err := g.resolveSearchScope(ctx, scope, false)
	if err != nil {
		return nil, err
	}
	current, err := g.SearchSettings(ctx)
	if err != nil {
		return nil, err
	}
	freshDocs, err := g.searchDocuments(ctx, fresh.Tools)
	if err != nil {
		return nil, err
	}
	fingerprints := map[uint]string{}
	for _, d := range freshDocs {
		fingerprints[d.Tool.Id] = vectorFingerprint(d, current.Embedding)
	}
	if settings.Version != current.Version {
		return nil, ConflictError{"模型配置已变化，请重新更新索引"}
	}
	for _, d := range batch {
		if fingerprints[d.Tool.Id] != vectorFingerprint(d, settings.Embedding) {
			return nil, ConflictError{"工具或已发布检索信息已变化，请重新更新索引"}
		}
	}
	err = g.Repo.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for i, d := range batch {
			if err := ctx.Err(); err != nil {
				return err
			}
			row := model.SearchVector{ToolID: d.Tool.Id, Fingerprint: vectorFingerprint(d, settings.Embedding), Vector: embeddings[i], UpdatedAt: time.Now().UTC()}
			if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "tool_id"}}, DoUpdates: clause.AssignmentColumns([]string{"fingerprint", "vector", "updated_at"})}).Create(&row).Error; err != nil {
				return err
			}
		}
		return ctx.Err()
	})
	if err != nil {
		return nil, err
	}
	for i, d := range batch {
		vectors[d.Tool.Id] = embeddings[i]
	}
	out.Processed, out.IndexedCount = len(batch), len(vectors)
	if !force {
		out.Remaining = len(missing) - len(batch)
	}
	return out, nil
}
