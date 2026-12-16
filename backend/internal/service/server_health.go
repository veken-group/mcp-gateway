package service

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/veken/veken-mcp-gateway/internal/base/infra"
	"github.com/veken/veken-mcp-gateway/internal/mcpclient"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"github.com/veken/veken-mcp-gateway/internal/observation"
	"github.com/veken/veken-mcp-gateway/internal/openapi"
	"github.com/veken/veken-mcp-gateway/internal/repo"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

var (
	ErrHealthBusy        = errors.New("健康检查繁忙，请稍后重试")
	ErrHealthCooldown    = errors.New("检查过于频繁，请稍后重试")
	ErrHealthPaused      = errors.New("服务或健康监测已停用")
	ErrHealthUnavailable = errors.New("健康监测暂不可用，请稍后重试")
)

type healthPlan struct {
	generation uint64
	next       time.Time
	fallback   bool
	lastManual time.Time
}
type healthFlight struct {
	done       chan struct{}
	cancel     context.CancelFunc
	generation uint64
	result     *model.HealthView
	err        error
}
type Health struct {
	calls    *observation.Recorder
	repo     *repo.Gateway
	cfg      *infra.HealthCheckCfg
	syncCfg  *infra.ToolSyncCfg
	log      *zap.SugaredLogger
	sequence atomic.Uint64
	mu       sync.Mutex
	plans    map[uint]*healthPlan
	flights  map[uint]*healthFlight
	slots    chan struct{}
	ctx      context.Context
	cancel   context.CancelFunc
	closed   bool
	wg       sync.WaitGroup
	wake     chan struct{}
}

func NewHealth(r *repo.Gateway, cfg *infra.HealthCheckCfg, syncCfg *infra.ToolSyncCfg, log *zap.SugaredLogger, calls *observation.Recorder) *Health {
	ctx, cancel := context.WithCancel(context.Background())
	return &Health{
		repo: r, cfg: cfg, syncCfg: syncCfg, log: log, calls: calls,
		plans:   make(map[uint]*healthPlan),
		flights: make(map[uint]*healthFlight),
		slots:   make(chan struct{}, cfg.MaxConcurrency),
		ctx:     ctx, cancel: cancel, wake: make(chan struct{}, 1),
	}
}
func (h *Health) Notify() {
	select {
	case h.wake <- struct{}{}:
	default:
	}
}
func (h *Health) NextSequence() uint64 { return h.sequence.Add(1) }

