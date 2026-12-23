package repo

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/ronannnn/infra/data/query"
	"github.com/veken/veken-mcp-gateway/internal/base/infra"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Capture SQL after GORM has expanded nested queries and bound all arguments.
// Only a constant empty result is executed locally, never the captured SQL.
type statementRecorder struct {
	gorm.ConnPool
	statements []string
	snapshots  int
}

type recordedTx struct{ *statementRecorder }

func (s *statementRecorder) BeginTx(_ context.Context, opts *sql.TxOptions) (gorm.ConnPool, error) {
	if opts != nil && opts.Isolation == sql.LevelRepeatableRead && opts.ReadOnly {
		s.snapshots++
	}
	return &recordedTx{s}, nil
}
func (s *recordedTx) Commit() error   { return nil }
func (s *recordedTx) Rollback() error { return nil }

var pgBind = regexp.MustCompile(`\$[0-9]+`)

func (s *statementRecorder) capture(q string, args []any) error {
	s.statements = append(s.statements, q)
	matches := pgBind.FindAllString(q, -1)
	if len(matches) != len(args) {
		return fmt.Errorf("got %d arguments for %d placeholders in %s", len(args), len(matches), q)
	}
	for i, m := range matches {
		if m != fmt.Sprintf("$%d", i+1) {
			return fmt.Errorf("out of order placeholder %s in %s", m, q)
		}
	}
	return nil
}
func (s *statementRecorder) QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error) {
	if err := s.capture(q, args); err != nil {
		return nil, err
	}
	return s.ConnPool.QueryContext(ctx, "SELECT 1 WHERE FALSE")
}
func (s *statementRecorder) ExecContext(_ context.Context, q string, args ...any) (sql.Result, error) {
	return driver.RowsAffected(0), s.capture(q, args)
}

func TestPostgresRepositorySQL(t *testing.T) {
	base := analyticsDB(t)
	rec := &statementRecorder{ConnPool: base.ConnPool}
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: rec}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	r := NewGateway(db, &infra.HealthCheckCfg{Enabled: true})
	ctx := context.Background()
	now := time.Now().UTC()
	q := model.AnalysisQuery{From: now.Add(-time.Minute), To: now, BucketSeconds: 30, ServerIds: []uint{12, 13}, VirtualMCPId: 5}
	if _, err := r.Analysis(ctx, q, now); err != nil {
		t.Fatal(err)
	}
	if _, err := r.AnalysisOptions(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := r.RuntimeEvents(ctx, model.EventQuery{AnalysisQuery: q, PageSize: 10, Page: 1}); err != nil {
		t.Fatal(err)
	}
	if err := r.RecoverSyncRecords(ctx); err != nil {
		t.Fatal(err)
	}
	if err := r.RecoverCircuitEvents(ctx); err != nil {
		t.Fatal(err)
	}
	req := query.Request{IncludeTotal: true, Filter: &query.Filter{Field: "createdAt", Op: "between", Value: []byte(`{"start":"2026-01-01T08:00:00+08:00","end":"2026-12-01T00:00:00Z"}`)}}
	if _, err := r.ServerQuery(ctx, req); err != nil {
		t.Fatal(err)
	}
	req.Filter = &query.Filter{Field: "available", Op: "eq", Value: []byte("true")}
	if _, err := r.ToolQuery(ctx, req); err != nil {
		t.Fatal(err)
	}
	if _, err := r.VirtualMCPToolQuery(ctx, 5, req); err != nil {
		t.Fatal(err)
	}
	if rec.snapshots != 6 {
		t.Fatalf("expected 6 consistent read transactions, got %d", rec.snapshots)
	}
	queries := strings.Join(rec.statements, "\n")
	for _, want := range []string{"FLOOR(EXTRACT(EPOCH FROM (started_at - CAST($1 AS timestamptz)))", "NULLIF(CAST($2 AS bigint),0)", "event_at - CAST($1 AS timestamptz)", "GREATEST(0, CAST(EXTRACT(EPOCH", "SUM(CASE WHEN status=", "TO_CHAR(started_at AT TIME ZONE 'Asia/Shanghai', 'HH24')", "TO_CHAR(event_at AT TIME ZONE 'UTC'", "jsonb_build_object(", "pg_input_is_valid(t.definition, 'jsonb')", "CAST(t.definition AS jsonb) ->> 'description'", "CAST(s.id AS TEXT)", "GROUP BY ids.id,s.id,s.name,s.deleted_at", ") AS tools ORDER BY", ") AS sub GROUP BY", `"server_catalog"."created_at" >= $`, "NOT s.enabled", "THEN TRUE ELSE FALSE END AS available"} {
		if !strings.Contains(queries, want) {
			t.Errorf("missing PG SQL %s", want)
		}
	}
	for _, bad := range []string{"?", "strftime(", "julianday(", "unixepoch(", "json_object(", "json_extract(", "SUM(status", "MAX(0,", "enabled=0", "enabled=1", string(rune(96))} {
		if strings.Contains(queries, bad) {
			t.Errorf("incompatible PG SQL: %s", bad)
		}
	}
}

func TestDialectBoundaries(t *testing.T) {
	q := model.AnalysisQuery{From: time.Date(2026, 1, 1, 8, 0, 0, 123456000, time.FixedZone("CST", 8*3600)), BucketSeconds: 60}
	expr, args := sqlDialect("postgres").bucketSQL("started_at", q)
	if !strings.Contains(expr, "NULLIF") || len(args) != 2 || args[0] != q.From.UTC() || args[1] != q.BucketSeconds {
		t.Fatal(expr, args)
	}
	db := analyticsDB(t)
	r := NewGateway(db, &infra.HealthCheckCfg{})
	if _, err := r.Analysis(context.Background(), model.AnalysisQuery{From: q.From, To: q.From.Add(time.Hour)}, q.From); err == nil {
		t.Fatal("zero bucket accepted")
	}
	for _, value := range []any{nil, "", "malformed", "{}"} {
		var description string
		if err := db.Raw("SELECT "+dialect(db).descriptionSQL()+" FROM (SELECT ? AS definition) AS t", value).Scan(&description).Error; err != nil || description != "" {
			t.Fatal(description, err)
		}
	}
}
