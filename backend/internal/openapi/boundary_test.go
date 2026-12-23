package openapi

import (
	"fmt"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/veken/veken-mcp-gateway/internal/enterprise"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOpenAPITargetAndIdentityBoundary(t *testing.T) {
	hits := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if r.Header.Get("Authorization") != "trusted" || r.Header.Get("X-Param") != "ok" || r.Header.Get("X-Veken-Other") != "" {
			t.Error("invalid header precedence")
		}
		w.WriteHeader(204)
	}))
	defer upstream.Close()
	src := upstream.URL + "/openapi.json"
	server := &model.Server{URL: &src, Headers: "{}"}
	ctx := enterprise.WithUpstreamHeaders(t.Context(), enterprise.UpstreamHeaders{Headers: map[string]string{"Authorization": "trusted"}})
	spec := `{"openapi":"3.0.3","servers":[{"url":"%s"}],"paths":{"/v":{"get":{"parameters":[{"in":"header","name":"%s"}]}}}}`
	for _, name := range []string{"AuthorIzation", "PROXY-AUTHORIZATION", "cookie", "x-veKen-secret", "x-forwarded-for", "Forwarded", "Host"} {
		if _, _, err := ParseSpec([]byte(fmt.Sprintf(spec, upstream.URL, name)), src, ""); err == nil {
			t.Fatal(name)
		}
		def := mcp.Tool{Meta: mcp.Meta{InternalMetaKey: OperationMeta{Path: "/v", Method: "GET", BaseURL: upstream.URL, HeaderParams: []string{name}}}}
		if _, err := Execute(ctx, http.DefaultTransport, server, def, map[string]any{name: "injected"}, nil); err == nil {
			t.Fatal(name)
		}
	}
	for _, target := range []string{"https://127.0.0.1:443", "http://127.0.0.1:1", "http://other.invalid:80"} {
		if _, _, err := ParseSpec([]byte(fmt.Sprintf(spec, target, "X-Param")), src, upstream.URL); err == nil {
			t.Fatal(target)
		}
		def := mcp.Tool{Meta: mcp.Meta{InternalMetaKey: OperationMeta{Path: "/v", Method: "GET", BaseURL: target}}}
		if _, err := Execute(ctx, http.DefaultTransport, server, def, nil, nil); err == nil {
			t.Fatal(target)
		}
	}
	tools, _, err := ParseSpec([]byte(fmt.Sprintf(spec, upstream.URL, "X-Param")), src, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Execute(ctx, http.DefaultTransport, server, *tools[0], map[string]any{"X-Param": "ok"}, http.Header{"X-Veken-Other": {"forged"}}); err != nil {
		t.Fatal(err)
	}
	if hits != 1 {
		t.Fatal(hits)
	}
}
