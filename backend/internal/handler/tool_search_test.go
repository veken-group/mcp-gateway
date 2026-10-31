package handler_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"github.com/veken/veken-mcp-gateway/internal/service"
)

func decodeSearchResult(t *testing.T, result *mcp.CallToolResult, out any) {
	t.Helper()
	if result == nil || result.IsError || len(result.Content) != 1 {
		t.Fatalf("unexpected result: %+v", result)
	}
	text, ok := result.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatal("not text")
	}
	if err := json.Unmarshal([]byte(text.Text), out); err != nil {
		t.Fatal(err)
	}
}

func TestSearchModeEndToEndIsolationAndExecution(t *testing.T) {
	g, httpServer, calls, secrets := newVirtualFixture(t)
	ctx := context.Background()
	sources, err := g.Repo.ListServers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	v, err := g.SaveVirtualMCP(ctx, 0, model.VirtualMCPInput{Name: "Echo only", Slug: "echo-only", Sources: []model.VirtualMCPSourceInput{{ServerId: sources[0].Id, Mode: "selected", ToolNames: []string{"echo"}}}})
	if err != nil {
		t.Fatal(err)
	}
	scope := fmt.Sprintf("virtual:%d", v.Id)
	_, err = g.UpdateSearchEntry(ctx, "mode", service.SearchEntryCommand{Scope: scope, Mode: "search"})
	if err != nil {
		t.Fatal(err)
	}
	session := connectVirtual(t, httpServer.URL+"/mcp/echo-only")
	tools, err := session.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 3 {
		t.Fatalf("tools=%+v err=%v", tools, err)
	}
	for _, tool := range tools.Tools {
		if strings.HasPrefix(tool.Name, "fake__") || !strings.Contains(tool.Description, "Echo only") {
			t.Fatalf("wrong meta tool: %+v", tool)
		}
	}
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "search_tools", Arguments: map[string]any{"query": "fake__echo"}})
	if err != nil {
		t.Fatal(err)
	}
	var hits model.ToolSearchResult
	decodeSearchResult(t, result, &hits)
	if len(hits.Tools) != 1 || hits.Tools[0].Name != "fake__echo" {
		t.Fatalf("hits=%+v", hits)
	}
	for _, name := range []string{"describe_tool", "execute_tool"} {
		args := map[string]any{"name": "fake__secret"}
		if name == "execute_tool" {
			args["arguments"] = map[string]any{}
			args["definitionHash"] = "guess"
		}
		result, err = session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err == nil && (result == nil || !result.IsError) {
			t.Fatalf("%s allowed excluded tool", name)
		}
	}
	if secrets.Load() != 0 {
		t.Fatal("excluded tool reached upstream")
	}
	result, err = session.CallTool(ctx, &mcp.CallToolParams{Name: "describe_tool", Arguments: map[string]any{"name": "fake__echo"}})
	if err != nil {
		t.Fatal(err)
	}
	var detail struct {
		DefinitionHash string `json:"definitionHash"`
	}
	decodeSearchResult(t, result, &detail)
	result, err = session.CallTool(ctx, &mcp.CallToolParams{Name: "execute_tool", Arguments: map[string]any{"name": "fake__echo", "definitionHash": detail.DefinitionHash, "arguments": map[string]any{"text": "hi"}}})
	if err != nil || result.IsError || calls.Load() != 1 {
		t.Fatalf("execution=%+v err=%v calls=%d", result, err, calls.Load())
	}
	var record model.ToolCallRecord
	if err := g.Repo.DB.Where("upstream_tool_name = ?", "echo").Order("id DESC").First(&record).Error; err != nil {
		t.Fatal(err)
	}
	if record.VirtualMCPId != v.Id || record.ServerId != sources[0].Id || record.GatewayToolName != "fake__echo" {
		t.Fatalf("execution provenance=%+v", record.ToolCallRow)
	}
	// Schema changes between describe and execute must not reach upstream.
	if err := g.Repo.DB.Model(&model.Tool{}).Where("gateway_name=?", "fake__echo").Update("definition", `{"name":"echo","inputSchema":{"type":"object","required":["count"],"properties":{"count":{"type":"integer"}}}}`).Error; err != nil {
		t.Fatal(err)
	}
	result, err = session.CallTool(ctx, &mcp.CallToolParams{Name: "execute_tool", Arguments: map[string]any{"name": "fake__echo", "definitionHash": detail.DefinitionHash, "arguments": map[string]any{}}})
	if err == nil && (result == nil || !result.IsError) {
		t.Fatal("outdated definition accepted")
	}
	if calls.Load() != 1 {
		t.Fatal("outdated call reached upstream")
	}
	result, err = session.CallTool(ctx, &mcp.CallToolParams{Name: "describe_tool", Arguments: map[string]any{"name": "fake__echo"}})
	if err != nil {
		t.Fatal(err)
	}
	decodeSearchResult(t, result, &detail)
	result, err = session.CallTool(ctx, &mcp.CallToolParams{Name: "execute_tool", Arguments: map[string]any{"name": "fake__echo", "definitionHash": detail.DefinitionHash, "arguments": map[string]any{"count": "wrong"}}})
	if err == nil && (result == nil || !result.IsError) {
		t.Fatal("invalid arguments accepted")
	}
	if calls.Load() != 1 {
		t.Fatal("invalid arguments reached upstream")
	}
	if err := g.Enable(ctx, sources[0].Id, false, false); err != nil {
		t.Fatal(err)
	}
	result, err = session.CallTool(ctx, &mcp.CallToolParams{Name: "describe_tool", Arguments: map[string]any{"name": "fake__echo"}})
	if err == nil && (result == nil || !result.IsError) {
		t.Fatal("disabled tool described")
	}
}

