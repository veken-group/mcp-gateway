package observation

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

// HTTPRequests wraps the router, preserving streaming and optional writer interfaces.
// It records route templates, never URL queries, literal IDs, bodies or headers.
func (r *Recorder) HTTPRequests(next http.Handler) http.Handler {
	if !r.cfg.Telemetry.HTTPEnabled {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		started := time.Now()
		method := req.Method
		switch method {
		case "GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "HEAD", "CONNECT", "TRACE":
		default:
			method = "_OTHER"
		}
		ctx := propagation.TraceContext{}.Extract(req.Context(), propagation.HeaderCarrier(req.Header))
		ctx, span := r.telemetry.tracer.Start(ctx, method, trace.WithSpanKind(trace.SpanKindServer))
		wrapped := middleware.NewWrapResponseWriter(w, req.ProtoMajor)
		r.telemetry.httpActive.Add(ctx, 1, metric.WithAttributes(attribute.String("http.request.method", method)))
		defer func() {
			caught := recover()
			status := wrapped.Status()
			if status == 0 {
				status = http.StatusOK
			}
			if caught != nil {
				status = http.StatusInternalServerError
			}
			route := "unmatched"
			if rc := chi.RouteContext(req.Context()); rc != nil && rc.RoutePattern() != "" {
				route = rc.RoutePattern()
			}
			labels := []attribute.KeyValue{attribute.String("http.request.method", method), attribute.String("http.route", route), attribute.Int("http.response.status_code", status)}
			elapsed := time.Since(started)
			span.SetName(method + " " + route)
			span.SetAttributes(labels...)
			if status >= 500 {
				span.SetStatus(codes.Error, "HTTP "+strconv.Itoa(status))
			}
			clean := context.WithoutCancel(ctx)
			r.telemetry.httpDuration.Record(clean, elapsed.Seconds(), metric.WithAttributes(labels...))
			r.telemetry.httpActive.Add(clean, -1, metric.WithAttributes(attribute.String("http.request.method", method)))
			// Business tool logs already describe both MCP entry shapes. Access summaries
			// cover other routes; failures still log the requested virtual slug.
			suppress := route == "/mcp" || route == "/mcp/{slug}"
			if !suppress || status >= 400 {
				eventAttrs := append([]attribute.KeyValue{}, labels...)
				if route == "/mcp/{slug}" && status >= 400 {
					if slug := chi.URLParam(req, "slug"); slug != "" {
						eventAttrs = append(eventAttrs, attribute.String("veken.mcp.virtual_mcp.requested_slug", bounded(slug, 64)))
					}
				}
				r.Event(ctx, "http.request.completed", status >= 500, append(eventAttrs, attribute.Int64("duration_ms", elapsed.Milliseconds()), attribute.Int("response_bytes", wrapped.BytesWritten()))...)
			}
			span.End()
			if caught != nil {
				panic(caught)
			}
		}()
		next.ServeHTTP(wrapped, req.WithContext(ctx))
	})
}
