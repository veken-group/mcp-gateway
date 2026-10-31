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

	"github.com/veken/veken-mcp-gateway/internal/model"
)

func TestSearchDefaultsScopesAndReviewLifecycle(t *testing.T) {
	g := virtualServiceGateway(t)
	ctx := context.Background()
	a := virtualServiceServer(t, g.Repo.DB, "Orders", "orders", true)
	b := virtualServiceServer(t, g.Repo.DB, "Payments", "payments", true)
	order := virtualServiceTool(t, g.Repo.DB, a, "lookup", true)
	virtualServiceTool(t, g.Repo.DB, b, "charge", true)
	virtualServiceTool(t, g.Repo.DB, a, "disabled", false)
	settings, err := g.SearchSettings(ctx)
	if err != nil || settings.ToolGenerationEnabled || settings.EntryGenerationEnabled || settings.Version != 0 {
		t.Fatalf("defaults=%+v err=%v", settings, err)
	}
	entry, err := g.SearchEntry(ctx, "global")
	if err != nil || entry.Mode != "direct" || entry.ToolCount != 2 {
		t.Fatalf("entry=%+v err=%v", entry, err)
	}
	v, err := g.SaveVirtualMCP(ctx, 0, model.VirtualMCPInput{Name: "Only orders", Slug: "only-orders", Sources: []model.VirtualMCPSourceInput{{ServerId: a.Id, Mode: "selected", ToolNames: []string{"lookup"}}}})
	if err != nil {
		t.Fatal(err)
	}
	scope := fmt.Sprintf("virtual:%d", v.Id)
	if _, _, _, err := g.resolveSearchTool(ctx, scope, "payments__charge"); err == nil {
		t.Fatal("cross-entry tool resolved")
	}
	profile, err := g.SearchProfile(ctx, order.Id)
	if err != nil {
		t.Fatal(err)
	}
	input := SearchProfileCommand{Version: profile.Version, SourceHash: profile.SourceHash, Enrichment: model.ToolEnrichment{Purpose: "查询业务订单", Aliases: []string{"查失败订单"}, Tags: []string{"订单"}}}
	draft, err := g.UpdateSearchProfile(ctx, order.Id, "draft", input)
	if err != nil {
		t.Fatal(err)
	}
	hits, err := g.SearchTools(ctx, scope, "失败订单", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits.Tools) != 0 {
		t.Fatalf("unpublished metadata leaked: %+v", hits)
	}
	published, err := g.UpdateSearchProfile(ctx, order.Id, "publish", SearchProfileCommand{Version: draft.Version})
	if err != nil {
		t.Fatal(err)
	}
	hits, err = g.SearchTools(ctx, scope, "失败订单", 1)
	if err != nil || len(hits.Tools) != 1 || hits.Tools[0].Name != "orders__lookup" {
		t.Fatalf("published hits=%+v err=%v", hits, err)
	}
	if _, err := g.UpdateSearchProfile(ctx, order.Id, "draft", input); err == nil {
		t.Fatal("concurrent overwrite accepted")
	}
	// An upstream definition change makes both enhancement and vectors ineligible.
	if err := g.Repo.DB.Model(&order).Update("definition", `{"name":"lookup","description":"new definition","inputSchema":{"type":"object"}}`).Error; err != nil {
		t.Fatal(err)
	}
	stale, err := g.SearchProfile(ctx, order.Id)
	if err != nil || !stale.PublishedStale {
		t.Fatalf("stale=%+v err=%v", stale, err)
	}
	hits, err = g.SearchTools(ctx, scope, "失败订单", 1)
	if err != nil || len(hits.Tools) != 0 {
		t.Fatalf("stale metadata searchable: %+v %v", hits, err)
	}
	if published.Published.Purpose == "" {
		t.Fatal("publish lost content")
	}
	for _, bad := range []string{"", "server:0", "server:01", "virtual:999", "other:1"} {
		if _, err := g.SearchEntry(ctx, bad); err == nil {
			t.Fatalf("invalid scope accepted: %q", bad)
		}
	}
}

