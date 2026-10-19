package observation

import (
	"context"
	"time"

	"github.com/veken/veken-mcp-gateway/internal/mcpclient"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
)

func ServerAttributes(server *model.Server) []attribute.KeyValue {
	return []attribute.KeyValue{attribute.Int("veken.mcp.server.id", int(server.Id)), attribute.String("veken.mcp.server.name", stringOrEmpty(server.Name)), attribute.String("veken.mcp.namespace", stringOrEmpty(server.Namespace))}
}

type Operation struct {
	recorder     *Recorder
	ctx          context.Context
	span         trace.Span
	started      time.Time
	name, source string
	serverID     uint
	serverAttrs  []attribute.KeyValue
}

// StartOperation describes one real attempt, not each caller sharing its result.
func (r *Recorder) StartOperation(ctx context.Context, name string, server *model.Server, source string) (context.Context, *Operation) {
	o := &Operation{recorder: r, ctx: ctx, started: time.Now(), name: name, source: source, serverID: server.Id}
	if !r.cfg.Telemetry.OperationsEnabled {
		return ctx, o
	}
	o.serverAttrs = ServerAttributes(server)
	attrs := append(o.serverAttrs, attribute.String("operation", name), attribute.String("source", source))
	ctx, o.span = r.telemetry.tracer.Start(ctx, "mcp.server."+name, trace.WithAttributes(attrs...))
	o.ctx = ctx
	return mcpclient.WithTracer(ctx, r.telemetry.tracer), o
}
func (o *Operation) End(err error, extra ...attribute.KeyValue) {
	if o.span == nil {
		return
	}
	defer o.span.End()
	status, kind := "success", ""
	if err != nil {
		status, kind, _, _ = errorInfo(err)
		o.span.SetStatus(codes.Error, "MCP Server operation failed")
	}
	elapsed := time.Since(o.started)
	labels := []attribute.KeyValue{attribute.String("operation", o.name), attribute.String("source", o.source), attribute.Int("veken.mcp.server.id", int(o.serverID)), attribute.String("status", status), attribute.String("error.type", kind)}
	ctx := context.WithoutCancel(o.ctx)
	o.recorder.telemetry.operations.Add(ctx, 1, metric.WithAttributes(labels...))
	o.recorder.telemetry.operationDuration.Record(ctx, elapsed.Seconds(), metric.WithAttributes(labels...))
	attrs := append(append([]attribute.KeyValue{}, o.serverAttrs...), labels...)
	attrs = append(attrs, attribute.Int64("duration_ms", elapsed.Milliseconds()))
	attrs = append(attrs, extra...)
	if o.name == "sync" && err == nil {
		for _, a := range extra {
			change := ""
			switch a.Key {
			case "tools_added":
				change = "added"
			case "tools_updated":
				change = "updated"
			case "tools_removed":
				change = "removed"
			}
			if change != "" {
				o.recorder.telemetry.syncChanges.Add(ctx, a.Value.AsInt64(), metric.WithAttributes(attribute.Int("veken.mcp.server.id", int(o.serverID)), attribute.String("source", o.source), attribute.String("change", change)))
			}
		}
	}
	o.span.SetAttributes(attrs...)
	o.recorder.Event(o.ctx, "mcp.server."+o.name+".completed", err != nil, attrs...)
}

// Phase adds an internal phase without another normal-path log line.
func (r *Recorder) Phase(ctx context.Context, name string) (context.Context, trace.Span) {
	ctx, span := r.telemetry.tracer.Start(ctx, name)
	return mcpclient.WithTracer(ctx, r.telemetry.tracer), span
}
func EndPhase(span trace.Span, err error) {
	if err != nil {
		_, kind, summary, _ := errorInfo(err)
		span.SetAttributes(attribute.String("error.type", kind))
		span.SetStatus(codes.Error, summary)
	}
	span.End()
}
func (r *Recorder) slow(d time.Duration) bool {
	threshold := r.cfg.Telemetry.SlowThreshold
	if threshold <= 0 {
		threshold = time.Second
	}
	return d >= threshold
}

func stringOrEmpty(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// HealthChanged runs only after the state transition transaction has committed.
func (r *Recorder) HealthChanged(ctx context.Context, server *model.Server, event *model.ServerHealthEvent) {
	labels := []attribute.KeyValue{attribute.Int("veken.mcp.server.id", int(server.Id)), attribute.String("from_status", event.FromStatus), attribute.String("to_status", event.ToStatus), attribute.String("source", event.Source)}
	r.telemetry.healthChanges.Add(context.WithoutCancel(ctx), 1, metric.WithAttributes(labels...))
	attrs := append(ServerAttributes(server), labels...)
	attrs = append(attrs, attribute.String("error.type", event.ErrorCategory))
	if event.OutageDurationMs != nil {
		attrs = append(attrs, attribute.Int64("outage_duration_ms", *event.OutageDurationMs))
		r.telemetry.recoveryDuration.Record(context.WithoutCancel(ctx), float64(*event.OutageDurationMs)/1000, metric.WithAttributes(attribute.Int("veken.mcp.server.id", int(server.Id))))
	}
	r.Event(ctx, "mcp.server.health.changed", event.ToStatus != "healthy", attrs...)
}
