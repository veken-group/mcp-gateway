package handler_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/veken/veken-mcp-gateway/internal/base/infra"
	infradb "github.com/veken/veken-mcp-gateway/internal/base/infra/db"
	"github.com/veken/veken-mcp-gateway/internal/enterprise"
	"github.com/veken/veken-mcp-gateway/internal/handler"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"github.com/veken/veken-mcp-gateway/internal/observation"
	"github.com/veken/veken-mcp-gateway/internal/repo"
	"github.com/veken/veken-mcp-gateway/internal/router"
	"github.com/veken/veken-mcp-gateway/internal/service"
	"go.uber.org/zap"
)

type enterpriseFixture struct {
	svc                *service.Gateway
	dataSrv            *httptest.Server
	adminSrv           *httptest.Server
	jwtPriv, adminPriv ed25519.PrivateKey
	assertionPub       ed25519.PublicKey
	dataProof          string
	adminProof         string
	capturedMu         sync.Mutex
	capturedHeader     http.Header
}

func newEnterpriseFixture(t *testing.T, allowedCIDRs ...string) *enterpriseFixture {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	assertPub, assertPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	db, closeDB, err := infradb.ProvideService(&infra.DbCfg{Path: filepath.Join(t.TempDir(), "enterprise.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeDB)

	entCfg := enterprise.DefaultConfig()
	entCfg.Enabled = true
	demo := true
	entCfg.BuiltinPolicyEnabled = &demo
	entCfg.JWTPublicKeyBase64 = base64.StdEncoding.EncodeToString(pub)
	entCfg.WorkloadProof = rand.Text() + rand.Text()
	entCfg.AdminWorkloadProof = rand.Text() + rand.Text()
	entCfg.AssertionSeedBase64 = base64.StdEncoding.EncodeToString(assertPriv.Seed())
	entCfg.PlaygroundEnabled = false

	adminPub, adminPriv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	entCfg.AdminJWTPublicKeyBase64 = base64.StdEncoding.EncodeToString(adminPub)
	master := make([]byte, 32)
	rand.Read(master)
	cfg := &infra.Cfg{
		Enterprise:      entCfg,
		Security:        infra.SecurityCfg{MasterKey: base64.StdEncoding.EncodeToString(master), BlockPrivateNetworks: true, AllowedUpstreamCIDRs: allowedCIDRs},
		ToolCallRecords: infra.ToolCallRecordsCfg{Enabled: true, MaxContentBytes: 16384},
		ToolCallLog:     infra.ToolCallLogCfg{StdoutEnabled: false},
	}
	recorder, closeRecorder, err := observation.New(cfg, db, zap.NewNop().Sugar())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeRecorder)
	repoGateway := repo.NewGateway(db, &infra.HealthCheckCfg{})
	health := service.NewHealth(repoGateway, &infra.HealthCheckCfg{}, &infra.ToolSyncCfg{}, zap.NewNop().Sugar(), recorder)
	svc, err := service.NewConfiguredGateway(repoGateway, health, recorder, cfg)
	if err != nil {
		t.Fatal(err)
	}
	h := handler.NewGateway(svc, zap.NewNop().Sugar())
	rtr := router.NewApiV1Router(h, &infra.WebCfg{}, recorder)

	dataSrv := httptest.NewServer(rtr.RegisterDataPlaneRoutes())
	adminSrv := httptest.NewServer(rtr.RegisterAdminPlaneRoutes())
	t.Cleanup(dataSrv.Close)
	t.Cleanup(adminSrv.Close)

	return &enterpriseFixture{
		svc:      svc,
		dataSrv:  dataSrv,
		adminSrv: adminSrv,
		jwtPriv:  priv, adminPriv: adminPriv,
		assertionPub: assertPub,
		dataProof:    entCfg.WorkloadProof,
		adminProof:   entCfg.AdminWorkloadProof,
	}
}

func (f *enterpriseFixture) signDataToken(t *testing.T, slug string, roles, depts []string) string {
	t.Helper()
	now := time.Now().UTC()
	tok := jwt.NewWithClaims(jwt.SigningMethodEdDSA, jwt.MapClaims{
		"iss":            "veken-ai-server",
		"aud":            []string{"veken-mcp-gateway"},
		"sub":            "user-uuid-1008",
		"iat":            now.Unix(),
		"exp":            now.Add(2 * time.Minute).Unix(),
		"jti":            "jti-data-1",
		"workload_id":    "capability-proxy",
		"tenant_id":      "veken",
		"employee_no":    "E1008",
		"display_name":   "王芳",
		"department_ids": depts,
		"roles":          roles,
		"device_id":      "dev-1008",
		"session_id":     "sess-1008",
		"authz_version":  int64(3),
		"slug":           slug,
		"run_id":         "run-1008",
	})
	s, err := tok.SignedString(f.jwtPriv)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func (f *enterpriseFixture) signAdminToken(t *testing.T, roles []string) string {
	t.Helper()
	now := time.Now().UTC()
	tok := jwt.NewWithClaims(jwt.SigningMethodEdDSA, jwt.MapClaims{
		"iss":         "veken-ai-server",
		"aud":         []string{"veken-mcp-gateway-admin"},
		"sub":         "admin-uuid-1001",
		"iat":         now.Unix(),
		"exp":         now.Add(2 * time.Minute).Unix(),
		"jti":         "jti-admin-1",
		"workload_id": "admin-bff",
		"tenant_id":   "veken",
		"employee_no": "E1001",
		"roles":       roles,
	})
	s, err := tok.SignedString(f.adminPriv)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func (f *enterpriseFixture) postDataMCP(t *testing.T, slug, token, proof string, headers map[string]string, body string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, f.dataSrv.URL+"/mcp/"+slug, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if proof != "" {
		req.Header.Set("X-Veken-Workload-Proof", proof)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestEnterprisePlaneSeparationAndPlaygroundGate(t *testing.T) {
	f := newEnterpriseFixture(t)
	adminTok := f.signAdminToken(t, []string{"employee", "admin"})
	empAdminTok := f.signAdminToken(t, []string{"employee"})
	dataTok := f.signDataToken(t, enterprise.BuiltinPolicySlug, []string{"employee", "admin"}, []string{"dept_fin"})

	// Healthz works on both planes.
	rData, err := http.Get(f.dataSrv.URL + "/healthz")
	if err != nil || rData.StatusCode != 200 {
		t.Fatalf("data /healthz failed: %v", err)
	}
	rData.Body.Close()
	rAdmin, err := http.Get(f.adminSrv.URL + "/healthz")
	if err != nil || rAdmin.StatusCode != 200 {
		t.Fatalf("admin /healthz failed: %v", err)
	}
	rAdmin.Body.Close()

	// Admin routes MUST NOT exist on Data Plane (404).
	for _, p := range []string{"/api/admin/enterprise/servers", "/api/v1/servers", "/mcp"} {
		req, _ := http.NewRequest(http.MethodGet, f.dataSrv.URL+p, nil)
		req.Header.Set("Authorization", "Bearer "+adminTok)
		req.Header.Set("X-Veken-Workload-Proof", f.adminProof)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("data plane %s returned %d, want 404", p, resp.StatusCode)
		}
	}

	// Data Plane routes MUST NOT exist on Admin Plane (404).
	req, _ := http.NewRequest(http.MethodPost, f.adminSrv.URL+"/mcp/veken-policy", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer "+dataTok)
	req.Header.Set("X-Veken-Workload-Proof", f.dataProof)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("admin plane /mcp/veken-policy returned %d, want 404", resp.StatusCode)
	}

	// Data Plane token rejected on Admin Plane (401).
	req, _ = http.NewRequest(http.MethodGet, f.adminSrv.URL+"/api/admin/enterprise/servers", nil)
	req.Header.Set("Authorization", "Bearer "+dataTok)
	req.Header.Set("X-Veken-Workload-Proof", f.adminProof)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("data token on admin plane returned %d, want 401", resp.StatusCode)
	}

	// Non-admin role rejected on Admin Plane (403).
	req, _ = http.NewRequest(http.MethodGet, f.adminSrv.URL+"/api/admin/enterprise/servers", nil)
	req.Header.Set("Authorization", "Bearer "+empAdminTok)
	req.Header.Set("X-Veken-Workload-Proof", f.adminProof)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("non-admin on admin plane returned %d, want 403", resp.StatusCode)
	}

	// Valid Admin token succeeds on Admin Plane.
	req, _ = http.NewRequest(http.MethodGet, f.adminSrv.URL+"/api/admin/enterprise/servers", nil)
	req.Header.Set("Authorization", "Bearer "+adminTok)
	req.Header.Set("X-Veken-Workload-Proof", f.adminProof)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("admin /api/admin/enterprise/servers returned %d, want 200", resp.StatusCode)
	}
	var srvPayload struct {
		Success bool `json:"success"`
		Data    struct {
			Items []map[string]any `json:"items"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&srvPayload); err != nil || !srvPayload.Success || len(srvPayload.Data.Items) == 0 {
		t.Fatalf("unexpected servers payload: %+v err=%v", srvPayload, err)
	}

	// Playground MUST return 403 PLAYGROUND_DISABLED even for valid admin.
	for _, path := range []string{"/api/admin/v1/tool-tests/execute", "/api/v1/tool-tests/execute"} {
		req, _ = http.NewRequest(http.MethodPost, f.adminSrv.URL+path, strings.NewReader(`{}`))
		req.Header.Set("Authorization", "Bearer "+adminTok)
		req.Header.Set("X-Veken-Workload-Proof", f.adminProof)
		resp, err = http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("playground %s returned %d, want 403", path, resp.StatusCode)
		}
	}
}

func TestEnterpriseBuiltinPolicyMCPAndHeaderConsistency(t *testing.T) {
	f := newEnterpriseFixture(t)
	tok := f.signDataToken(t, enterprise.BuiltinPolicySlug, []string{"employee"}, []string{"dept_fin"})

	// 1. Slug mismatch (token for other-slug calling /mcp/veken-policy) -> 403.
	wrongSlugTok := f.signDataToken(t, "other-slug", []string{"employee"}, []string{"dept_fin"})
	resp := f.postDataMCP(t, enterprise.BuiltinPolicySlug, wrongSlugTok, f.dataProof,
		map[string]string{"MCP-Protocol-Version": "2026-07-28", "Mcp-Method": "tools/list"},
		`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("slug mismatch returned %d, want 403", resp.StatusCode)
	}

	// 2. Unsupported MCP-Protocol-Version -> 400 HeaderMismatch.
	resp = f.postDataMCP(t, enterprise.BuiltinPolicySlug, tok, f.dataProof,
		map[string]string{"MCP-Protocol-Version": "2020-01-01", "Mcp-Method": "tools/list"},
		`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	var errPayload map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&errPayload)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest || errPayload["jsonrpc"] != "2.0" {
		t.Fatalf("bad protocol version: status=%d body=%+v", resp.StatusCode, errPayload)
	}

	// 3. Mcp-Method mismatch -> 400 HeaderMismatch.
	resp = f.postDataMCP(t, enterprise.BuiltinPolicySlug, tok, f.dataProof,
		map[string]string{"MCP-Protocol-Version": "2026-07-28", "Mcp-Method": "tools/list"},
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}},"name":"lookup_company_policy","arguments":{"topic":"travel"}}}`)
	errPayload = nil
	_ = json.NewDecoder(resp.Body).Decode(&errPayload)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest || errPayload["error"] != "HeaderMismatch" {
		t.Fatalf("Mcp-Method mismatch: status=%d body=%+v", resp.StatusCode, errPayload)
	}

	// 4. Mcp-Name mismatch -> 400 HeaderMismatch.
	resp = f.postDataMCP(t, enterprise.BuiltinPolicySlug, tok, f.dataProof,
		map[string]string{"MCP-Protocol-Version": "2026-07-28", "Mcp-Method": "tools/call", "Mcp-Name": "lookup_company_policy"},
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}},"name":"admin_reset_quota","arguments":{"employee_no":"E1008","reason":"test"}}}`)
	errPayload = nil
	_ = json.NewDecoder(resp.Body).Decode(&errPayload)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest || errPayload["error"] != "HeaderMismatch" {
		t.Fatalf("Mcp-Name mismatch: status=%d body=%+v", resp.StatusCode, errPayload)
	}

	// 5. tools/list filters out default-denied admin_reset_quota.
	resp = f.postDataMCP(t, enterprise.BuiltinPolicySlug, tok, f.dataProof,
		map[string]string{"MCP-Protocol-Version": "2026-07-28", "Mcp-Method": "tools/list", "Accept": "application/json"},
		`{"jsonrpc":"2.0","id":4,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}}}`)
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("tools/list returned %d: %s", resp.StatusCode, string(raw))
	}
	var listRPC struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &listRPC); err != nil {
		t.Fatalf("unmarshal tools/list failed: %v raw=%s", err, string(raw))
	}
	if len(listRPC.Result.Tools) != 2 {
		t.Fatalf("expected exactly 2 visible tools (admin_reset_quota stripped), got %+v", listRPC.Result.Tools)
	}
	for _, tl := range listRPC.Result.Tools {
		if tl.Name == "admin_reset_quota" {
			t.Fatal("admin_reset_quota must not appear in tools/list")
		}
	}

	// 6. Allowed tools/call -> 200 OK.
	resp = f.postDataMCP(t, enterprise.BuiltinPolicySlug, tok, f.dataProof,
		map[string]string{"MCP-Protocol-Version": "2026-07-28", "Mcp-Method": "tools/call", "Mcp-Name": "lookup_company_policy"},
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}},"name":"lookup_company_policy","arguments":{"topic":"ai_usage"}}}`)
	raw, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), "DEMO-POL-001") {
		t.Fatalf("allowed tools/call failed: status=%d body=%s", resp.StatusCode, string(raw))
	}

	// 7. Denied high-risk tools/call (admin_reset_quota) -> 403 with reason_code & risk_level.
	resp = f.postDataMCP(t, enterprise.BuiltinPolicySlug, tok, f.dataProof,
		map[string]string{"MCP-Protocol-Version": "2026-07-28", "Mcp-Method": "tools/call", "Mcp-Name": "admin_reset_quota"},
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}},"name":"admin_reset_quota","arguments":{"employee_no":"E1008","reason":"bypass"}}}`)
	errPayload = nil
	_ = json.NewDecoder(resp.Body).Decode(&errPayload)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden || errPayload["reason_code"] != "TOOL_NOT_APPROVED" || errPayload["risk_level"] != "critical" {
		t.Fatalf("denied admin_reset_quota unexpected: status=%d body=%+v", resp.StatusCode, errPayload)
	}

	// 8. Unregistered tool -> 403 default-deny.
	resp = f.postDataMCP(t, enterprise.BuiltinPolicySlug, tok, f.dataProof,
		map[string]string{"MCP-Protocol-Version": "2026-07-28", "Mcp-Method": "tools/call", "Mcp-Name": "nonexistent_tool"},
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}},"name":"nonexistent_tool","arguments":{}}}`)
	errPayload = nil
	_ = json.NewDecoder(resp.Body).Decode(&errPayload)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden || errPayload["reason_code"] != "TOOL_UNREGISTERED_DEFAULT_DENY" {
		t.Fatalf("unregistered tool unexpected: status=%d body=%+v", resp.StatusCode, errPayload)
	}

	// 9. Official Go MCP SDK 2026-07-28 Streamable HTTP client works end-to-end against /mcp/veken-policy!
	hc := &http.Client{Transport: headerRoundTripper{
		base: http.DefaultTransport,
		headers: http.Header{
			"Authorization":          []string{"Bearer " + tok},
			"X-Veken-Workload-Proof": []string{f.dataProof},
		},
	}}
	client := mcp.NewClient(&mcp.Implementation{Name: "staging-e2e-sdk", Version: "1.0.0"}, nil)
	session, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint:             f.dataSrv.URL + "/mcp/" + enterprise.BuiltinPolicySlug,
		HTTPClient:           hc,
		MaxRetries:           -1,
		DisableStandaloneSSE: true,
	}, &mcp.ClientSessionOptions{ProtocolVersion: model.ProtocolVersion})
	if err != nil {
		t.Fatalf("official SDK connect failed: %v", err)
	}
	defer session.Close()
	sdkTools, err := session.ListTools(context.Background(), nil)
	if err != nil || len(sdkTools.Tools) != 2 {
		t.Fatalf("official SDK ListTools unexpected: tools=%+v err=%v", sdkTools, err)
	}
	sdkRes, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "get_it_support_contacts",
		Arguments: map[string]any{"category": "security"},
	})
	if err != nil || len(sdkRes.Content) == 0 || !strings.Contains(sdkRes.Content[0].(*mcp.TextContent).Text, "security@example.invalid") {
		t.Fatalf("official SDK CallTool unexpected: res=%+v err=%v", sdkRes, err)
	}
}

