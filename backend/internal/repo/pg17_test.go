//go:build pg17

package repo

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/ronannnn/infra/data/query"
	"github.com/veken/veken-mcp-gateway/internal/base/infra"
	infradb "github.com/veken/veken-mcp-gateway/internal/base/infra/db"
	"github.com/veken/veken-mcp-gateway/internal/enterprise"
	"github.com/veken/veken-mcp-gateway/internal/model"
)

// Run explicitly on an empty, migrated staging DB before the first gateway
// starts. Rows roll back, but PostgreSQL sequence advances are not transactional.
func TestPG17FirstBoot(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	db, closeDB, err := infradb.ProvideService(&infra.DbCfg{
		Driver: "postgres", DSN: os.Getenv("VEKEN_MCP_PG17_TEST_URL"),
		ExpectedDB: "veken_mcp", SkipAutoMigrate: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer closeDB()
	tx := db.WithContext(ctx).Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	var safe bool
	if err := tx.Raw(`SELECT current_setting('server_version_num')::int / 10000 = 17
		AND current_user = 'veken_mcp_app'
		AND NOT has_schema_privilege('public','CREATE')
		AND NOT has_database_privilege(current_database(),'CREATE')
		AND NOT EXISTS (SELECT FROM mcp_servers)
		AND NOT EXISTS (SELECT FROM mcp_tool_sync_records)
		AND NOT EXISTS (SELECT FROM enterprise_tool_policies)`).Scan(&safe).Error; err != nil || !safe {
		t.Fatalf("requires a fresh migrated PG17 staging DB and the DML role: %v", err)
	}
	if _, err := enterprise.NewPolicyStore(tx, true); err != nil {
		t.Fatal(err)
	}
	r := NewGateway(tx, &infra.HealthCheckCfg{Enabled: true})
	name := "pg17check"
	s := model.Server{Name: &name, Namespace: &name, Enabled: true}
	if err := tx.Create(&s).Error; err != nil {
		t.Fatal(err)
	}
	for tool, definition := range map[string]string{"broken": "not JSON", "empty": "", "valid": `{"description":"ok"}`} {
		if err := tx.Create(&model.Tool{ServerId: s.Id, Name: tool, GatewayName: model.GatewayName(name, tool), Definition: definition, Enabled: true}).Error; err != nil {
			t.Fatal(err)
		}
	}
	req := query.Request{IncludeTotal: true, Filter: &query.Filter{Field: "available", Op: "eq", Value: []byte("true")}}
	tools, err := r.ToolQuery(ctx, req)
	if err != nil || len(tools.Items) != 3 {
		t.Fatalf("catalog: %v", err)
	}
	for _, tool := range tools.Items {
		if !json.Valid(tool.Definition) || (tool.Name == "valid") != (tool.Description == "ok") {
			t.Fatal("unexpected description", tool.Name)
		}
	}
	if _, err := r.VirtualMCPToolQuery(ctx, 1, req); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ServerQuery(ctx, query.Request{}); err != nil {
		t.Fatal(err)
	}
	from := time.Date(2026, 1, 1, 16, 0, 0, 123456000, time.UTC)
	for i, status := range []string{"success", "timeout"} {
		at := from.Add(time.Minute - time.Microsecond + time.Duration(i)*time.Microsecond)
		row := model.ToolCallRecord{ToolCallRow: model.ToolCallRow{ServerId: s.Id, CallId: "pg17-" + status, StartedAt: at, FinishedAt: &at, Status: status, GatewayToolName: "pg17check__valid"}}
		if err := tx.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	sync := model.ToolSyncRecord{ServerId: s.Id, StartedAt: from, Status: "running"}
	if _, err := r.StartSyncRecord(ctx, &sync); err != nil {
		t.Fatal(err)
	}
	if err := r.RecoverSyncRecords(ctx); err != nil {
		t.Fatal(err)
	}
	if err := r.RecoverCircuitEvents(ctx); err != nil {
		t.Fatal(err)
	}
	q := model.AnalysisQuery{From: from, To: from.Add(2 * time.Minute), BucketSeconds: 60, ServerIds: []uint{s.Id}}
	result, err := r.Analysis(ctx, q, q.To)
	if err != nil {
		t.Fatal(err)
	}
	p := result.Current
	if p.Trend[0].Success != 1 || p.Trend[1].Failed != 1 || p.Sync.Failed != 1 || len(p.Hourly) != 1 || p.Hourly[0].Name != "00" {
		t.Fatal("PG aggregate mismatch")
	}
	if _, err := r.AnalysisOptions(ctx); err != nil {
		t.Fatal(err)
	}
	page, err := r.RuntimeEvents(ctx, model.EventQuery{AnalysisQuery: q, Kind: "call", Page: 1, PageSize: 10})
	if err != nil || page.Total != 1 || len(page.Items) != 1 || !json.Valid([]byte(page.Items[0].Details)) || len(page.Trend) != 1 || !page.Trend[0].At.Equal(from.Add(time.Minute)) {
		t.Fatalf("PG events: %v", err)
	}
}
