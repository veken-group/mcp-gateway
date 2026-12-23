package service

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/veken/veken-mcp-gateway/internal/base/infra"
	"github.com/veken/veken-mcp-gateway/internal/enterprise"
	"github.com/veken/veken-mcp-gateway/internal/mcpclient"
	"github.com/veken/veken-mcp-gateway/internal/model"
)

func TestRejectReservedRegistrationAndMissingMasterKey(t *testing.T) {
	for _, name := range []string{"auTHorization", "Host", "x-Forwarded-user", "x-veken-new", "Forwarded", "Proxy-Authorization", "COOKIE"} {
		if validateInput(&model.ServerInput{Name: "docs", Namespace: "docs", URL: "https://docs.invalid", Headers: &map[string]string{name: "x"}}) == nil {
			t.Fatal(name)
		}
	}
	cfg := &infra.Cfg{}
	cfg.Enterprise.Enabled = true
	if _, e := NewConfiguredGateway(nil, nil, nil, cfg); e == nil {
		t.Fatal("missing master key")
	}
}

func TestSearchSSRFTransport(t *testing.T) {
	var calls atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Write([]byte("{}"))
	}))
	defer up.Close()
	defer mcpclient.SetDefaultNetworkPolicy(mcpclient.NetworkPolicy{})
	p := model.SearchProvider{BaseURL: up.URL, Model: "test"}
	for _, allowed := range []bool{false, true} {
		var entries []string
		if allowed {
			entries = []string{up.URL}
		}
		policy, e := mcpclient.ParseNetworkPolicy(true, entries)
		if e != nil {
			t.Fatal(e)
		}
		mcpclient.SetDefaultNetworkPolicy(policy)
		err := searchProviderPOST(t.Context(), p, "", "/test", nil, &map[string]any{})
		if (err == nil) != allowed {
			t.Fatal(allowed, err)
		}
	}
	if calls.Load() != 1 {
		t.Fatal("unexpected upstream calls")
	}
}

func TestPolicyFailureNeverFallsBackOrExposesSearch(t *testing.T) {
	g := virtualServiceGateway(t)
	srv := virtualServiceServer(t, g.Repo.DB, "Docs", "docs", true)
	tool := virtualServiceTool(t, g.Repo.DB, srv, "lookup", true)
	g.EnterpriseCfg.Enabled = true
	p := enterprise.Principal{TenantID: "tenant", UserID: "user", SessionID: "s", DeviceID: "device", Slug: "docs"}
	ctx := enterprise.WithPrincipal(t.Context(), p)
	if e := g.AuthorizeTool(ctx, "global", srv.Id, "docs", tool.GatewayName, tool.Name, nil, "list"); e == nil {
		t.Fatal("nil authorizer")
	}
	hits, err := g.SearchTools(ctx, "global", "lookup", 3)
	if err == nil && len(hits.Tools) != 0 {
		t.Fatal("unauthorized results")
	}
	g.EnterprisePolicies, err = enterprise.NewPolicyStore(g.Repo.DB, false)
	if err != nil {
		t.Fatal(err)
	}
	g.EnterpriseCreds, err = enterprise.NewGatewayCredentialProvider(g.EnterpriseCfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := g.resolveEnterpriseUpstreamHeaders(ctx, p, &srv, tool, nil); err == nil {
		t.Fatal("missing policy")
	}
	if err := g.Repo.DB.Migrator().DropTable(&enterprise.EnterpriseToolPolicy{}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := g.resolveEnterpriseUpstreamHeaders(ctx, p, &srv, tool, nil); err == nil {
		t.Fatal("query error fell back")
	}
}
