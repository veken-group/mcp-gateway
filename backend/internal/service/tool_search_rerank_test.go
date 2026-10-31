package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/veken/veken-mcp-gateway/internal/model"
)

func TestOptionalSearchRerankerOnlySelectsScopedCandidates(t *testing.T) {
	g := virtualServiceGateway(t)
	ctx := context.Background()
	server := virtualServiceServer(t, g.Repo.DB, "Catalog", "catalog", true)
	a := virtualServiceTool(t, g.Repo.DB, server, "generic", true)
	b := virtualServiceTool(t, g.Repo.DB, server, "specific", true)
	for _, tool := range []model.Tool{a, b} {
		raw, _ := json.Marshal(map[string]any{"name": tool.Name, "description": "retrieve catalog information", "inputSchema": map[string]any{"type": "object"}})
		g.Repo.DB.Model(&model.Tool{}).Where("id = ?", tool.Id).UpdateColumn("definition", string(raw))
	}
	var calls atomic.Int32
	var response atomic.Value
	response.Store(`{"ids":[1]}`)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": response.Load().(string)}}}})
	}))
	defer provider.Close()
	settings, err := g.SaveSearchSettings(ctx, model.SearchSettingsInput{SearchSettings: model.SearchSettings{Generation: model.SearchProvider{BaseURL: provider.URL, Model: "test"}}})
	if err != nil {
		t.Fatal(err)
	}
	// Configuring a model does not opt into automatic query-time calls.
	if _, err = g.SearchTools(ctx, "global", "catalog", 1); err != nil || calls.Load() != 0 {
		t.Fatalf("rerank was not opt-in: %v", err)
	}
	enabled := true
	result, err := g.SearchToolsWithOptions(ctx, "global", "catalog", 1, "hybrid", &enabled)
	if err != nil || !result.Reranked || len(result.Tools) != 1 || result.Tools[0].Name != b.GatewayName {
		t.Fatalf("rerank=%+v %v", result, err)
	}
	response.Store(`{"ids":[]}`)
	result, err = g.SearchToolsWithOptions(ctx, "global", "unrelated catalog request", 1, "hybrid", &enabled)
	if err != nil || !result.Reranked || len(result.Tools) != 0 {
		t.Fatalf("no-match ignored: %+v %v", result, err)
	}
	for i, invalid := range []string{`{"ids":[99]}`, `{"ids":[0,0]}`, `{}`, `not JSON`} {
		response.Store(invalid)
		result, err = g.SearchToolsWithOptions(ctx, "global", fmt.Sprintf("catalog invalid%d", i), 1, "hybrid", &enabled)
		if err != nil || result.Reranked || result.Warning == "" || len(result.Tools) > 1 {
			t.Fatalf("invalid selection trusted: %+v %v", result, err)
		}
	}
	response.Store(`{"ids":[1]}`)
	// Even a valid tool from another scope cannot be returned by the reranker.
	scope := fmt.Sprintf("server:%d", server.Id)
	if err := g.Repo.DB.Model(&model.Tool{}).Where("id = ?", b.Id).UpdateColumn("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	result, err = g.SearchToolsWithOptions(ctx, scope, "catalog", 1, "hybrid", &enabled)
	if err != nil || result.Reranked || len(result.Tools) != 1 || result.Tools[0].Name != a.GatewayName {
		t.Fatalf("out-of-scope selection trusted: %+v %v", result, err)
	}
	before := calls.Load()
	if _, err = g.SearchToolsWithOptions(ctx, scope, a.GatewayName, 1, "hybrid", &enabled); err != nil || calls.Load() != before {
		t.Fatal("exact name unnecessarily reranked")
	}
	// Default enablement requires a configured model, not a generation permission.
	settings.SearchRerankEnabled = true
	_, err = g.SaveSearchSettings(ctx, model.SearchSettingsInput{SearchSettings: *settings})
	if err != nil {
		t.Fatal(err)
	}
	response.Store(`{"ids":[0]}`)
	result, err = g.SearchTools(ctx, scope, "catalog", 1)
	if err != nil || !result.Reranked {
		t.Fatalf("enabled default ignored: %+v %v", result, err)
	}
}

