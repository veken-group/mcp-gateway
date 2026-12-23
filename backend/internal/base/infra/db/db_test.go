package db

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgproto3"
	"github.com/veken/veken-mcp-gateway/internal/base/infra"
	"github.com/veken/veken-mcp-gateway/internal/enterprise"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// A local wire stub exercises the actual pgx startup hook. It answers only
// current_database() and ping. Any other SQL (especially DDL) fails the test.
func stubDatabase(t *testing.T, actual string) string {
	t.Helper()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	t.Cleanup(func() {
		ln.Close()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	go func() {
		done <- func() error {
			conn, err := ln.Accept()
			if err != nil {
				return err
			}
			defer conn.Close()
			conn.SetDeadline(time.Now().Add(10 * time.Second))
			b := pgproto3.NewBackend(conn, conn)
			if _, err := b.ReceiveStartupMessage(); err != nil {
				return err
			}
			b.Send(&pgproto3.AuthenticationOk{})
			b.Send(&pgproto3.ParameterStatus{Name: "standard_conforming_strings", Value: "on"})
			b.Send(&pgproto3.ParameterStatus{Name: "client_encoding", Value: "UTF8"})
			b.Send(&pgproto3.ReadyForQuery{TxStatus: 'I'})
			if err := b.Flush(); err != nil {
				return err
			}
			msg, err := b.Receive()
			if err != nil {
				return err
			}
			q, ok := msg.(*pgproto3.Query)
			if !ok || q.String != "SELECT current_database()" {
				return fmt.Errorf("unexpected first message: %v", msg)
			}
			b.Send(&pgproto3.RowDescription{Fields: []pgproto3.FieldDescription{{Name: []byte("current_database"), DataTypeOID: 19}}})
			b.Send(&pgproto3.DataRow{Values: [][]byte{[]byte(actual)}})
			b.Send(&pgproto3.CommandComplete{CommandTag: []byte("SELECT 1")})
			b.Send(&pgproto3.ReadyForQuery{TxStatus: 'I'})
			if err := b.Flush(); err != nil {
				return err
			}
			for {
				msg, err := b.Receive()
				if err != nil {
					return err
				}
				switch m := msg.(type) {
				case *pgproto3.Terminate:
					return nil
				case *pgproto3.Query:
					if m.String != "-- ping" {
						return fmt.Errorf("unexpected query %q", m.String)
					}
					b.Send(&pgproto3.EmptyQueryResponse{})
					b.Send(&pgproto3.ReadyForQuery{TxStatus: 'I'})
					if err := b.Flush(); err != nil {
						return err
					}
				default:
					return fmt.Errorf("unexpected statement %T", msg)
				}
			}
		}()
	}()
	return "postgres://test@" + ln.Addr().String() + "/veken_mcp?sslmode=disable&default_query_exec_mode=simple_protocol"
}

func TestPostgresGuardBeforeDDLAndRuntime(t *testing.T) {
	for _, tc := range []struct {
		actual string
		skip   bool
	}{
		{"postgres", false}, {"other_auth", true}, {"other_app", false}, {"veken_mcp", true},
	} {
		t.Run(tc.actual, func(t *testing.T) {
			c := &infra.DbCfg{DSN: stubDatabase(t, tc.actual), SkipAutoMigrate: tc.skip}
			db, closeDB, err := ProvideService(c)
			if err == nil {
				defer closeDB()
			}
			if tc.actual != "veken_mcp" {
				if err == nil || !strings.Contains(err.Error(), "wrong PostgreSQL database") {
					t.Fatalf("guard: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			pool, _ := db.DB()
			if pool.Stats().MaxOpenConnections != 12 || db.Name() != "postgres" {
				t.Fatal("wrong driver or pool")
			}
		})
	}
}

func TestSQLiteSkipMigrationAndPolicyStore(t *testing.T) {
	db, closeDB, err := ProvideService(&infra.DbCfg{Path: ":memory:", SkipAutoMigrate: true})
	if err != nil {
		t.Fatal(err)
	}
	defer closeDB()
	if _, err := enterprise.NewPolicyStore(db, false); err == nil {
		t.Fatal("missing schema was silently created or ignored")
	}
	var count int
	if err := db.Raw("SELECT COUNT(*) FROM sqlite_master WHERE type='table'").Scan(&count).Error; err != nil || count != 0 {
		t.Fatalf("DDL in runtime: %d %v", count, err)
	}
}

type ddlLog struct {
	logger.Interface
	queries []string
}

func (l *ddlLog) Trace(_ context.Context, _ time.Time, sql func() (string, int64), _ error) {
	q, _ := sql()
	l.queries = append(l.queries, q)
}

func TestEnterpriseRuntimeGrants(t *testing.T) {
	if len(enterpriseACL) == 0 || !strings.HasPrefix(enterpriseACL[0], "REVOKE ALL ON TABLE") {
		t.Fatal("must revoke legacy defaults before granting runtime privileges")
	}
	want := map[string]bool{
		"SELECT, INSERT ON TABLE public.enterprise_policy_audits":                                                                           true,
		"SELECT, INSERT ON TABLE public.enterprise_approval_requests":                                                                       true,
		"UPDATE (status,version,reviewer_id,reviewer_note,reviewed_at,consumed_at,expires_at) ON TABLE public.enterprise_approval_requests": true,
		"SELECT, INSERT, UPDATE ON TABLE public.enterprise_tool_policies":                                                                   true,
	}
	for _, sql := range enterpriseACL {
		if !strings.HasPrefix(sql, "GRANT ") || strings.HasPrefix(sql, "GRANT USAGE ON SEQUENCE ") {
			continue
		}
		grant := strings.TrimSuffix(strings.TrimPrefix(sql, "GRANT "), " TO veken_mcp_app")
		if !want[grant] {
			t.Fatalf("unexpected enterprise grant %s", sql)
		}
		delete(want, grant)
	}
	if len(want) != 0 {
		t.Fatal("missing grants", want)
	}
}

func TestPostgresSchemaDDL(t *testing.T) {
	log := &ddlLog{Interface: logger.Discard}
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: &sql.DB{}}), &gorm.Config{
		DisableAutomaticPing: true, DryRun: true, IgnoreRelationshipsWhenMigrating: true, Logger: log,
	})
	if err != nil {
		t.Fatal(err)
	}
	models := schemaModels()
	const expectedModels = 26
	if len(models) != expectedModels {
		t.Fatalf("%d models", len(models))
	}
	indexes := map[string]bool{}
	for _, m := range models {
		stmt := &gorm.Statement{DB: db}
		if err := stmt.Parse(m); err != nil {
			t.Fatal(err)
		}
		s := stmt.Schema
		if len(s.PrimaryFields) != 1 {
			t.Fatalf("%s primary key", s.Table)
		}
		pk := s.PrimaryFields[0]
		if pk.AutoIncrement != (pk.DBName == "id" && pk.DataType != "string") {
			t.Fatalf("%s auto-increment: %s", s.Table, pk.DBName)
		}
		for _, index := range s.ParseIndexes() {
			if indexes[index.Name] || len(index.Name) > 63 {
				t.Fatalf("invalid or duplicate index %s", index.Name)
			}
			indexes[index.Name] = true
		}
		for _, name := range s.DBNames {
			f := s.FieldsByDBName[name]
			typ := db.DataTypeOf(f)
			if typ == "" || (f.DataType == "time" && typ != "timestamptz") || (f.Serializer != nil && typ != "text") || (f.DataType == "bool" && typ != "boolean") {
				t.Errorf("%s.%s mapped to %s", s.Table, name, typ)
			}
		}
	}
	if err := db.Migrator().CreateTable(models...); err != nil {
		t.Fatal(err)
	}
	ddl := strings.Join(log.queries, "\n")
	if strings.Count(ddl, "CREATE TABLE ") != expectedModels || strings.Count(ddl, "PRIMARY KEY") != expectedModels || strings.Contains(ddl, "AUTOINCREMENT") {
		t.Fatalf("invalid DDL: %s", ddl)
	}
	for _, want := range []string{"bigserial", "timestamptz", "boolean NOT NULL DEFAULT false", "CREATE UNIQUE INDEX", "server_tool", "virtual_source_tool", "schedule_key", "enterprise_tool_policies", "enterprise_approval_requests", "enterprise_policy_audits", "approved_tool_revision", "approval_status", "approval_other_reviewer", "bytea"} {
		if !strings.Contains(ddl, want) {
			t.Errorf("missing DDL: %s", want)
		}
	}
}
