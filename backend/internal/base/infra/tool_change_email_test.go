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
`, true},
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

func TestUnifiedSMTPConfigPrecedence(t *testing.T) {
	p := filepath.Join(t.TempDir(), "smtp.toml")
	body := `[tool-change-email]
enabled=true
host='old.example.com'
from='old@example.com'
to=['old-ops@example.com']
[notification-email]
enabled=true
host='new.example.com'
from='new@example.com'
`
	if err := os.WriteFile(p, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := NewCfg(p)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ToolChangeEmail.Host != "new.example.com" || len(cfg.ToolChangeEmail.To) != 0 || cfg.ToolChangeEmail.Port != 587 || cfg.ToolChangeEmail.Timeout == 0 {
		t.Fatalf("wrong SMTP precedence/defaults: %+v", cfg.ToolChangeEmail)
	}
}
