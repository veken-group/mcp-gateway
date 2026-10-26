package repo

import (
	"context"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"testing"
	"time"
)

func TestRuntimeEventsScopePaginationAndRestart(t *testing.T) {
	db := analyticsDB(t)
	r := &Gateway{DB: db, HealthRunId: "new"}
	ctx := context.Background()
	at := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	for _, e := range []model.CircuitEvent{{ServerId: 1, RunId: "old", Kind: "opened", OccurredAt: at}, {ServerId: 2, RunId: "old", Kind: "opened", OccurredAt: at}} {
		if err := db.Create(&e).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := r.RecoverCircuitEvents(ctx); err != nil {
		t.Fatal(err)
	}
	for i, v := range []uint{11, 12} {
		e := model.ToolCallRecord{ToolCallRow: model.ToolCallRow{CallId: string(rune('a' + i)), ServerId: 1, VirtualMCPId: v, StartedAt: at, Status: "rejected", ErrorType: "rate_limited"}}
		if err := db.Create(&e).Error; err != nil {
			t.Fatal(err)
		}
	}
	q := model.EventQuery{AnalysisQuery: model.AnalysisQuery{From: at.Add(-time.Minute), To: time.Now().UTC().Add(time.Minute), ServerIds: []uint{1}, VirtualMCPId: 11, BucketSeconds: 60}, Page: 1, PageSize: 1}
	page, err := r.RuntimeEvents(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 3 || len(page.Items) != 1 {
		t.Fatalf("scope/page: %+v", page)
	}
	if page.Items[0].Status != "reset" || page.Items[0].OccurredAt.IsZero() {
		t.Fatalf("restart not recorded: %+v", page.Items)
	}
	if len(page.Intervals) != 3 || page.Intervals[1].EndedAt == nil {
		t.Fatalf("state boundary missing: %+v", page.Intervals)
	}
	q.SummaryOnly = true
	summary, err := r.RuntimeEvents(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if summary.Total != page.Total || len(summary.Trend) != len(page.Trend) || len(summary.Trend) == 0 || len(summary.Items) != 0 || len(summary.Intervals) != 0 {
		t.Fatalf("summary must preserve aggregates without returning raw records: %+v", summary)
	}
	for i, point := range summary.Trend {
		if point != page.Trend[i] {
			t.Fatalf("summary trend differs: %+v vs %+v", summary.Trend, page.Trend)
		}
	}
	q.SummaryOnly = false
	q.Kind = "call"
	page, err = r.RuntimeEvents(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 1 || page.Items[0].CallId != "a" {
		t.Fatalf("virtual leaked: %+v", page)
	}
	q.Kind = ""
	q.From = at.Add(time.Minute)
	page, err = r.RuntimeEvents(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Intervals) != 2 {
		t.Fatalf("preceding state lost: %+v", page.Intervals)
	}
}
func TestSyncRecoveryAndRejectedAnalysis(t *testing.T) {
	db := analyticsDB(t)
	at := time.Now().UTC().Add(-time.Hour)
	done := at.Add(time.Minute)
	for i, status := range []string{"failed", "success", "success"} {
		record := model.ToolSyncRecord{ServerId: 1, Status: status, StartedAt: at.Add(time.Duration(i) * time.Minute), FinishedAt: &done}
		if err := db.Create(&record).Error; err != nil {
			t.Fatal(err)
		}
	}
	q := model.EventQuery{AnalysisQuery: model.AnalysisQuery{From: at.Add(-time.Minute), To: at.Add(time.Hour), BucketSeconds: 60, ServerIds: []uint{1}}, Kind: "sync", Page: 1, PageSize: 20}
	page, err := (&Gateway{DB: db}).RuntimeEvents(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	if page.Items[1].Status != "recovered" || page.Items[0].Status != "success" {
		t.Fatalf("false recovery: %+v", page.Items)
	}
}

func TestErrorTrendUsesVirtualHistoryAndExactBuckets(t *testing.T) {
	db := analyticsDB(t)
	from := time.Date(2026, 10, 24, 0, 0, 0, 123000000, time.UTC)
	for i, v := range []uint{7, 7, 8} {
		at := from.Add(time.Duration(i) * time.Minute)
		row := model.ToolCallRecord{ToolCallRow: model.ToolCallRow{CallId: "trend-" + time.Duration(i).String(), ServerId: 99, VirtualMCPId: v, StartedAt: at, Status: "rejected", ErrorType: "queue_full"}}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	q := model.AnalysisQuery{From: from, To: from.Add(3 * time.Minute), VirtualMCPId: 7, ServerIds: []uint{0}, BucketSeconds: 60}
	trend, err := analysisErrorTrend(db, q)
	if err != nil {
		t.Fatal(err)
	}
	if len(trend) != 2 || !trend[0].At.Equal(from) || !trend[1].At.Equal(from.Add(time.Minute)) || trend[0].Count != 1 {
		t.Fatalf("wrong error buckets or lost removed-source history: %+v", trend)
	}
}

func TestMonitorCallSummaryWindowScopeAndP90(t *testing.T) {
	db := analyticsDB(t)
	r := &Gateway{DB: db}
	now := time.Now().UTC().Truncate(time.Millisecond)
	from := now.Add(-time.Minute)
	for i := 0; i < 20; i++ {
		virtual := uint(11)
		if i >= 10 {
			virtual = 12
		}
		at := from.Add(time.Duration(i) * time.Second)
		done := at.Add(time.Millisecond)
		row := model.ToolCallRecord{ToolCallRow: model.ToolCallRow{
			CallId: "recent-" + time.Duration(i).String(), ServerId: 7, VirtualMCPId: virtual,
			StartedAt: at, FinishedAt: &done, Status: "success", DurationMs: int64(i+1) * 100,
		}}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	for i, at := range []time.Time{from.Add(-time.Millisecond), now} {
		row := model.ToolCallRecord{ToolCallRow: model.ToolCallRow{CallId: "outside-" + time.Duration(i).String(), ServerId: 7, VirtualMCPId: 11, StartedAt: at, Status: "rejected"}}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	q := model.AnalysisQuery{From: from, To: now, ServerIds: []uint{7}}
	result, err := r.MonitorCallSummary(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	got := result.Selected
	if result.AllTime.Total != 22 || result.AllTime.Rejected != 2 {
		t.Fatalf("cumulative summary lost history: %+v", result.AllTime)
	}
	if got.Total != 20 || got.Rejected != 0 || got.P90Ms == nil || *got.P90Ms != 1800 || got.P95Ms == nil || *got.P95Ms != 1900 {
		t.Fatalf("wrong recent window or percentiles: %+v", got)
	}
	q.VirtualMCPId = 11
	result, err = r.MonitorCallSummary(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	got = result.Selected
	if got.Total != 10 || got.P90Ms == nil || *got.P90Ms != 900 {
		t.Fatalf("virtual scope leaked: %+v", got)
	}
	q.VirtualMCPId = 99
	result, err = r.MonitorCallSummary(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	got = result.Selected
	if got.Total != 0 || got.P90Ms != nil || got.SuccessRate != nil {
		t.Fatalf("empty window must not fabricate statistics: %+v, %v", got, err)
	}
}

func TestMonitorToolCardsScopeCatalogAndToolSummary(t *testing.T) {
	db := analyticsDB(t)
	r := &Gateway{DB: db}
	ctx := context.Background()
	now := time.Now().UTC()
	from := now.Add(-time.Hour)
	for _, tool := range []model.Tool{{ServerId: 1, Name: "alpha", GatewayName: "one__alpha", Enabled: true}, {ServerId: 1, Name: "beta", GatewayName: "one__beta", Enabled: true}, {ServerId: 2, Name: "other", GatewayName: "two__other", Enabled: true}} {
		if err := db.Create(&tool).Error; err != nil {
			t.Fatal(err)
		}
	}
	at := from.Add(time.Minute)
	done := at.Add(time.Second)
	for i, row := range []model.ToolCallRow{
		{ServerId: 1, VirtualMCPId: 11, GatewayToolName: "one__alpha", StartedAt: at, FinishedAt: &done, Status: "success", DurationMs: 100},
		{ServerId: 1, VirtualMCPId: 12, GatewayToolName: "one__alpha", StartedAt: at, FinishedAt: &done, Status: "tool_error", DurationMs: 200},
		{ServerId: 1, VirtualMCPId: 11, GatewayToolName: "one__removed", StartedAt: at, FinishedAt: &done, Status: "rejected", DurationMs: 50},
		{ServerId: 2, VirtualMCPId: 12, GatewayToolName: "two__other", StartedAt: at, FinishedAt: &done, Status: "success", DurationMs: 999},
	} {
		row.CallId = "tool-card-" + time.Duration(i).String()
		if err := db.Create(&model.ToolCallRecord{ToolCallRow: row}).Error; err != nil {
			t.Fatal(err)
		}
	}
	q := model.AnalysisQuery{From: from, To: now, ServerIds: []uint{1}}
	cards, err := r.MonitorTools(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if len(cards) != 3 || cards[0].ToolName != "one__alpha" || cards[0].Total != 2 || cards[0].SuccessRate == nil || *cards[0].SuccessRate != 50 {
		t.Fatalf("wrong tool cards: %+v", cards)
	}
	byName := map[string]model.MonitorToolSummary{}
	for _, c := range cards {
		byName[c.ToolName] = c
	}
	if !byName["one__beta"].Current || byName["one__beta"].Total != 0 || byName["one__removed"].Current {
		t.Fatalf("zero-call/current/historical tools lost: %+v", cards)
	}
	source := model.VirtualMCPSource{VirtualMCPId: 11, ServerId: 1, Mode: model.VirtualMCPSourceModeSelected}
	if err := db.Create(&source).Error; err != nil {
		t.Fatal(err)
	}
	selection := model.VirtualMCPSourceTool{VirtualMCPId: 11, ServerId: 1, ToolName: "beta"}
	if err := db.Create(&selection).Error; err != nil {
		t.Fatal(err)
	}
	q.VirtualMCPId = 11
	cards, err = r.MonitorTools(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	byName = map[string]model.MonitorToolSummary{}
	for _, c := range cards {
		byName[c.ToolName] = c
	}
	if len(cards) != 3 || byName["one__alpha"].Total != 1 || byName["one__alpha"].Current || !byName["one__beta"].Current {
		t.Fatalf("virtual scope or membership leaked: %+v", cards)
	}
	q.ToolName = "one__alpha"
	summary, err := r.MonitorCallSummary(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if summary.Selected.Total != 1 || summary.AllTime.Total != 1 || summary.Selected.Success != 1 {
		t.Fatalf("single-tool summary included other calls: %+v", summary)
	}
}

func TestRuntimeEventsOperationalScopeAndIntervalsOnly(t *testing.T) {
	db := analyticsDB(t)
	r := &Gateway{DB: db}
	ctx := context.Background()
	at := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	done := at.Add(2 * time.Minute)
	for _, row := range []any{
		&model.CircuitEvent{ServerId: 1, Kind: "opened", OccurredAt: at},
		&model.ServerHealthEvent{ServerId: 1, EventType: "check", ToStatus: "unhealthy", OccurredAt: at.Add(time.Minute)},
		&model.ServerHealthEvent{ServerId: 2, EventType: "check", ToStatus: "healthy", OccurredAt: at.Add(time.Minute)},
		&model.ToolSyncRecord{ServerId: 1, Status: "failed", StartedAt: at.Add(time.Minute), FinishedAt: &done},
		&model.ToolSyncRecord{ServerId: 2, Status: "success", StartedAt: at.Add(time.Minute), FinishedAt: &done},
		&model.ToolSyncRecord{ServerId: 1, Status: "success", StartedAt: at.Add(-2 * time.Hour)},
		&model.ToolSyncRecord{ServerId: 1, Status: "success", StartedAt: at.Add(time.Hour)},
		&model.ToolCallRecord{ToolCallRow: model.ToolCallRow{CallId: "operational-scope", ServerId: 1, VirtualMCPId: 11, StartedAt: at.Add(3 * time.Minute), Status: "tool_error"}},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	q := model.EventQuery{AnalysisQuery: model.AnalysisQuery{From: at.Add(-time.Minute), To: at.Add(10 * time.Minute), ServerIds: []uint{1}, VirtualMCPId: 11, BucketSeconds: 60}, Page: 1, PageSize: 20}
	all, err := r.RuntimeEvents(ctx, q)
	if err != nil || all.Total != 4 {
		t.Fatalf("legacy event query: %+v, %v", all, err)
	}
	q.ExcludeCalls = true
	operational, err := r.RuntimeEvents(ctx, q)
	if err != nil || operational.Total != 3 {
		t.Fatalf("operational event count: %+v, %v", operational, err)
	}
	for _, e := range operational.Items {
		if e.Kind == "call" || e.ServerId != 1 {
			t.Fatalf("call or source leaked: %+v", e)
		}
	}
	for _, p := range operational.Trend {
		if p.Kind == "call" {
			t.Fatal("call leaked into operational trend")
		}
	}
	q.IntervalsOnly = true
	timeline, err := r.RuntimeEvents(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if timeline.Total != 0 || len(timeline.Items) != 0 || len(timeline.Trend) != 0 || len(timeline.Intervals) < 2 {
		t.Fatalf("timeline unexpectedly includes record/aggregate payloads: %+v", timeline)
	}
	for _, e := range timeline.Intervals {
		if e.ServerId != 1 || (e.Kind != "health" && e.Kind != "circuit" && e.Kind != "sync") {
			t.Fatalf("invalid timeline scope: %+v", e)
		}
	}
	q.Kind = "sync"
	syncHistory, err := r.RuntimeEvents(ctx, q)
	if err != nil || len(syncHistory.Intervals) != 1 || syncHistory.Intervals[0].Kind != "sync" || syncHistory.Intervals[0].ServerId != 1 {
		t.Fatalf("sync history scope: %+v, %v", syncHistory, err)
	}

	q.Kind = "health"
	health, err := r.RuntimeEvents(ctx, q)
	if err != nil || len(health.Intervals) != 1 || health.Intervals[0].Kind != "health" {
		t.Fatalf("independent timeline filter: %+v, %v", health, err)
	}
}