func TestEntryDescriptionsReviewAndStaleness(t *testing.T) {
	g := virtualServiceGateway(t)
	ctx := context.Background()
	s := virtualServiceServer(t, g.Repo.DB, "Warehouse", "warehouse", true)
	virtualServiceTool(t, g.Repo.DB, s, "list", true)
	scope := fmt.Sprintf("server:%d", s.Id)
	view, err := g.SearchEntry(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(view.Effective.Search, "Warehouse") {
		t.Fatal("default description not scoped")
	}
	d := model.SearchDescriptions{Search: "search warehouse", Describe: "describe warehouse", Execute: "execute warehouse"}
	view, err = g.UpdateSearchEntry(ctx, "draft", SearchEntryCommand{Scope: scope, Version: view.Version, SourceHash: view.SourceHash, Descriptions: d})
	if err != nil {
		t.Fatal(err)
	}
	if view.Effective == d {
		t.Fatal("draft prematurely published")
	}
	view, err = g.UpdateSearchEntry(ctx, "publish", SearchEntryCommand{Scope: scope, Version: view.Version})
	if err != nil {
		t.Fatal(err)
	}
	if view.Effective != d {
		t.Fatal("publish did not take effect")
	}
	view, err = g.UpdateSearchEntry(ctx, "draft", SearchEntryCommand{Scope: scope, Version: view.Version, SourceHash: view.SourceHash, Descriptions: d})
	if err != nil {
		t.Fatal(err)
	}
	virtualServiceTool(t, g.Repo.DB, s, "new_tool", true)
	fresh, err := g.SearchEntry(ctx, scope)
	if err != nil || !fresh.PublishedStale || !fresh.DraftStale || fresh.Effective == d {
		t.Fatalf("fresh=%+v err=%v", fresh, err)
	}
	if _, err := g.UpdateSearchEntry(ctx, "publish", SearchEntryCommand{Scope: scope, Version: view.Version}); err == nil {
		t.Fatal("stale draft published")
	}
}

func TestHybridSearchProviderAndFailureFallback(t *testing.T) {
	g := virtualServiceGateway(t)
	ctx := context.Background()
	s := virtualServiceServer(t, g.Repo.DB, "Commerce", "commerce", true)
	shipping := virtualServiceTool(t, g.Repo.DB, s, "shipping", true)
	virtualServiceTool(t, g.Repo.DB, s, "payment", true)
	var embeddingCalls, generationCalls atomic.Int64
	var fail atomic.Bool
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-credential" {
			t.Error("wrong credential")
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v1/embeddings" {
			embeddingCalls.Add(1)
			if fail.Load() {
				w.WriteHeader(503)
				fmt.Fprint(w, "secret provider body test-credential")
				return
			}
			var in struct {
				Input []string `json:"input"`
			}
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
				t.Error(err)
			}
			data := []map[string]any{}
			// Deliberately return embeddings in reverse order; index must be respected.
			for i := len(in.Input) - 1; i >= 0; i-- {
				v := []float64{1, 0}
				if strings.Contains(in.Input[i], "payment") {
					v = []float64{0, 1}
				}
				data = append(data, map[string]any{"index": i, "embedding": v})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
			return
		}
		generationCalls.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": `{"purpose":"追踪物流","tags":["物流"],"aliases":["包裹位置"]}`}}}})
	}))
	defer provider.Close()
	key := "test-credential"
	settings, err := g.SaveSearchSettings(ctx, model.SearchSettingsInput{SearchSettings: model.SearchSettings{Embedding: model.SearchProvider{BaseURL: provider.URL + "/v1", Model: "embeddings-v1"}, Generation: model.SearchProvider{BaseURL: provider.URL + "/v1", Model: "drafts"}}, EmbeddingKey: &key, GenerationKey: &key})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(settings)
	if strings.Contains(string(raw), key) {
		t.Fatal("credential leaked")
	}
	if embeddingCalls.Load() != 0 || generationCalls.Load() != 0 {
		t.Fatal("saving settings triggered generation")
	}
	if _, err := g.UpdateSearchProfile(ctx, shipping.Id, "draft", SearchProfileCommand{Generate: true}); err == nil {
		t.Fatal("generation switch bypassed")
	}
	if generationCalls.Load() != 0 {
		t.Fatal("disabled generation called model")
	}
	index, err := g.IndexSearchTools(ctx, "global")
	if err != nil || index.Processed != 2 || index.Remaining != 0 {
		t.Fatalf("index=%+v err=%v", index, err)
	}
	hits, err := g.SearchTools(ctx, "global", "包裹在哪", 1)
	if err != nil || len(hits.Tools) != 1 || hits.Tools[0].Name != "commerce__shipping" {
		t.Fatalf("semantic search=%+v err=%v", hits, err)
	}
	hits, err = g.SearchTools(ctx, "global", "commerce__payment", 1)
	if err != nil || hits.Tools[0].Name != "commerce__payment" || hits.Uncertain {
		t.Fatalf("exact match not first: %+v %v", hits, err)
	}
	fail.Store(true)
	hits, err = g.SearchTools(ctx, "global", "shipping", 1)
	if err != nil || len(hits.Tools) == 0 || hits.Warning == "" || strings.Contains(hits.Warning, key) {
		t.Fatalf("fallback=%+v err=%v", hits, err)
	}
	fail.Store(false)
	settings.ToolGenerationEnabled = true
	settings, err = g.SaveSearchSettings(ctx, model.SearchSettingsInput{SearchSettings: *settings})
	if err != nil {
		t.Fatal(err)
	}
	profile, err := g.UpdateSearchProfile(ctx, shipping.Id, "draft", SearchProfileCommand{Generate: true})
	if err != nil || !profile.HasDraft || profile.PublishedHash != "" {
		t.Fatalf("generated=%+v err=%v", profile, err)
	}
	if generationCalls.Load() != 1 {
		t.Fatal("unexpected generation count")
	}
	// Changing model invalidates vectors without mixing incompatible spaces.
	settings.Embedding.Model = "embeddings-v2"
	_, err = g.SaveSearchSettings(ctx, model.SearchSettingsInput{SearchSettings: *settings})
	if err != nil {
		t.Fatal(err)
	}
	entry, err := g.SearchEntry(ctx, "global")
	if err != nil || entry.IndexedCount != 0 {
		t.Fatalf("stale vectors retained: %+v %v", entry, err)
	}
	// Changing provider must not inherit its predecessor's secret.
	settings, _ = g.SearchSettings(ctx)
	settings.Embedding.BaseURL = "https://another.example/v1"
	settings, err = g.SaveSearchSettings(ctx, model.SearchSettingsInput{SearchSettings: *settings})
	if err != nil || settings.HasEmbeddingKey {
		t.Fatalf("provider inherited secret: %+v %v", settings, err)
	}
}

