package infra

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"path/filepath"
	"testing"
)

func TestEnterpriseStartupKeys(t *testing.T) {
	cfgPath := filepath.Join("..", "..", "..", "configs", "config.enterprise.toml")
	public := func() string {
		pub, _, err := ed25519.GenerateKey(nil)
		if err != nil {
			t.Fatal(err)
		}
		return base64.StdEncoding.EncodeToString(pub)
	}
	random := func() string { b := make([]byte, 32); rand.Read(b); return base64.StdEncoding.EncodeToString(b) }
	t.Setenv("VEKEN_MCP_ENTERPRISE_MODE", "true")
	t.Setenv("VEKEN_MCP_ALLOWED_UPSTREAM_CIDRS", "http://127.0.0.2:8818")
	t.Setenv("VEKEN_MCP_JWT_PUBLIC_KEY", public())
	t.Setenv("VEKEN_MCP_WORKLOAD_PROOF", random())
	t.Setenv("VEKEN_MCP_ASSERTION_SIGNING_SEED", random())
	for k, v := range map[string]string{"VEKEN_MCP_ADMIN_JWT_PUBLIC_KEY": public(), "VEKEN_MCP_ADMIN_WORKLOAD_PROOF": random(), "GATEWAY_MASTER_KEY": random()} {
		t.Setenv(k, v)
	}
	cfg, err := NewCfg(cfgPath)
	if err != nil || !cfg.Security.BlockPrivateNetworks || cfg.Enterprise.MaxTokenTTLSeconds != 120 {
		t.Fatal(err)
	}
	for _, k := range []string{"GATEWAY_MASTER_KEY", "VEKEN_MCP_ADMIN_WORKLOAD_PROOF", "VEKEN_MCP_ADMIN_JWT_PUBLIC_KEY"} {
		t.Run(k, func(t *testing.T) {
			t.Setenv(k, "")
			if _, err := NewCfg(cfgPath); err == nil {
				t.Fatal("accepted missing", k)
			}
		})
	}
}
