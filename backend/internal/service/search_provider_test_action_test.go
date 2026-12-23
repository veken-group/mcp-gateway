package service

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/veken/veken-mcp-gateway/internal/model"
)

func TestSearchProviderDraftTestsDoNotSaveOrEnableGeneration(t *testing.T) {
	g := virtualServiceGateway(t)
	ctx := context.Background()
	calls := 0
	key := rand.Text()
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("Authorization") != "Bearer "+key {
			t.Error("saved credential missing")
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["model"] != "draft-model" {
			t.Error("draft model not tested")
		}
		switch r.URL.Path {
		case "/v1/embeddings":
			_, _ = w.Write([]byte(`{"data":[{"index":0,"embedding":[0.2,0.5]}]}`))
		case "/v1/chat/completions":
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"OK"}}]}`))
		default:
			t.Errorf("incorrect endpoint %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer provider.Close()

	saved, err := g.SaveSearchSettings(ctx, model.SearchSettingsInput{SearchSettings: model.SearchSettings{
		Embedding:  model.SearchProvider{BaseURL: provider.URL + "/v1/embeddings", Model: "saved-model"},
		Generation: model.SearchProvider{BaseURL: provider.URL + "/v1/chat/completions", Model: "saved-model"},
	}, EmbeddingKey: &key, GenerationKey: &key})
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"embedding", "generation"} {
		p := saved.Embedding
		if kind == "generation" {
			p = saved.Generation
		}
		p.Model = "draft-model"
		result, err := g.TestSearchProvider(ctx, SearchProviderTestInput{Kind: kind, Provider: p, Version: saved.Version})
		if err != nil {
			t.Fatal(err)
		}
		if kind == "embedding" && result.Dimensions != 2 {
			t.Fatal("dimensions missing")
		}
	}
	after, _ := g.SearchSettings(ctx)
	if after.Version != saved.Version || after.Embedding.Model != "saved-model" || after.ToolGenerationEnabled || after.EntryGenerationEnabled {
		t.Fatal("test persisted draft or enabled generation")
	}
	if calls != 2 {
		t.Fatalf("calls=%d", calls)
	}
}

func TestSearchProviderDraftCredentialIsolationAndInvalidResponse(t *testing.T) {
	g := virtualServiceGateway(t)
	ctx := context.Background()
	calls := 0
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("Authorization") != "" {
			t.Error("credential leaked to changed address or clear-key test")
		}
		_, _ = w.Write([]byte(`{"data":[{"index":0,"embedding":[0,0]}]}`))
	}))
	defer provider.Close()
	key := rand.Text()
	saved, err := g.SaveSearchSettings(ctx, model.SearchSettingsInput{SearchSettings: model.SearchSettings{Embedding: model.SearchProvider{BaseURL: "http://previous.invalid/v1", Model: "old"}}, EmbeddingKey: &key})
	if err != nil {
		t.Fatal(err)
	}
	in := SearchProviderTestInput{Kind: "embedding", Provider: model.SearchProvider{BaseURL: provider.URL, Model: "new"}, Version: saved.Version}
	if _, err = g.TestSearchProvider(ctx, in); err == nil {
		t.Fatal("invalid zero vector accepted")
	}
	empty := ""
	in.Key = &empty
	if _, err = g.TestSearchProvider(ctx, in); err == nil {
		t.Fatal("invalid response accepted")
	}
	in.Version--
	if _, err = g.TestSearchProvider(ctx, in); err == nil || calls != 2 {
		t.Fatal("stale config called provider")
	}
	in.Kind = "invalid"
	if _, err = g.TestSearchProvider(ctx, in); err == nil || calls != 2 {
		t.Fatal("invalid kind called provider")
	}
}

func TestGenerationConnectionTestReservesReasoningBudget(t *testing.T) {
	g := virtualServiceGateway(t)
	var calls atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			MaxTokens int `json:"max_tokens"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		calls.Add(1)
		if body.MaxTokens < searchReasoningTokenBudget {
			t.Error("test could truncate a reasoning-only response")
		}
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"content":"OK"}}]}`))
	}))
	defer provider.Close()
	_, err := g.TestSearchProvider(context.Background(), SearchProviderTestInput{Kind: "generation", Provider: model.SearchProvider{BaseURL: provider.URL, Model: "reasoning-model"}})
	if err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatal("generation test did not invoke provider exactly once")
	}
}
