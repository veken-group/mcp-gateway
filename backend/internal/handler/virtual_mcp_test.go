package handler_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/veken/veken-mcp-gateway/internal/base/infra"
	infradb "github.com/veken/veken-mcp-gateway/internal/base/infra/db"
	"github.com/veken/veken-mcp-gateway/internal/handler"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"github.com/veken/veken-mcp-gateway/internal/observation"
	"github.com/veken/veken-mcp-gateway/internal/repo"
	"github.com/veken/veken-mcp-gateway/internal/router"
	"github.com/veken/veken-mcp-gateway/internal/service"
	"go.uber.org/zap"
)

func newVirtualFixture(t *testing.T) (*service.Gateway, *httptest.Server, *atomic.Int64, *atomic.Int64) {
	t.Helper()
	// Keep handler deadlines independent of disk flush latency. The fixture uses one SQLite connection.
	db, closeDB, err := infradb.ProvideService(&infra.DbCfg{Path: ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeDB)
	calls := &atomic.Int64{}
	secrets := &atomic.Int64{}
	upstreamServer := mcp.NewServer(&mcp.Implementation{Name: "fake", Version: "0.1.0"}, &mcp.ServerOptions{})
	upstreamServer.AddTool(&mcp.Tool{Name: "echo", InputSchema: map[string]any{"type": "object"}}, func(ctx context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		calls.Add(1)
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "ok"}}}, nil
	})
	upstreamServer.AddTool(&mcp.Tool{Name: "secret", InputSchema: map[string]any{"type": "object"}}, func(ctx context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		secrets.Add(1)
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "secret"}}}, nil
	})
	upstream := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return upstreamServer }, &mcp.StreamableHTTPOptions{Stateless: true}))
	t.Cleanup(upstream.Close)

	name, namespace := "Fake", "fake"
	url := upstream.URL
	source := model.Server{Name: &name, Namespace: &namespace, URL: &url, Enabled: true, Status: "healthy", Headers: "{}", ProtocolVersion: model.ProtocolVersion}
	if err := db.Create(&source).Error; err != nil {
		t.Fatal(err)
	}
	for _, tool := range []struct {
		name string
		def  string
	}{
		{"echo", `{"name":"echo","description":"echo","inputSchema":{"type":"object"}}`},
		{"secret", `{"name":"secret","description":"secret","inputSchema":{"type":"object"}}`},
	} {
		row := model.Tool{ServerId: source.Id, Name: tool.name, GatewayName: model.GatewayName(namespace, tool.name), Definition: tool.def, Enabled: true}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}

	cfg := &infra.Cfg{ToolCallRecords: infra.ToolCallRecordsCfg{Enabled: true, MaxContentBytes: 16384}, ToolCallLog: infra.ToolCallLogCfg{StdoutEnabled: false}}
	recorder, closeRecorder, err := observation.New(cfg, db, zap.NewNop().Sugar())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeRecorder)
	repoGateway := repo.NewGateway(db, &infra.HealthCheckCfg{})
	health := service.NewHealth(repoGateway, &infra.HealthCheckCfg{}, &infra.ToolSyncCfg{}, zap.NewNop().Sugar(), recorder)
	svc, err := service.New(repoGateway, health, recorder)
	if err != nil {
		t.Fatal(err)
	}
	h := handler.NewGateway(svc, zap.NewNop().Sugar())
	routes := router.NewApiV1Router(h, &infra.WebCfg{}, recorder).RegisterRoutes()
	gateway := httptest.NewServer(routes)
	t.Cleanup(gateway.Close)
	return svc, gateway, calls, secrets
}

