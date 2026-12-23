package mcpclient

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/veken/veken-mcp-gateway/internal/model"
)

func TestNetworkPolicyValidateIP(t *testing.T) {
	openPolicy, err := ParseNetworkPolicy(false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := openPolicy.ValidateIP(netip.MustParseAddr("127.0.0.1")); err != nil {
		t.Fatalf("expected open policy to allow loopback, got %v", err)
	}

	strictPolicy, err := ParseNetworkPolicy(true, []string{"100.64.0.0/16:443"})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		ip      string
		blocked bool
	}{
		{"127.0.0.1", true},
		{"::1", true},
		{"169.254.169.254", true},
		{"127.0.0.10", true},
		{"fd00::4", true},
		{"100.64.0.1", true},
		{"fc00::1", true},
		{"100.64.1.5", true},
		{"8.8.8.8", false},
	}
	for _, tc := range cases {
		err := strictPolicy.ValidateIP(netip.MustParseAddr(tc.ip))
		if tc.blocked && !errors.Is(err, ErrBlockedNetwork) {
			t.Fatalf("ip %s: expected ErrBlockedNetwork, got %v", tc.ip, err)
		}
		if !tc.blocked && err != nil {
			t.Fatalf("ip %s: expected allow, got %v", tc.ip, err)
		}
	}
}

func TestSSRFBlocksLoopbackHTTPTransport(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	pool := NewPool(NetworkPolicy{BlockPrivateNetworks: true})
	defer pool.Close()

	name, ns, u := "Local", "local", srv.URL
	server := &model.Server{
		Name:      &name,
		Namespace: &ns,
		URL:       &u,
		Headers:   "{}",
	}
	server.Id = 99
	_, _, err := pool.Acquire(context.Background(), server, ConnectOptions{})
	if err == nil {
		t.Fatal("expected loopback request to be blocked by SSRF policy")
	}
	var ue *UpstreamError
	if !errors.As(err, &ue) || ue.Category != "security" {
		t.Fatalf("expected security UpstreamError, got %v", err)
	}
}

func TestOriginAndPortDialPolicy(t *testing.T) {
	for _, raw := range []string{"127.0.0.2", "192.0.2.0/24", "example.org", "http://docs", "http://docs:80/path", "192.0.2.1:0"} {
		if _, e := ParseNetworkPolicy(true, []string{raw}); e == nil {
			t.Fatal(raw)
		}
	}
	p, e := ParseNetworkPolicy(true, []string{"100.64.0.0/16:443", "https://127.0.0.1:8818", "127.0.0.2:9012"})
	if e != nil {
		t.Fatal(e)
	}
	for _, url := range []string{"https://100.64.1.1", "https://127.0.0.1:8818", "http://127.0.0.2:9012"} {
		if e := p.ValidateURL(t.Context(), url); e != nil {
			t.Fatal(url, e)
		}
	}
	for _, url := range []string{"http://100.64.1.1", "http://127.0.0.1:8818", "http://127.0.0.2:9013"} {
		if e := p.ValidateURL(t.Context(), url); !errors.Is(e, ErrBlockedNetwork) {
			t.Fatal(url, e)
		}
	}
	tr := p.NewHTTPTransport()
	if _, e := tr.DialContext(t.Context(), "tcp", "127.0.0.1:8818"); !errors.Is(e, ErrBlockedNetwork) {
		t.Fatal(e)
	}
}
