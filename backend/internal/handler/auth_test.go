package handler_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/veken/veken-mcp-gateway/internal/base/infra"
	infradb "github.com/veken/veken-mcp-gateway/internal/base/infra/db"
	"github.com/veken/veken-mcp-gateway/internal/handler"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"github.com/veken/veken-mcp-gateway/internal/observation"
	"github.com/veken/veken-mcp-gateway/internal/repo"
	"github.com/veken/veken-mcp-gateway/internal/router"
	"github.com/veken/veken-mcp-gateway/internal/security"
	"github.com/veken/veken-mcp-gateway/internal/service"
	"go.uber.org/zap"
)

type headerRoundTripper struct {
	base    http.RoundTripper
	headers http.Header
}

func (h headerRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.Header = req.Header.Clone()
	for k, vs := range h.headers {
		clone.Header[k] = append([]string(nil), vs...)
	}
	return h.base.RoundTrip(clone)
}

func newAuthGatewayFixture(t *testing.T, authCfg infra.AuthCfg) (*service.Gateway, *httptest.Server, *atomic.Value) {
	t.Helper()
	// Keep handler deadlines independent of disk flush latency. The fixture uses one SQLite connection.
	db, closeDB, err := infradb.ProvideService(&infra.DbCfg{Path: ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeDB)

	lastAuthHeader := &atomic.Value{}
	upstreamServer := mcp.NewServer(&mcp.Implementation{Name: "auth-upstream", Version: "1.0.0"}, &mcp.ServerOptions{
		SupportedProtocolVersions: model.SupportedProtocolVersions,
		Capabilities:              &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}},
	})
	upstreamServer.AddTool(&mcp.Tool{Name: "read", InputSchema: map[string]any{"type": "object"}}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		if req.Extra != nil && req.Extra.Header != nil {
			lastAuthHeader.Store(req.Extra.Header.Get("Authorization"))
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "read-ok"}}}, nil
	})
	destructive := true
	upstreamServer.AddTool(&mcp.Tool{
		Name:        "drop",
		InputSchema: map[string]any{"type": "object"},
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &destructive},
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "drop-ok"}}}, nil
	})

	upstreamHandler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return upstreamServer }, &mcp.StreamableHTTPOptions{Stateless: true})
	upstream := httptest.NewServer(upstreamHandler)
	t.Cleanup(upstream.Close)

	name, namespace := "Secure", "sec"
	u := upstream.URL
	source := model.Server{Name: &name, Namespace: &namespace, URL: &u, Enabled: true, Status: "healthy", Headers: "{}", AuthType: "static_headers", ProtocolVersion: model.ProtocolVersion}
	if err := db.Create(&source).Error; err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct {
		name string
		def  string
	}{
		{"read", `{"name":"read","description":"read","inputSchema":{"type":"object"}}`},
		{"drop", `{"name":"drop","description":"drop","annotations":{"destructiveHint":true},"inputSchema":{"type":"object"}}`},
	} {
		if err := db.Create(&model.Tool{
			ServerId:    source.Id,
			Name:        item.name,
			GatewayName: model.GatewayName(namespace, item.name),
			Definition:  item.def,
			Enabled:     true,
		}).Error; err != nil {
			t.Fatal(err)
		}
	}

	cfg := &infra.Cfg{
		ToolCallRecords: infra.ToolCallRecordsCfg{Enabled: true, MaxContentBytes: 16384},
		ToolCallLog:     infra.ToolCallLogCfg{StdoutEnabled: false},
		Auth:            authCfg,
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
	t.Cleanup(func() { security.SetDefaultCipher(security.NewCipher("")) })

	h := handler.NewGateway(svc, zap.NewNop().Sugar())
	routes := router.NewApiV1Router(h, &infra.WebCfg{}, recorder).RegisterRoutes()
	gateway := httptest.NewServer(routes)
	t.Cleanup(gateway.Close)
	return svc, gateway, lastAuthHeader
}

