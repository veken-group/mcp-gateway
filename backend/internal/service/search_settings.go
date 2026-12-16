package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"strings"

	"github.com/veken/veken-mcp-gateway/internal/model"
	"github.com/veken/veken-mcp-gateway/internal/repo"
)

func searchHash(parts ...string) string {
	raw, _ := json.Marshal(parts)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
func searchJSON(v any) string { raw, _ := json.Marshal(v); return string(raw) }
func searchConflict(err error) error {
	if errors.Is(err, repo.ErrSearchRevision) {
		return ConflictError{err.Error()}
	}
	return err
}
func (g *Gateway) SearchSettings(ctx context.Context) (*model.SearchSettings, error) {
	stored, err := g.Repo.SearchConfig(ctx)
	if err != nil {
		return nil, err
	}
	out := &model.SearchSettings{}
	if stored.Payload != "" {
		if err := json.Unmarshal([]byte(stored.Payload), out); err != nil {
			return nil, err
		}
	}
	out.Version, out.HasEmbeddingKey, out.HasGenerationKey = stored.Version, stored.EmbeddingKey != "", stored.GenerationKey != ""
	return out, nil
}
func validateSearchProvider(p *model.SearchProvider) error {
	p.BaseURL, p.Model = strings.TrimRight(strings.TrimSpace(p.BaseURL), "/"), strings.TrimSpace(p.Model)
	if p.BaseURL == "" && p.Model == "" {
		return nil
	}
	u, err := url.Parse(p.BaseURL)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" || p.Model == "" || len(p.Model) > 200 || len(p.BaseURL) > 2000 {
		return ValidationError{"模型配置需包含有效的 HTTP(S) Base URL 和模型名称，凭证请单独填写"}
	}
	return nil
}
func (g *Gateway) SaveSearchSettings(ctx context.Context, in model.SearchSettingsInput) (*model.SearchSettings, error) {
	if in.SearchRerankThinking != "" && in.SearchRerankThinking != "disabled" && in.SearchRerankThinking != "enabled" {
		return nil, ValidationError{"复核思考模式无效"}
	}

	if err := validateSearchProvider(&in.Embedding); err != nil {
		return nil, err
	}
	if err := validateSearchProvider(&in.Generation); err != nil {
		return nil, err
	}
	if (in.ToolGenerationEnabled || in.EntryGenerationEnabled || in.SearchRerankEnabled) && in.Generation.BaseURL == "" {
		return nil, ValidationError{"启用生成或检索复核前请配置生成模型"}
	}
	stored, err := g.Repo.SearchConfig(ctx)
	if err != nil {
		return nil, err
	}
	if stored.Version != in.Version {
		return nil, ConflictError{"配置已更新，请刷新后重试"}
	}
	// Changing the provider never sends the previous provider's credential to it.
	old, err := g.SearchSettings(ctx)
	if err != nil {
		return nil, err
	}
	if old.Embedding.BaseURL != in.Embedding.BaseURL {
		stored.EmbeddingKey = ""
	}
	if old.Generation.BaseURL != in.Generation.BaseURL {
		stored.GenerationKey = ""
	}
	if in.EmbeddingKey != nil {
		stored.EmbeddingKey = strings.TrimSpace(*in.EmbeddingKey)
	}
	if in.GenerationKey != nil {
		stored.GenerationKey = strings.TrimSpace(*in.GenerationKey)
	}
	if len(stored.EmbeddingKey) > 8192 || len(stored.GenerationKey) > 8192 || strings.ContainsAny(stored.EmbeddingKey+stored.GenerationKey, "\r\n") {
		return nil, ValidationError{"API Key 无效"}
	}
	stored.Payload, stored.Version = searchJSON(in.SearchSettings), in.Version+1
	if err := repo.SaveSearchRevision(ctx, g.Repo.DB, &stored, in.Version); err != nil {
		return nil, searchConflict(err)
	}
	g.InvalidateEntryCache()
	return g.SearchSettings(ctx)
}
