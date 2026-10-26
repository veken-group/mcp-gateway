package repo

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/veken/veken-mcp-gateway/internal/base/infra"
	infradb "github.com/veken/veken-mcp-gateway/internal/base/infra/db"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"gorm.io/gorm"
)

func analyticsDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, closeDB, err := infradb.ProvideService(&infra.DbCfg{Path: filepath.Join(t.TempDir(), "analysis.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeDB)
	return db
}

func TestCallAnalysisBoundariesAndDenominators(t *testing.T) {
	db := analyticsDB(t)
	// Fractional boundaries must not be rounded into a neighbouring minute.
	from := time.Date(2026, 10, 19, 12, 0, 0, 123456789, time.UTC)
	q := model.AnalysisQuery{From: from, To: from.Add(2 * time.Minute), BucketSeconds: 60, ServerIds: []uint{7}}
	for i, sample := range []struct {
		offset   time.Duration
		status   string
		duration int64
	}{
		{-time.Nanosecond, "success", 1},
		{0, "success", 100},
		{time.Minute - time.Nanosecond, "tool_error", 200},
		{time.Minute, "cancelled", 300},
		{time.Minute + time.Second, "running", 999},
		{time.Minute + 2*time.Second, "interrupted", 999},
		{2 * time.Minute, "success", 1},
	} {
		at := from.Add(sample.offset)
		record := model.ToolCallRecord{ToolCallRow: model.ToolCallRow{CallId: time.Duration(i).String(), ServerId: 7, GatewayToolName: "test__tool", StartedAt: at, Status: sample.status, DurationMs: sample.duration, Phase: "execute"}}
		if sample.status != "running" {
			finished := at.Add(time.Millisecond)
			record.FinishedAt = &finished
		}
		if err := db.Create(&record).Error; err != nil {
			t.Fatal(err)
		}
	}
	groups, err := aggregateCalls(db, q, "all")
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 1 {
		t.Fatalf("groups: %d", len(groups))
	}
	stats := groups[0].CallStats
	if stats.Total != 5 || stats.Success != 1 || stats.Failed != 1 || stats.LatencySamples != 3 || stats.SuccessRate == nil || *stats.SuccessRate != 50 {
		t.Fatalf("wrong denominators: %+v", stats)
	}
	if stats.P50Ms == nil || *stats.P50Ms != 200 || stats.P90Ms == nil || *stats.P90Ms != 300 || stats.P95Ms == nil || *stats.P95Ms != 300 {
		t.Fatalf("wrong percentiles: %+v", stats)
	}
	buckets, err := aggregateCalls(db, q, "bucket")
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int64{}
	for _, b := range buckets {
		counts[b.Key] = b.Total
	}
	if counts["0"] != 2 || counts["1"] != 3 {
		t.Fatalf("bucket boundary mismatch: %v", counts)
	}
	q.ServerIds = []uint{8}
	empty, err := aggregateCalls(db, q, "all")
	if err != nil || len(empty) != 0 {
		t.Fatalf("server filter: %v, %v", empty, err)
	}
}

func TestHealthOutagesClipWindowAndPreserveRecovery(t *testing.T) {
	db := analyticsDB(t)
	from := time.Date(2026, 10, 19, 12, 0, 0, 0, time.UTC)
	start := from.Add(-time.Hour)
	recovered := from.Add(30 * time.Minute)
	duration := recovered.Sub(start).Milliseconds()
	events := []model.ServerHealthEvent{
		{ServerId: 7, OccurredAt: start, EventType: "unhealthy", ToStatus: "unhealthy", UnhealthySince: &start, Source: "scheduled", CheckOutcome: "failure"},
		{ServerId: 7, OccurredAt: recovered, EventType: "recovered", ToStatus: "healthy", UnhealthySince: &start, OutageDurationMs: &duration, Source: "scheduled", CheckOutcome: "success", DurationMs: 100},
		// Configuration changes are neither probe samples nor recoveries.
		{ServerId: 7, OccurredAt: recovered.Add(time.Minute), EventType: "config_changed", ToStatus: "unknown", Source: "config"},
	}
	if err := db.Create(&events).Error; err != nil {
		t.Fatal(err)
	}
	r := NewGateway(db, &infra.HealthCheckCfg{})
	q := model.AnalysisQuery{From: from, To: from.Add(time.Hour), BucketSeconds: 3600}
	result, err := r.analysisHealth(db.WithContext(context.Background()), q, q.To)
	if err != nil {
		t.Fatal(err)
	}
	if result.OutageCount != 1 || result.OutageMs != (30*time.Minute).Milliseconds() || result.Recoveries != 1 || result.MTTRMs == nil || *result.MTTRMs != float64(duration) {
		t.Fatalf("outage/recovery mismatch: %+v", result)
	}
	if result.Samples != 1 || result.Success != 1 || result.Failed != 0 || result.LegacyEvents != 0 {
		t.Fatalf("probe samples: %+v", result.ProbeStats)
	}
	if len(result.Outages) != 1 || result.Outages[0].EndReason != "recovered" {
		t.Fatalf("episodes: %+v", result.Outages)
	}
}
