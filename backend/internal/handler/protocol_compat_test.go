package handler_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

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

func newElicitationFixture(t *testing.T) (*service.Gateway, *httptest.Server) {
	t.Helper()
	db, closeDB, err := infradb.ProvideService(&infra.DbCfg{Path: filepath.Join(t.TempDir(), "compat.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeDB)

	upstreamServer := mcp.NewServer(&mcp.Implementation{Name: "elicit-upstream", Version: "1.0.0"}, &mcp.ServerOptions{
		SupportedProtocolVersions: model.SupportedProtocolVersions,
		Capabilities:              &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}},
	})
	upstreamServer.AddTool(&mcp.Tool{Name: "ask", InputSchema: map[string]any{"type": "object"}}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		meta := req.Params.GetMeta()
		progressToken, _ := meta["progressToken"].(string)
		customMeta, _ := meta["customKey"].(string)
		if resp, ok := req.Params.InputResponses["confirm"]; ok && req.Params.RequestState == "state-round-1" {
			elicitResp, _ := resp.(*mcp.ElicitResult)
			val, _ := elicitResp.Content["answer"].(string)
			return &mcp.CallToolResult{
				Content: []mcp.Content{
					&mcp.TextContent{Text: "confirmed:" + val + "|pt=" + progressToken + "|ck=" + customMeta},
				},
			}, nil
		}
		return &mcp.CallToolResult{
			InputRequests: mcp.InputRequestMap{
				"confirm": &mcp.ElicitParams{
					Mode:    "form",
					Message: "Please confirm",
					RequestedSchema: map[string]any{
						"type": "object",
						"properties": map[string]any{
							"answer": map[string]any{"type": "string"},
						},
					},
				},
			},
			RequestState: "state-round-1",
		}, nil
	})
	upstreamServer.AddTool(&mcp.Tool{Name: "bad_url", InputSchema: map[string]any{"type": "object"}}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{
			InputRequests: mcp.InputRequestMap{
				"auth": &mcp.ElicitParams{
					Mode:          "url",
					Message:       "Open unsafe URL",
					URL:           "javascript:alert(1)",
					ElicitationID: "elicit-1",
				},
			},
			RequestState: "state-url",
		}, nil
	})
	upstreamServer.AddTool(&mcp.Tool{Name: "greet", InputSchema: map[string]any{"type": "object"}}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "hello"}}}, nil
	})

	upstreamHandler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return upstreamServer }, &mcp.StreamableHTTPOptions{Stateless: true})
	upstream := httptest.NewServer(upstreamHandler)
	t.Cleanup(upstream.Close)

	name, namespace := "Elicit", "elicit"
	u := upstream.URL
	source := model.Server{Name: &name, Namespace: &namespace, URL: &u, Enabled: true, Status: "healthy", Headers: "{}", ProtocolVersion: model.ProtocolVersion}
	if err := db.Create(&source).Error; err != nil {
		t.Fatal(err)
	}
	for _, toolName := range []string{"ask", "bad_url", "greet"} {
		row := model.Tool{
			ServerId:    source.Id,
			Name:        toolName,
			GatewayName: model.GatewayName(namespace, toolName),
			Definition:  `{"name":"` + toolName + `","description":"` + toolName + `","inputSchema":{"type":"object"}}`,
			Enabled:     true,
		}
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
	return svc, gateway
}

func TestElicitationMultiRoundTripAndMetaForwarding(t *testing.T) {
	_, gateway := newElicitationFixture(t)

	var handlerCalled bool
	client := mcp.NewClient(&mcp.Implementation{Name: "elicit-client", Version: "1.0.0"}, &mcp.ClientOptions{
		Capabilities: &mcp.ClientCapabilities{
			Elicitation: &mcp.ElicitationCapabilities{
				Form: &mcp.FormElicitationCapabilities{},
				URL:  &mcp.URLElicitationCapabilities{},
			},
		},
		ElicitationHandler: func(ctx context.Context, req *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
			handlerCalled = true
			return &mcp.ElicitResult{
				Action:  "accept",
				Content: map[string]any{"answer": "yes-42"},
			}, nil
		},
	})
	session, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint:             gateway.URL + "/mcp",
		MaxRetries:           -1,
		DisableStandaloneSSE: true,
	}, &mcp.ClientSessionOptions{ProtocolVersion: model.ProtocolVersion})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "elicit__ask",
		Meta: mcp.Meta{
			"progressToken": "pt-99",
			"customKey":     "meta-ok",
		},
	})
	if err != nil {
		t.Fatalf("multi-round-trip CallTool failed: %v", err)
	}
	if !handlerCalled {
		t.Fatal("expected downstream ElicitationHandler to be invoked during multi-round-trip")
	}
	text := res.Content[0].(*mcp.TextContent).Text
	if text != "confirmed:yes-42|pt=pt-99|ck=meta-ok" {
		t.Fatalf("unexpected result text: %q", text)
	}

	if _, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "elicit__bad_url"}); err == nil {
		t.Fatal("expected unsafe javascript: elicitation URL to be rejected")
	}
}

func TestDownstreamLegacyProtocolNegotiation(t *testing.T) {
	_, gateway := newElicitationFixture(t)

	for _, ver := range []string{"2025-11-25", "2025-06-18"} {
		t.Run(ver, func(t *testing.T) {
			client := mcp.NewClient(&mcp.Implementation{Name: "legacy-" + ver, Version: "1.0.0"}, nil)
			session, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
				Endpoint:             gateway.URL + "/mcp",
				MaxRetries:           -1,
				DisableStandaloneSSE: true,
			}, &mcp.ClientSessionOptions{ProtocolVersion: ver})
			if err != nil {
				t.Fatalf("connect %s failed: %v", ver, err)
			}
			defer session.Close()
			if session.InitializeResult().ProtocolVersion != ver {
				t.Fatalf("negotiated version = %q, want %q", session.InitializeResult().ProtocolVersion, ver)
			}
			list, err := session.ListTools(context.Background(), nil)
			if err != nil || len(list.Tools) != 3 {
				t.Fatalf("tools/list = %v, err = %v", list, err)
			}
			res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "elicit__greet"})
			if err != nil || res.Content[0].(*mcp.TextContent).Text != "hello" {
				t.Fatalf("tools/call = %+v, err = %v", res, err)
			}
		})
	}
}

func TestUnsupportedProtocolVersionListsAllSupported(t *testing.T) {
	_, gateway := newElicitationFixture(t)
	req, err := http.NewRequest(http.MethodPost, gateway.URL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", "2020-01-01")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
	var payload struct {
		Error struct {
			Code int `json:"code"`
			Data struct {
				Supported []string `json:"supported"`
				Requested string   `json:"requested"`
			} `json:"data"`
		} `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if payload.Error.Code != mcp.CodeUnsupportedProtocolVersion {
		t.Fatalf("error code = %d, want %d", payload.Error.Code, mcp.CodeUnsupportedProtocolVersion)
	}
	if !slices.Equal(payload.Error.Data.Supported, model.SupportedProtocolVersions) {
		t.Fatalf("supported = %v, want %v", payload.Error.Data.Supported, model.SupportedProtocolVersions)
	}
}
