package router

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/veken/veken-mcp-gateway/internal/base/infra"
	"github.com/veken/veken-mcp-gateway/internal/handler"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"github.com/veken/veken-mcp-gateway/internal/observation"
)

type ApiV1Router struct {
	handler *handler.Gateway
	webCfg  *infra.WebCfg
	calls   *observation.Recorder
}

func NewApiV1Router(h *handler.Gateway, config *infra.WebCfg, calls *observation.Recorder) *ApiV1Router {
	return &ApiV1Router{handler: h, webCfg: config, calls: calls}
}

func (router *ApiV1Router) RegisterRoutes() *chi.Mux {
	h, staticDir := router.handler, router.webCfg.StaticDir
	r := chi.NewRouter()
	r.Use(middleware.RequestID, router.calls.HTTPRequests, middleware.Recoverer)
	protection := http.NewCrossOriginProtection()
	r.Use(protection.Handler)
	r.Get("/api/health", func(w http.ResponseWriter, r *http.Request) {
		handler.Write(w, 200, map[string]any{"data": map[string]any{"status": "ok", "protocolVersion": model.ProtocolVersion}})
	})
	r.Route("/api/v1", func(r chi.Router) {
		r.Post("/analysis", h.Analysis)
		r.Get("/analysis/options", h.AnalysisOptions)
		r.Put("/servers", h.Save)
		r.Post("/servers/list", h.Catalog)
		r.Post("/servers/countlist", h.Catalog)
		r.Post("/servers/count", h.Catalog)
		r.Post("/servers/batch-delete", h.BatchDelete)
		r.Post("/tools/list", h.Catalog)
		r.Post("/tools/countlist", h.Catalog)
		r.Post("/tools/count", h.Catalog)
		r.Post("/sync-records/list", h.Catalog)
		r.Post("/sync-records/countlist", h.Catalog)
		r.Post("/sync-records/count", h.Catalog)
		r.Get("/servers", h.ListServers)
		r.Post("/servers", h.Save)
		r.Post("/servers/test", h.Test)
		r.Put("/servers/{id}", h.Save)
		r.Delete("/servers/{id}", h.Delete)
		r.Post("/servers/{id}/sync", h.Sync)
		r.Get("/servers/{id}/health", h.HealthView)
		r.Post("/servers/{id}/health-check", h.HealthCheck)
		r.Post("/tool-call-records/countlist", h.ToolCalls)
		r.Post("/tool-call-records/list", h.ToolCalls)
		r.Post("/tool-call-records/count", h.ToolCalls)
		r.Get("/tool-call-records/{id}", h.ToolCallDetail)
		r.Post("/health-events/countlist", h.HealthEvents)
		r.Post("/health-events/list", h.HealthEvents)
		r.Post("/health-events/count", h.HealthEvents)
		r.Patch("/servers/{id}/enabled", h.Enable)
		r.Put("/servers/{id}/enabled", h.Enable)
		r.Get("/tools", h.Tools)
		r.Patch("/tools/{id}/enabled", h.Enable)
		r.Put("/tools/{id}/enabled", h.Enable)
	})
	r.HandleFunc("/mcp", h.MCP)
	if staticDir != "" {
		r.Handle("/*", http.FileServer(http.Dir(staticDir)))
	}
	return r
}
