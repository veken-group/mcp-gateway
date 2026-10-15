package server

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/ronannnn/infra/cfg"
	infraHandler "github.com/ronannnn/infra/handler"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"github.com/veken/veken-mcp-gateway/internal/router"
	"go.uber.org/zap"
)

type HttpServer struct {
	infraHandler.BaseHttpServer
	apiV1Router *router.ApiV1Router
}

func NewHttpServer(sysCfg *cfg.Sys, log *zap.SugaredLogger, apiV1Router *router.ApiV1Router) *HttpServer {
	hs := &HttpServer{BaseHttpServer: infraHandler.BaseHttpServer{Sys: sysCfg, Log: log}, apiV1Router: apiV1Router}
	hs.HttpServerRunner.HttpServerBaseRunner = hs
	return hs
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
		hs.LogRegisteredRoutes(routes, hs.Log)
	}
	server := &http.Server{Handler: routes, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 64 << 10}
	result := make(chan error, 1)
	go func() { result <- server.Serve(listener) }()
	hs.Log.Infow("MCP Gateway ready", "address", listener.Addr().String(), "protocolVersion", model.ProtocolVersion, "startup", time.Since(startTime))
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
