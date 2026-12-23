package handler_test

import (
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/veken/veken-mcp-gateway/internal/enterprise"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"github.com/veken/veken-mcp-gateway/internal/security"
)

func TestTestAndSaveNeverCarryCredentialsAcrossTargets(t *testing.T) {
	g, _ := newExtensionGateway(t, nil, nil)
	ctx := t.Context()
	var sent, received atomic.Int32
	handler := func(old bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if old && r.Header.Get("X-Api-Key") != "" {
				sent.Add(1)
			}
			if !old {
				received.Add(1)
				if r.Header.Get("X-Api-Key") != "" || r.Header.Get("Authorization") != "" {
					t.Error("inherited headers")
				}
			}
			io.WriteString(w, `{"openapi":"3.0.3","paths":{"/read":{"get":{"operationId":"read"}}}}`)
		}
	}
	a, b := httptest.NewServer(handler(true)), httptest.NewServer(handler(false))
	defer a.Close()
	defer b.Close()
	tt := "openapi"
	in := model.ServerInput{Name: "docs", Namespace: "docs", URL: a.URL, TransportType: &tt, Headers: &map[string]string{"X-Api-Key": rand.Text()}}
	srv, err := g.Save(ctx, 0, in)
	if err != nil || sent.Load() == 0 {
		t.Fatal("original sync", err)
	}
	cfg := model.ServerOAuthConfig{TokenURL: a.URL + "/token", ClientID: "client", ClientSecret: rand.Text()}
	raw, _ := json.Marshal(cfg)
	encrypted, err := security.DefaultCipher().Encrypt(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Repo.DB.Model(&model.Server{}).Where("id=?", srv.Id).Update("oauth_config", encrypted).Error; err != nil {
		t.Fatal(err)
	}
	yes := true
	approve := func() {
		_, err := g.EnterprisePolicies.UpsertPolicy(ctx, "admin", enterprise.PolicyUpsertInput{Slug: "virtual", GatewayName: "docs__read", Approved: &yes})
		if err != nil {
			t.Fatal(err)
		}
	}
	check := func() {
		p, e := g.EnterprisePolicies.LookupPolicy(ctx, "virtual", "docs__read")
		if e != nil || p == nil || p.Approved {
			t.Fatal("approval remained", p, e)
		}
		row, e := g.Repo.Server(ctx, srv.Id)
		if e != nil || row.Headers != "{}" {
			t.Fatal("static headers retained", e)
		}
		raw, e := security.DefaultCipher().Decrypt(row.OAuthConfig)
		if e != nil {
			t.Fatal(e)
		}
		var got model.ServerOAuthConfig
		if raw != "" && (json.Unmarshal([]byte(raw), &got) != nil || got.ClientSecret != "") {
			t.Fatal("inherited oauth secret")
		}
	}
	approve()
	in.Headers = nil
	in.URL = b.URL
	if _, _, err := g.Test(ctx, srv.Id, in); err != nil {
		t.Fatal(err)
	}
	if received.Load() != 1 {
		t.Fatal("test never reached new target")
	}
	if _, err := g.Save(ctx, srv.Id, in); err != nil {
		t.Fatal(err)
	}
	check()
	in.Headers = &map[string]string{"X-Api-Key": rand.Text()}
	in.OAuthConfig = &cfg
	in.URL = a.URL
	if _, err := g.Save(ctx, srv.Id, in); err != nil {
		t.Fatal(err)
	}
	approve()
	in.Headers = nil
	in.OAuthConfig = &model.ServerOAuthConfig{TokenURL: a.URL + "/other", ClientID: "client"}
	if _, _, err := g.Test(ctx, srv.Id, in); err != nil {
		t.Fatal(err)
	}
	if _, err := g.Save(ctx, srv.Id, in); err != nil {
		t.Fatal(err)
	}
	check()
}
