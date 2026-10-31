package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/veken/veken-mcp-gateway/internal/model"
)

func TestGenerateSingleEntryDescriptionPreservesSiblings(t *testing.T) {
	g := virtualServiceGateway(t)
	ctx := context.Background()
	server := virtualServiceServer(t, g.Repo.DB, "Orders", "orders", true)
	tool := virtualServiceTool(t, g.Repo.DB, server, "lookup", true)
	scope := fmt.Sprintf("server:%d", server.Id)
	var calls atomic.Int32
	var change atomic.Bool
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if change.Load() {
			g.Repo.DB.Model(&model.Tool{}).Where("id = ?", tool.Id).UpdateColumn("definition", `{"name":"lookup","description":"changed","inputSchema":{"type":"object"}}`)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": `{"description":"仅查询当前入口工具，先确认需求"}`}}}})
	}))
	defer provider.Close()
	view, _ := g.SearchEntry(ctx, scope)
	original := model.SearchDescriptions{Search: "manual search", Describe: "manual describe", Execute: "manual execute"}
	cmd := SearchEntryCommand{Scope: scope, Version: view.Version, SourceHash: view.SourceHash, Generate: true, Field: "search", Descriptions: original}
	if _, err := g.UpdateSearchEntry(ctx, "draft", cmd); err == nil || calls.Load() != 0 {
		t.Fatal("disabled generation invoked")
	}
	_, err := g.SaveSearchSettings(ctx, model.SearchSettingsInput{SearchSettings: model.SearchSettings{EntryGenerationEnabled: true, Generation: model.SearchProvider{BaseURL: provider.URL, Model: "test"}}})
	if err != nil {
		t.Fatal(err)
	}
	generated, err := g.UpdateSearchEntry(ctx, "draft", cmd)
	if err != nil || generated.Draft.Describe != original.Describe || generated.Draft.Execute != original.Execute || generated.Draft.Search == original.Search || !generated.HasDraft {
		t.Fatalf("siblings overwritten: %+v %v", generated, err)
	}
	if generated.Effective.Search == generated.Draft.Search {
		t.Fatal("generation published automatically")
	}
	before := generated.Draft
	cmd.Version, cmd.Descriptions = generated.Version, before
	cmd.Field = "unknown"
	if _, err := g.UpdateSearchEntry(ctx, "draft", cmd); err == nil || calls.Load() != 1 {
		t.Fatal("invalid target called provider")
	}
	cmd.Field = "describe"
	next, err := g.UpdateSearchEntry(ctx, "draft", cmd)
	if err != nil || next.Draft.Search != before.Search || next.Draft.Execute != before.Execute {
		t.Fatalf("regeneration lost siblings: %+v %v", next, err)
	}
	cmd.Version, cmd.Descriptions = next.Version, next.Draft
	change.Store(true)
	if _, err := g.UpdateSearchEntry(ctx, "draft", cmd); err == nil {
		t.Fatal("source change accepted")
	}
	stored, _ := g.SearchEntry(ctx, scope)
	if stored.Version != next.Version || stored.Draft != next.Draft {
		t.Fatal("failed generation changed draft")
	}
}

