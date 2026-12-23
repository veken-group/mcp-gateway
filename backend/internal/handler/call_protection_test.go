package handler_test

import (
	"context"
	"encoding/json"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"github.com/veken/veken-mcp-gateway/internal/service"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func intPtr(v int) *int { return &v }
func protectionRecord(t *testing.T, svc *service.Gateway, kind string) model.ToolCallRecord {
	t.Helper()
	var record model.ToolCallRecord
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if err := svc.Repo.DB.Where("error_type=? AND finished_at IS NOT NULL", kind).Order("id DESC").First(&record).Error; err == nil {
			return record
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("missing completed record %s", kind)
	return record
}
func TestProtectionRateSharedByVirtualAndUnified(t *testing.T) {
	svc, gateway, calls, _ := newVirtualFixture(t)
	ctx := context.Background()
	var source model.Server
	if err := svc.Repo.DB.First(&source).Error; err != nil {
		t.Fatal(err)
	}
	source.Protection = model.CallProtection{RequestsPerSecond: intPtr(1)}
	if err := svc.Repo.DB.Save(&source).Error; err != nil {
		t.Fatal(err)
	}
	_, err := svc.SaveVirtualMCP(ctx, 0, model.VirtualMCPInput{Name: "Limited", Slug: "limited", Sources: []model.VirtualMCPSourceInput{{ServerId: source.Id, Mode: "all"}}})
	if err != nil {
		t.Fatal(err)
	}
	virtual := connectVirtual(t, gateway.URL+"/mcp/limited")
	_, err = virtual.CallTool(ctx, &mcp.CallToolParams{Name: "fake__echo", Arguments: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	unified := connectVirtual(t, gateway.URL+"/mcp")
	_, err = unified.CallTool(ctx, &mcp.CallToolParams{Name: "fake__echo", Arguments: map[string]any{}})
	if err == nil {
		t.Fatal("rate limited request succeeded")
	}
	if calls.Load() != 1 {
		t.Fatalf("unexpected upstream executions: %d", calls.Load())
	}
	record := protectionRecord(t, svc, "rate_limited")
	if record.Status != "rejected" || record.Phase != "queue" || !record.OutcomeKnown || record.ConnectStarted || record.ExecuteStarted {
		t.Fatalf("bad rejection: %+v", record)
	}
	// Directory discovery has not consumed tokens or made tool calls.
}
func TestProtectionQueueRecordsAndExecutionDeadline(t *testing.T) {
	svc, gateway, _, _ := newVirtualFixture(t)
	entered := make(chan struct{}, 2)
	unblock := make(chan struct{})
	upstreamMCP := mcp.NewServer(&mcp.Implementation{Name: "slow", Version: "1"}, nil)
	upstreamMCP.AddTool(&mcp.Tool{Name: "echo", InputSchema: map[string]any{"type": "object"}}, func(ctx context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		entered <- struct{}{}
		select {
		case <-unblock:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return &mcp.CallToolResult{}, nil
	})
	upstream := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return upstreamMCP }, &mcp.StreamableHTTPOptions{Stateless: true, PropagateRequestCancellation: true}))
	defer upstream.Close()
	t.Cleanup(func() {
		select {
		case <-unblock:
		default:
			close(unblock)
		}
	})
	var source model.Server
	svc.Repo.DB.First(&source)
	source.URL = &upstream.URL
	source.Protection = model.CallProtection{MaxConcurrent: intPtr(1), MaxQueued: intPtr(1), QueueTimeoutMs: intPtr(40), ConnectTimeoutMs: intPtr(1000), ExecuteTimeoutMs: intPtr(500), TotalTimeoutMs: intPtr(2000)}
	if err := svc.Repo.DB.Save(&source).Error; err != nil {
		t.Fatal(err)
	}
	session := connectVirtual(t, gateway.URL+"/mcp")
	first := make(chan error, 1)
	go func() {
		_, e := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "fake__echo", Arguments: map[string]any{}})
		first <- e
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("first tool not executing")
	}

	cancelCtx, cancelQueued := context.WithCancel(context.Background())
	cancelledCall := make(chan error, 1)
	go func() {
		_, e := session.CallTool(cancelCtx, &mcp.CallToolParams{Name: "fake__echo", Arguments: map[string]any{}})
		cancelledCall <- e
	}()
	deadline := time.Now().Add(time.Second)
	for {
		var n int64
		if err := svc.Repo.DB.Model(&model.ToolCallRecord{}).Where("phase=? AND status=?", "queue", "running").Count(&n).Error; err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("cancelled call never queued")
		}
		time.Sleep(time.Millisecond)
	}
	cancelQueued()
	if e := <-cancelledCall; e == nil {
		t.Fatal("cancelled queue request succeeded")
	}
	cancelled := protectionRecord(t, svc, "cancelled")
	if cancelled.Phase != "queue" || cancelled.ExecuteStarted || cancelled.ConnectStarted || !cancelled.OutcomeKnown {
		t.Fatalf("cancelled record: %+v", cancelled)
	}
	_, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "fake__echo", Arguments: map[string]any{}})
	if err == nil {
		t.Fatal("queue timeout succeeded")
	}
	queued := protectionRecord(t, svc, "queue_timeout")
	if queued.Phase != "queue" || queued.QueueDurationMs < 20 || !queued.QueueStarted || queued.ConnectStarted || queued.ExecuteStarted || !queued.OutcomeKnown {
		t.Fatalf("queue record: %+v", queued)
	}
	select {
	case err := <-first:
		if err == nil {
			t.Fatal("execution deadline not applied")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("execution did not expire")
	}
	timeout := protectionRecord(t, svc, "timeout")
	if timeout.Phase != "execute" || timeout.OutcomeKnown || !timeout.ConnectStarted || !timeout.ExecuteStarted || timeout.ExecuteDurationMs < 300 {
		t.Fatalf("execution record: %+v", timeout)
	}
	select {
	case <-entered:
		t.Fatal("queued request executed or retried")
	default:
	}
	close(unblock)
}
func TestProtectionConfigurationRoundTrip(t *testing.T) {
	svc, gateway, _, _ := newVirtualFixture(t)
	ctx := context.Background()
	rows, err := svc.Repo.ListServers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	source := rows[0]
	saved, err := svc.Save(ctx, source.Id, model.ServerInput{Name: *source.Name, Namespace: *source.Namespace, URL: *source.URL, Protection: &model.CallProtection{MaxConcurrent: intPtr(3), MaxQueued: intPtr(0)}})
	if err != nil {
		t.Fatal(err)
	}
	if saved.Protection.MaxConcurrent == nil || *saved.Protection.MaxConcurrent != 3 {
		t.Fatalf("server policy lost: %+v", saved.Protection)
	}
	in := model.VirtualMCPInput{Name: "Configured", Slug: "configured", Protection: &model.CallProtection{MaxConcurrent: intPtr(2)}, Sources: []model.VirtualMCPSourceInput{{ServerId: source.Id, Mode: "all"}}}
	v, err := svc.SaveVirtualMCP(ctx, 0, in)
	if err != nil {
		t.Fatal(err)
	}
	if v.Protection.MaxConcurrent == nil || *v.Protection.MaxConcurrent != 2 {
		t.Fatalf("virtual policy lost: %+v", v.Protection)
	}
	in.Id = v.Id
	version := v.Version.Int64
	in.Version = &version
	in.Protection = &model.CallProtection{}
	v, err = svc.SaveVirtualMCP(ctx, v.Id, in)
	if err != nil {
		t.Fatal(err)
	}
	if v.Protection.MaxConcurrent != nil {
		t.Fatal("reset default failed")
	}
	resp, err := http.Get(gateway.URL + "/api/v1/call-protection/defaults")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var envelope struct{ Data model.CallProtectionPolicy }
	if err := json.NewDecoder(resp.Body).Decode(&envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Data.MaxConcurrent != 10 {
		t.Fatalf("defaults: %+v", envelope)
	}
	bad := model.CallProtection{MaxConcurrent: intPtr(0)}
	in.Protection = &bad
	if _, err := svc.SaveVirtualMCP(ctx, v.Id, in); err == nil {
		t.Fatal("invalid override accepted")
	}
}

func TestProtectionConnectAndTotalDeadlines(t *testing.T) {
	for _, totalWins := range []bool{false, true} {
		t.Run(map[bool]string{false: "connect", true: "total"}[totalWins], func(t *testing.T) {
			svc, gateway, _, _ := newVirtualFixture(t)
			stopSlow := make(chan struct{})
			slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.Copy(io.Discard, r.Body)
				select {
				case <-r.Context().Done():
				case <-stopSlow:
				}
			}))
			defer slow.Close()
			defer close(stopSlow)
			var source model.Server
			svc.Repo.DB.First(&source)
			source.URL = &slow.URL
			connect, total := 40, 2000
			if totalWins {
				// The total clock starts before the connection phase, including
				// queue admission and its audit writes.
				connect, total = 2000, 400
			}
			source.Protection = model.CallProtection{ConnectTimeoutMs: intPtr(connect), TotalTimeoutMs: intPtr(total)}
			if err := svc.Repo.DB.Save(&source).Error; err != nil {
				t.Fatal(err)
			}
			session := connectVirtual(t, gateway.URL+"/mcp")
			_, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "fake__echo", Arguments: map[string]any{}})
			if err == nil {
				t.Fatal("connection did not time out")
			}
			record := protectionRecord(t, svc, "timeout")
			if totalWins && (int64(record.DurationMs) < int64(total-10) || int64(record.DurationMs) >= int64(connect)) {
				t.Fatalf("total deadline did not take precedence: %+v", record)
			}
			if record.Phase != "connect" || !record.ConnectStarted || record.ExecuteStarted || !record.OutcomeKnown || record.ConnectDurationMs < 20 {
				t.Fatalf("connect timeout: %+v", record)
			}
		})
	}
}

