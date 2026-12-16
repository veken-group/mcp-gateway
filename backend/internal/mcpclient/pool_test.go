package mcpclient

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/veken/veken-mcp-gateway/internal/model"
)

func TestPoolSessionReuseAndParamHeaderAllowlist(t *testing.T) {
	var initCount atomic.Int32
	var seenAllowed atomic.Value
	var seenBlocked atomic.Value

	upstreamServer := mcp.NewServer(&mcp.Implementation{Name: "upstream", Version: "1.0.0"}, &mcp.ServerOptions{
		SupportedProtocolVersions: model.SupportedProtocolVersions,
		Capabilities:              &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}},
	})
	upstreamServer.AddTool(&mcp.Tool{Name: "ping", InputSchema: map[string]any{"type": "object"}}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		if req.Extra != nil && req.Extra.Header != nil {
			seenAllowed.Store(req.Extra.Header.Get("Mcp-Param-Tenant"))
			seenBlocked.Store(req.Extra.Header.Get("Mcp-Param-Secret"))
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "pong"}}}, nil
	})
	mcpHandler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return upstreamServer }, &mcp.StreamableHTTPOptions{
		Stateless: true,
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		initCount.Add(1)
		mcpHandler.ServeHTTP(w, r)
	}))
	defer srv.Close()

	pool := NewPool(NetworkPolicy{})
	defer pool.Close()

	name, ns, u := "Test", "test", srv.URL
	server := &model.Server{
		Name:                &name,
		Namespace:           &ns,
		URL:                 &u,
		Headers:             "{}",
		HealthGeneration:    1,
		AllowedParamHeaders: []string{"mcp-param-tenant"},
	}
	server.Id = 1
	forwarded := http.Header{}
	forwarded.Set("Mcp-Param-Tenant", "acme")
	forwarded.Set("Mcp-Param-Secret", "should-not-forward")

	opts := ConnectOptions{ForwardedHeaders: forwarded, DisableMultiRoundTrip: true}
	s1, rel1, err := pool.Acquire(context.Background(), server, opts)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s1.CallTool(context.Background(), &mcp.CallToolParams{Name: "ping"}); err != nil {
		t.Fatal(err)
	}
	rel1(true)

	if got, _ := seenAllowed.Load().(string); got != "acme" {
		t.Fatalf("expected allowlisted Mcp-Param-Tenant=acme, got %q", got)
	}
	if got, _ := seenBlocked.Load().(string); got != "" {
		t.Fatalf("expected non-allowlisted Mcp-Param-Secret to be stripped, got %q", got)
	}

	s2, rel2, err := pool.Acquire(context.Background(), server, opts)
	if err != nil {
		t.Fatal(err)
	}
	if s1 != s2 {
		t.Fatalf("expected pooled session reuse, got distinct session pointers")
	}
	rel2(true)

	pool.EvictServer(server.Id)
	s3, rel3, err := pool.Acquire(context.Background(), server, opts)
	if err != nil {
		t.Fatal(err)
	}
	if s3 == s1 {
		t.Fatalf("expected new session after EvictServer")
	}
	rel3(true)
}