func TestUnifiedAndServerSearchModesAreIndependent(t *testing.T) {
	g, httpServer, _, _ := newVirtualFixture(t)
	ctx := context.Background()
	sources, _ := g.Repo.ListServers(ctx)
	_, err := g.UpdateSearchEntry(ctx, "mode", service.SearchEntryCommand{Scope: "global", Mode: "search"})
	if err != nil {
		t.Fatal(err)
	}
	global := connectVirtual(t, httpServer.URL+"/mcp")
	tools, err := global.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 3 {
		t.Fatalf("global=%+v %v", tools, err)
	}
	server := connectVirtual(t, fmt.Sprintf("%s/mcp/servers/%d", httpServer.URL, sources[0].Id))
	tools, err = server.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 2 {
		t.Fatalf("server=%+v %v", tools, err)
	}
	scope := fmt.Sprintf("server:%d", sources[0].Id)
	_, err = g.UpdateSearchEntry(ctx, "mode", service.SearchEntryCommand{Scope: scope, Mode: "search"})
	if err != nil {
		t.Fatal(err)
	}
	tools, err = server.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 3 {
		t.Fatalf("server search=%+v %v", tools, err)
	}
}

func TestUnifiedMCPEnabledAndServerModesAreIndependent(t *testing.T) {
	g, gateway, _, _ := newVirtualFixture(t)
	ctx := context.Background()
	servers, err := g.Repo.ListServers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	source := servers[0]
	entry, err := g.SearchEntry(ctx, "global")
	if err != nil || !entry.Enabled {
		t.Fatalf("default entry: %+v, %v", entry, err)
	}
	globalSession := connectVirtual(t, gateway.URL+"/mcp")
	_, err = g.SaveVirtualMCP(ctx, 0, model.VirtualMCPInput{Name: "Independent", Slug: "independent", Sources: []model.VirtualMCPSourceInput{{ServerId: source.Id, Mode: "all"}}})
	if err != nil {
		t.Fatal(err)
	}
	enabled := false
	entry, err = g.UpdateSearchEntry(ctx, "mode", service.SearchEntryCommand{Scope: "global", Version: entry.Version, Enabled: &enabled})
	if err != nil || entry.Enabled {
		t.Fatalf("disable: %+v, %v", entry, err)
	}
	if _, err := globalSession.ListTools(ctx, nil); err == nil {
		t.Fatal("disabled unified MCP still lists tools")
	}
	serverURL := fmt.Sprintf("%s/mcp/servers/%d", gateway.URL, source.Id)
	serverSession := connectVirtual(t, serverURL)
	listed, err := serverSession.ListTools(ctx, nil)
	if err != nil || len(listed.Tools) != 2 {
		t.Fatalf("server affected: %+v %v", listed, err)
	}
	virtualSession := connectVirtual(t, gateway.URL+"/mcp/independent")
	if _, err := virtualSession.ListTools(ctx, nil); err != nil {
		t.Fatal(err)
	}
	entry, err = g.UpdateSearchEntry(ctx, "mode", service.SearchEntryCommand{Scope: "global", Version: entry.Version, Mode: "search"})
	if err != nil || entry.Enabled {
		t.Fatalf("mode reset enabled: %+v %v", entry, err)
	}
	enabled = true
	entry, err = g.UpdateSearchEntry(ctx, "mode", service.SearchEntryCommand{Scope: "global", Version: entry.Version, Enabled: &enabled})
	if err != nil || !entry.Enabled {
		t.Fatalf("enable: %+v %v", entry, err)
	}
	globalSession = connectVirtual(t, gateway.URL+"/mcp")
	listed, err = globalSession.ListTools(ctx, nil)
	if err != nil || len(listed.Tools) != 3 {
		t.Fatalf("global search: %+v %v", listed, err)
	}
	mode := "search"
	input := model.ServerInput{Name: *source.Name, Namespace: *source.Namespace, URL: *source.URL, ToolMode: &mode, ToolModeVersion: &source.ToolModeVersion}
	saved, err := g.Save(ctx, source.Id, input)
	if err != nil || saved.ToolMode != "search" {
		t.Fatalf("save server mode: %+v %v", saved, err)
	}
	serverSession = connectVirtual(t, serverURL)
	listed, err = serverSession.ListTools(ctx, nil)
	if err != nil || len(listed.Tools) != 3 {
		t.Fatalf("server search: %+v %v", listed, err)
	}
	mode = "direct"
	input.Name = "Must not be committed"
	if _, err := g.Save(ctx, source.Id, input); err == nil {
		t.Fatal("stale mode revision accepted")
	}
	fresh, err := g.Repo.ServerView(ctx, source.Id)
	if err != nil || *fresh.Name != *source.Name || fresh.ToolMode != "search" {
		t.Fatalf("partial save: %+v %v", fresh, err)
	}
	input.Name, input.ToolModeVersion = *source.Name, &fresh.ToolModeVersion
	saved, err = g.Save(ctx, source.Id, input)
	if err != nil || saved.ToolMode != "direct" {
		t.Fatalf("save direct: %+v %v", saved, err)
	}
	global, err := g.SearchEntry(ctx, "global")
	if err != nil || global.Mode != "search" || !global.Enabled {
		t.Fatalf("server save changed /mcp: %+v %v", global, err)
	}
	mode = "search"
	created, err := g.Save(ctx, 0, model.ServerInput{Name: "Created search", Namespace: "created-search", URL: *source.URL, ToolMode: &mode})
	if err != nil || created.ToolMode != "search" {
		t.Fatalf("create mode: %+v %v", created, err)
	}
}
