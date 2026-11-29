package handler_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/veken/veken-mcp-gateway/internal/model"
)

func TestToolChangesSyncPreviewPublishHTTP(t *testing.T) {
	svc, gateway, _, _ := newVirtualFixture(t)
	svc.NotificationSMTPEnabled = true
	var version atomic.Int32
	version.Store(1)
	upstream := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server {
		server := mcp.NewServer(&mcp.Implementation{Name: "changing", Version: "1"}, nil)
		description := "old"
		if version.Load() > 1 {
			description = "new"
		}
		fn := func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{}, nil
		}
		server.AddTool(&mcp.Tool{Name: "keep", Description: description, InputSchema: map[string]any{"type": "object"}}, fn)
		other := "removed"
		if version.Load() > 1 {
			other = "added"
		}
		server.AddTool(&mcp.Tool{Name: other, InputSchema: map[string]any{"type": "object"}}, fn)
		return server
	}, &mcp.StreamableHTTPOptions{Stateless: true}))
	defer upstream.Close()
	manual := "manual"
	source, err := svc.Save(context.Background(), 0, model.ServerInput{Name: "Changing", Namespace: "changing", URL: upstream.URL, PublishMode: &manual})
	if err != nil {
		t.Fatal(err)
	}
	if source.PublishedCatalogId == 0 || source.PendingCatalogId != 0 || source.ToolCount != 2 {
		t.Fatalf("first sync: %+v", source)
	}
	version.Store(2)
	source, err = svc.Sync(context.Background(), source.Id)
	if err != nil {
		t.Fatal(err)
	}
	pending := source.PendingCatalogId
	if pending == 0 {
		t.Fatal("missing pending")
	}
	rows, err := svc.Repo.Tools(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.GatewayName == "changing__added" {
			t.Fatal("unpublished tool leaked")
		}
		if row.GatewayName == "changing__keep" && !strings.Contains(row.Definition, "old") {
			t.Fatal("live definition changed before publication")
		}
	}
	response, err := http.Get(gateway.URL + "/api/v1/tool-changes/" + strconv.Itoa(int(pending)))
	if err != nil {
		t.Fatal(err)
	}
	var detail struct {
		Data model.ToolChangeDetail `json:"data"`
	}
	decodeJSON(t, response, &detail)
	if !detail.Data.CanPublish || len(detail.Data.Changes) != 3 || len(detail.Data.PublishChanges) != 3 {
		t.Fatalf("bad preview: %+v", detail.Data)
	}
	list := postJSON(t, gateway.URL+"/api/v1/tool-changes/query", map[string]any{"page": map[string]any{"mode": "offset", "number": 1, "size": 10}, "includeTotal": true})
	payload, _ := io.ReadAll(list.Body)
	list.Body.Close()
	if list.StatusCode != 200 || strings.Contains(string(payload), "inputSchema") {
		t.Fatalf("list exposes heavy definitions: %s", payload)
	}
	var page struct {
		Data struct {
			Total int `json:"total"`
		} `json:"data"`
	}
	if err := json.Unmarshal(payload, &page); err != nil || page.Data.Total < 2 {
		t.Fatalf("list failed: %s %v", payload, err)
	}
	response = postJSON(t, gateway.URL+"/api/v1/servers/"+strconv.Itoa(int(source.Id))+"/publish-tools", map[string]any{"revisionId": pending})
	var published struct {
		Data model.Server `json:"data"`
	}
	decodeJSON(t, response, &published)
	if published.Data.PendingCatalogId != 0 || published.Data.PublishedCatalogId != pending {
		t.Fatal("publish failed")
	}
	client := connectVirtual(t, gateway.URL+"/mcp")
	tools, err := client.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, tool := range tools.Tools {
		if tool.Name == "changing__added" {
			found = true
		}
		if tool.Name == "changing__removed" {
			t.Fatal("deleted tool still visible")
		}
	}
	if !found {
		t.Fatal("published tool not exposed through MCP")
	}
	response = postJSON(t, gateway.URL+"/api/v1/servers/"+strconv.Itoa(int(source.Id))+"/publish-tools", map[string]any{"revisionId": pending})
	defer response.Body.Close()
	if response.StatusCode != 409 {
		t.Fatalf("duplicate publication status=%d", response.StatusCode)
	}
	// An endpoint/credential change cannot silently auto-publish under manual mode.
	headers := map[string]string{"X-Test-Credential": "changed"}
	reset, err := svc.Save(context.Background(), source.Id, model.ServerInput{Name: "Changing", Namespace: "changing", URL: upstream.URL, PublishMode: &manual, Headers: &headers})
	if err != nil {
		t.Fatal(err)
	}
	if reset.PendingCatalogId == 0 || reset.PublishedCatalogId != 0 || reset.ToolCount != 0 {
		t.Fatalf("source reset bypassed manual publication: %+v", reset)
	}
	resetDetail, err := svc.ToolChangeDetail(context.Background(), reset.PendingCatalogId)
	if err != nil || len(resetDetail.Changes) != 0 || resetDetail.NotificationStatus != "unchanged" {
		t.Fatalf("identical source reset was treated as a tool change: %+v %v", resetDetail, err)
	}
	auto := "auto"
	automatic, err := svc.Save(context.Background(), source.Id, model.ServerInput{Name: "Changing", Namespace: "changing", URL: upstream.URL, PublishMode: &auto})
	if err != nil || automatic.PendingCatalogId != 0 || automatic.ToolCount != 2 {
		t.Fatalf("automatic switch did not publish: %+v %v", automatic, err)
	}

}

func TestNewServerDefaultsToAutomaticPublication(t *testing.T) {
	svc, _, _, _ := newVirtualFixture(t)
	var existing model.Server
	if err := svc.Repo.DB.First(&existing).Error; err != nil {
		t.Fatal(err)
	}
	input := model.ServerInput{Name: "Default automatic", Namespace: "default-automatic", URL: *existing.URL}
	created, err := svc.Save(context.Background(), 0, input)
	if err != nil {
		t.Fatal(err)
	}
	if created.PublishMode != "auto" {
		t.Fatalf("default mode = %q", created.PublishMode)
	}
	manual := "manual"
	input.PublishMode = &manual
	if _, err := svc.Save(context.Background(), created.Id, input); err != nil {
		t.Fatal(err)
	}
	input.PublishMode = nil
	updated, err := svc.Save(context.Background(), created.Id, input)
	if err != nil {
		t.Fatal(err)
	}
	if updated.PublishMode != "manual" {
		t.Fatal("omitting mode overwrote an existing manual setting")
	}
}