func (h *Health) View(ctx context.Context, id uint) (*model.HealthView, error) {
	server, err := h.repo.Server(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	state, err := h.repo.HealthState(ctx, id)
	if err != nil {
		return nil, err
	}
	reason := h.repo.HealthReason(server, state, time.Now().UTC())
	status := state.Status
	if reason != "" {
		status = "unknown"
	}
	return &model.HealthView{
		ServerHealthState:      *state,
		HealthStatus:           status,
		HealthDisplayReason:    reason,
		RecoveryThreshold:      h.cfg.RecoveryThreshold,
		HealthyIntervalSeconds: int64(h.cfg.HealthyInterval / time.Second),
		SyncIntervalSeconds:    int64(h.syncCfg.Interval / time.Second),
	}, nil
}

func (h *Health) Check(ctx context.Context, id uint) (*model.HealthView, error) {
	flight, shared, err := h.start(ctx, id, true)
	if err != nil {
		return nil, err
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-flight.done:
		if flight.err != nil {
			return nil, flight.err
		}
		result := *flight.result
		result.Shared = shared
		return &result, nil
	}
}

func (h *Health) start(ctx context.Context, id uint, manual bool) (*healthFlight, bool, error) {
	server, err := h.repo.Server(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, ErrNotFound
	}
	if err != nil {
		return nil, false, err
	}
	if !h.cfg.Enabled || !server.Enabled || !server.HealthCheckEnabled {
		return nil, false, ErrHealthPaused
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, false, ErrHealthUnavailable
	}
	if f := h.flights[id]; f != nil {
		if f.generation != server.HealthGeneration {
			f.cancel()
			return nil, false, repo.ErrHealthSuperseded
		}
		return f, true, nil
	}
	plan := h.plans[id]
	if plan == nil || plan.generation != server.HealthGeneration {
		plan = &healthPlan{generation: server.HealthGeneration}
		h.plans[id] = plan
	}
	if !manual && plan.next.After(time.Now()) {
		return nil, false, nil
	}
	if manual && time.Since(plan.lastManual) < h.cfg.ManualCooldown {
		return nil, false, ErrHealthCooldown
	}
	select {
	case h.slots <- struct{}{}:
	default:
		return nil, false, ErrHealthBusy
	}
	if manual {
		plan.lastManual = time.Now()
	}
	runCtx, cancel := context.WithTimeout(h.ctx, h.cfg.Timeout)
	// Share trace context, while a disconnected manual caller cannot cancel a shared probe.
	runCtx = trace.ContextWithSpan(runCtx, trace.SpanFromContext(ctx))
	flight := &healthFlight{done: make(chan struct{}), cancel: cancel, generation: server.HealthGeneration}
	h.flights[id] = flight
	method := server.HealthCheckMethod
	if method == "auto" && plan.fallback {
		method = "list_tools"
	}
	sequence := h.NextSequence()
	h.wg.Add(1)
	go h.execute(runCtx, server, sequence, method, manual, flight)
	return flight, false, nil
}

func (h *Health) execute(ctx context.Context, server *model.Server, seq uint64, method string, manual bool, flight *healthFlight) {
	defer h.wg.Done()
	defer flight.cancel()
	started := time.Now()
	source := "scheduled"
	if manual {
		source = "manual"
	}
	ctx, op := h.calls.StartOperation(ctx, "health_check", server, source)
	probeCtx, probeSpan := h.calls.Phase(ctx, "mcp.upstream.probe")
	var actual, version string
	var probeErr error
	if server.TransportType == "openapi" {
		actual = "openapi_spec"
		_, version, probeErr = openapi.DiscoverTools(probeCtx, nil, server)
	} else {
		actual, version, probeErr = mcpclient.Probe(probeCtx, server, method)
	}
	observation.EndPhase(probeSpan, probeErr)
	// Parent cancellation means shutdown/config replacement; a probe deadline is failure.
	var persistErr error
	if h.ctx.Err() != nil || errors.Is(ctx.Err(), context.Canceled) {
		persistErr = repo.ErrHealthSuperseded
	} else {
		persistErr = h.Observe(context.WithoutCancel(ctx), server, seq, source, actual, version, started, probeErr)
	}
	if persistErr == nil {
		viewCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		flight.result, persistErr = h.View(viewCtx, server.Id)
		cancel()
		if flight.result != nil {
			flight.result.CheckOutcome = "success"
			if probeErr != nil {
				flight.result.CheckOutcome = "failure"
			}
		}
	}
	if errors.Is(persistErr, repo.ErrHealthSuperseded) && h.ctx.Err() == nil {
		readCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		flight.result, _ = h.View(readCtx, server.Id)
		cancel()
	}
	flight.err = persistErr
	outcomeErr := probeErr
	if persistErr != nil {
		outcomeErr = persistErr
	}
	attrs := []attribute.KeyValue{attribute.String("mcp.probe.method", actual), attribute.String("mcp.protocol.version", version)}
	if flight.result != nil {
		attrs = append(attrs, attribute.String("health.status", flight.result.HealthStatus))
	}
	op.End(outcomeErr, attrs...)
	if persistErr != nil && !errors.Is(persistErr, repo.ErrHealthSuperseded) {
		h.log.Errorw("health result persistence failed", "serverId", server.Id)
	}
	h.mu.Lock()
	if plan := h.plans[server.Id]; plan != nil && plan.generation == server.HealthGeneration {
		plan.next = time.Now().Add(h.cfg.RetryInitial)
		if flight.result != nil && flight.result.NextCheckAt != nil {
			plan.next = *flight.result.NextCheckAt
		}
		if probeErr == nil && actual == "list_tools" && server.HealthCheckMethod == "auto" {
			plan.fallback = true
		}
	}
	delete(h.flights, server.Id)
	<-h.slots
	close(flight.done)
	h.mu.Unlock()
}
