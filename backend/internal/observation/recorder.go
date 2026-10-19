package observation

import (
	"context"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/veken/veken-mcp-gateway/internal/base/infra"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Recorder struct {
	cfg         *infra.Cfg
	db          *gorm.DB
	runtime     *zap.SugaredLogger
	stdout      *zap.Logger
	telemetry   *telemetry
	ctx         context.Context
	cancel      context.CancelFunc
	mu          sync.Mutex
	closed      bool
	active      sync.WaitGroup
	failures    atomic.Uint64
	lastWarning atomic.Int64
}

func New(cfg *infra.Cfg, db *gorm.DB, runtime *zap.SugaredLogger) (*Recorder, func(), error) {
	ctx, cancel := context.WithCancel(context.Background())
	r := &Recorder{cfg: cfg, db: db, runtime: runtime, ctx: ctx, cancel: cancel}
	encoder := zap.NewProductionEncoderConfig()
	encoder.TimeKey = "timestamp"
	encoder.EncodeTime = func(t time.Time, enc zapcore.PrimitiveArrayEncoder) {
		enc.AppendString(t.UTC().Format(time.RFC3339Nano))
	}
	r.stdout = zap.New(zapcore.NewCore(zapcore.NewJSONEncoder(encoder), zapcore.Lock(zapcore.AddSync(stdoutWriter{report: r.report})), zap.InfoLevel))
	var err error
	r.telemetry, err = newTelemetry(cfg.Telemetry, r.report, r.reportDropped)
	if err != nil {
		cancel()
		return nil, nil, err
	}
	if err = r.observeDatabase(); err == nil {
		err = r.observeRuntime()
	}
	if err != nil {
		r.Close()
		return nil, nil, err
	}
	if cfg.ToolCallRecords.Enabled {
		initCtx, done := context.WithTimeout(ctx, 3*time.Second)
		now := time.Now().UTC()
		err = db.WithContext(initCtx).Model(&model.ToolCallRecord{}).Where("status = ?", "running").Updates(map[string]any{"status": "interrupted", "finished_at": now, "outcome_known": false, "error_type": "process_interrupted", "error_summary": "进程停止前未取得最终结果"}).Error
		done()
		if err != nil {
			r.Close()
			return nil, nil, err
		}
	}
	return r, r.Close, nil
}

// No sampling or dependency on the runtime logger's severity configuration.
type stdoutWriter struct{ report func(string) }

func (w stdoutWriter) Write(p []byte) (int, error) {
	n, err := os.Stdout.Write(p)
	if err != nil {
		w.report("stdout")
	}
	return n, err
}
func (r *Recorder) report(sink string) {
	r.failures.Add(1)
	if r.telemetry != nil {
		r.telemetry.failures.Add(context.Background(), 1, metric.WithAttributes(attribute.String("sink", sink)))
	}
	now := time.Now().Unix()
	old := r.lastWarning.Load()
	if now-old >= 30 && r.lastWarning.CompareAndSwap(old, now) {
		r.runtime.Warnw("tool call observation failed", "sink", sink, "failures", r.failures.Load())
	}
}
func (r *Recorder) reportDropped(signal string, count int64) {
	if r.telemetry != nil {
		r.telemetry.dropped.Add(context.Background(), count, metric.WithAttributes(attribute.String("signal", signal)))
	}
	r.report("otel_" + signal + "_queue")
}
func (r *Recorder) persist(parent context.Context, record *model.ToolCallRecord) {
	if !r.cfg.ToolCallRecords.Enabled {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), time.Second)
	defer cancel()
	if err := r.db.WithContext(ctx).Omit("id").Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "call_id"}}, UpdateAll: true}).Create(record).Error; err != nil {
		r.report("database")
	}
}
func (r *Recorder) Run(ctx context.Context) {
	if !r.cfg.ToolCallRecords.Enabled {
		return
	}
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			cleanCtx, cancel := context.WithTimeout(ctx, time.Second)
			err := r.db.WithContext(cleanCtx).Exec("DELETE FROM mcp_tool_call_records WHERE id IN (SELECT id FROM mcp_tool_call_records WHERE started_at < ? AND status <> 'running' ORDER BY id LIMIT 500)", now.UTC().AddDate(0, 0, -r.cfg.ToolCallRecords.RetentionDays)).Error
			cancel()
			if err != nil && ctx.Err() == nil {
				r.report("retention")
			}
		}
	}
}
func (r *Recorder) Close() {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return
	}
	r.closed = true
	r.cancel()
	r.mu.Unlock()
	done := make(chan struct{})
	go func() { r.active.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		r.report("shutdown")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if r.telemetry != nil {
		r.telemetry.shutdown(ctx)
	}
	_ = r.stdout.Sync()
}
