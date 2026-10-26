package infra

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMCPDeploymentAddress(t *testing.T) {
	t.Setenv("GATEWAY_ADDR", "127.0.0.1:19080")
	for _, tt := range []struct {
		name, body, want string
		invalid          bool
	}{
		{"default", "", "http://0.0.0.0:19080", false},
		{"ipv4", "[mcp]\ndeployment-ip='192.0.2.42'", "http://192.0.2.42:19080", false},
		{"ipv6", "[mcp]\ndeployment-ip='2001:db8::42'", "http://[2001:db8::42]:19080", false},
		{"invalid", "[mcp]\ndeployment-ip='http://example.com'", "", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.toml")
			if err := os.WriteFile(path, []byte(tt.body), 0600); err != nil {
				t.Fatal(err)
			}
			c, err := NewCfg(path)
			if tt.invalid {
				if err == nil {
					t.Fatal("invalid deployment IP accepted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if c.Web.MCPBaseURL != tt.want {
				t.Fatalf("base URL = %q, want %q", c.Web.MCPBaseURL, tt.want)
			}
			if c.Sys.HttpAddr != "127.0.0.1" {
				t.Fatal("deployment IP changed the bind address")
			}
		})
	}
}
