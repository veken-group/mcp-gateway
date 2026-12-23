package db

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/veken/veken-mcp-gateway/internal/base/infra"
	"github.com/veken/veken-mcp-gateway/internal/enterprise"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Each physical connection is checked before it can enter the pool. This
// also covers reconnects after startup and the connection that runs DDL.
func checkDatabase(ctx context.Context, conn *pgx.Conn, expected string) error {
	var actual string
	if err := conn.QueryRow(ctx, "SELECT current_database()").Scan(&actual); err != nil {
		return fmt.Errorf("verify PostgreSQL database: %w", err)
	}
	if actual != expected {
		return fmt.Errorf("wrong PostgreSQL database: expected %q, got %q", expected, actual)
	}
	return nil
}

func openPostgres(c infra.DbCfg, options *gorm.Config) (*gorm.DB, error) {
	cfg, err := pgx.ParseConfig(c.DSN)
	if err != nil {
		// Parse errors may include the original, unredacted connection string.
		return nil, errors.New("invalid PostgreSQL DSN")
	}
	cfg.RuntimeParams["timezone"] = "UTC"
	cfg.RuntimeParams["search_path"] = "public"
	pool := stdlib.OpenDB(*cfg, stdlib.OptionAfterConnect(func(ctx context.Context, conn *pgx.Conn) error {
		err := checkDatabase(ctx, conn, c.ExpectedDB)
		if err != nil {
			_ = conn.Close(ctx)
		}
		return err
	}))
	pool.SetMaxOpenConns(c.MaxOpenConns)
	pool.SetMaxIdleConns(c.MaxIdleConns)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := pool.PingContext(ctx); err != nil {
		_ = pool.Close()
		return nil, fmt.Errorf("connect to MCP database: %w", err)
	}
	options.DisableAutomaticPing = true
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: pool}), options)
	if err != nil {
		_ = pool.Close()
	}
	return db, err
}

func openSQLite(path string, options *gorm.Config) (*gorm.DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	db, err := gorm.Open(sqlite.Open(path), options)
	if err != nil {
		return nil, err
	}
	pool, err := db.DB()
	if err != nil {
		return nil, err
	}
	pool.SetMaxOpenConns(1)
	for _, pragma := range []string{"PRAGMA busy_timeout = 5000", "PRAGMA journal_mode = WAL"} {
		if err := db.Exec(pragma).Error; err != nil {
			_ = pool.Close()
			return nil, err
		}
	}
	return db, nil
}

func ProvideService(config *infra.DbCfg) (*gorm.DB, func(), error) {
	c := *config
	if err := c.Normalize(); err != nil {
		return nil, nil, err
	}
	options := &gorm.Config{Logger: logger.Default.LogMode(logger.Silent), IgnoreRelationshipsWhenMigrating: true}
	var db *gorm.DB
	var err error
	if c.Driver == "postgres" {
		db, err = openPostgres(c, options)
	} else {
		db, err = openSQLite(c.Path, options)
	}
	if err != nil {
		return nil, nil, err
	}
	pool, err := db.DB()
	if err != nil {
		return nil, nil, err
	}
	closeDB := func() { _ = pool.Close() }
	if !c.SkipAutoMigrate {
		migrate := func(tx *gorm.DB) error { return tx.AutoMigrate(schemaModels()...) }
		if c.Driver == "postgres" {
			err = db.Transaction(func(tx *gorm.DB) error {
				var valid bool
				if err := tx.Raw("SELECT current_database()='veken_mcp' AND current_user='veken_mcp_mig' AND current_setting('server_version_num')::integer BETWEEN 170000 AND 179999").Scan(&valid).Error; err != nil {
					return err
				}
				if !valid {
					return errors.New("migration requires PG17 veken_mcp as veken_mcp_mig")
				}
				if err := migrate(tx); err != nil {
					return err
				}
				for _, stmt := range enterpriseACL {
					if err := tx.Exec(stmt).Error; err != nil {
						return err
					}
				}
				return nil
			})
		} else {
			err = migrate(db)
		}
		if err != nil {
			closeDB()
			return nil, nil, fmt.Errorf("migrate MCP schema: %w", err)
		}
	}
	return db, closeDB, nil
}

// Override any legacy blanket default privileges in the DDL transaction.
var enterpriseACL = []string{
	"REVOKE ALL ON TABLE public.enterprise_policy_audits, public.enterprise_approval_requests, public.enterprise_tool_policies FROM PUBLIC, veken_mcp_app",
	"GRANT SELECT, INSERT ON TABLE public.enterprise_policy_audits TO veken_mcp_app",
	"GRANT SELECT, INSERT, UPDATE ON TABLE public.enterprise_tool_policies TO veken_mcp_app",
	"GRANT SELECT, INSERT ON TABLE public.enterprise_approval_requests TO veken_mcp_app",
	"GRANT UPDATE (status,version,reviewer_id,reviewer_note,reviewed_at,consumed_at,expires_at) ON TABLE public.enterprise_approval_requests TO veken_mcp_app",
	"REVOKE ALL ON SEQUENCE public.enterprise_policy_audits_id_seq, public.enterprise_tool_policies_id_seq FROM PUBLIC, veken_mcp_app",
	"GRANT USAGE ON SEQUENCE public.enterprise_policy_audits_id_seq, public.enterprise_tool_policies_id_seq TO veken_mcp_app",
}

// GORM creates the declared unique and secondary indexes with the tables.
func schemaModels() []any {
	return []any{
		&model.SearchConfig{}, &model.SearchEntry{}, &model.SearchProfile{},
		&model.SearchVector{}, &model.NotificationSetting{}, &model.AlertState{},
		&model.Notification{}, &model.NotificationCursor{}, &model.NotificationReceipt{},
		&model.Server{}, &model.ToolCatalogRevision{}, &model.Tool{},
		&model.ToolSyncRecord{}, &model.ServerHealthState{}, &model.ServerHealthEvent{},
		&model.ToolCallRecord{}, &model.CircuitEvent{}, &model.VirtualMCP{},
		&model.VirtualMCPSource{}, &model.VirtualMCPSourceTool{}, &model.APIKey{},
		&model.AccessPolicy{}, &model.MCPTask{}, &enterprise.EnterpriseToolPolicy{},
		&enterprise.PolicyAudit{}, &enterprise.ApprovalRequest{},
	}
}
