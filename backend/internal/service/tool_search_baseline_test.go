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

func TestSearchBaselineFieldsStrictLimitAndCatalogInvalidation(t *testing.T) {
	g := virtualServiceGateway(t)
	ctx := context.Background()
	server := virtualServiceServer(t, g.Repo.DB, "Catalog", "catalog", true)
	var tools []model.Tool
	for i := 0; i < 8; i++ {
		tools = append(tools, virtualServiceTool(t, g.Repo.DB, server, fmt.Sprintf("lookup%d", i), true))
	}
	setDefinition := func(tool model.Tool, description, paramDescription string) {
		t.Helper()
		raw, _ := json.Marshal(map[string]any{"name": tool.Name, "description": description, "inputSchema": map[string]any{"type": "object", "properties": map[string]any{"cursor": map[string]string{"type": "string", "description": paramDescription}}}})
		if err := g.Repo.DB.Model(&model.Tool{}).Where("id = ?", tool.Id).UpdateColumn("definition", string(raw)).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, tool := range tools {
		setDefinition(tool, "common catalog lookup", "sharedparameter")
	}
	// Parameter evidence appears after the old 2400-character truncation point.
	setDefinition(tools[3], strings.Repeat("long description ", 250), "paginationneedle 翻页游标")
	for _, query := range []string{"paginationneedle", "翻页游标", "cursor", "ＣＵＲＳＯＲ"} {
		hits, err := g.SearchToolsWithStrategy(ctx, "global", query, 1, "keyword")
		if err != nil || len(hits.Tools) != 1 {
			t.Fatalf("query=%s hits=%+v err=%v", query, hits, err)
		}
		if strings.Contains(query, "needle") || query == "翻页游标" {
			if hits.Tools[0].Name != tools[3].GatewayName {
				t.Fatalf("parameter description not indexed: %+v", hits)
			}
		}
	}
	cached := g.searchIndexes["global"]
	hits, err := g.SearchToolsWithStrategy(ctx, "global", "sharedparameter", 0, "keyword")
	if err != nil || len(hits.Tools) != 5 || !hits.HasMore {
		t.Fatalf("default top-K=%+v err=%v", hits, err)
	}
	if g.searchIndexes["global"] != cached {
		t.Fatal("unchanged catalog rebuilt index")
	}
	for _, limit := range []int{1, 3, 5} {
		hits, err = g.SearchTools(ctx, "global", "lookup", limit)
		if err != nil || len(hits.Tools) > limit {
			t.Fatalf("limit expanded: %+v %v", hits, err)
		}
	}
	setDefinition(tools[3], "changed description", "newparameterneedle")
	hits, err = g.SearchToolsWithStrategy(ctx, "global", "paginationneedle", 5, "keyword")
	if err != nil || len(hits.Tools) != 0 || g.searchIndexes["global"] == cached {
		t.Fatalf("stale catalog: %+v %v", hits, err)
	}
	hits, err = g.SearchToolsWithStrategy(ctx, "global", "newparameterneedle", 5, "keyword")
	if err != nil || len(hits.Tools) != 1 {
		t.Fatalf("new text missing: %+v %v", hits, err)
	}
	if err := g.Repo.DB.Model(&model.Tool{}).Where("id = ?", tools[3].Id).UpdateColumn("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	hits, err = g.SearchToolsWithStrategy(ctx, "global", "newparameterneedle", 5, "keyword")
	if err != nil || len(hits.Tools) != 0 {
		t.Fatalf("disabled tool cached: %+v %v", hits, err)
	}
	// A separately scoped index must not inherit another Server's candidates.
	other := virtualServiceServer(t, g.Repo.DB, "Other", "other", true)
	virtualServiceTool(t, g.Repo.DB, other, "unrelated", true)
	hits, err = g.SearchToolsWithStrategy(ctx, fmt.Sprintf("server:%d", other.Id), "sharedparameter", 5, "keyword")
	if err != nil || len(hits.Tools) != 0 {
		t.Fatalf("scope cache leak: %+v %v", hits, err)
	}
	if _, err = g.SearchToolsWithStrategy(ctx, "global", "test", 5, "invalid"); err == nil {
		t.Fatal("invalid strategy accepted")
	}
	hits, err = g.SearchToolsWithStrategy(ctx, "global", "totallyunrelatedxyz", 5, "keyword")
	if err != nil || len(hits.Tools) != 0 {
		t.Fatalf("unrelated lexical result: %+v %v", hits, err)
	}
}

func TestSearchStrategiesAreIsolatedAndSemanticLimitIsStrict(t *testing.T) {
	g := virtualServiceGateway(t)
	ctx := context.Background()
	server := virtualServiceServer(t, g.Repo.DB, "Catalog", "catalog", true)
	for i := 0; i < 8; i++ {
		virtualServiceTool(t, g.Repo.DB, server, fmt.Sprintf("candidate%d", i), true)
	}
	var calls atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var body struct {
			Input []string `json:"input"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		data := []any{}
		for i := range body.Input {
			data = append(data, map[string]any{"index": i, "embedding": []float64{1, 1}})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer provider.Close()
	_, err := g.SaveSearchSettings(ctx, model.SearchSettingsInput{SearchSettings: model.SearchSettings{Embedding: model.SearchProvider{BaseURL: provider.URL, Model: "test"}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = g.IndexSearchToolsBatch(ctx, "global", false, 0); err != nil {
		t.Fatal(err)
	}
	before := calls.Load()
	hits, err := g.SearchToolsWithStrategy(ctx, "global", "catalog", 1, "keyword")
	if err != nil || len(hits.Tools) != 1 || calls.Load() != before {
		t.Fatalf("keyword invoked model: %+v %v", hits, err)
	}
	for _, strategy := range []string{"semantic", "hybrid"} {
		hits, err = g.SearchToolsWithStrategy(ctx, "global", "a query with no matching words", 1, strategy)
		if err != nil || len(hits.Tools) != 1 || !hits.HasMore {
			t.Fatalf("%s expanded candidates: %+v %v", strategy, hits, err)
		}
	}
	if calls.Load() != before+2 {
		t.Fatal("semantic query not embedded")
	}
}
