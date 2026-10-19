package mcpclient

import (
	"context"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"
)

type tracerKey struct{}

// WithTracer avoids a global provider and keeps telemetry optional for clients.
func WithTracer(ctx context.Context, tracer trace.Tracer) context.Context {
	return context.WithValue(ctx, tracerKey{}, tracer)
}
func startProtocol(ctx context.Context, method string) (context.Context, trace.Span) {
	tracer, ok := ctx.Value(tracerKey{}).(trace.Tracer)
	if !ok {
		tracer = noop.NewTracerProvider().Tracer("veken/mcp/client")
	}
	return tracer.Start(ctx, method, trace.WithSpanKind(trace.SpanKindClient), trace.WithAttributes(attribute.String("mcp.method.name", method)))
}
func endProtocol(span trace.Span, err error) {
	if err != nil {
		span.SetStatus(codes.Error, "Upstream protocol operation failed")
		span.SetAttributes(attribute.String("error.type", "upstream_protocol"))
	}
	span.End()
}