func TestCircuitSharedAcrossVirtualAndUnifiedAndRecorded(t *testing.T) {
	svc, gateway, _, _ := newVirtualFixture(t)
	var requests atomic.Int64
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests.Add(1); http.Error(w, "unavailable", 503) }))
	defer upstream.Close()
	var source model.Server
	if err := svc.Repo.DB.First(&source).Error; err != nil {
		t.Fatal(err)
	}
	source.URL = &upstream.URL
	if err := svc.Repo.DB.Save(&source).Error; err != nil {
		t.Fatal(err)
	}
	_, err := svc.SaveVirtualMCP(context.Background(), 0, model.VirtualMCPInput{Name: "Circuit", Slug: "circuit", Sources: []model.VirtualMCPSourceInput{{ServerId: source.Id, Mode: "all"}}})
	if err != nil {
		t.Fatal(err)
	}
	unified := connectVirtual(t, gateway.URL+"/mcp")
	virtual := connectVirtual(t, gateway.URL+"/mcp/circuit")
	for i := 0; i < 5; i++ {
		session := unified
		if i%2 == 1 {
			session = virtual
		}
		if _, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "fake__echo", Arguments: map[string]any{}}); err == nil {
			t.Fatal("failed upstream returned success")
		}
	}
	before := requests.Load()
	for _, session := range []*mcp.ClientSession{virtual, unified} {
		if _, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "fake__echo", Arguments: map[string]any{}}); err == nil {
			t.Fatal("open circuit admitted")
		}
	}
	if requests.Load() != before {
		t.Fatal("circuit rejected requests touched upstream")
	}
	var records []model.ToolCallRecord
	if err := svc.Repo.DB.Where("error_type=?", "circuit_open").Find(&records).Error; err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 {
		t.Fatalf("got %d circuit records", len(records))
	}
	for _, record := range records {
		if record.Status != "rejected" || record.Phase != "queue" || !record.OutcomeKnown || record.ConnectStarted || record.ExecuteStarted {
			t.Fatalf("bad circuit record: %+v", record)
		}
	}
	if records[0].VirtualMCPId == 0 || records[1].VirtualMCPId != 0 {
		t.Fatal("entry snapshots lost")
	}
}

