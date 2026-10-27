package handler_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/veken/veken-mcp-gateway/internal/base/infra"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"github.com/veken/veken-mcp-gateway/internal/observation"
	"go.uber.org/zap"
)

func testRequest(t *testing.T, gateway *httptest.Server, method, path string, body any, target any) int {
	t.Helper()
	var data []byte
	if body != nil {
		var err error
		data, err = json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
	}
	req, err := http.NewRequest(method, gateway.URL+"/api/v1"+path, bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	response, err := gateway.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if target != nil {
		if err := json.NewDecoder(response.Body).Decode(target); err != nil {
			t.Fatal(err)
		}
	}
	return response.StatusCode
}
func executeTestHTTP(t *testing.T, gateway *httptest.Server, in model.ToolTestInput) model.ToolTestOutput {
	t.Helper()
	var envelope struct {
		Data model.ToolTestOutput `json:"data"`
	}
	if status := testRequest(t, gateway, "POST", "/tool-tests/execute", in, &envelope); status != 200 {
		t.Fatalf("execute HTTP %d", status)
	}
	return envelope.Data
}
func TestToolTestingScopeSchemaAndObservation(t *testing.T) {
	svc, gateway, calls, secrets := newVirtualFixture(t)
	var server model.Server
	svc.Repo.DB.First(&server)
	schema := `{"name":"echo","inputSchema":{"type":"object","properties":{"n":{"type":"integer"},"flag":{"type":"boolean"},"nested":{"type":"object","required":["tags"],"properties":{"tags":{"type":"array","items":{"type":"string"}}}}},"required":["n","flag","nested"],"additionalProperties":false}}`
	if err := svc.Repo.DB.Model(&model.Tool{}).Where("name=?", "echo").Update("definition", schema).Error; err != nil {
		t.Fatal(err)
	}
	input := model.ToolTestInput{ServerId: server.Id, ToolName: "echo", Arguments: json.RawMessage(`{"n":0,"flag":false,"nested":{"tags":["a"]}}`)}
	out := executeTestHTTP(t, gateway, input)
	if out.Error != "" || out.Result == nil || out.Call.Status != "success" || out.Call.CallId == "" || !out.Call.ExecuteStarted || !out.Call.ConnectStarted || !out.Call.QueueStarted {
		t.Fatalf("bad output: %+v", out)
	}
	var record model.ToolCallRecord
	if err := svc.Repo.DB.Where("call_id=?", out.Call.CallId).First(&record).Error; err != nil {
		t.Fatal(err)
	}
	if record.ArgumentsCaptured || record.ResultCaptured {
		t.Fatal("test unexpectedly changes capture policy")
	}
	for _, invalid := range []string{`null`, `[]`, `{"n":1}`, `{"n":1.5,"flag":false,"nested":{"tags":[]}}`, `{"n":1,"flag":false,"nested":{"tags":[1]}}`} {
		input.Arguments = json.RawMessage(invalid)
		failed := executeTestHTTP(t, gateway, input)
		if failed.Error == "" || failed.Call.ExecuteStarted || failed.Call.QueueStarted {
			t.Fatalf("invalid args reached routing: %s %+v", invalid, failed)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("invalid requests reached upstream: %d", calls.Load())
	}
	virtual, err := svc.SaveVirtualMCP(context.Background(), 0, model.VirtualMCPInput{Name: "Tester", Slug: "tester", Sources: []model.VirtualMCPSourceInput{{ServerId: server.Id, Mode: "selected", ToolNames: []string{"echo"}}}})
	if err != nil {
		t.Fatal(err)
	}
	input.Arguments = json.RawMessage(`{"n":0,"flag":false,"nested":{"tags":[]}}`)
	input.VirtualMCPId = virtual.Id
	out = executeTestHTTP(t, gateway, input)
	if out.Call.Status != "success" || out.Call.VirtualMCPId != virtual.Id {
		t.Fatalf("virtual snapshot missing: %+v", out)
	}
	input.ToolName = "secret"
	rejected := executeTestHTTP(t, gateway, input)
	if rejected.Error == "" || rejected.Call.ConnectStarted || secrets.Load() != 0 {
		t.Fatalf("scope bypass: %+v", rejected)
	}
	input.ToolName = "echo"
	svc.Repo.DB.Model(&model.VirtualMCP{}).Where("id=?", virtual.Id).Update("enabled", false)
	if out = executeTestHTTP(t, gateway, input); out.Error == "" || out.Call.ConnectStarted {
		t.Fatalf("disabled virtual executed: %+v", out)
	}
	input.VirtualMCPId = 0
	svc.Repo.DB.Model(&model.Tool{}).Where("server_id=? AND name=?", server.Id, "echo").Update("enabled", false)
	if out = executeTestHTTP(t, gateway, input); out.Error == "" || out.Call.ConnectStarted {
		t.Fatalf("disabled tool executed: %+v", out)
	}
}

func TestToolTestingSharesProtectionWithMCP(t *testing.T) {
	svc, gateway, calls, _ := newVirtualFixture(t)
	var server model.Server
	svc.Repo.DB.First(&server)
	server.Protection = model.CallProtection{RequestsPerSecond: intPtr(1)}
	svc.Repo.DB.Save(&server)
	session := connectVirtual(t, gateway.URL+"/mcp")
	if _, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "fake__echo", Arguments: map[string]any{}}); err != nil {
		t.Fatal(err)
	}
	out := executeTestHTTP(t, gateway, model.ToolTestInput{ServerId: server.Id, ToolName: "echo", Arguments: json.RawMessage(`{}`)})
	if out.Call.Status != "rejected" || out.Call.ErrorType != "rate_limited" || calls.Load() != 1 {
		t.Fatalf("protection bypass: %+v", out)
	}
}

