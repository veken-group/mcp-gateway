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
		r.Get("/mcp/connection", func(w http.ResponseWriter, r *http.Request) {
			handler.Write(w, http.StatusOK, map[string]any{"data": map[string]any{"baseURL": router.webCfg.MCPBaseURL}})
		})
		r.Get("/search/settings", h.SearchSettings)
		r.Put("/search/settings", h.SearchSettings)
		r.Post("/search/settings/test", h.TestSearchProvider)
		r.Get("/search/entry", h.SearchEntry)
		r.Put("/search/entry", h.SearchEntry)
		r.Post("/search/entry/draft", h.SearchEntry)
		r.Post("/search/entry/publish", h.SearchEntry)
		r.Post("/search/index", h.SearchIndex)
		r.Post("/search/preview", h.SearchPreview)
		r.Get("/tools/{id}/search-index", h.ToolSearchIndex)
		r.Post("/tools/{id}/search-index", h.ToolSearchIndex)
		r.Get("/tools/{id}/enrichment", h.SearchProfile)
		r.Post("/tools/{id}/enrichment/draft", h.SearchProfile)
		r.Post("/tools/{id}/enrichment/publish", h.SearchProfile)
		r.Get("/notifications/settings", h.NotificationSettings)
		r.Put("/notifications/settings", h.NotificationSettings)
		r.Post("/notifications/records", h.NotificationRecords)
		r.Post("/notifications/alerts", h.NotificationRecords)
		for _, mode := range []string{"countlist", "list", "count"} {
			r.Post("/notifications/records/"+mode, h.NotificationCatalog)
			r.Post("/notifications/alerts/"+mode, h.AlertCatalog)
		}
		r.Get("/call-protection/defaults", h.CallProtectionDefaults)
		r.Post("/tool-tests/execute", h.ExecuteToolTest)
		r.Get("/tool-tests/tool", h.TestToolDefinition)
		r.Get("/tool-changes/{id}", h.ToolChange)
		r.Post("/tool-changes/countlist", h.Catalog)
		r.Post("/tool-changes/list", h.Catalog)
		r.Post("/tool-changes/count", h.Catalog)
		r.Post("/servers/{id}/publish-tools", h.PublishTools)
		for _, prefix := range []string{"/servers/{id}/monitor", "/virtual-mcps/{id}/monitor"} {
			r.Get(prefix, h.Monitor)
			r.Post(prefix+"/analysis", h.Monitor)
			r.Post(prefix+"/summary", h.Monitor)
			r.Post(prefix+"/tools", h.Monitor)
			r.Post(prefix+"/events", h.Monitor)
		}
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
		r.Post("/virtual-mcps/countlist", h.VirtualMCPs)
		r.Post("/virtual-mcps/list", h.VirtualMCPs)
		r.Post("/virtual-mcps/count", h.VirtualMCPs)
		r.Get("/virtual-mcps", h.ListVirtualMCPs)
		r.Get("/virtual-mcps/options", h.VirtualMCPOptions)
		r.Post("/virtual-mcps/preview", h.PreviewVirtualMCP)
		r.Post("/virtual-mcps", h.SaveVirtualMCP)
		r.Put("/virtual-mcps", h.SaveVirtualMCP)
		r.Put("/virtual-mcps/{id}", h.SaveVirtualMCP)
		r.Delete("/virtual-mcps/{id}", h.DeleteVirtualMCP)
		r.Post("/virtual-mcps/batch-delete", h.BatchDeleteVirtualMCP)
		r.Get("/virtual-mcps/{id}", h.VirtualMCPDetail)
		r.Put("/virtual-mcps/{id}/enabled", h.EnableVirtualMCP)
		r.Patch("/virtual-mcps/{id}/enabled", h.EnableVirtualMCP)
		r.Post("/virtual-mcps/{id}/tools/countlist", h.VirtualMCPTools)
		r.Post("/virtual-mcps/{id}/tools/list", h.VirtualMCPTools)
		r.Post("/virtual-mcps/{id}/tools/count", h.VirtualMCPTools)
	})
	r.HandleFunc("/mcp", h.MCP)
	r.HandleFunc("/mcp/{slug}", h.NamedMCP)
	r.HandleFunc("/mcp/servers/{id}", h.ServerMCP)
	if staticDir != "" {
		r.Handle("/*", http.FileServer(http.Dir(staticDir)))
	}
	return r
}