func TestCircuitExecutionTimeoutsAndBusinessErrors(t *testing.T) {
	for _, timeout := range []bool{false, true} {
		t.Run(map[bool]string{false: "business_errors_ignored", true: "execution_timeouts_open"}[timeout], func(t *testing.T) {
			svc, gateway, _, _ := newVirtualFixture(t)
			var executed atomic.Int64
			upstreamMCP := mcp.NewServer(&mcp.Implementation{Name: "circuit-test", Version: "1"}, nil)
			upstreamMCP.AddTool(&mcp.Tool{Name: "echo", InputSchema: map[string]any{"type": "object"}}, func(ctx context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				executed.Add(1)
				if timeout {
					<-ctx.Done()
					return nil, ctx.Err()
				}
				return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "business error"}}}, nil
			})
			upstream := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return upstreamMCP }, &mcp.StreamableHTTPOptions{Stateless: true, PropagateRequestCancellation: true}))
			defer upstream.Close()
			var source model.Server
			if err := svc.Repo.DB.First(&source).Error; err != nil {
				t.Fatal(err)
			}
			source.URL = &upstream.URL
			// Only inject a short deadline for the deliberately blocked upstream.
			// A business error must reach the breaker as an MCP result.
			if timeout {
				source.Protection = model.CallProtection{ExecuteTimeoutMs: intPtr(30), TotalTimeoutMs: intPtr(1000)}
			}
			if err := svc.Repo.DB.Save(&source).Error; err != nil {
				t.Fatal(err)
			}
			session := connectVirtual(t, gateway.URL+"/mcp")
			for range 6 {
				result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "fake__echo", Arguments: map[string]any{}})
				if timeout {
					if err == nil {
						t.Fatal("timed out call succeeded")
					}
				} else if err != nil || result == nil || !result.IsError {
					t.Fatalf("business result: %+v, %v", result, err)
				}
			}
			if timeout {
				if executed.Load() != 5 {
					t.Fatalf("executed %d calls, want exactly 5 with no retries", executed.Load())
				}
				record := protectionRecord(t, svc, "circuit_open")
				if !record.OutcomeKnown || record.ExecuteStarted {
					t.Fatalf("rejection: %+v", record)
				}
			} else if executed.Load() != 6 {
				t.Fatalf("business errors tripped breaker after %d calls", executed.Load())
			}
		})
	}
}