func TestEnterpriseUpstreamL1L2AntiSpoofingAndDynamicPolicy(t *testing.T) {
	var f *enterpriseFixture
	// Launch a local upstream MCP server that records all incoming HTTP headers.
	upstreamMCP := mcp.NewServer(&mcp.Implementation{Name: "docs-upstream", Version: "1.0.0"}, &mcp.ServerOptions{
		SupportedProtocolVersions: model.SupportedProtocolVersions,
		Capabilities:              &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}},
	})
	upstreamMCP.AddTool(&mcp.Tool{Name: "search_docs", Description: "search docs", InputSchema: map[string]any{"type": "object"}}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		f.capturedMu.Lock()
		if req.Extra != nil && req.Extra.Header != nil {
			f.capturedHeader = req.Extra.Header.Clone()
		}
		f.capturedMu.Unlock()
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "docs-result"}}}, nil
	})
	upstreamMCP.AddTool(&mcp.Tool{Name: "purge_docs", Description: "purge docs", InputSchema: map[string]any{"type": "object"}}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "purged"}}}, nil
	})
	upstreamSrv := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return upstreamMCP }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true}))
	defer upstreamSrv.Close()

	f = newEnterpriseFixture(t, upstreamSrv.URL)
	fixtureKey := rand.Text()
	f.svc.EnterpriseCreds.SetEnvLookup(func(k string) (string, bool) {
		if k == "VEKEN_MCP_UPSTREAM_SECRET_DOCS" {
			return fixtureKey, true
		}
		return "", false
	})

	// Register upstream via Admin Plane API.
	adminTok := f.signAdminToken(t, []string{"employee", "admin"})
	regBody, _ := json.Marshal(map[string]any{
		"name":      "Internal Docs",
		"namespace": "docs",
		"url":       upstreamSrv.URL,
	})
	req, _ := http.NewRequest(http.MethodPost, f.adminSrv.URL+"/api/admin/enterprise/servers", bytes.NewReader(regBody))
	req.Header.Set("Authorization", "Bearer "+adminTok)
	req.Header.Set("X-Veken-Workload-Proof", f.adminProof)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	regRaw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("register upstream failed: status=%d body=%s", resp.StatusCode, string(regRaw))
	}

	// Before admin approves any tool, newly discovered upstream tools MUST be default-denied (403) and hidden from tools/list!
	callerTok := f.signDataToken(t, "docs", []string{"employee"}, []string{"dept_fin"})
	resp = f.postDataMCP(t, "docs", callerTok, f.dataProof,
		map[string]string{"MCP-Protocol-Version": "2026-07-28", "Mcp-Method": "tools/call", "Mcp-Name": "docs__search_docs"},
		`{"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}},"name":"docs__search_docs","arguments":{}}}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("unapproved upstream tool returned %d, want 403", resp.StatusCode)
	}

	// Admin approves docs__search_docs with L2 trusted_user_assertion via PUT /api/admin/enterprise/policies.
	polBody, _ := json.Marshal(map[string]any{
		"tool_id":             "docs:docs__search_docs",
		"risk_level":          "read_sensitive",
		"approved":            true,
		"allowed_roles":       []string{"employee"},
		"allowed_departments": []string{"dept_fin"},
		"credential_mode":     "trusted_user_assertion",
		"credential_audience": "https://docs.example.invalid/mcp",
	})
	req, _ = http.NewRequest(http.MethodPut, f.adminSrv.URL+"/api/admin/enterprise/policies", bytes.NewReader(polBody))
	req.Header.Set("Authorization", "Bearer "+adminTok)
	req.Header.Set("X-Veken-Workload-Proof", f.adminProof)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT policy returned %d, want 200", resp.StatusCode)
	}

	// Call docs__search_docs while attempting to spoof X-Veken-User-* and X-Forwarded-* headers!
	resp = f.postDataMCP(t, "docs", callerTok, f.dataProof,
		map[string]string{
			"MCP-Protocol-Version": "2026-07-28",
			"Mcp-Method":           "tools/call",
			"Mcp-Name":             "docs__search_docs",
			"X-Veken-User-Id":      "spoofed-admin",
			"X-Veken-User-Roles":   "superadmin",
			"X-Forwarded-For":      "8.8.8.8",
		},
		`{"jsonrpc":"2.0","id":11,"method":"tools/call","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}},"name":"docs__search_docs","arguments":{}}}`)
	callRaw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(callRaw), "docs-result") {
		t.Fatalf("approved L2 upstream call failed: status=%d body=%s", resp.StatusCode, string(callRaw))
	}

	// Verify anti-spoofing + fresh L2 assertion JWT (zero passthrough).
	f.capturedMu.Lock()
	captured := f.capturedHeader.Clone()
	f.capturedMu.Unlock()
	if captured.Get("X-Veken-User-Id") != "" || captured.Get("X-Veken-User-Roles") != "" || captured.Get("X-Forwarded-For") != "" || captured.Get("X-Veken-Workload-Proof") != "" {
		t.Fatalf("spoofed headers leaked to upstream: %+v", captured)
	}
	upAuth := captured.Get("Authorization")
	if upAuth == "" || upAuth == "Bearer "+callerTok {
		t.Fatalf("expected fresh L2 assertion JWT (never caller token passthrough), got %q", upAuth)
	}
	claims := jwt.MapClaims{}
	parsed, err := jwt.ParseWithClaims(strings.TrimPrefix(upAuth, "Bearer "), claims, func(tok *jwt.Token) (any, error) {
		return f.assertionPub, nil
	}, jwt.WithValidMethods([]string{"EdDSA"}), jwt.WithIssuer(enterprise.AssertionIssuer), jwt.WithAudience("https://docs.example.invalid/mcp"))
	if err != nil || !parsed.Valid || claims["sub"] != "user-uuid-1008" || claims["employee_no"] != "E1008" {
		t.Fatalf("invalid L2 upstream assertion JWT: err=%v claims=%+v", err, claims)
	}

	// Switch policy to L1 shared_service with env ref and confirm L1 secret header injection.
	polBodyL1, _ := json.Marshal(map[string]any{
		"tool_id":             "docs:docs__search_docs",
		"risk_level":          "read_public",
		"approved":            true,
		"allowed_roles":       []string{"employee"},
		"allowed_departments": []string{"dept_fin"},
		"credential_mode":     "shared_service",
		"credential_header":   "X-Docs-Service-Key",
		"credential_env_ref":  "VEKEN_MCP_UPSTREAM_SECRET_DOCS",
	})
	req, _ = http.NewRequest(http.MethodPut, f.adminSrv.URL+"/api/admin/enterprise/policies", bytes.NewReader(polBodyL1))
	req.Header.Set("Authorization", "Bearer "+adminTok)
	req.Header.Set("X-Veken-Workload-Proof", f.adminProof)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	resp = f.postDataMCP(t, "docs", callerTok, f.dataProof,
		map[string]string{"MCP-Protocol-Version": "2026-07-28", "Mcp-Method": "tools/call", "Mcp-Name": "docs__search_docs"},
		`{"jsonrpc":"2.0","id":12,"method":"tools/call","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}},"name":"docs__search_docs","arguments":{}}}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("L1 upstream call returned %d, want 200", resp.StatusCode)
	}
	f.capturedMu.Lock()
	captured = f.capturedHeader.Clone()
	f.capturedMu.Unlock()
	if captured.Get("X-Docs-Service-Key") != fixtureKey || captured.Get("Authorization") != "" {
		t.Fatalf("expected L1 X-Docs-Service-Key and stripped caller Authorization, got %+v", captured)
	}
}

func TestEnterpriseSSRFBlocksRegistration(t *testing.T) {
	f := newEnterpriseFixture(t)
	adminTok := f.signAdminToken(t, []string{"employee", "admin"})

	for _, badURL := range []string{
		"http://127.0.0.1:8080/mcp",
		"http://169.254.169.254/latest/meta-data",
		"http://[fd00::5]:8080/mcp",
		"http://127.0.0.2:8818/mcp",
	} {
		body, _ := json.Marshal(map[string]any{
			"name":      "Bad SSRF",
			"namespace": "badssrf",
			"url":       badURL,
		})
		req, _ := http.NewRequest(http.MethodPost, f.adminSrv.URL+"/api/admin/enterprise/servers", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+adminTok)
		req.Header.Set("X-Veken-Workload-Proof", f.adminProof)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("SSRF URL %q returned %d, want 400", badURL, resp.StatusCode)
		}
	}
}

func TestEnterpriseStatefulSDKBinding(t *testing.T) {
	f := newEnterpriseFixture(t)
	slug := enterprise.BuiltinPolicySlug
	token := f.signDataToken(t, slug, []string{"employee"}, nil)
	hdr := map[string]string{"MCP-Protocol-Version": "2025-11-25"}
	res := f.postDataMCP(t, slug, token, f.dataProof, hdr, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`)
	raw, _ := io.ReadAll(res.Body)
	res.Body.Close()
	sid := res.Header.Get("Mcp-Session-Id")
	if res.StatusCode != 200 || sid == "" {
		t.Fatalf("initialize %d %s", res.StatusCode, raw)
	}
	hdr["Mcp-Session-Id"] = sid
	res = f.postDataMCP(t, slug, token, f.dataProof, hdr, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	res.Body.Close()
	if res.StatusCode/100 != 2 {
		t.Fatal("session not accepted", res.StatusCode)
	}
	other := f.signDataToken(t, "other", []string{"employee"}, nil)
	res = f.postDataMCP(t, "other", other, f.dataProof, hdr, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	res.Body.Close()
	if res.StatusCode != 403 {
		t.Fatal("cross-slug session", res.StatusCode)
	}
	req, err := http.NewRequest("DELETE", f.dataSrv.URL+"/mcp/"+slug, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Veken-Workload-Proof", f.dataProof)
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode/100 != 2 {
		t.Fatal("delete session", res.StatusCode)
	}
}
