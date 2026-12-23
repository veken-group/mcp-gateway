package infra

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPostgresConfiguration(t *testing.T) {
	for _, dsn := range []string{"postgres://db/veken_mcp", "postgresql://db/veken_mcp"} {
		cfg := DbCfg{DSN: dsn}
		if err := cfg.Normalize(); err != nil || cfg.Driver != "postgres" || cfg.MaxOpenConns != 12 || cfg.MaxIdleConns != 4 || cfg.ExpectedDB != "veken_mcp" {
			t.Fatalf("wrong PG defaults: %v", err)
		}
	}
	for _, cfg := range []DbCfg{{Driver: "mysql"}, {DSN: "dbname=unexpected"}, {Driver: "postgres"}, {Driver: "sqlite"}, {DSN: "postgres://db", MaxOpenConns: 1, MaxIdleConns: 2}, {DSN: "postgres://db", MaxIdleConns: -1}} {
		if cfg.Normalize() == nil {
			t.Fatal("accepted invalid configuration")
		}
	}
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(`[db]
driver = "postgres"
dsn = "host=db dbname=mcp"
expected_db = "mcp"
max_open_conns = 8
max_idle_conns = 3
`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := NewCfg(path)
	if err != nil || cfg.Db.Driver != "postgres" || cfg.Db.DSN != "host=db dbname=mcp" || cfg.Db.ExpectedDB != "mcp" || cfg.Db.MaxOpenConns != 8 || cfg.Db.MaxIdleConns != 3 {
		t.Fatal("TOML settings", err)
	}
	t.Setenv("GATEWAY_DATABASE_URL", "postgres://a/first")
	t.Setenv("VEKEN_MCP_EXPECTED_DB", "first")
	t.Setenv("VEKEN_MCP_SKIP_AUTOMIGRATE", "true")
	cfg, err = NewCfg(path)
	if err != nil || cfg.Db.DSN != "postgres://a/first" || cfg.Db.ExpectedDB != "first" || !cfg.Db.SkipAutoMigrate {
		t.Fatal("environment overrides", err)
	}
	t.Setenv("VEKEN_MCP_DATABASE_URL", "postgresql://b/second")
	t.Setenv("VEKEN_MCP_EXPECTED_DB", "second")
	t.Setenv(ConfigEnvKey, path)
	t.Setenv("VEKEN_MCP_ENTERPRISE_MODE", "true")
	t.Setenv("GATEWAY_MASTER_KEY", "")
	mig, err := MigrationDBConfig()
	if err != nil || mig.SkipAutoMigrate || mig.DSN != "postgresql://b/second" || mig.ExpectedDB != "second" {
		t.Fatal("migration settings", err)
	}
	t.Setenv("VEKEN_MCP_SKIP_AUTOMIGRATE", "typo")
	if _, err := readCfg(path); err == nil {
		t.Fatal("invalid skip flag allowed DDL")
	}
}
