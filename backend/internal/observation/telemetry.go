package observation

import (
	"context"
	"crypto/rand"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/go-logr/logr"
	"github.com/veken/veken-mcp-gateway/internal/base/infra"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploggrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/log"
	"go.opentelemetry.io/otel/metric"
	metricnoop "go.opentelemetry.io/otel/metric/noop"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
	tracenoop "go.opentelemetry.io/otel/trace/noop"
)

type telemetry struct {
	meter             metric.Meter
	tracer            trace.Tracer
	logger            log.Logger
	calls             metric.Int64Counter
	checks            metric.Int64Counter
	duration          metric.Float64Histogram
	failures          metric.Int64Counter
	dropped           metric.Int64Counter
	inflight          metric.Int64UpDownCounter
	stageDuration     metric.Float64Histogram
	operations        metric.Int64Counter
	healthChanges     metric.Int64Counter
	recoveryDuration  metric.Float64Histogram
	syncChanges       metric.Int64Counter
	operationDuration metric.Float64Histogram
	httpDuration      metric.Float64Histogram
	httpActive        metric.Int64UpDownCounter
	dbDuration        metric.Float64Histogram
	close             []func(context.Context) error
	flush             map[string]func(context.Context) error
}

func protocol(cfg infra.TelemetryCfg, signal string) (string, error) {
	value := signalConfig(cfg, signal).Protocol
	if value == "" {
		value = cfg.Protocol
	}
	if value == "" {
		value = os.Getenv("OTEL_EXPORTER_OTLP_" + signal + "_PROTOCOL")
	}
	if value == "" {
		value = os.Getenv("OTEL_EXPORTER_OTLP_PROTOCOL")
	}
	if value == "" {
		value = "http/protobuf"
	}
	if value != "grpc" && value != "http/protobuf" {
		return "", fmt.Errorf("unsupported OTLP %s protocol: %s", signal, value)
	}
	return value, nil
}
func sampler(cfg infra.TelemetryCfg) (sdktrace.Sampler, error) {
	name := cfg.Sampler
	if name == "" {
		name = os.Getenv("OTEL_TRACES_SAMPLER")
	}
	if name == "" {
		name = "parentbased_always_on"
	}
	ratio := 1.0
	if name == "traceidratio" || name == "parentbased_traceidratio" {
		var err error
		if cfg.SamplerArg != nil {
			ratio = *cfg.SamplerArg
		} else if arg := os.Getenv("OTEL_TRACES_SAMPLER_ARG"); arg != "" {
			ratio, err = strconv.ParseFloat(arg, 64)
		}
		if err != nil || math.IsNaN(ratio) || math.IsInf(ratio, 0) || ratio < 0 || ratio > 1 {
			return nil, fmt.Errorf("telemetry sampler ratio must be between 0 and 1")
		}
	}
	switch name {
	case "always_on":
		return sdktrace.AlwaysSample(), nil
	case "always_off":
		return sdktrace.NeverSample(), nil
	case "traceidratio":
		return sdktrace.TraceIDRatioBased(ratio), nil
	case "parentbased_traceidratio":
		return sdktrace.ParentBased(sdktrace.TraceIDRatioBased(ratio)), nil
	case "parentbased_always_on":
		return sdktrace.ParentBased(sdktrace.AlwaysSample()), nil
	case "parentbased_always_off":
		return sdktrace.ParentBased(sdktrace.NeverSample()), nil
	default:
		return nil, fmt.Errorf("unsupported OTEL_TRACES_SAMPLER: %s", name)
	}
}
func newTelemetry(cfg infra.TelemetryCfg, report func(string), dropped func(string, int64)) (_ *telemetry, err error) {
	t := &telemetry{tracer: tracenoop.NewTracerProvider().Tracer("veken/mcp"), flush: make(map[string]func(context.Context) error)}
	meter := metricnoop.NewMeterProvider().Meter("veken/mcp")
	defer func() {
		if err != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			t.shutdown(ctx)
		}
	}()
	if cfg.Enabled && !strings.EqualFold(os.Getenv("OTEL_SDK_DISABLED"), "true") {
		otel.SetLogger(logr.New(&diagnostics{report: report, dropped: dropped}))
		otel.SetErrorHandler(otel.ErrorHandlerFunc(func(error) { report("otel_export") }))
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		name := cfg.ServiceName
		if name == "" {
			name = os.Getenv("OTEL_SERVICE_NAME")
		}
		attrs := make([]attribute.KeyValue, 0, len(cfg.ResourceAttributes)+1)
		for key, value := range cfg.ResourceAttributes {
			attrs = append(attrs, attribute.String(key, value))
		}
		attrs = append(attrs, attribute.String("service.name", name))
		res, e := resource.New(ctx, resource.WithAttributes(attribute.String("service.instance.id", rand.Text()), attribute.String("service.version", infra.ApplicationVersion)), resource.WithFromEnv(), resource.WithTelemetrySDK(), resource.WithAttributes(attrs...))
		if e != nil {
			return nil, e
		}
		if cfg.TracesEnabled {
			p, e := protocol(cfg, "TRACES")
			if e != nil {
				return nil, e
			}
			var exporter sdktrace.SpanExporter
			if p == "grpc" {
				exporter, e = otlptracegrpc.New(ctx, exporterOptions(cfg, "TRACES", p, otlptracegrpc.WithEndpointURL, otlptracegrpc.WithHeaders)...)
			} else {
				exporter, e = otlptracehttp.New(ctx, exporterOptions(cfg, "TRACES", p, otlptracehttp.WithEndpointURL, otlptracehttp.WithHeaders)...)
			}
			if e != nil {
				return nil, e
			}
			sample, e := sampler(cfg)
			if e != nil {
				_ = exporter.Shutdown(ctx)
				return nil, e
			}
			provider := sdktrace.NewTracerProvider(sdktrace.WithResource(res), sdktrace.WithSampler(sample), sdktrace.WithBatcher(exporter, sdktrace.WithMaxQueueSize(2048), sdktrace.WithExportTimeout(3*time.Second)))
			t.tracer = provider.Tracer("veken/mcp")
			t.flush["traces"] = provider.ForceFlush
			t.close = append(t.close, provider.Shutdown)
		}
		if cfg.MetricsEnabled {
			p, e := protocol(cfg, "METRICS")
			if e != nil {
				return nil, e
			}
			var exporter sdkmetric.Exporter
			if p == "grpc" {
				exporter, e = otlpmetricgrpc.New(ctx, exporterOptions(cfg, "METRICS", p, otlpmetricgrpc.WithEndpointURL, otlpmetricgrpc.WithHeaders)...)
			} else {
				exporter, e = otlpmetrichttp.New(ctx, exporterOptions(cfg, "METRICS", p, otlpmetrichttp.WithEndpointURL, otlpmetrichttp.WithHeaders)...)
			}
			if e != nil {
				return nil, e
			}
			provider := sdkmetric.NewMeterProvider(sdkmetric.WithResource(res), sdkmetric.WithReader(sdkmetric.NewPeriodicReader(exporter, sdkmetric.WithTimeout(3*time.Second))))
			meter = provider.Meter("veken/mcp")
			t.flush["metrics"] = provider.ForceFlush
			t.close = append(t.close, provider.Shutdown)
		}
		if cfg.LogsEnabled {
			p, e := protocol(cfg, "LOGS")
			if e != nil {
				return nil, e
			}
			var exporter sdklog.Exporter
			if p == "grpc" {
				exporter, e = otlploggrpc.New(ctx, exporterOptions(cfg, "LOGS", p, otlploggrpc.WithEndpointURL, otlploggrpc.WithHeaders)...)
			} else {
				exporter, e = otlploghttp.New(ctx, exporterOptions(cfg, "LOGS", p, otlploghttp.WithEndpointURL, otlploghttp.WithHeaders)...)
			}
			if e != nil {
				return nil, e
			}
			provider := sdklog.NewLoggerProvider(sdklog.WithResource(res), sdklog.WithProcessor(sdklog.NewBatchProcessor(exporter, sdklog.WithMaxQueueSize(2048), sdklog.WithExportTimeout(3*time.Second))))
			t.logger = provider.Logger("veken/mcp")
			t.flush["logs"] = provider.ForceFlush
			t.close = append(t.close, provider.Shutdown)
		}
	}
	t.initMetrics(meter)
	return t, nil
}