func TestEntryGenerationOptInReviewAndSourceChanges(t *testing.T) {
	g := virtualServiceGateway(t)
	ctx := context.Background()
	source := virtualServiceServer(t, g.Repo.DB, "Orders", "orders", true)
	virtualServiceTool(t, g.Repo.DB, source, "lookup", true)
	var requests atomic.Int64
	var changeSource atomic.Bool
	generated := model.SearchDescriptions{Search: "仅搜索 Orders 工具，先查看详情", Describe: "读取 Orders 参数与定义指纹", Execute: "执行 Orders 工具并校验参数"}
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if changeSource.Load() {
			virtualServiceTool(t, g.Repo.DB, source, "arrived_during_generation", true)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": searchJSON(generated)}}}})
	}))
	defer provider.Close()
	settings, err := g.SaveSearchSettings(ctx, model.SearchSettingsInput{SearchSettings: model.SearchSettings{Generation: model.SearchProvider{BaseURL: provider.URL, Model: "drafts"}}})
	if err != nil {
		t.Fatal(err)
	}
	scope := fmt.Sprintf("server:%d", source.Id)
	if _, err := g.UpdateSearchEntry(ctx, "draft", SearchEntryCommand{Scope: scope, Generate: true}); err == nil {
		t.Fatal("disabled entry generation accepted")
	}
	if requests.Load() != 0 {
		t.Fatal("disabled entry generation reached model")
	}
	settings.EntryGenerationEnabled = true
	if _, err := g.SaveSearchSettings(ctx, model.SearchSettingsInput{SearchSettings: *settings}); err != nil {
		t.Fatal(err)
	}
	view, err := g.UpdateSearchEntry(ctx, "draft", SearchEntryCommand{Scope: scope, Generate: true})
	if err != nil || !view.HasDraft || view.Effective == generated {
		t.Fatalf("draft=%+v err=%v", view, err)
	}
	view, err = g.UpdateSearchEntry(ctx, "publish", SearchEntryCommand{Scope: scope, Version: view.Version})
	if err != nil || view.Effective != generated {
		t.Fatalf("published=%+v err=%v", view, err)
	}
	changeSource.Store(true)
	if _, err := g.UpdateSearchEntry(ctx, "draft", SearchEntryCommand{Scope: scope, Version: view.Version, Generate: true}); err == nil {
		t.Fatal("source changed during generation but draft was accepted")
	}
}