func connectVirtual(t *testing.T, endpoint string) *mcp.ClientSession {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0.0"}, nil)
	session, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: endpoint, MaxRetries: -1, DisableStandaloneSSE: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func TestVirtualMCPRoutingAndRecords(t *testing.T) {
	svc, gateway, calls, secrets := newVirtualFixture(t)
	ctx := context.Background()
	source, err := svc.Repo.ListServers(ctx)
	if err != nil || len(source) != 1 {
		t.Fatalf("servers = %+v, %v", source, err)
	}
	selected, err := svc.SaveVirtualMCP(ctx, 0, model.VirtualMCPInput{
		Name: "Selected",
		Slug: "selected",
		Sources: []model.VirtualMCPSourceInput{
			{ServerId: source[0].Id, Mode: model.VirtualMCPSourceModeSelected, ToolNames: []string{"echo"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	enabled := false
	if _, err := svc.SaveVirtualMCP(ctx, 0, model.VirtualMCPInput{
		Name:    "Disabled",
		Slug:    "disabled",
		Enabled: &enabled,
		Sources: []model.VirtualMCPSourceInput{{ServerId: source[0].Id, Mode: model.VirtualMCPSourceModeAll}},
	}); err != nil {
		t.Fatal(err)
	}

	session := connectVirtual(t, gateway.URL+"/mcp/selected")
	tools, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(tools.Tools) != 1 || tools.Tools[0].Name != "fake__echo" {
		t.Fatalf("tools = %+v", tools.Tools)
	}

	if _, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "fake__secret"}); err == nil {
		t.Fatal("excluded tool call succeeded")
	}
	if secrets.Load() != 0 {
		t.Fatal("excluded tool reached upstream")
	}
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "fake__echo", Arguments: map[string]any{"text": "hi"}})
	if err != nil || result.IsError || calls.Load() != 1 {
		t.Fatalf("echo result = %+v, %v, calls=%d", result, err, calls.Load())
	}

	unified := connectVirtual(t, gateway.URL+"/mcp")
	unifiedTools, err := unified.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, tool := range unifiedTools.Tools {
		names[tool.Name] = true
	}
	if !names["fake__echo"] || !names["fake__secret"] {
		t.Fatalf("unified tools = %+v", unifiedTools.Tools)
	}

	waitFor(t, func() bool {
		var record model.ToolCallRecord
		return svc.Repo.DB.Where("virtual_mcp_id = ?", selected.Id).Order("id DESC").First(&record).Error == nil
	})
	var record model.ToolCallRecord
	if err := svc.Repo.DB.Where("virtual_mcp_id = ?", selected.Id).Order("id DESC").First(&record).Error; err != nil {
		t.Fatal(err)
	}
	if record.VirtualMCPSlug != "selected" || record.VirtualMCPName != "Selected" || record.UpstreamToolName != "echo" || record.ServerId != source[0].Id {
		t.Fatalf("record = %+v", record)
	}

	detailResponse, err := http.Get(gateway.URL + "/api/v1/virtual-mcps/" + strconv.Itoa(int(selected.Id)))
	if err != nil {
		t.Fatal(err)
	}
	defer detailResponse.Body.Close()
	if detailResponse.StatusCode != http.StatusOK {
		t.Fatalf("detail status = %d", detailResponse.StatusCode)
	}
	var detail struct {
		Data model.VirtualMCPDetail `json:"data"`
	}
	if err := json.NewDecoder(detailResponse.Body).Decode(&detail); err != nil {
		t.Fatal(err)
	}
	if detail.Data.Slug != "selected" || detail.Data.EffectiveToolCount != 1 || len(detail.Data.Sources) != 1 {
		t.Fatalf("detail = %+v", detail.Data)
	}

	unknown := mcpRequest(t, gateway.URL+"/mcp/missing")
	unknown.Body.Close()
	if unknown.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown status = %d", unknown.StatusCode)
	}
	disabled := mcpRequest(t, gateway.URL+"/mcp/disabled")
	disabled.Body.Close()
	if disabled.StatusCode != http.StatusForbidden {
		t.Fatalf("disabled status = %d", disabled.StatusCode)
	}
}

func TestVirtualMCPAdminAPI(t *testing.T) {
	svc, gateway, _, _ := newVirtualFixture(t)
	servers, err := svc.Repo.ListServers(context.Background())
	if err != nil || len(servers) != 1 {
		t.Fatalf("servers = %+v, %v", servers, err)
	}
	body := map[string]any{
		"name":        "Admin Tools",
		"slug":        "admin-tools",
		"description": "created over HTTP",
		"enabled":     true,
		"sources":     []map[string]any{{"serverId": servers[0].Id, "mode": "selected", "toolNames": []string{"echo"}}},
	}
	created := postJSON(t, gateway.URL+"/api/v1/virtual-mcps", body)
	var createResult struct {
		Data model.VirtualMCPDetail `json:"data"`
	}
	decodeJSON(t, created, &createResult)
	if createResult.Data.Id == 0 || createResult.Data.Slug != "admin-tools" || createResult.Data.EffectiveToolCount != 1 {
		t.Fatalf("create = %+v", createResult.Data)
	}

	list := postJSON(t, gateway.URL+"/api/v1/virtual-mcps/query", map[string]any{"page": map[string]any{"mode": "offset", "number": 1, "size": 10}, "includeTotal": true})
	var listResult struct {
		Data struct {
			Items []model.VirtualMCPRow `json:"items"`
			Total int                   `json:"total"`
		} `json:"data"`
	}
	decodeJSON(t, list, &listResult)
	if listResult.Data.Total != 1 || len(listResult.Data.Items) != 1 {
		t.Fatalf("list = %+v", listResult.Data)
	}

	preview := postJSON(t, gateway.URL+"/api/v1/virtual-mcps/preview", map[string]any{"sources": []map[string]any{{"serverId": servers[0].Id, "mode": "all", "toolNames": []string{}}}})
	var previewResult struct {
		Data model.VirtualMCPPreview `json:"data"`
	}
	decodeJSON(t, preview, &previewResult)
	if previewResult.Data.ToolCount != 2 {
		t.Fatalf("preview = %+v", previewResult.Data)
	}

	optionsResponse, err := http.Get(gateway.URL + "/api/v1/virtual-mcps/options")
	if err != nil {
		t.Fatal(err)
	}
	defer optionsResponse.Body.Close()
	if optionsResponse.StatusCode != http.StatusOK {
		t.Fatalf("options status = %d", optionsResponse.StatusCode)
	}

	enabled := putJSON(t, gateway.URL+"/api/v1/virtual-mcps/"+strconv.Itoa(int(createResult.Data.Id))+"/enabled", map[string]any{"enabled": false})
	enabled.Body.Close()
	if enabled.StatusCode != http.StatusOK {
		t.Fatalf("enabled status = %d", enabled.StatusCode)
	}

	deleteRequest, err := http.NewRequest(http.MethodDelete, gateway.URL+"/api/v1/virtual-mcps/"+strconv.Itoa(int(createResult.Data.Id)), nil)
	if err != nil {
		t.Fatal(err)
	}
	deleteResponse, err := http.DefaultClient.Do(deleteRequest)
	if err != nil {
		t.Fatal(err)
	}
	deleteResponse.Body.Close()
	if deleteResponse.StatusCode != http.StatusOK {
		t.Fatalf("delete status = %d", deleteResponse.StatusCode)
	}
}

func postJSON(t *testing.T, url string, body any) *http.Response {
	t.Helper()
	return doJSON(t, http.MethodPost, url, body)
}

func putJSON(t *testing.T, url string, body any) *http.Response {
	t.Helper()
	return doJSON(t, http.MethodPut, url, body)
}

func doJSON(t *testing.T, method, url string, body any) *http.Response {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequest(method, url, strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	return response
}

func decodeJSON(t *testing.T, response *http.Response, target any) {
	t.Helper()
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", response.StatusCode)
	}
	if err := json.NewDecoder(response.Body).Decode(target); err != nil {
		t.Fatal(err)
	}
}

func mcpRequest(t *testing.T, url string) *http.Response {
	t.Helper()
	request, err := http.NewRequest(http.MethodPost, url, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	request.Header.Set("MCP-Protocol-Version", model.ProtocolVersion)
	request.Header.Set("Mcp-Method", "tools/list")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	return response
}

func waitFor(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("condition not met")
}

func TestSharedToolRecordsVirtualMCPEntry(t *testing.T) {
	svc, gateway, calls, _ := newVirtualFixture(t)
	ctx := context.Background()
	servers, err := svc.Repo.ListServers(ctx)
	if err != nil || len(servers) != 1 {
		t.Fatalf("servers = %+v, %v", servers, err)
	}
	for _, slug := range []string{"frontend", "design"} {
		entry, err := svc.SaveVirtualMCP(ctx, 0, model.VirtualMCPInput{
			Name: slug, Slug: slug,
			Sources: []model.VirtualMCPSourceInput{{ServerId: servers[0].Id, Mode: model.VirtualMCPSourceModeSelected, ToolNames: []string{"echo"}}},
		})
		if err != nil {
			t.Fatal(err)
		}
		session := connectVirtual(t, gateway.URL+"/mcp/"+slug)
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "fake__echo"})
		if err != nil || result == nil || result.IsError {
			t.Fatalf("%s call = %+v, %v", slug, result, err)
		}
		waitFor(t, func() bool {
			var record model.ToolCallRecord
			return svc.Repo.DB.Where("virtual_mcp_id = ? AND status = ?", entry.Id, "success").First(&record).Error == nil
		})
		var records []model.ToolCallRecord
		if err := svc.Repo.DB.Where("virtual_mcp_id = ?", entry.Id).Find(&records).Error; err != nil {
			t.Fatal(err)
		}
		if len(records) != 1 {
			t.Fatalf("%s records = %+v", slug, records)
		}
		record := records[0]
		if record.VirtualMCPSlug != slug || record.VirtualMCPName != entry.Name || record.ServerId != servers[0].Id || record.ServerName != *servers[0].Name || record.GatewayToolName != "fake__echo" {
			t.Fatalf("%s record has wrong entry or upstream: %+v", slug, record)
		}
	}
	if calls.Load() != 2 {
		t.Fatalf("upstream calls = %d, want 2", calls.Load())
	}
}