func TestMonitorScopeCannotBeOverriddenAndEmptyVirtualIsIsolated(t *testing.T) {
	svc, gateway, _, _ := newVirtualFixture(t)
	ctx := context.Background()
	v := model.VirtualMCP{Name: "Empty monitor", Slug: "empty-monitor", Enabled: true}
	if err := svc.Repo.DB.Create(&v).Error; err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Add(-time.Minute)
	record := model.ToolCallRecord{ToolCallRow: model.ToolCallRow{CallId: "other-entry", ServerId: 1, VirtualMCPId: v.Id + 1, Status: "rejected", StartedAt: at, ErrorType: "rate_limited"}}
	if err := svc.Repo.DB.Create(&record).Error; err != nil {
		t.Fatal(err)
	}
	snapshot, err := svc.MonitorSnapshot(ctx, "virtual", v.Id)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Total != 0 || len(snapshot.Sources) != 0 {
		t.Fatalf("snapshot leaked: %+v", snapshot)
	}
	q, err := svc.MonitorQuery(ctx, "virtual", v.Id, model.AnalysisQuery{From: at.Add(-time.Minute), To: time.Now().UTC(), ServerIds: []uint{1}, VirtualMCPId: v.Id + 1})
	if err != nil {
		t.Fatal(err)
	}
	analysis, err := svc.Repo.Analysis(ctx, q, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if analysis.Current.Calls.Total != 0 || analysis.Current.Sync.Total != 0 {
		t.Fatalf("analysis leaked: %+v", analysis.Current)
	}
	events, err := svc.MonitorEvents(ctx, "virtual", v.Id, model.EventQuery{AnalysisQuery: q, Page: 1, PageSize: 20})
	if err != nil {
		t.Fatal(err)
	}
	if events.Total != 0 {
		t.Fatalf("events leaked: %+v", events)
	}
	// Removing an upstream must not remove that virtual entry's historical calls.
	record.CallId = "removed-source"
	record.Id = 0
	record.VirtualMCPId = v.Id
	record.ServerId = 999
	if err := svc.Repo.DB.Create(&record).Error; err != nil {
		t.Fatal(err)
	}
	analysis, err = svc.Repo.Analysis(ctx, q, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if analysis.Current.Calls.Total != 1 {
		t.Fatalf("removed-source history lost: %+v", analysis.Current.Calls)
	}
	events, err = svc.MonitorEvents(ctx, "virtual", v.Id, model.EventQuery{AnalysisQuery: q, Page: 1, PageSize: 20})
	if err != nil {
		t.Fatal(err)
	}
	if events.Total != 1 || events.Items[0].CallId != "removed-source" {
		t.Fatalf("removed-source events lost: %+v", events)
	}
	response, err := http.Get(gateway.URL + "/api/v1/servers/1/monitor")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		b, _ := io.ReadAll(response.Body)
		t.Fatalf("monitor endpoint: %d %s", response.StatusCode, b)
	}
}
