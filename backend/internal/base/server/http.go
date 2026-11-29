package server

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/veken/veken-mcp-gateway/internal/base/infra"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"github.com/veken/veken-mcp-gateway/internal/observation"
	"github.com/veken/veken-mcp-gateway/internal/router"
	"github.com/veken/veken-mcp-gateway/internal/service"
	"go.opentelemetry.io/otel/attribute"
	"go.uber.org/zap"
)

type HttpServer struct {
	Sys         *infra.SysCfg
	Log         *zap.SugaredLogger
	apiV1Router *router.ApiV1Router
	toolSync    *service.ToolSyncScheduler
	mailer      *service.NotificationWorker
	health      *service.Health
	calls       *observation.Recorder
}

func NewHttpServer(sysCfg *infra.SysCfg, log *zap.SugaredLogger, apiV1Router *router.ApiV1Router, toolSync *service.ToolSyncScheduler, health *service.Health, calls *observation.Recorder, mailer *service.NotificationWorker) *HttpServer {
	return &HttpServer{Sys: sysCfg, Log: log, apiV1Router: apiV1Router, toolSync: toolSync, health: health, calls: calls, mailer: mailer}
}

func (hs *HttpServer) RegisterRoutes() *chi.Mux { return hs.apiV1Router.RegisterRoutes() }

func (hs *HttpServer) Run(startTime time.Time) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	listener, err := net.Listen("tcp", net.JoinHostPort(hs.Sys.HttpAddr, strconv.Itoa(hs.Sys.HttpPort)))
	if err != nil {
		return err
	}
	return hs.Serve(ctx, listener, startTime)
}

// Serve preserves the gateway's header limits and timeouts, without imposing a
// response deadline on Streamable HTTP. Errors return through main for cleanup.
func (hs *HttpServer) Serve(ctx context.Context, listener net.Listener, startTime time.Time) error {
	defer listener.Close()
	routes := hs.RegisterRoutes()
	if hs.Sys.PrintRoutes {
		logRegisteredRoutes(routes, hs.Log)
	}
	server := &http.Server{Handler: routes, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 64 << 10}
	// Stop and join background work before Wire closes the database and logger.
	workerCtx, stopWorker := context.WithCancel(ctx)
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		var workers sync.WaitGroup
		workers.Add(3)
		go func() { defer workers.Done(); hs.toolSync.Run(workerCtx) }()
		go func() { defer workers.Done(); hs.health.Run(workerCtx) }()
		go func() { defer workers.Done(); hs.mailer.Run(workerCtx) }()
		workers.Wait()
	}()
	defer func() { stopWorker(); <-workerDone }()
	result := make(chan error, 1)
	go func() { result <- server.Serve(listener) }()
	hs.Log.Infow("MCP Gateway ready", "address", listener.Addr().String(), "protocolVersion", model.ProtocolVersion, "startup", time.Since(startTime))
	hs.calls.Event(ctx, "gateway.started", false, attribute.String("service.version", infra.ApplicationVersion), attribute.String("mcp.protocol.version", model.ProtocolVersion), attribute.Int64("startup_ms", time.Since(startTime).Milliseconds()))
	defer hs.calls.Event(context.Background(), "gateway.stopped", false)
	select {
	case err := <-result:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			_ = server.Close()
			return err
		}
		return nil
	}
}

func logRegisteredRoutes(routes chi.Router, log *zap.SugaredLogger) {
	_ = chi.Walk(routes, func(method string, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		log.Infow("registered route", "method", method, "route", route)
		return nil
	})
}
