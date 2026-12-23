package observation

import (
	"context"
	"crypto/rand"
	"errors"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

type callState struct {
	record       model.ToolCallRecord
	started      time.Time
	active       bool
	activeLabels []attribute.KeyValue
}
type callKey struct{}

var errRejected = errors.New("工具请求未通过协议校验")

func (r *Recorder) Middleware(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (result mcp.Result, err error) {
		if method != "tools/call" {
			return next(ctx, method, req)
		}
		params, ok := req.GetParams().(*mcp.CallToolParamsRaw)
		validParams := ok && params != nil
		if !validParams {
			params = &mcp.CallToolParamsRaw{}
		}
		if claimed, ok := ctx.Value(claimKey{}).(*atomic.Bool); ok {
			claimed.Store(true)
		}
		r.mu.Lock()
		if r.closed {
			r.mu.Unlock()
			return nil, errors.New("网关正在停止")
		}
		r.active.Add(1)
		r.mu.Unlock()
		defer r.active.Done()
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		stop := context.AfterFunc(r.ctx, cancel)
		defer stop()
		carrier := propagation.MapCarrier{}
		for _, key := range []string{"traceparent", "tracestate"} {
			if value, ok := params.GetMeta()[key].(string); ok {
				carrier[key] = value
			}
		}
		parent := propagation.TraceContext{}.Extract(ctx, carrier)
		if !trace.SpanContextFromContext(parent).IsValid() && req.GetExtra() != nil {
			parent = propagation.TraceContext{}.Extract(ctx, propagation.HeaderCarrier(req.GetExtra().Header))
		}
		call := &callState{started: time.Now(), record: model.ToolCallRecord{ToolCallRow: model.ToolCallRow{TimingVersion: 1, CallId: rand.Text(), GatewayToolName: bounded(params.Name, 256), StartedAt: time.Now().UTC(), Status: "running", Phase: "validate"}}}
		if p := trace.SpanContextFromContext(parent); p.IsValid() {
			call.record.TraceId = p.TraceID().String()
			call.record.ParentSpanId = p.SpanID().String()
		}
		// Unknown client-supplied names must not become unbounded span names.
		ctx, span := r.telemetry.tracer.Start(parent, "tools/call", trace.WithSpanKind(trace.SpanKindServer), trace.WithAttributes(attribute.String("mcp.method.name", method), attribute.String("gen_ai.operation.name", "execute_tool"), attribute.String("veken.mcp.call.id", call.record.CallId)))
		if sc := span.SpanContext(); sc.IsValid() && (sc.SpanID().String() != call.record.ParentSpanId) {
			call.record.TraceId = sc.TraceID().String()
			call.record.SpanId = sc.SpanID().String()
			call.record.TraceSampled = sc.IsSampled()
		}
		ctx = context.WithValue(ctx, callKey{}, call)
		if req.GetExtra() != nil {
			call.record.UserAgent = bounded(req.GetExtra().Header.Get("User-Agent"), 256)
		}
		if info, ok := VirtualMCPFromContext(ctx); ok {
			call.record.VirtualMCPId = info.Id
			call.record.VirtualMCPName = bounded(info.Name, 100)
			call.record.VirtualMCPSlug = bounded(info.Slug, 48)
		}
		// Never duplicate encrypted enterprise review data in operational records.
		if !r.cfg.Enterprise.Enabled && r.cfg.ToolCallRecords.CaptureArguments {
			call.record.Arguments, call.record.ArgumentsTruncated = capture(params.Arguments, r.cfg.ToolCallRecords.MaxContentBytes)
			call.record.ArgumentsCaptured = call.record.Arguments != ""
		}
		r.resolveTarget(ctx, call)
		call.active = true
		call.activeLabels = callAttributes(call)
		r.telemetry.inflight.Add(ctx, 1, metric.WithAttributes(call.activeLabels...))
		r.persist(ctx, &call.record)
		defer func() {
			if recover() != nil {
				err = errors.New("工具处理发生内部错误")
				result = nil
				call.record.ErrorType = "internal"
			}
			r.finish(ctx, call, result, err, span)
			if summary, ok := ctx.Value(callSummaryKey{}).(*model.ToolCallRow); ok {
				*summary = call.record.ToolCallRow
			}
		}()
		if !validParams {
			return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "缺少工具调用参数"}
		}
		return next(ctx, method, req)
	}
}
func (r *Recorder) Route(ctx context.Context, tool *model.Tool, server *model.Server) {
	c, _ := ctx.Value(callKey{}).(*callState)
	if c == nil {
		return
	}
	// A meta-tool call is attributed to the actual routed tool for per-tool monitoring.
	c.record.GatewayToolName = tool.GatewayName
	c.record.ServerId = server.Id
	c.record.ServerName = bounded(*server.Name, 100)
	c.record.Namespace = *server.Namespace
	c.record.UpstreamToolName = bounded(tool.Name, 256)
	c.record.Phase = "queue"
	c.record.QueueStarted = true
	span := trace.SpanFromContext(ctx)
	span.SetName("tools/call " + tool.GatewayName)
	spanAttrs := []attribute.KeyValue{attribute.String("gen_ai.tool.name", tool.GatewayName), attribute.Int("veken.mcp.server.id", int(server.Id)), attribute.String("veken.mcp.server.name", *server.Name), attribute.String("veken.mcp.namespace", *server.Namespace), attribute.String("veken.mcp.entry.type", entryType(c.record))}
	if c.record.VirtualMCPId > 0 {
		spanAttrs = append(spanAttrs, attribute.Int("veken.mcp.virtual_mcp.id", int(c.record.VirtualMCPId)), attribute.String("veken.mcp.virtual_mcp.slug", c.record.VirtualMCPSlug), attribute.String("veken.mcp.virtual_mcp.name", c.record.VirtualMCPName))
	}
	span.SetAttributes(spanAttrs...)
	r.persist(ctx, &c.record)
}

