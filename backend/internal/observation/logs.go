package observation

import (
	"context"
	"strconv"
	"time"

	"go.opentelemetry.io/otel/attribute"
	otellog "go.opentelemetry.io/otel/log"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

// Event emits diagnostic metadata to local/OTLP sinks; never pass tool payloads,
// SQL text, headers or credentials.
func (r *Recorder) Event(ctx context.Context, event string, failed bool, attrs ...attribute.KeyValue) {
	// Shared labels can include the same server key; emit each key only once.
	set := attribute.NewSet(attrs...)
	attrs = set.ToSlice()
	fields := make([]zap.Field, 0, len(attrs)+2)
	for _, a := range attrs {
		fields = append(fields, zap.Any(string(a.Key), a.Value.AsInterface()))
	}
	if sc := trace.SpanContextFromContext(ctx); sc.IsValid() {
		fields = append(fields, zap.String("trace_id", sc.TraceID().String()), zap.String("span_id", sc.SpanID().String()))
	}
	level := zap.InfoLevel
	if failed {
		level = zap.WarnLevel
	}
	r.emitLog(ctx, time.Now().UTC(), event, event, level, fields, attrs)
}

// Preserve each event's public JSON schema while sharing severity, timestamps
// and cancellation-independent OTLP emission.
func (r *Recorder) emitLog(ctx context.Context, at time.Time, event, message string, level zapcore.Level, fields []zap.Field, attrs []attribute.KeyValue) {
	if r.cfg.ToolCallLog.StdoutEnabled {
		r.stdout.Log(level, message, append([]zap.Field{zap.String("event", event)}, fields...)...)
	}
	if r.telemetry.logger == nil {
		return
	}
	severity := otellog.SeverityInfo
	switch level {
	case zap.WarnLevel:
		severity = otellog.SeverityWarn
	case zap.ErrorLevel:
		severity = otellog.SeverityError
	}
	var record otellog.Record
	record.SetTimestamp(at)
	record.SetEventName(event)
	record.SetBody(attribute.StringValue(event))
	record.SetSeverity(severity)
	record.SetSeverityText(severity.String())
	record.AddAttributes(attrs...)
	r.telemetry.logger.Emit(context.WithoutCancel(ctx), record)
}

func (r *Recorder) completedLog(ctx context.Context, c *callState, now time.Time) {
	fields := []zap.Field{
		zap.Int("schema_version", 1),
		zap.String("call_id", c.record.CallId),
		zap.Uint("server_id", c.record.ServerId),
		zap.String("server_name", c.record.ServerName),
		zap.String("namespace", c.record.Namespace),
		zap.String("entry_type", entryType(c.record)),
		zap.Uint("virtual_mcp_id", c.record.VirtualMCPId),
		zap.String("virtual_mcp_name", c.record.VirtualMCPName),
		zap.String("virtual_mcp_slug", c.record.VirtualMCPSlug),
		zap.String("gateway_tool_name", c.record.GatewayToolName),
		zap.String("upstream_tool_name", c.record.UpstreamToolName),
		zap.Time("started_at", c.record.StartedAt),
		zap.Time("finished_at", now),
		zap.Int64("duration_ms", c.record.DurationMs),
		zap.Int64("queue_duration_ms", c.record.QueueDurationMs),
		zap.Bool("queue_started", c.record.QueueStarted), zap.Bool("connect_started", c.record.ConnectStarted), zap.Bool("execute_started", c.record.ExecuteStarted),
		zap.Int64("connect_duration_ms", c.record.ConnectDurationMs),
		zap.Int64("execute_duration_ms", c.record.ExecuteDurationMs),
		zap.String("status", c.record.Status),
		zap.String("phase", c.record.Phase),
		zap.Bool("outcome_known", c.record.OutcomeKnown),
	}
	if c.record.ErrorCode != 0 {
		fields = append(fields, zap.Int64("error_code", c.record.ErrorCode))
	}
	if c.record.ErrorType != "" {
		fields = append(fields, zap.String("error_type", c.record.ErrorType), zap.String("error_summary", c.record.ErrorSummary))
	}
	if c.record.TraceId != "" {
		fields = append(fields, zap.String("trace_id", c.record.TraceId), zap.Bool("trace_sampled", c.record.TraceSampled))
	}
	if c.record.SpanId != "" {
		fields = append(fields, zap.String("span_id", c.record.SpanId))
	}
	level := zap.InfoLevel
	if c.record.Status == "tool_error" || c.record.Status == "timeout" {
		level = zap.WarnLevel
	}
	if c.record.Status == "gateway_error" {
		level = zap.ErrorLevel
	}
	var attrs []attribute.KeyValue
	attrs = append(attrs, attribute.String("veken.mcp.call.id", c.record.CallId), attribute.String("mcp.method.name", "tools/call"), attribute.String("gen_ai.tool.name", c.record.GatewayToolName), attribute.String("status", c.record.Status), attribute.Int64("duration_ms", c.record.DurationMs), attribute.String("error.type", c.record.ErrorType))
	attrs = append(attrs, attribute.Int("veken.mcp.server.id", int(c.record.ServerId)), attribute.String("veken.mcp.server.name", c.record.ServerName), attribute.String("veken.mcp.namespace", c.record.Namespace), attribute.String("veken.mcp.entry.type", entryType(c.record)), attribute.Int("veken.mcp.virtual_mcp.id", int(c.record.VirtualMCPId)), attribute.String("veken.mcp.virtual_mcp.slug", c.record.VirtualMCPSlug), attribute.String("veken.mcp.virtual_mcp.name", c.record.VirtualMCPName), attribute.String("veken.mcp.upstream.tool.name", c.record.UpstreamToolName), attribute.String("phase", c.record.Phase), attribute.Int64("queue_duration_ms", c.record.QueueDurationMs), attribute.Bool("queue_started", c.record.QueueStarted), attribute.Bool("connect_started", c.record.ConnectStarted), attribute.Bool("execute_started", c.record.ExecuteStarted), attribute.Int64("connect_duration_ms", c.record.ConnectDurationMs), attribute.Int64("execute_duration_ms", c.record.ExecuteDurationMs), attribute.Bool("outcome_known", c.record.OutcomeKnown), attribute.String("error_summary", c.record.ErrorSummary))
	if c.record.ErrorCode != 0 {
		attrs = append(attrs, attribute.String("rpc.response.status_code", strconv.FormatInt(c.record.ErrorCode, 10)))
	}
	r.emitLog(ctx, now, "mcp.tool_call.completed", "tool call completed", level, fields, attrs)
}