func (t *telemetry) initMetrics(meter metric.Meter) {
	t.meter = meter
	latency := metric.WithExplicitBucketBoundaries(.005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10, 20, 30, 60)
	t.inflight, _ = meter.Int64UpDownCounter("veken.mcp.tool.active", metric.WithDescription("In-flight business tool calls"))
	t.stageDuration, _ = meter.Float64Histogram("veken.mcp.tool.stage.duration", metric.WithUnit("s"), latency)
	t.operations, _ = meter.Int64Counter("veken.mcp.server.operations")
	t.healthChanges, _ = meter.Int64Counter("veken.mcp.server.health.transitions")
	t.recoveryDuration, _ = meter.Float64Histogram("veken.mcp.server.recovery.duration", metric.WithUnit("s"), metric.WithExplicitBucketBoundaries(15, 30, 60, 300, 900, 1800, 3600, 10800, 21600, 43200, 86400))
	t.syncChanges, _ = meter.Int64Counter("veken.mcp.sync.tool.changes")
	t.operationDuration, _ = meter.Float64Histogram("veken.mcp.server.operation.duration", metric.WithUnit("s"), latency)
	t.httpDuration, _ = meter.Float64Histogram("http.server.request.duration", metric.WithUnit("s"), latency)
	t.httpActive, _ = meter.Int64UpDownCounter("http.server.active_requests")
	t.dbDuration, _ = meter.Float64Histogram("db.client.operation.duration", metric.WithUnit("s"), latency)
	t.calls, _ = meter.Int64Counter("veken.mcp.tool.calls", metric.WithDescription("Completed business tool calls"))
	t.checks, _ = meter.Int64Counter("veken.mcp.telemetry.checks", metric.WithDescription("Explicit telemetry connectivity checks"))
	t.duration, _ = meter.Float64Histogram("mcp.server.operation.duration", metric.WithUnit("s"), latency)
	t.failures, _ = meter.Int64Counter("veken.mcp.observation.failures")
	t.dropped, _ = meter.Int64Counter("veken.mcp.observation.dropped")
}
func (t *telemetry) shutdown(ctx context.Context) {
	for i := len(t.close) - 1; i >= 0; i-- {
		_ = t.close[i](ctx)
	}
}
