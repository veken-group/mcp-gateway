package observation

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/veken/veken-mcp-gateway/internal/base/infra"
	"go.opentelemetry.io/otel/attribute"
	otellog "go.opentelemetry.io/otel/log"
	"go.opentelemetry.io/otel/trace"
)

type CheckResult struct {
	CheckID     string            `json:"checkId"`
	TraceID     string            `json:"traceId"`
	SpanID      string            `json:"spanId"`
	ServiceName string            `json:"serviceName"`
	StartedAt   time.Time         `json:"startedAt"`
	Signals     map[string]string `json:"signals"`
}

// Check sends an explicitly diagnostic observation through the same exporters as
// business calls. It never opens the database or invokes an MCP tool. An accepted
// export only proves receiver acknowledgement, not backend persistence.
func Check(ctx context.Context, cfg infra.TelemetryCfg) (*CheckResult, error) {
	if !cfg.Enabled || !cfg.TracesEnabled || !cfg.LogsEnabled || !cfg.MetricsEnabled || strings.EqualFold(os.Getenv("OTEL_SDK_DISABLED"), "true") {
		return nil, errors.New("接入检查需要启用 telemetry 及 traces/logs/metrics，且 OTEL_SDK_DISABLED 不能为 true")
	}
	// A diagnostic must be searchable even if business traffic is sampled out.
	cfg.Sampler, cfg.SamplerArg = "always_on", nil
	var exportIssue atomic.Bool
	t, err := newTelemetry(cfg, func(string) { exportIssue.Store(true) }, func(string, int64) { exportIssue.Store(true) })
	if err != nil {
		return nil, errors.New("无法初始化 OTLP 导出，请检查配置中的地址、协议及采样设置")
	}
	defer func() {
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		t.shutdown(shutdown)
	}()
	result := &CheckResult{CheckID: rand.Text(), ServiceName: cfg.ServiceName, StartedAt: time.Now().UTC(), Signals: make(map[string]string)}
	ctx, span := t.tracer.Start(ctx, "veken.mcp.telemetry.check", trace.WithAttributes(attribute.String("veken.telemetry.check.id", result.CheckID)))
	sc := span.SpanContext()
	result.TraceID, result.SpanID = sc.TraceID().String(), sc.SpanID().String()
	var record otellog.Record
	record.SetTimestamp(result.StartedAt)
	record.SetSeverity(otellog.SeverityInfo)
	record.SetSeverityText("INFO")
	record.SetEventName("veken.mcp.telemetry.check")
	record.SetBody(attribute.StringValue("MCP Gateway telemetry connectivity check"))
	record.AddAttributes(attribute.String("veken.telemetry.check.id", result.CheckID))
	t.logger.Emit(ctx, record)
	// A separate, low-cardinality series keeps diagnostics out of tool-call stats.
	t.checks.Add(ctx, 1)
	span.End()
	var failures []string
	for _, signal := range []string{"traces", "logs", "metrics"} {
		if err := t.flush[signal](ctx); err != nil {
			// Exporter errors can contain URLs or authentication details.
			result.Signals[signal] = "failed"
			failures = append(failures, signal)
		} else {
			result.Signals[signal] = "receiver_accepted"
		}
	}
	// SDKs report partial rejection and background batch errors through the error
	// handler. ForceFlush alone must not turn those into a successful check.
	if exportIssue.Load() {
		for signal, status := range result.Signals {
			if status == "receiver_accepted" {
				result.Signals[signal] = "unconfirmed"
			}
		}
		failures = append(failures, "SDK 报告导出错误或丢弃")
	}
	if len(failures) > 0 {
		return result, fmt.Errorf("OTLP 接收未确认：%s；检查端口、认证及 Collector 管线", strings.Join(failures, ", "))
	}
	return result, nil
}