func TestProtectedResourceMetadataAndUnauthorized(t *testing.T) {
	_, gateway, _ := newAuthGatewayFixture(t, infra.AuthCfg{
		Enabled:              true,
		ResourceURL:          "https://mcp.veken.local",
		AuthorizationServers: []string{"https://idp.veken.local"},
		ScopesSupported:      []string{"mcp:tools"},
	})

	resp, err := http.Get(gateway.URL + "/.well-known/oauth-protected-resource")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("metadata status = %d, want 200", resp.StatusCode)
	}
	var prm struct {
		Resource             string   `json:"resource"`
		AuthorizationServers []string `json:"authorization_servers"`
		ScopesSupported      []string `json:"scopes_supported"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&prm); err != nil {
		t.Fatal(err)
	}
	if prm.Resource != "https://mcp.veken.local" || len(prm.AuthorizationServers) != 1 || prm.AuthorizationServers[0] != "https://idp.veken.local" {
		t.Fatalf("unexpected PRM: %+v", prm)
	}

	unauthReq, _ := http.NewRequest(http.MethodPost, gateway.URL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	unauthReq.Header.Set("Content-Type", "application/json")
	unauthReq.Header.Set("MCP-Protocol-Version", model.ProtocolVersion)
	unauthResp, err := http.DefaultClient.Do(unauthReq)
	if err != nil {
		t.Fatal(err)
	}
	defer unauthResp.Body.Close()
	if unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated /mcp status = %d, want 401", unauthResp.StatusCode)
	}
	wwwAuth := unauthResp.Header.Get("WWW-Authenticate")
	if !strings.Contains(wwwAuth, `resource_metadata="https://mcp.veken.local/.well-known/oauth-protected-resource"`) {
		t.Fatalf("unexpected WWW-Authenticate header: %q", wwwAuth)
	}
}

func TestVirtualKeyFilteringAndCallAuthorization(t *testing.T) {
	svc, gateway, _ := newAuthGatewayFixture(t, infra.AuthCfg{Enabled: true})

	created, err := svc.SaveAPIKey(context.Background(), 0, model.APIKeyInput{
		Name:         "read-only-key",
		Owner:        "alice",
		Team:         "dev",
		AllowedTools: []string{"sec__read"},
		RateLimitRPS: 10,
	})
	if err != nil || !strings.HasPrefix(created.SecretKey, "vkn_") {
		t.Fatalf("SaveAPIKey failed: %v", err)
	}

	hc := &http.Client{Transport: headerRoundTripper{
		base:    http.DefaultTransport,
		headers: http.Header{"Authorization": []string{"Bearer " + created.SecretKey}},
	}}
	client := mcp.NewClient(&mcp.Implementation{Name: "vk-client", Version: "1.0.0"}, nil)
	session, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint:             gateway.URL + "/mcp",
		HTTPClient:           hc,
		MaxRetries:           -1,
		DisableStandaloneSSE: true,
	}, &mcp.ClientSessionOptions{ProtocolVersion: model.ProtocolVersion})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	list, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Tools) != 1 || list.Tools[0].Name != "sec__read" {
		t.Fatalf("expected only sec__read in tools/list, got %+v", list.Tools)
	}

	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "sec__read"})
	if err != nil || res.Content[0].(*mcp.TextContent).Text != "read-ok" {
		t.Fatalf("allowed call failed: %+v, err=%v", res, err)
	}

	if _, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "sec__drop"}); err == nil {
		t.Fatal("expected sec__drop call outside APIKey allowlist to be denied")
	}
}

func TestOAuth2JWTAndCELPolicyEnforcement(t *testing.T) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	nStr := base64.RawURLEncoding.EncodeToString(priv.PublicKey.N.Bytes())
	eStr := base64.RawURLEncoding.EncodeToString(big.NewInt(int64(priv.PublicKey.E)).Bytes())
	jwksSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"keys": []map[string]any{{
				"kty": "RSA", "kid": "k1", "alg": "RS256", "use": "sig", "n": nStr, "e": eStr,
			}},
		})
	}))
	defer jwksSrv.Close()

	svc, gateway, _ := newAuthGatewayFixture(t, infra.AuthCfg{
		Enabled:     true,
		Issuer:      "https://idp.example.com",
		Audience:    "https://mcp.example.com",
		JWKSURL:     jwksSrv.URL,
		ResourceURL: "https://mcp.example.com",
	})

	if _, err := svc.SaveAccessPolicy(context.Background(), 0, model.AccessPolicyInput{
		Name:       "block-destructive-non-ops",
		Effect:     "deny",
		Expression: `tool.destructive && principal.claims["dept"] != "ops"`,
	}); err != nil {
		t.Fatal(err)
	}

	signJWT := func(dept string) string {
		tok := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
			"iss":  "https://idp.example.com",
			"aud":  "https://mcp.example.com",
			"sub":  "u-" + dept,
			"dept": dept,
			"exp":  time.Now().Add(time.Hour).Unix(),
		})
		tok.Header["kid"] = "k1"
		s, err := tok.SignedString(priv)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}

	callWithDept := func(dept, toolName string) error {
		hc := &http.Client{Transport: headerRoundTripper{
			base:    http.DefaultTransport,
			headers: http.Header{"Authorization": []string{"Bearer " + signJWT(dept)}},
		}}
		client := mcp.NewClient(&mcp.Implementation{Name: "jwt-client", Version: "1.0.0"}, nil)
		session, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
			Endpoint: gateway.URL + "/mcp", HTTPClient: hc, MaxRetries: -1, DisableStandaloneSSE: true,
		}, &mcp.ClientSessionOptions{ProtocolVersion: model.ProtocolVersion})
		if err != nil {
			return err
		}
		defer session.Close()
		_, err = session.CallTool(context.Background(), &mcp.CallToolParams{Name: toolName})
		return err
	}

	if err := callWithDept("finance", "sec__read"); err != nil {
		t.Fatalf("expected non-destructive tool for finance to pass, got %v", err)
	}
	if err := callWithDept("finance", "sec__drop"); err == nil {
		t.Fatal("expected destructive tool for finance to be blocked by CEL policy")
	}
	if err := callWithDept("ops", "sec__drop"); err != nil {
		t.Fatalf("expected destructive tool for ops to pass, got %v", err)
	}
}

func TestUpstreamOAuth2ClientCredentialsInjection(t *testing.T) {
	access := rand.Text()
	tokenSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": access,
			"token_type":   "Bearer",
			"expires_in":   3600,
		})
	}))
	defer tokenSrv.Close()

	svc, gateway, lastAuthHeader := newAuthGatewayFixture(t, infra.AuthCfg{Enabled: false})
	security.SetDefaultCipher(security.NewCipher(rand.Text()))

	servers, err := svc.Repo.ListServers(context.Background())
	if err != nil || len(servers) == 0 {
		t.Fatalf("list servers: %v", err)
	}
	s := servers[0]
	authType := "oauth2_client_credentials"
	updated, err := svc.Save(context.Background(), s.Id, model.ServerInput{
		Name:      *s.Name,
		Namespace: *s.Namespace,
		URL:       *s.URL,
		AuthType:  &authType,
		OAuthConfig: &model.ServerOAuthConfig{
			TokenURL:     tokenSrv.URL,
			ClientID:     "gw-client",
			ClientSecret: rand.Text(),
			Scopes:       []string{"mcp:tools"},
		},
	})
	if err != nil {
		t.Fatalf("save oauth server: %v", err)
	}
	if !updated.HasOAuthSecret || (updated.OAuthView != nil && updated.OAuthView.ClientSecret != "") {
		t.Fatalf("expected HasOAuthSecret=true and ClientSecret redacted in view, got %+v", updated.OAuthView)
	}

	client := mcp.NewClient(&mcp.Implementation{Name: "oauth-upstream-test", Version: "1.0.0"}, nil)
	session, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint: gateway.URL + "/mcp", MaxRetries: -1, DisableStandaloneSSE: true,
	}, &mcp.ClientSessionOptions{ProtocolVersion: model.ProtocolVersion})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	if _, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "sec__read"}); err != nil {
		t.Fatalf("CallTool failed: %v", err)
	}
	if got, _ := lastAuthHeader.Load().(string); got != "Bearer "+access {
		t.Fatalf("expected upstream Authorization Bearer token, got %q", got)
	}
}