func TestRerankCacheInvalidationAndEmptyResults(t *testing.T) {
	g := virtualServiceGateway(t)
	ctx := context.Background()
	server := virtualServiceServer(t, g.Repo.DB, "Catalog", "catalog", true)
	tool := virtualServiceTool(t, g.Repo.DB, server, "lookup", true)
	var calls atomic.Int32
	var response atomic.Value
	response.Store(`{"ids":[0]}`)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": response.Load().(string)}}}})
	}))
	defer provider.Close()
	settings, err := g.SaveSearchSettings(ctx, model.SearchSettingsInput{SearchSettings: model.SearchSettings{Generation: model.SearchProvider{BaseURL: provider.URL, Model: "test"}}})
	if err != nil {
		t.Fatal(err)
	}
	enabled := true
	search := func(scope, query string) *model.ToolSearchResult {
		t.Helper()
		result, err := g.SearchToolsWithOptions(ctx, scope, query, 1, "hybrid", &enabled)
		if err != nil || !result.Reranked {
			t.Fatalf("result=%+v error=%v", result, err)
		}
		return result
	}
	search("global", "catalog")
	search("global", "catalog")
	if calls.Load() != 1 {
		t.Fatal("repeated query called model")
	}
	search(fmt.Sprintf("server:%d", server.Id), "catalog")
	if calls.Load() != 2 {
		t.Fatal("scope reused cache")
	}
	if err := g.Repo.DB.Model(&model.Tool{}).Where("id = ?", tool.Id).UpdateColumn("definition", `{"name":"lookup","description":"changed catalog","inputSchema":{"type":"object"}}`).Error; err != nil {
		t.Fatal(err)
	}
	search("global", "catalog")
	if calls.Load() != 3 {
		t.Fatal("changed description reused cache")
	}
	if err := g.Repo.DB.Model(&model.Tool{}).Where("id = ?", tool.Id).UpdateColumn("definition", `{"name":"lookup","description":"changed catalog","inputSchema":{"type":"object","additionalProperties":false}}`).Error; err != nil {
		t.Fatal(err)
	}
	search("global", "catalog")
	if calls.Load() != 4 {
		t.Fatal("schema-only change reused cache")
	}
	settings.Generation.Model = "another-model"
	if _, err = g.SaveSearchSettings(ctx, model.SearchSettingsInput{SearchSettings: *settings}); err != nil {
		t.Fatal(err)
	}
	search("global", "catalog")
	if calls.Load() != 5 {
		t.Fatal("changed model reused cache")
	}
	g.rerankMu.Lock()
	for key, entry := range g.rerankCache {
		entry.expires = time.Now().Add(-time.Second)
		g.rerankCache[key] = entry
	}
	g.rerankMu.Unlock()
	search("global", "catalog")
	if calls.Load() != 6 {
		t.Fatal("expired decision reused")
	}
	response.Store(`{"ids":[]}`)
	first := search("global", "catalog no applicable tool")
	second := search("global", "catalog no applicable tool")
	if len(first.Tools) != 0 || len(second.Tools) != 0 || calls.Load() != 7 {
		t.Fatal("empty selection not cached correctly")
	}
}

func TestRerankReasoningBudgetAndTruncation(t *testing.T) {
	g := virtualServiceGateway(t)
	ctx := context.Background()
	server := virtualServiceServer(t, g.Repo.DB, "Catalog", "catalog", true)
	virtualServiceTool(t, g.Repo.DB, server, "lookup", true)
	var calls atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var body struct {
			Thinking *struct {
				Type string `json:"type"`
			} `json:"thinking"`
			MaxTokens int `json:"max_tokens"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if body.Thinking != nil && body.Thinking.Type == "disabled" {
			if body.MaxTokens != 512 {
				t.Error("fast output budget changed")
			}
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"content":"{\"ids\":[0]}"}}]}`))
		} else {
			if body.MaxTokens < 4096 {
				t.Error("reasoning tokens underbudgeted")
			}
			// Even syntactically valid content must not be trusted after truncation.
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"length","message":{"content":"{\"ids\":[0]}"}}]}`))
		}
	}))
	defer provider.Close()
	settings := model.SearchSettings{Generation: model.SearchProvider{BaseURL: provider.URL, Model: "reasoning"}}
	enabled := true
	for _, mode := range []string{"", "enabled", "disabled"} {
		settings.SearchRerankThinking = mode
		value, err := g.SaveSearchSettings(ctx, model.SearchSettingsInput{SearchSettings: settings})
		if err != nil {
			t.Fatal(err)
		}
		settings = *value
		result, err := g.SearchToolsWithOptions(ctx, "global", "catalog", 1, "hybrid", &enabled)
		if err != nil {
			t.Fatal(err)
		}
		if mode == "disabled" {
			if !result.Reranked || result.Warning != "" {
				t.Fatalf("fast mode did not succeed: %+v", result)
			}
		} else if result.Reranked || !strings.Contains(result.Warning, "截断") {
			t.Fatalf("truncated output accepted: %+v", result)
		}
	}
	if calls.Load() != 3 {
		t.Fatal("model config did not invalidate cached decision")
	}
	settings.SearchRerankThinking = "unsupported"
	if _, err := g.SaveSearchSettings(ctx, model.SearchSettingsInput{SearchSettings: settings}); err == nil {
		t.Fatal("invalid thinking mode accepted")
	}
}
