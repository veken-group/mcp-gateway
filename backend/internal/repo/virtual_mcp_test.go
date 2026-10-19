package repo

import (
	"context"
	"testing"

	"github.com/ronannnn/infra/model/request/query"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"gorm.io/gorm"
)

func virtualServer(t *testing.T, db *gorm.DB, name, namespace string, enabled bool) model.Server {
	t.Helper()
	url := "http://example.invalid/mcp"
	server := model.Server{Name: &name, Namespace: &namespace, URL: &url, Enabled: enabled, Status: "healthy", Headers: "{}"}
	if err := db.Create(&server).Error; err != nil {
		t.Fatal(err)
	}
	return server
}

func virtualTool(t *testing.T, db *gorm.DB, server model.Server, name string, enabled bool) model.Tool {
	t.Helper()
	tool := model.Tool{ServerId: server.Id, Name: name, GatewayName: model.GatewayName(*server.Namespace, name), Definition: `{"name":"` + name + `","inputSchema":{"type":"object"}}`, Enabled: enabled}
	if err := db.Create(&tool).Error; err != nil {
		t.Fatal(err)
	}
	return tool
}

func virtualMCP(t *testing.T, db *gorm.DB, name, slug string, enabled bool, sources []model.VirtualMCPSource, selected []model.VirtualMCPSourceTool) model.VirtualMCP {
	t.Helper()
	value := model.VirtualMCP{Name: name, Slug: slug, Enabled: enabled}
	if err := db.Create(&value).Error; err != nil {
		t.Fatal(err)
	}
	for i := range sources {
		sources[i].VirtualMCPId = value.Id
	}
	for i := range selected {
		selected[i].VirtualMCPId = value.Id
	}
	if len(sources) > 0 {
		if err := db.Create(&sources).Error; err != nil {
			t.Fatal(err)
		}
	}
	if len(selected) > 0 {
		if err := db.Create(&selected).Error; err != nil {
			t.Fatal(err)
		}
	}
	return value
}

func TestVirtualMCPResolutionAndCounts(t *testing.T) {
	db := analyticsDB(t)
	a := virtualServer(t, db, "A", "a", true)
	b := virtualServer(t, db, "B", "b", true)
	c := virtualServer(t, db, "C", "c", false)
	virtualTool(t, db, a, "echo", true)
	virtualTool(t, db, a, "hidden", false)
	virtualTool(t, db, a, "plain", true)
	virtualTool(t, db, b, "query", true)
	virtualTool(t, db, b, "unselected", true)
	virtualTool(t, db, c, "c_tool", true)
	value := virtualMCP(t, db, "Demo", "demo", true, []model.VirtualMCPSource{
		{ServerId: a.Id, ServerNamespace: "a", Mode: model.VirtualMCPSourceModeAll},
		{ServerId: b.Id, ServerNamespace: "b", Mode: model.VirtualMCPSourceModeSelected},
		{ServerId: c.Id, ServerNamespace: "c", Mode: model.VirtualMCPSourceModeSelected},
	}, []model.VirtualMCPSourceTool{
		{ServerId: b.Id, ToolName: "query"},
		{ServerId: b.Id, ToolName: "gone"},
		{ServerId: c.Id, ToolName: "c_tool"},
	})
	r := NewGateway(db, nil)

	tools, err := r.EffectiveVirtualMCPTools(context.Background(), value.Id)
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, len(tools))
	for i, tool := range tools {
		got[i] = tool.GatewayName
	}
	want := []string{"a__echo", "a__plain", "b__query"}
	if len(got) != len(want) {
		t.Fatalf("tools = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("tools = %v, want %v", got, want)
		}
	}

	var page = query.Query{Pagination: query.Pagination{PageNum: 1, PageSize: 20}}
	rows, err := r.VirtualMCPPage(context.Background(), page, CatalogList)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows.List) != 1 {
		t.Fatalf("rows = %d", len(rows.List))
	}
	row := rows.List[0]
	if row.SourceCount != 3 || row.ConfiguredToolCount != 6 || row.EffectiveToolCount != 3 || row.InvalidCount != 1 {
		t.Fatalf("counts = %+v", row)
	}

	detail, err := r.VirtualMCPDetail(context.Background(), value.Id)
	if err != nil {
		t.Fatal(err)
	}
	if detail.InvalidSourceCount != 0 || detail.InvalidToolCount != 1 || len(detail.Sources) != 3 {
		t.Fatalf("detail = %+v", detail)
	}
	if detail.Sources[0].Mode != model.VirtualMCPSourceModeAll || detail.Sources[0].ToolCount != 3 || len(detail.Sources[0].Tools) != 0 {
		t.Fatalf("all source = %+v", detail.Sources[0])
	}
	if len(detail.Sources[1].Tools) != 2 || detail.Sources[1].Tools[0].Exists || !detail.Sources[1].Tools[1].Exists {
		t.Fatalf("selected source = %+v", detail.Sources[1])
	}

	toolPage, err := r.VirtualMCPToolPage(context.Background(), value.Id, query.Query{Pagination: query.Pagination{PageNum: 1, PageSize: 20}}, CatalogList)
	if err != nil {
		t.Fatal(err)
	}
	if len(toolPage.List) != 5 {
		t.Fatalf("tool rows = %d", len(toolPage.List))
	}
	reasons := map[string]string{}
	for _, tool := range toolPage.List {
		reasons[tool.GatewayName] = tool.Reason
	}
	if reasons["a__hidden"] != "工具已停用" || reasons["c__c_tool"] != "来源 Server 已停用" || reasons["a__echo"] != "" {
		t.Fatalf("reasons = %+v", reasons)
	}

	options, err := r.VirtualMCPOptions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(options.Servers) != 3 || len(options.Servers[0].Tools) != 3 {
		t.Fatalf("options = %+v", options)
	}
}

