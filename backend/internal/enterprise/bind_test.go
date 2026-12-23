package enterprise

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestBothPlanesBindOnlyInternalIPv4(t *testing.T) {
	c := DefaultConfig()
	internal := &net.IPNet{IP: net.ParseIP("192.0.2.9"), Mask: net.CIDRMask(24, 32)}
	other := &net.IPNet{IP: net.ParseIP("198.51.100.8"), Mask: net.CIDRMask(16, 32)}
	for _, invalid := range [][]net.Addr{nil, {internal, other}, {&net.IPNet{IP: net.IPv4zero}}, {&net.IPNet{IP: net.IPv6loopback}}, {&net.IPNet{IP: internal.IP, Mask: net.CIDRMask(0, 32)}}} {
		if err := c.bindIPv4(invalid); err == nil {
			t.Fatal("unsafe bind", invalid)
		}
	}
	if err := c.BindInterface("missing-mcp-interface"); err == nil {
		t.Fatal("missing interface accepted")
	}
	if err := c.bindIPv4([]net.Addr{internal}); err != nil {
		t.Fatal(err)
	}
	if c.DataAddr != "192.0.2.9:18083" || c.AdminAddr != "192.0.2.9:18084" {
		t.Fatal(c.DataAddr, c.AdminAddr)
	}
	h := c.RestrictIngress(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) }))
	for peer, want := range map[string]int{"192.0.2.20:1": 200, "198.51.100.8:2": 403, "invalid": 403, "127.0.0.1:42": 403} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/healthz", nil)
		req.RemoteAddr = peer
		req.Header.Set("X-Forwarded-For", "192.0.2.20")
		h.ServeHTTP(w, req)
		if w.Code != want {
			t.Errorf("peer %s got %d", peer, w.Code)
		}
	}
}
