package infra

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCallProtectionConfigDefaultsAndValidation(t *testing.T) {
	for _, test := range []struct {
		name, body     string
		wantConcurrent int
		wantError      bool
	}{
		{"inherit", "", 10, false},
		{"override", "[call-protection]\nmax-concurrent=3\nmax-queued=0\nrequests-per-second=4\n", 3, false},
		{"invalid", "[call-protection]\nconnect-timeout-ms=0\n", 0, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.toml")
			if err := os.WriteFile(path, []byte(test.body), 0600); err != nil {
				t.Fatal(err)
			}
			cfg, err := NewCfg(path)
			if test.wantError {
				if err == nil {
					t.Fatal("invalid startup policy accepted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if cfg.CallProtection.MaxConcurrent != test.wantConcurrent || cfg.CallProtection.TotalTimeoutMs != 30000 {
				t.Fatalf("policy: %+v", cfg.CallProtection)
			}
			if test.name == "override" && (cfg.CallProtection.MaxQueued != 0 || cfg.CallProtection.RequestsPerSecond != 4) {
				t.Fatal("explicit zero or rate override ignored")
			}
		})
	}
}
