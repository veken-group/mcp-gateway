package observation

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/veken/veken-mcp-gateway/internal/base/infra"
	infradb "github.com/veken/veken-mcp-gateway/internal/base/infra/db"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	otellog "go.opentelemetry.io/otel/log"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

type memoryLogs struct{ records []sdklog.Record }

func (m *memoryLogs) Export(_ context.Context, records []sdklog.Record) error {
	for _, r := range records {
		m.records = append(m.records, r.Clone())
	}
	return nil
}
func (*memoryLogs) Shutdown(context.Context) error   { return nil }
func (*memoryLogs) ForceFlush(context.Context) error { return nil }
func fixture(t *testing.T) (*Recorder, *tracetest.InMemoryExporter, *sdkmetric.ManualReader, *memoryLogs) {
	t.Helper()
	db, closeDB, err := infradb.ProvideService(&infra.DbCfg{Path: filepath.Join(t.TempDir(), "gateway.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeDB)
	cfg := &infra.Cfg{ToolCallRecords: infra.ToolCallRecordsCfg{Enabled: true, CaptureArguments: true, CaptureResults: true, MaxContentBytes: 16384}, Telemetry: infra.TelemetryCfg{HTTPEnabled: true, DatabaseEnabled: true, OperationsEnabled: true, SlowThreshold: time.Hour}}
	r, closeRecorder, err := New(cfg, db, zap.NewNop().Sugar())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeRecorder)
	spans := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(spans))
	reader := sdkmetric.NewManualReader()
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	logs := &memoryLogs{}
	lp := sdklog.NewLoggerProvider(sdklog.WithProcessor(sdklog.NewSimpleProcessor(logs)))
	r.telemetry.tracer = tp.Tracer("test")
	r.telemetry.logger = lp.Logger("test")
	r.telemetry.initMetrics(mp.Meter("test"))
	r.telemetry.close = append(r.telemetry.close, tp.Shutdown, mp.Shutdown, lp.Shutdown)
	return r, spans, reader, logs
}
func metricResult(t *testing.T, reader *sdkmetric.ManualReader, name string) metricdata.Metrics {
	t.Helper()
	var data metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &data); err != nil {
		t.Fatal(err)
	}
	for _, s := range data.ScopeMetrics {
		for _, m := range s.Metrics {
			if m.Name == name {
				return m
			}
		}
	}
	t.Fatalf("metric not found: %s", name)
	return metricdata.Metrics{}
}
func TestEnterpriseDisablesPayloadCapture(t *testing.T) {
	r, _, _, _ := fixture(t)
	r.cfg.Enterprise.Enabled = true
	req := &mcp.ServerRequest[*mcp.CallToolParamsRaw]{Params: &mcp.CallToolParamsRaw{Name: "demo", Arguments: json.RawMessage(`{"value":"sample"}`)}}
	invoke := r.Middleware(func(context.Context, string, mcp.Request) (mcp.Result, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "sample"}}}, nil
	})
	if _, err := invoke(t.Context(), "tools/call", req); err != nil {
		t.Fatal(err)
	}
	var record model.ToolCallRecord
	if err := r.db.First(&record).Error; err != nil {
		t.Fatal(err)
	}
	if record.ArgumentsCaptured || record.ResultCaptured || record.Arguments != "" || record.Result != "" {
		t.Fatal("enterprise call payload persisted")
	}
}