// StartedAt returns the actual call start so routing work counts toward the total deadline.
func (r *Recorder) StartedAt(ctx context.Context) time.Time {
	if c, _ := ctx.Value(callKey{}).(*callState); c != nil {
		return c.started
	}
	return time.Now()
}
func (r *Recorder) Queued(ctx context.Context, elapsed time.Duration, err error) {
	if c, _ := ctx.Value(callKey{}).(*callState); c != nil {
		c.record.QueueDurationMs = elapsed.Milliseconds()
		status := "success"
		if err != nil {
			status = "error"
			c.record.OutcomeKnown = true
		}
		r.stage(ctx, c, "queue", status, elapsed)
	}
}
func (r *Recorder) Connecting(ctx context.Context) {
	if c, _ := ctx.Value(callKey{}).(*callState); c != nil {
		c.record.Phase = "connect"
		c.record.ConnectStarted = true
		r.persist(ctx, &c.record)
	}
}
func (r *Recorder) ConnectFailed(ctx context.Context, elapsed time.Duration) {
	if c, _ := ctx.Value(callKey{}).(*callState); c != nil {
		c.record.ConnectDurationMs = elapsed.Milliseconds()
		r.stage(ctx, c, "connect", "error", elapsed)
	}
}
func (r *Recorder) Connected(ctx context.Context, elapsed time.Duration) {
	if c, _ := ctx.Value(callKey{}).(*callState); c != nil {
		c.record.ConnectDurationMs = elapsed.Milliseconds()
		r.stage(ctx, c, "connect", "success", elapsed)
		c.record.Phase = "execute"
		c.record.ExecuteStarted = true
		r.persist(ctx, &c.record)
	}
}
func (r *Recorder) Executed(ctx context.Context, elapsed time.Duration, result *mcp.CallToolResult, err error) {
	if c, _ := ctx.Value(callKey{}).(*callState); c != nil {
		c.record.ExecuteDurationMs = elapsed.Milliseconds()
		status := "success"
		if err != nil || (result != nil && result.IsError) {
			status = "error"
		}
		r.stage(ctx, c, "execute", status, elapsed)
	}
}
func (r *Recorder) Upstream(ctx context.Context, name string) (context.Context, trace.Span) {
	attrs := []attribute.KeyValue{attribute.String("mcp.method.name", "tools/call"), attribute.String("gen_ai.operation.name", "execute_tool"), attribute.String("gen_ai.tool.name", name)}
	if c, _ := ctx.Value(callKey{}).(*callState); c != nil {
		attrs = append(attrs, attribute.String("veken.mcp.entry.type", entryType(c.record)))
		if c.record.VirtualMCPId > 0 {
			attrs = append(attrs, attribute.Int("veken.mcp.virtual_mcp.id", int(c.record.VirtualMCPId)), attribute.String("veken.mcp.virtual_mcp.slug", c.record.VirtualMCPSlug), attribute.String("veken.mcp.virtual_mcp.name", c.record.VirtualMCPName))
		}
	}
	return r.telemetry.tracer.Start(ctx, "tools/call "+name, trace.WithSpanKind(trace.SpanKindClient), trace.WithAttributes(attrs...))
}
func (r *Recorder) finish(ctx context.Context, c *callState, result mcp.Result, err error, span trace.Span) {
	now := time.Now().UTC()
	c.record.FinishedAt = &now
	c.record.DurationMs = time.Since(c.started).Milliseconds()
	c.record.Status = "success"
	switch {
	case err != nil:
		if c.record.Phase != "execute" {
			c.record.OutcomeKnown = true
		}
		originalType := c.record.ErrorType
		c.record.Status, c.record.ErrorType, c.record.ErrorSummary, c.record.ErrorCode = errorInfo(err)
		if originalType != "" {
			c.record.ErrorType = originalType
		}

	case result == nil:
		c.record.Status = "gateway_error"
		c.record.ErrorType = "empty_result"
		c.record.ErrorSummary = "未取得工具结果"
	default:
		if tool, ok := result.(*mcp.CallToolResult); ok {
			c.record.OutcomeKnown = true
			if tool.IsError {
				if c.record.Phase == "validate" {
					c.record.Status = "gateway_error"
					c.record.ErrorType = "invalid_arguments"
					c.record.ErrorSummary = "工具请求未通过校验"
				} else {
					c.record.Status = "tool_error"
					c.record.ErrorType = "tool_error"
					c.record.ErrorSummary = "上游工具返回执行错误"
				}
			}
			if tool.NeedsInput() {
				c.record.Status = "input_required"
				c.record.OutcomeKnown = false
			}
			if !r.cfg.Enterprise.Enabled && r.cfg.ToolCallRecords.CaptureResults {
				maxBytes := r.cfg.ToolCallRecords.MaxContentBytes
				if maxBytes <= 0 {
					maxBytes = 16384
				}
				captured, truncated := capture(tool, maxBytes)
				if captured == "" {
					r.report("result_serialization")
				} else {
					c.record.Result = captured
					c.record.ResultTruncated = truncated
					c.record.ResultCaptured = true
				}
			}
		}
	}
	if err != nil && c.record.Phase == "queue" {
		if c.record.Status == "cancelled" {
			c.record.ErrorSummary = "等待期间调用已取消，上游未执行"
		}
		if c.record.Status == "timeout" && c.record.ErrorType != "queue_timeout" {
			c.record.ErrorSummary = "等待期间总超时，上游未执行"
		}
	} else if err != nil && c.record.Phase == "connect" && c.record.Status == "timeout" {
		c.record.ErrorSummary = "连接或 MCP 协商超时，工具未执行"
	}
	// Server-side invalid-argument/method errors remain failed records, but aren't server faults in MCP semconv.
	if c.record.ErrorType != "" && !(c.record.Phase == "validate" && (c.record.ErrorType == "invalid_request" || c.record.ErrorType == "invalid_arguments" || c.record.ErrorCode == -32602 || c.record.ErrorCode == -32601)) {
		span.SetStatus(codes.Error, c.record.ErrorSummary)
		kind := c.record.ErrorType
		if c.record.ErrorCode != 0 {
			kind = strconv.FormatInt(c.record.ErrorCode, 10)
		}
		span.SetAttributes(attribute.String("error.type", kind))
	}
	if c.record.ErrorCode != 0 {
		span.SetAttributes(attribute.String("rpc.response.status_code", strconv.FormatInt(c.record.ErrorCode, 10)))
	}
	r.persist(ctx, &c.record)
	r.completedLog(ctx, c, now)
	attrs := append(callAttributes(c), attribute.String("mcp.method.name", "tools/call"), attribute.String("status", c.record.Status), attribute.String("error.type", c.record.ErrorType))
	if c.active {
		r.telemetry.inflight.Add(context.WithoutCancel(ctx), -1, metric.WithAttributes(c.activeLabels...))
	}
	spanAttrs := append(attrs, attribute.String("veken.mcp.server.name", c.record.ServerName), attribute.String("veken.mcp.upstream.tool.name", c.record.UpstreamToolName), attribute.Int64("duration_ms", c.record.DurationMs), attribute.Int64("queue_duration_ms", c.record.QueueDurationMs), attribute.Bool("queue_started", c.record.QueueStarted), attribute.Bool("connect_started", c.record.ConnectStarted), attribute.Bool("execute_started", c.record.ExecuteStarted), attribute.Int64("connect_duration_ms", c.record.ConnectDurationMs), attribute.Int64("execute_duration_ms", c.record.ExecuteDurationMs), attribute.String("phase", c.record.Phase), attribute.Bool("outcome_known", c.record.OutcomeKnown))
	if c.record.VirtualMCPId > 0 {
		spanAttrs = append(spanAttrs, attribute.String("veken.mcp.virtual_mcp.name", c.record.VirtualMCPName))
	}
	span.SetAttributes(spanAttrs...)
	if r.slow(time.Since(c.started)) {
		span.AddEvent("slow_call", trace.WithAttributes(attribute.Int64("duration_ms", c.record.DurationMs)))
	}
	r.telemetry.calls.Add(context.WithoutCancel(ctx), 1, metric.WithAttributes(attrs...))
	r.telemetry.duration.Record(context.WithoutCancel(ctx), float64(c.record.DurationMs)/1000, metric.WithAttributes(attrs...))
	span.End()
}