func TestVirtualMCPCallableAndRecovery(t *testing.T) {
	db := analyticsDB(t)
	a := virtualServer(t, db, "A", "a", true)
	b := virtualServer(t, db, "B", "b", true)
	echo := virtualTool(t, db, a, "echo", true)
	virtualTool(t, db, a, "hidden", false)
	virtualTool(t, db, b, "query", true)
	value := virtualMCP(t, db, "Demo", "demo", true, []model.VirtualMCPSource{
		{ServerId: a.Id, ServerNamespace: "a", Mode: model.VirtualMCPSourceModeAll},
		{ServerId: b.Id, ServerNamespace: "b", Mode: model.VirtualMCPSourceModeSelected},
	}, []model.VirtualMCPSourceTool{{ServerId: b.Id, ToolName: "query"}})
	r := NewGateway(db, nil)

	if _, _, ok, err := r.VirtualMCPToolCallable(context.Background(), value.Id, a.Id, "echo"); err != nil || !ok {
		t.Fatalf("echo callable = %v, %v", ok, err)
	}
	if _, _, ok, err := r.VirtualMCPToolCallable(context.Background(), value.Id, a.Id, "hidden"); err != nil || !ok {
		t.Fatalf("hidden membership = %v, %v", ok, err)
	}
	if _, _, ok, err := r.VirtualMCPToolCallable(context.Background(), value.Id, b.Id, "echo"); err != nil || ok {
		t.Fatalf("cross-source membership = %v, %v", ok, err)
	}
	if _, _, ok, err := r.VirtualMCPToolCallable(context.Background(), value.Id, b.Id, "query"); err != nil || !ok {
		t.Fatalf("query callable = %v, %v", ok, err)
	}

	if err := db.Unscoped().Delete(&model.Tool{}, echo.Id).Error; err != nil {
		t.Fatal(err)
	}
	tools, err := r.EffectiveVirtualMCPTools(context.Background(), value.Id)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools {
		if tool.Name == "echo" {
			t.Fatal("deleted tool still effective")
		}
	}
	virtualTool(t, db, a, "echo", true)
	tools, err = r.EffectiveVirtualMCPTools(context.Background(), value.Id)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, tool := range tools {
		if tool.Name == "echo" {
			found = true
		}
	}
	if !found {
		t.Fatal("recreated tool did not recover by name")
	}

	if err := db.Unscoped().Delete(&model.Server{}, b.Id).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Unscoped().Where("server_id = ?", b.Id).Delete(&model.Tool{}).Error; err != nil {
		t.Fatal(err)
	}
	detail, err := r.VirtualMCPDetail(context.Background(), value.Id)
	if err != nil {
		t.Fatal(err)
	}
	if detail.InvalidSourceCount != 1 || detail.Sources[1].ServerExists {
		t.Fatalf("deleted source detail = %+v", detail)
	}
	if _, _, ok, err := r.VirtualMCPToolCallable(context.Background(), value.Id, b.Id, "query"); err != nil || ok {
		t.Fatalf("deleted source callable = %v, %v", ok, err)
	}
}

func TestEffectiveVirtualMCPToolsExcludesSoftDeletedRows(t *testing.T) {
	db := analyticsDB(t)
	a := virtualServer(t, db, "A", "a", true)
	b := virtualServer(t, db, "B", "b", true)
	tool := virtualTool(t, db, a, "deleted", true)
	virtualTool(t, db, b, "orphan", true)
	value := virtualMCP(t, db, "Demo", "demo", true, []model.VirtualMCPSource{
		{ServerId: a.Id, Mode: model.VirtualMCPSourceModeAll},
		{ServerId: b.Id, Mode: model.VirtualMCPSourceModeAll},
	}, nil)
	if err := db.Delete(&tool).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Delete(&b).Error; err != nil {
		t.Fatal(err)
	}
	r := NewGateway(db, nil)
	tools, err := r.EffectiveVirtualMCPTools(context.Background(), value.Id)
	if err != nil {
		t.Fatal(err)
	}
	if tools == nil || len(tools) != 0 {
		t.Fatalf("expected empty catalog, got %+v", tools)
	}
}