func TestToolSummaryPayloadSeparationAndCancellation(t *testing.T) {
	r, spans, reader, logs := fixture(t)
	name, namespace, url := "Nuxt UI", "nuxt-ui", "https://ui.nuxt.com/mcp"
	server := model.Server{Name: &name, Namespace: &namespace, URL: &url, Enabled: true}
	if err := r.db.Create(&server).Error; err != nil {
		t.Fatal(err)
	}
	tool := model.Tool{ServerId: server.Id, Name: "get-component", GatewayName: "nuxt-ui__get-component", Enabled: true}
	if err := r.db.Create(&tool).Error; err != nil {
		t.Fatal(err)
	}
	ctx, parent := r.telemetry.tracer.Start(context.Background(), "request")
	ctx, cancel := context.WithCancel(ctx)
	request := &mcp.ServerRequest[*mcp.CallToolParamsRaw]{Params: &mcp.CallToolParamsRaw{Name: tool.GatewayName, Arguments: json.RawMessage(`{"name":"PRIVATE_ARGUMENT"}`)}}
	invoke := r.Middleware(func(ctx context.Context, _ string, _ mcp.Request) (mcp.Result, error) {
		r.Route(ctx, &tool, &server)
		_, phase := r.Phase(ctx, "mcp.upstream.connect")
		EndPhase(phase, nil)
		r.Connected(ctx, 10*time.Millisecond)
		_, span := r.Upstream(ctx, tool.Name)
		result := &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "PRIVATE_RESULT"}}}
		r.Executed(ctx, 5*time.Millisecond, result, nil)
		EndUpstream(span, result, nil)
		cancel()
		return result, nil
	})
	if _, err := invoke(ctx, "tools/call", request); err != nil {
		t.Fatal(err)
	}
	parent.End()
	var record model.ToolCallRecord
	if err := r.db.First(&record).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(record.Arguments, "PRIVATE_ARGUMENT") || !strings.Contains(record.Result, "PRIVATE_RESULT") {
		t.Fatal("database payload missing")
	}
	if record.TraceId != parent.SpanContext().TraceID().String() {
		t.Fatal("database trace link missing")
	}
	summaries := 0
	for _, l := range logs.records {
		if l.EventName() != "mcp.tool_call.completed" {
			continue
		}
		summaries++
		if l.TraceID() != parent.SpanContext().TraceID() {
			t.Fatal("log trace link missing")
		}
		l.WalkAttributes(func(a attribute.KeyValue) bool {
			if strings.Contains(a.Value.Emit(), "PRIVATE_") {
				t.Fatal("payload leaked to log")
			}
			return true
		})
	}
	if summaries != 1 {
		t.Fatalf("completion summaries: %d", summaries)
	}
	foundConnect, foundExecute := false, false
	for _, s := range spans.GetSpans() {
		if s.Name == "mcp.upstream.connect" {
			foundConnect = true
		}
		if s.Name == "tools/call get-component" {
			foundExecute = true
		}
		for _, a := range s.Attributes {
			if strings.Contains(a.Value.Emit(), "PRIVATE_") {
				t.Fatal("payload leaked to trace")
			}
		}
	}
	if !foundConnect || !foundExecute {
		t.Fatal("missing phase spans")
	}
	active := metricResult(t, reader, "veken.mcp.tool.active").Data.(metricdata.Sum[int64])
	for _, p := range active.DataPoints {
		if p.Value != 0 {
			t.Fatal("active calls leaked")
		}
	}
	stages := metricResult(t, reader, "veken.mcp.tool.stage.duration").Data.(metricdata.Histogram[float64])
	if len(stages.DataPoints) != 2 {
		t.Fatal("stage metrics missing")
	}
}
func TestHTTPRouteCardinalityStreamingAndFaults(t *testing.T) {
	r, spans, reader, _ := fixture(t)
	mux := chi.NewRouter()
	mux.Use(r.HTTPRequests)
	mux.Get("/items/{id}", func(w http.ResponseWriter, _ *http.Request) { w.(http.Flusher).Flush(); w.Write([]byte("ok")) })
	mux.Get("/failure", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(503) })
	for _, path := range []string{"/items/private-one?token=SECRET", "/items/private-two", "/unknown-unique-path", "/failure"} {
		mux.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", path, nil))
	}
	data := metricResult(t, reader, "http.server.request.duration").Data.(metricdata.Histogram[float64])
	if len(data.DataPoints) != 3 {
		t.Fatalf("route/status series: %d", len(data.DataPoints))
	}
	for _, p := range data.DataPoints {
		v, _ := p.Attributes.Value("http.route")
		if strings.Contains(v.AsString(), "private") || strings.Contains(v.AsString(), "unique") {
			t.Fatal("literal path in metric")
		}
	}
	failed := false
	for _, s := range spans.GetSpans() {
		if strings.Contains(s.Name, "private") || strings.Contains(s.Name, "SECRET") {
			t.Fatal("sensitive URL in span")
		}
		if s.Name == "GET /failure" {
			failed = s.Status.Code == codes.Error
		}
	}
	if !failed {
		t.Fatal("HTTP 503 not classified as span error")
	}
}
func TestDatabaseParentAndSafeFailure(t *testing.T) {
	r, spans, reader, logs := fixture(t)
	ctx, parent := r.telemetry.tracer.Start(context.Background(), "request")
	session := r.db.WithContext(ctx)
	for range 2 {
		if err := session.Exec("SELECT ?", "PRIVATE_SQL_VALUE").Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := session.Exec("SELECT * FROM missing_private_table").Error; err == nil {
		t.Fatal("expected database error")
	}
	parent.End()
	count := 0
	for _, s := range spans.GetSpans() {
		if !strings.HasPrefix(s.Name, "EXEC ") {
			continue
		}
		count++
		if s.Parent.SpanID() != parent.SpanContext().SpanID() {
			t.Fatal("DB spans nested under ended sibling")
		}
		for _, a := range s.Attributes {
			if strings.Contains(a.Value.Emit(), "PRIVATE") || strings.Contains(a.Value.Emit(), "missing_private") {
				t.Fatal("SQL leaked")
			}
		}
	}
	if count != 3 {
		t.Fatalf("DB spans %d", count)
	}
	if len(logs.records) != 1 || logs.records[0].EventName() != "db.operation.completed" {
		t.Fatal("only failing query should log")
	}
	if len(metricResult(t, reader, "db.client.operation.duration").Data.(metricdata.Histogram[float64]).DataPoints) != 2 {
		t.Fatal("DB success/error metrics missing")
	}
}
func TestOperationFailureAndRuntimeCollection(t *testing.T) {
	r, spans, reader, logs := fixture(t)
	_, op := r.StartOperation(context.Background(), "health_check", &model.Server{}, "manual")
	op.End(context.DeadlineExceeded)
	if spans.GetSpans()[0].Status.Code != codes.Error {
		t.Fatal("failed check has no trace error")
	}
	if len(logs.records) != 1 {
		t.Fatal("operation summary missing")
	}
	data := metricResult(t, reader, "veken.mcp.server.operations").Data.(metricdata.Sum[int64])
	status, _ := data.DataPoints[0].Attributes.Value("status")
	if status.AsString() != "timeout" {
		t.Fatal("timeout classification lost")
	}
	r.cfg.Telemetry.RuntimeEnabled = true
	if err := r.observeRuntime(); err != nil {
		t.Fatal(err)
	}
	if len(metricResult(t, reader, "go.memory.used").Data.(metricdata.Gauge[int64]).DataPoints) != 1 {
		t.Fatal("heap sample missing")
	}
}

func TestInvalidNamesDoNotBecomeMetricDimensions(t *testing.T) {
	r, _, reader, _ := fixture(t)
	invoke := r.Middleware(func(context.Context, string, mcp.Request) (mcp.Result, error) { return nil, errRejected })
	for _, name := range []string{"random_client_name_one", "random_client_name_two"} {
		_, _ = invoke(context.Background(), "tools/call", &mcp.ServerRequest[*mcp.CallToolParamsRaw]{Params: &mcp.CallToolParamsRaw{Name: name}})
	}
	data := metricResult(t, reader, "veken.mcp.tool.calls").Data.(metricdata.Sum[int64])
	if len(data.DataPoints) != 1 || data.DataPoints[0].Value != 2 {
		t.Fatal("invalid names created separate metric series")
	}
	for _, a := range data.DataPoints[0].Attributes.ToSlice() {
		if strings.Contains(a.Value.Emit(), "random_client") {
			t.Fatal("untrusted metric label")
		}
	}
}

func TestSharedLogSinksPreserveSeverityAndTrace(t *testing.T) {
	r, _, _, logs := fixture(t)
	core, local := observer.New(zap.InfoLevel)
	r.stdout = zap.New(core)
	r.cfg.ToolCallLog.StdoutEnabled = true
	ctx, span := r.telemetry.tracer.Start(context.Background(), "operation")
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	r.Event(cancelled, "test.operation", true, attribute.Int("server_id", 1), attribute.Int("server_id", 7))
	r.completedLog(cancelled, &callState{record: model.ToolCallRecord{ToolCallRow: model.ToolCallRow{CallId: "test", Status: "gateway_error"}}}, time.Now())
	span.End()
	entries := local.All()
	if len(entries) != 2 || entries[0].Level != zap.WarnLevel || entries[1].Level != zap.ErrorLevel {
		t.Fatalf("local severities: %+v", entries)
	}
	if len(logs.records) != 2 || logs.records[0].Severity() != otellog.SeverityWarn || logs.records[1].Severity() != otellog.SeverityError {
		t.Fatal("OTLP severities differ from local logs")
	}
	keys := map[string]int{}
	for _, field := range entries[0].Context {
		keys[field.Key]++
	}
	if keys["server_id"] != 1 || entries[0].ContextMap()["server_id"] != int64(7) {
		t.Fatal("duplicated shared metadata")
	}
	for _, record := range logs.records {
		if record.TraceID() != span.SpanContext().TraceID() {
			t.Fatal("cancelled context lost trace link")
		}
	}
}

func TestResultCaptureTruncationAndSecretRedaction(t *testing.T) {
	r, _, _, _ := fixture(t)
	r.cfg.ToolCallRecords.MaxContentBytes = 512
	name, namespace, url := "Secret", "sec", "https://sec.example.com/mcp"
	server := model.Server{Name: &name, Namespace: &namespace, URL: &url, Enabled: true}
	if err := r.db.Create(&server).Error; err != nil {
		t.Fatal(err)
	}
	tool := model.Tool{ServerId: server.Id, Name: "dump", GatewayName: "sec__dump", Enabled: true}
	if err := r.db.Create(&tool).Error; err != nil {
		t.Fatal(err)
	}
	token, apiKey := rand.Text(), "sk-"+rand.Text()
	longText := "Bearer " + token + " " + apiKey + " " + strings.Repeat("x", 700)
	invoke := r.Middleware(func(ctx context.Context, _ string, _ mcp.Request) (mcp.Result, error) {
		r.Route(ctx, &tool, &server)
		r.Connected(ctx, time.Millisecond)
		result := &mcp.CallToolResult{
			Content: []mcp.Content{
				&mcp.TextContent{Text: longText},
				&mcp.ImageContent{Data: []byte("raw-image-bytes"), MIMEType: "image/png"},
			},
		}
		r.Executed(ctx, time.Millisecond, result, nil)
		return result, nil
	})
	req := &mcp.ServerRequest[*mcp.CallToolParamsRaw]{Params: &mcp.CallToolParamsRaw{Name: tool.GatewayName}}
	if _, err := invoke(context.Background(), "tools/call", req); err != nil {
		t.Fatal(err)
	}
	var record model.ToolCallRecord
	if err := r.db.Order("id desc").First(&record).Error; err != nil {
		t.Fatal(err)
	}
	if !record.ResultCaptured || !record.ResultTruncated {
		t.Fatalf("expected result captured and truncated, got captured=%v truncated=%v", record.ResultCaptured, record.ResultTruncated)
	}
	if strings.Contains(record.Result, token) || strings.Contains(record.Result, apiKey) {
		t.Fatalf("secrets were not redacted from captured result: %s", record.Result)
	}
	if !strings.Contains(record.Result, "[REDACTED]") {
		t.Fatalf("expected redaction marker in result: %s", record.Result)
	}
	if len(record.Result) > 512 {
		t.Fatalf("captured result exceeded MaxContentBytes: %d", len(record.Result))
	}
}