// Resolve snapshots even when the SDK rejects a known (for example disabled) tool
// before executing the business callback. This does not change routing or flags.
func (r *Recorder) resolveTarget(parent context.Context, c *callState) {
	ctx, cancel := context.WithTimeout(parent, time.Second)
	defer cancel()
	var target struct {
		ServerId         uint
		ServerName       string
		Namespace        string
		UpstreamToolName string
	}
	result := r.db.WithContext(ctx).Table("mcp_tools t").Joins("JOIN mcp_servers s ON s.id=t.server_id AND s.deleted_at IS NULL").Select("s.id AS server_id,s.name AS server_name,s.namespace,t.name AS upstream_tool_name").Where("t.gateway_name=? AND t.deleted_at IS NULL", c.record.GatewayToolName).Limit(1).Scan(&target)
	if result.Error != nil {
		r.report("target_snapshot")
		return
	}
	if target.ServerId != 0 {
		c.record.ServerId = target.ServerId
		c.record.ServerName = target.ServerName
		c.record.Namespace = target.Namespace
		c.record.UpstreamToolName = target.UpstreamToolName
	}
}

// Metric dimensions come only from catalog snapshots; unknown client tool names
// stay in logs/traces and cannot create an unbounded series per invalid request.
func callAttributes(c *callState) []attribute.KeyValue {
	attrs := []attribute.KeyValue{
		attribute.Int("veken.mcp.server.id", int(c.record.ServerId)),
		attribute.String("veken.mcp.entry.type", entryType(c.record)),
	}
	if c.record.VirtualMCPId > 0 {
		attrs = append(attrs, attribute.Int("veken.mcp.virtual_mcp.id", int(c.record.VirtualMCPId)), attribute.String("veken.mcp.virtual_mcp.slug", c.record.VirtualMCPSlug))
	}
	if c.record.ServerId > 0 {
		attrs = append(attrs, attribute.String("gen_ai.tool.name", c.record.UpstreamToolName), attribute.String("veken.mcp.namespace", c.record.Namespace))
	}
	return attrs
}

func entryType(record model.ToolCallRecord) string {
	if record.VirtualMCPId > 0 {
		return "virtual"
	}
	return "unified"
}
func (r *Recorder) stage(ctx context.Context, c *callState, name, status string, elapsed time.Duration) {
	attrs := append(callAttributes(c), attribute.String("phase", name), attribute.String("status", status))
	r.telemetry.stageDuration.Record(context.WithoutCancel(ctx), elapsed.Seconds(), metric.WithAttributes(attrs...))
}

func (r *Recorder) CallID(ctx context.Context) string {
	if c, _ := ctx.Value(callKey{}).(*callState); c != nil {
		return c.record.CallId
	}
	return ""
}

// WithCallSummary collects the completed summary even when database recording is disabled.
// The caller reads summary only after Middleware has returned.
type callSummaryKey struct{}

func WithCallSummary(ctx context.Context, summary *model.ToolCallRow) context.Context {
	return context.WithValue(ctx, callSummaryKey{}, summary)
}
