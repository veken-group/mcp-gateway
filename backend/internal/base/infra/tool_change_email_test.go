package infra

import (
	"os"
	"path/filepath"
	"testing"
)

func TestToolChangeEmailConfig(t *testing.T) {
	for _, tt := range []struct {
		name, body string
		valid      bool
	}{
		{"disabled", "", true},
		{"valid", `[tool-change-email]
enabled=true
host='smtp.example.com'
from='MCP <mcp@example.com>'
to=['ops@example.com']
console-url='https://mcp.example.com'
`, true},
		{"no recipients", `[tool-change-email]
enabled=true
host='smtp.example.com'
from='mcp@example.com'
`, false},
		{"plaintext auth", `[tool-change-email]
enabled=true
host='smtp.example.com'
from='mcp@example.com'
to=['ops@example.com']
security='none'
username='user'
password='secret'
`, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "config.toml")
			if err := os.WriteFile(p, []byte(tt.body), 0600); err != nil {
				t.Fatal(err)
			}
			_, err := NewCfg(p)
			if (err == nil) != tt.valid {
				t.Fatalf("validation err=%v", err)
			}
		})
	}
}
