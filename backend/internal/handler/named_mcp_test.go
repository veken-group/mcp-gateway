package handler_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/ronannnn/infra/model/request/query"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"github.com/veken/veken-mcp-gateway/internal/repo"
	"github.com/veken/veken-mcp-gateway/internal/service"
)

func TestServerReadableAndCustomMCPPaths(t *testing.T) {
	g, gateway, calls, _ := newVirtualFixture(t)
	ctx := context.Background()
	servers, err := g.Repo.ListServers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	source := servers[0]
	if source.MCPPath != "/mcp/fake" {
		t.Fatalf("legacy default path: %s", source.MCPPath)
	}
	original := connectVirtual(t, gateway.URL+source.MCPPath)
	tools, err := original.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 2 {
		t.Fatalf("default route: %+v %v", tools, err)
	}
	// A Server default path also reserves the identifier against virtual entries.
	_, err = g.SaveVirtualMCP(ctx, 0, model.VirtualMCPInput{Name: "Collision", Slug: "fake", Sources: []model.VirtualMCPSourceInput{{ServerId: source.Id, Mode: "all"}}})
	if err == nil {
		t.Fatal("virtual path shadowed Server")
	}
	generated, err := g.SaveVirtualMCP(ctx, 0, model.VirtualMCPInput{Name: "Fake", Sources: []model.VirtualMCPSourceInput{{ServerId: source.Id, Mode: "all"}}})
	if err != nil || generated.Slug != "fake-2" {
		t.Fatalf("auto slug collision: %+v %v", generated, err)
	}
	custom := "/mcp/my-nuxt"
	in := model.ServerInput{Name: *source.Name, Namespace: *source.Namespace, URL: *source.URL, MCPPath: &custom}
	saved, err := g.Save(ctx, source.Id, in)
	if err != nil || saved.MCPPath != custom {
		t.Fatalf("custom path: %+v %v", saved, err)
	}
	entry, err := g.SearchEntry(ctx, fmt.Sprintf("server:%d", source.Id))
	if err != nil || entry.Path != custom {
		t.Fatalf("search path: %+v %v", entry, err)
	}
	session := connectVirtual(t, gateway.URL+custom)
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "fake__echo", Arguments: map[string]any{}})
	if err != nil || result.IsError || calls.Load() != 1 {
		t.Fatalf("custom invocation: %+v %v calls=%d", result, err, calls.Load())
	}
	legacy := connectVirtual(t, fmt.Sprintf("%s/mcp/servers/%d", gateway.URL, source.Id))
	if _, err := legacy.ListTools(ctx, nil); err != nil {
		t.Fatal("numeric compatibility:", err)
	}
	// Path identity is independent of display name and tool namespace.
	in.MCPPath = nil
	in.Name = "Renamed display name"
	saved, err = g.Save(ctx, source.Id, in)
	if err != nil || saved.MCPPath != custom || *saved.Namespace != "fake" {
		t.Fatalf("rename changed path: %+v %v", saved, err)
	}
	entry, err = g.UpdateSearchEntry(ctx, "mode", service.SearchEntryCommand{Scope: entry.Scope, Version: entry.Version, Mode: "search"})
	if err != nil {
		t.Fatal(err)
	}
	session = connectVirtual(t, gateway.URL+custom)
	tools, err = session.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 3 {
		t.Fatalf("custom search mode: %+v %v", tools, err)
	}
	for _, tool := range tools.Tools {
		if strings.HasPrefix(tool.Name, "fake__") {
			t.Fatal("search route leaked full tools")
		}
	}
	page, err := g.Repo.ServerPage(ctx, query.Query{}, repo.CatalogList)
	if err != nil || len(page.List) != 1 || page.List[0].MCPPath != custom || page.List[0].ToolMode != "search" || page.List[0].ToolModeVersion != entry.Version {
		t.Fatalf("catalog omitted entry state: %+v %v", page, err)
	}
	virtual := connectVirtual(t, gateway.URL+"/mcp/fake-2")
	tools, err = virtual.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 2 {
		t.Fatalf("virtual changed: %+v %v", tools, err)
	}
	// Other Servers and virtual entries cannot claim a custom path.
	_, err = g.Save(ctx, 0, model.ServerInput{Name: "Other", Namespace: "other", URL: *source.URL, MCPPath: &custom})
	if err == nil {
		t.Fatal("duplicate Server path accepted")
	}
	_, err = g.SaveVirtualMCP(ctx, 0, model.VirtualMCPInput{Name: "Custom conflict", Slug: "my-nuxt", Sources: []model.VirtualMCPSourceInput{{ServerId: source.Id, Mode: "all"}}})
	if err == nil {
		t.Fatal("virtual custom collision accepted")
	}
	blocked := "/mcp/fake-2"
	in.MCPPath = &blocked
	if _, err = g.Save(ctx, source.Id, in); err == nil {
		t.Fatal("Server path shadowed virtual")
	}
	for _, path := range []string{"/mcp", "/other/my-name", "/mcp/a/b", "/mcp/../foo", "/mcp/Upper", "/mcp/foo?token=x"} {
		in.MCPPath = &path
		if _, err = g.Save(ctx, source.Id, in); err == nil {
			t.Fatalf("invalid path accepted: %s", path)
		}
	}
	empty := ""
	in.MCPPath = &empty
	saved, err = g.Save(ctx, source.Id, in)
	if err != nil || saved.MCPPath != "/mcp/fake" {
		t.Fatalf("restore default: %+v %v", saved, err)
	}
}
