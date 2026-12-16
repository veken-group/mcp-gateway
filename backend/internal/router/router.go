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
	r.Get("/.well-known/oauth-protected-resource", h.ProtectedResourceMetadata)
	r.Get("/.well-known/oauth-protected-resource/*", h.ProtectedResourceMetadata)
	r.Route("/api/v1", func(r chi.Router) {
		r.Get("/permissions/{resource}", h.Permissions)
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
		r.Post("/notifications/records/query", h.NotificationCatalogQuery)
		r.Get("/notifications/records/query-metadata", h.NotificationCatalogMetadata)
		r.Post("/notifications/records/export/all", h.NotificationCatalogExport)
		r.Post("/notifications/alerts/query", h.AlertCatalogQuery)
		r.Get("/notifications/alerts/query-metadata", h.AlertCatalogMetadata)
		r.Post("/notifications/alerts/export/all", h.AlertCatalogExport)
		r.Get("/call-protection/defaults", h.CallProtectionDefaults)
		r.Post("/tool-tests/execute", h.ExecuteToolTest)
		r.Get("/tool-tests/tool", h.TestToolDefinition)
		r.Get("/tool-changes/{id}", h.ToolChange)
		r.Post("/tool-changes/query", h.ToolChangesQuery)
		r.Get("/tool-changes/query-metadata", h.ToolChangesMetadata)
		r.Post("/tool-changes/export/all", h.ToolChangesExport)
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
		r.Post("/servers/query", h.ServersQuery)
		r.Get("/servers/query-metadata", h.ServersMetadata)
		r.Post("/servers/export/all", h.ServersExport)
		r.Post("/servers/batch-delete", h.BatchDelete)
		r.Post("/tools/query", h.ToolsQuery)
		r.Get("/tools/query-metadata", h.ToolsMetadata)
		r.Post("/tools/export/all", h.ToolsExport)
		r.Post("/sync-records/query", h.SyncRecordsQuery)
		r.Get("/sync-records/query-metadata", h.SyncRecordsMetadata)
		r.Post("/sync-records/export/all", h.SyncRecordsExport)
		r.Get("/servers", h.ListServers)
		r.Post("/servers", h.Save)
		r.Post("/servers/test", h.Test)
		r.Put("/servers/{id}", h.Save)
		r.Delete("/servers/{id}", h.Delete)
		r.Post("/servers/{id}/sync", h.Sync)
		r.Get("/servers/{id}/health", h.HealthView)
		r.Post("/servers/{id}/health-check", h.HealthCheck)
		r.Post("/tool-call-records/query", h.ToolCallsQuery)
		r.Get("/tool-call-records/query-metadata", h.ToolCallsMetadata)
		r.Post("/tool-call-records/export/all", h.ToolCallsExport)
		r.Get("/tool-call-records/{id}", h.ToolCallDetail)
		r.Post("/health-events/query", h.HealthEventsQuery)
		r.Get("/health-events/query-metadata", h.HealthEventsMetadata)
		r.Post("/health-events/export/all", h.HealthEventsExport)
		r.Patch("/servers/{id}/enabled", h.Enable)
		r.Put("/servers/{id}/enabled", h.Enable)
		r.Get("/tools", h.Tools)
		r.Patch("/tools/{id}/enabled", h.Enable)
		r.Put("/tools/{id}/enabled", h.Enable)
		r.Post("/virtual-mcps/query", h.VirtualMCPsQuery)
		r.Get("/virtual-mcps/query-metadata", h.VirtualMCPsMetadata)
		r.Post("/virtual-mcps/export/all", h.VirtualMCPsExport)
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
		r.Post("/virtual-mcps/{id}/tools/query", h.VirtualMCPToolsQuery)
		r.Get("/virtual-mcps/{id}/tools/query-metadata", h.VirtualMCPToolsMetadata)
		r.Post("/virtual-mcps/{id}/tools/export/all", h.VirtualMCPToolsExport)
		r.Post("/api-keys/query", h.APIKeysQuery)
		r.Get("/api-keys/query-metadata", h.APIKeysMetadata)
		r.Post("/api-keys/export/all", h.APIKeysExport)
		r.Post("/api-keys", h.SaveAPIKey)
		r.Put("/api-keys", h.SaveAPIKey)
		r.Put("/api-keys/{id}", h.SaveAPIKey)
		r.Delete("/api-keys/{id}", h.DeleteAPIKey)
		r.Post("/api-keys/batch-delete", h.BatchDeleteAPIKeys)
		r.Put("/api-keys/{id}/enabled", h.EnableAPIKey)
		r.Patch("/api-keys/{id}/enabled", h.EnableAPIKey)
		r.Post("/access-policies/query", h.AccessPoliciesQuery)
		r.Get("/access-policies/query-metadata", h.AccessPoliciesMetadata)
		r.Post("/access-policies/export/all", h.AccessPoliciesExport)
		r.Post("/access-policies/validate", h.ValidateAccessPolicy)
		r.Post("/access-policies", h.SaveAccessPolicy)
		r.Put("/access-policies", h.SaveAccessPolicy)
		r.Put("/access-policies/{id}", h.SaveAccessPolicy)
		r.Delete("/access-policies/{id}", h.DeleteAccessPolicy)
		r.Post("/access-policies/batch-delete", h.BatchDeleteAccessPolicies)
		r.Put("/access-policies/{id}/enabled", h.EnableAccessPolicy)
		r.Patch("/access-policies/{id}/enabled", h.EnableAccessPolicy)
		r.Post("/openapi/preview", h.OpenAPIPreview)
		r.Post("/tasks/query", h.TasksQuery)
		r.Get("/tasks/query-metadata", h.TasksMetadata)
		r.Post("/tasks/export/all", h.TasksExport)
		r.Post("/tasks/{taskId}/cancel", h.CancelTask)
	})
	r.HandleFunc("/mcp", h.RequireMCPAuth(h.MCP))
	r.HandleFunc("/mcp/{slug}", h.RequireMCPAuth(h.NamedMCP))
	r.HandleFunc("/mcp/servers/{id}", h.RequireMCPAuth(h.ServerMCP))
	if staticDir != "" {
		r.Handle("/*", http.FileServer(http.Dir(staticDir)))
	}
	return r
}
