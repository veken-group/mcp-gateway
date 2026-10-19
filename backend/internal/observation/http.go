package observation

import (
	"context"
	"crypto/rand"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/go-chi/chi/v5/middleware"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

type claimKey struct{}

// The SDK can reject header/name validation before its receiving middleware.
// Observe identifiable HTTP tool-call attempts without buffering/parsing the body.
func (r *Recorder) HTTP(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodPost || req.Header.Get("Mcp-Method") != "tools/call" {
			next.ServeHTTP(w, req)
			return
		}
		var claimed atomic.Bool
		started := time.Now()
		wrapped := middleware.NewWrapResponseWriter(w, req.ProtoMajor)
		next.ServeHTTP(wrapped, req.WithContext(context.WithValue(req.Context(), claimKey{}, &claimed)))
		if claimed.Load() || wrapped.Status() < 400 {
			return
		}
		r.mu.Lock()
		if r.closed {
			r.mu.Unlock()
			return
		}
		r.active.Add(1)
		r.mu.Unlock()
		defer r.active.Done()
		ctx := propagation.TraceContext{}.Extract(req.Context(), propagation.HeaderCarrier(req.Header))
		c := &callState{started: started, record: model.ToolCallRecord{ToolCallRow: model.ToolCallRow{CallId: rand.Text(), GatewayToolName: bounded(req.Header.Get("Mcp-Name"), 256), UserAgent: bounded(req.UserAgent(), 256), StartedAt: started.UTC(), Status: "running", Phase: "validate", ErrorType: "invalid_request"}}}
		if info, ok := VirtualMCPFromContext(ctx); ok {
			c.record.VirtualMCPId = info.Id
			c.record.VirtualMCPName = bounded(info.Name, 100)
			c.record.VirtualMCPSlug = bounded(info.Slug, 48)
		}
		if p := trace.SpanContextFromContext(ctx); p.IsValid() {
			c.record.TraceId = p.TraceID().String()
			c.record.ParentSpanId = p.SpanID().String()
		}
		ctx, span := r.telemetry.tracer.Start(ctx, "tools/call", trace.WithSpanKind(trace.SpanKindServer), trace.WithAttributes(attribute.String("mcp.method.name", "tools/call"), attribute.String("veken.mcp.call.id", c.record.CallId)))
		if sc := span.SpanContext(); sc.IsValid() && sc.SpanID().String() != c.record.ParentSpanId {
			c.record.TraceId = sc.TraceID().String()
			c.record.SpanId = sc.SpanID().String()
			c.record.TraceSampled = sc.IsSampled()
		}
		r.resolveTarget(ctx, c)
		r.finish(ctx, c, nil, errRejected, span)
	})
}
