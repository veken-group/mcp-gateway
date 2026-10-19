package observation

import (
	"context"
	"runtime/metrics"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// Runtime collection is read-only and uses no sampling goroutine of its own.
func (r *Recorder) observeRuntime() error {
	if !r.cfg.Telemetry.RuntimeEnabled {
		return nil
	}
	meter := r.telemetry.meter
	heap, err := meter.Int64ObservableGauge("go.memory.used", metric.WithUnit("By"))
	if err != nil {
		return err
	}
	goroutines, err := meter.Int64ObservableGauge("go.goroutine.count")
	if err != nil {
		return err
	}
	gc, err := meter.Float64ObservableCounter("go.gc.pause.cpu.time", metric.WithUnit("s"))
	if err != nil {
		return err
	}
	cpu, err := meter.Float64ObservableCounter("go.cpu.time", metric.WithUnit("s"))
	if err != nil {
		return err
	}
	uptime, err := meter.Float64ObservableGauge("process.uptime", metric.WithUnit("s"))
	if err != nil {
		return err
	}
	pool, err := meter.Int64ObservableGauge("veken.db.pool.connections")
	if err != nil {
		return err
	}
	waits, err := meter.Int64ObservableCounter("veken.db.pool.waits")
	if err != nil {
		return err
	}
	waitTime, err := meter.Float64ObservableCounter("veken.db.pool.wait.duration", metric.WithUnit("s"))
	if err != nil {
		return err
	}
	sqlDB, err := r.db.DB()
	if err != nil {
		return err
	}
	started := time.Now()
	registration, err := meter.RegisterCallback(func(ctx context.Context, o metric.Observer) error {
		samples := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}, {Name: "/sched/goroutines:goroutines"}, {Name: "/cpu/classes/gc/pause:cpu-seconds"}, {Name: "/cpu/classes/total:cpu-seconds"}, {Name: "/cpu/classes/idle:cpu-seconds"}}
		metrics.Read(samples)
		o.ObserveInt64(heap, int64(samples[0].Value.Uint64()))
		o.ObserveInt64(goroutines, int64(samples[1].Value.Uint64()))
		o.ObserveFloat64(gc, samples[2].Value.Float64())
		o.ObserveFloat64(cpu, max(0, samples[3].Value.Float64()-samples[4].Value.Float64()))
		o.ObserveFloat64(uptime, time.Since(started).Seconds())
		s := sqlDB.Stats()
		o.ObserveInt64(pool, int64(s.InUse), metric.WithAttributes(attribute.String("state", "used")))
		o.ObserveInt64(pool, int64(s.Idle), metric.WithAttributes(attribute.String("state", "idle")))
		o.ObserveInt64(waits, s.WaitCount)
		o.ObserveFloat64(waitTime, s.WaitDuration.Seconds())
		return nil
	}, heap, goroutines, gc, cpu, uptime, pool, waits, waitTime)
	if err != nil {
		return err
	}
	r.telemetry.close = append(r.telemetry.close, func(context.Context) error { return registration.Unregister() })
	return nil
}
