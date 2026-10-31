package service

import (
	"context"
	"strings"
	"time"

	"github.com/veken/veken-mcp-gateway/internal/model"
)

// SearchProviderTestInput tests a draft without persisting it or generating metadata.
// A saved key is reused only for the same provider address and config revision.
type SearchProviderTestInput struct {
	Kind     string               `json:"kind"`
	Provider model.SearchProvider `json:"provider"`
	Key      *string              `json:"key"`
	Version  int64                `json:"version"`
}
type SearchProviderTestResult struct {
	DurationMS int64 `json:"durationMS"`
	Dimensions int   `json:"dimensions,omitempty"`
}

func (g *Gateway) TestSearchProvider(ctx context.Context, in SearchProviderTestInput) (*SearchProviderTestResult, error) {
	if in.Kind != "embedding" && in.Kind != "generation" {
		return nil, ValidationError{"请选择 Embedding 或生成模型"}
	}
	if err := validateSearchProvider(&in.Provider); err != nil {
		return nil, err
	}
	if in.Provider.BaseURL == "" {
		return nil, ValidationError{"请先填写模型地址和名称"}
	}
	stored, err := g.Repo.SearchConfig(ctx)
	if err != nil {
		return nil, err
	}
	settings, err := g.SearchSettings(ctx)
	if err != nil {
		return nil, err
	}
	if stored.Version != in.Version || settings.Version != in.Version {
		return nil, ConflictError{"模型配置已变更，请刷新后重试"}
	}
	previous, savedKey := settings.Embedding, stored.EmbeddingKey
	if in.Kind == "generation" {
		previous, savedKey = settings.Generation, stored.GenerationKey
	}
	key := ""
	if in.Key != nil {
		key = strings.TrimSpace(*in.Key)
	} else if previous.BaseURL == in.Provider.BaseURL {
		key = savedKey
	}
	if len(key) > 8192 || strings.ContainsAny(key, "\r\n") {
		return nil, ValidationError{"API Key 无效"}
	}
	start := time.Now()
	out := &SearchProviderTestResult{}
	if in.Kind == "embedding" {
		var response searchEmbeddingResponse
		err = searchProviderPOST(ctx, in.Provider, key, "/embeddings", map[string]any{"model": in.Provider.Model, "input": []string{"connection test"}, "encoding_format": "float"}, &response)
		if err == nil {
			if len(response.Data) != 1 || response.Data[0].Index != 0 || !validVector(response.Data[0].Embedding) {
				return nil, ValidationError{"模型返回了无效的 Embedding 向量"}
			}
			out.Dimensions = len(response.Data[0].Embedding)
		}
	} else {
		var response searchChatResponse
		err = searchProviderPOST(ctx, in.Provider, key, "/chat/completions", map[string]any{"model": in.Provider.Model, "messages": []map[string]string{{"role": "user", "content": "Reply with OK."}}, "max_tokens": searchReasoningTokenBudget}, &response)
		if err == nil && len(response.Choices) == 1 && response.Choices[0].FinishReason == "length" {
			return nil, ValidationError{"模型服务已连通，但测试响应被截断，请调整模型思考设置后重试"}
		}
		if err == nil && (len(response.Choices) == 0 || strings.TrimSpace(response.Choices[0].Message.Content) == "") {
			return nil, ValidationError{"生成模型没有返回有效文本"}
		}
	}
	if err != nil {
		return nil, err
	}
	out.DurationMS = time.Since(start).Milliseconds()
	return out, nil
}