func TestToolTestingSummaryWithoutPersistingRecords(t *testing.T) {
	svc, gateway, _, _ := newVirtualFixture(t)
	recorder, closeRecorder, err := observation.New(&infra.Cfg{}, svc.Repo.DB, zap.NewNop().Sugar())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeRecorder)
	svc.Calls = recorder
	var server model.Server
	svc.Repo.DB.First(&server)
	out := executeTestHTTP(t, gateway, model.ToolTestInput{ServerId: server.Id, ToolName: "echo", Arguments: json.RawMessage(`{}`)})
	if out.Call.Status != "success" || !out.Call.ExecuteStarted || out.Call.CallId == "" {
		t.Fatalf("missing in-memory timings: %+v", out)
	}
	var count int64
	svc.Repo.DB.Model(&model.ToolCallRecord{}).Where("call_id=?", out.Call.CallId).Count(&count)
	if count != 0 {
		t.Fatal("disabled record policy ignored")
	}
}

func TestToolTestingToolErrorAndTimeout(t *testing.T) {
	svc, gateway, _, _ := newVirtualFixture(t)
	fake := mcp.NewServer(&mcp.Implementation{Name: "failure", Version: "1"}, nil)
	fake.AddTool(&mcp.Tool{Name: "echo", InputSchema: map[string]any{"type": "object"}}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		if strings.Contains(string(req.Params.Arguments), "slow") {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Second):
			}
		}
		return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "business failed"}}}, nil
	})
	upstream := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return fake }, &mcp.StreamableHTTPOptions{Stateless: true, PropagateRequestCancellation: true}))
	t.Cleanup(upstream.Close)
	var server model.Server
	svc.Repo.DB.First(&server)
	server.URL = &upstream.URL
	server.Protection = model.CallProtection{ExecuteTimeoutMs: intPtr(30)}
	svc.Repo.DB.Save(&server)
	in := model.ToolTestInput{ServerId: server.Id, ToolName: "echo", Arguments: json.RawMessage(`{}`)}
	out := executeTestHTTP(t, gateway, in)
	if out.Call.Status != "tool_error" || out.Result == nil || !out.Result.IsError {
		t.Fatalf("tool error reported as success: %+v", out)
	}
	in.Arguments = json.RawMessage(`{"slow":true}`)
	out = executeTestHTTP(t, gateway, in)
	if out.Call.Status != "timeout" || !out.Call.ExecuteStarted || out.Call.ExecuteDurationMs < 20 {
		t.Fatalf("timeout not measured: %+v", out)
	}
}

func TestToolTestingStoppedRecorderReturnsError(t *testing.T) {
	svc, _, calls, _ := newVirtualFixture(t)
	var server model.Server
	if err := svc.Repo.DB.First(&server).Error; err != nil {
		t.Fatal(err)
	}
	svc.Calls.Close()
	out, err := svc.ExecuteToolTest(context.Background(), model.ToolTestInput{ServerId: server.Id, ToolName: "echo", Arguments: json.RawMessage(`{}`)})
	if err != nil || out == nil || out.Error == "" || out.Result != nil || calls.Load() != 0 {
		t.Fatalf("stopped recorder output: %+v, %v", out, err)
	}
}