func TestSingleToolReembeddingPreservesOtherVectorsAndFailures(t *testing.T) {
	g := virtualServiceGateway(t)
	ctx := context.Background()
	server := virtualServiceServer(t, g.Repo.DB, "Orders", "orders", true)
	tool := virtualServiceTool(t, g.Repo.DB, server, "lookup", true)
	other := virtualServiceTool(t, g.Repo.DB, server, "list", true)
	var fail, change atomic.Bool
	var lastCount atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail.Load() {
			http.Error(w, "test failure", http.StatusBadRequest)
			return
		}
		var request struct {
			Input []string `json:"input"`
		}
		_ = json.NewDecoder(r.Body).Decode(&request)
		lastCount.Store(int32(len(request.Input)))
		if change.Load() {
			g.Repo.DB.Model(&model.Tool{}).Where("id = ?", tool.Id).UpdateColumn("definition", `{"name":"lookup","description":"updated","inputSchema":{"type":"object"}}`)
		}
		data := []any{}
		for i := range request.Input {
			data = append(data, map[string]any{"index": i, "embedding": []float64{1, 2}})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer provider.Close()
	_, err := g.SaveSearchSettings(ctx, model.SearchSettingsInput{SearchSettings: model.SearchSettings{Embedding: model.SearchProvider{BaseURL: provider.URL, Model: "embed"}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = g.IndexSearchTools(ctx, "global"); err != nil {
		t.Fatal(err)
	}
	var sibling model.SearchVector
	g.Repo.DB.First(&sibling, "tool_id = ?", other.Id)
	state, err := g.ToolSearchIndex(ctx, tool.Id, true)
	if err != nil || !state.Indexed || lastCount.Load() != 1 {
		t.Fatalf("not single rebuild: %+v %v", state, err)
	}
	var siblingAfter model.SearchVector
	g.Repo.DB.First(&siblingAfter, "tool_id = ?", other.Id)
	if sibling.Fingerprint != siblingAfter.Fingerprint || !sibling.UpdatedAt.Equal(siblingAfter.UpdatedAt) {
		t.Fatal("sibling changed")
	}
	var before model.SearchVector
	g.Repo.DB.First(&before, "tool_id = ?", tool.Id)
	fail.Store(true)
	if _, err = g.ToolSearchIndex(ctx, tool.Id, true); err == nil {
		t.Fatal("provider failure ignored")
	}
	fail.Store(false)
	change.Store(true)
	if _, err = g.ToolSearchIndex(ctx, tool.Id, true); err == nil {
		t.Fatal("source change accepted")
	}
	var after model.SearchVector
	g.Repo.DB.First(&after, "tool_id = ?", tool.Id)
	if before.Fingerprint != after.Fingerprint || !before.UpdatedAt.Equal(after.UpdatedAt) {
		t.Fatal("failed rebuild destroyed previous vector")
	}
	state, err = g.ToolSearchIndex(ctx, tool.Id, false)
	if err != nil || state.Indexed || !state.Stale {
		t.Fatalf("stale status incorrect: %+v %v", state, err)
	}
	change.Store(false)
	g.Repo.DB.Model(&model.Tool{}).Where("id = ?", tool.Id).UpdateColumn("enabled", false)
	if _, err = g.ToolSearchIndex(ctx, tool.Id, true); err == nil || !strings.Contains(err.Error(), "停用") {
		t.Fatalf("disabled tool indexed: %v", err)
	}
	if _, err = g.ToolSearchIndex(ctx, 999999, true); err == nil {
		t.Fatal("unknown tool indexed")
	}
}

func TestIndexBatchCancellationAndForcedCursorPreserveCompletedVectors(t *testing.T) {
	g := virtualServiceGateway(t)
	ctx := context.Background()
	server := virtualServiceServer(t, g.Repo.DB, "Orders", "orders", true)
	for i := 0; i < 20; i++ {
		virtualServiceTool(t, g.Repo.DB, server, fmt.Sprintf("tool-%d", i), true)
	}
	var block atomic.Bool
	started := make(chan struct{}, 1)
	canceled := make(chan struct{}, 1)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Input []string `json:"input"`
		}
		_ = json.NewDecoder(r.Body).Decode(&input)
		if block.Load() {
			started <- struct{}{}
			<-r.Context().Done()
			canceled <- struct{}{}
			return
		}
		data := []any{}
		for i := range input.Input {
			data = append(data, map[string]any{"index": i, "embedding": []float64{1, 2}})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer provider.Close()
	_, err := g.SaveSearchSettings(ctx, model.SearchSettingsInput{SearchSettings: model.SearchSettings{Embedding: model.SearchProvider{BaseURL: provider.URL, Model: "embed"}}})
	if err != nil {
		t.Fatal(err)
	}
	for {
		result, err := g.IndexSearchTools(ctx, "global")
		if err != nil {
			t.Fatal(err)
		}
		if result.Remaining == 0 {
			break
		}
	}
	var before []model.SearchVector
	g.Repo.DB.Order("tool_id").Find(&before)
	block.Store(true)
	requestCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := g.IndexSearchToolsBatch(requestCtx, "global", true, 0); done <- err }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("embedding not started")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancel lost: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("stop did not cancel active batch")
	}
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("provider request not canceled")
	}
	var after []model.SearchVector
	g.Repo.DB.Order("tool_id").Find(&after)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("canceling a rebuild removed or changed completed vectors")
	}
	block.Store(false)
	first, err := g.IndexSearchToolsBatch(ctx, "global", true, 0)
	if err != nil || first.Processed != 16 || first.Remaining != 4 || first.NextCursor != 16 || first.IndexedCount != 20 {
		t.Fatalf("first cursor batch: %+v %v", first, err)
	}
	second, err := g.IndexSearchToolsBatch(ctx, "global", true, first.NextCursor)
	if err != nil || second.Processed != 4 || second.Remaining != 0 || second.NextCursor != 20 || second.IndexedCount != 20 {
		t.Fatalf("second cursor batch: %+v %v", second, err)
	}
	if _, err := g.IndexSearchToolsBatch(ctx, "global", true, 100); err == nil {
		t.Fatal("invalid cursor accepted")
	}
}

func TestSearchProviderErrorsDistinguishTimeoutAndUserCancellation(t *testing.T) {
	caller := context.Background()
	expired, cancel := context.WithDeadline(caller, time.Now().Add(-time.Second))
	defer cancel()
	err := searchProviderError(caller, expired, context.DeadlineExceeded)
	var validation ValidationError
	if !errors.As(err, &validation) || !strings.Contains(err.Error(), "30 秒") {
		t.Fatalf("timeout hidden as generic failure: %v", err)
	}
	stopped, stop := context.WithCancel(caller)
	stop()
	if err := searchProviderError(stopped, stopped, context.Canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("user cancellation lost: %v", err)
	}
	err = searchProviderError(caller, caller, &net.OpError{Op: "dial", Net: "tcp", Err: context.DeadlineExceeded})
	if !errors.As(err, &validation) || !strings.Contains(err.Error(), "网络或 VPN") {
		t.Fatalf("connection error not actionable: %v", err)
	}
}
