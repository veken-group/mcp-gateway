package router

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/veken/veken-mcp-gateway/internal/enterprise"
	"github.com/veken/veken-mcp-gateway/internal/model"
)

// RegisterDataPlaneRoutes constructs the isolated MCP Data Plane router (default :18083).
// It exposes /healthz, employee APIs and /mcp/{slug} — zero admin APIs, zero Playground, zero unscoped /mcp.
func (router *ApiV1Router) RegisterDataPlaneRoutes() *chi.Mux {
	h := router.handler
	r := chi.NewRouter()
	r.Use(middleware.RequestID, router.calls.HTTPRequests, middleware.Recoverer)

	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		enterprise.WriteJSON(w, http.StatusOK, map[string]any{
			"status":           "ok",
			"plane":            "data",
			"enterprise_mode":  true,
			"protocol_version": model.ProtocolVersion,
		})
	})

	r.With(enterprise.RequireEmployeePlaneAuth(h.Service.EnterpriseAuth, "endpoints:read")).Get("/api/employee/endpoints", h.EmployeeEndpoints)
	r.With(enterprise.RequireEmployeePlaneAuth(h.Service.EnterpriseAuth, "approvals:create")).Post("/api/employee/approvals", h.CreateApproval)
	r.With(enterprise.RequireEmployeePlaneAuth(h.Service.EnterpriseAuth, "approvals:read:self")).Get("/api/employee/approvals/mine", h.MyApprovals)
	r.Route("/mcp/{slug}", func(r chi.Router) {
		r.Use(enterprise.RequireDataPlaneAuth(h.Service.EnterpriseAuth))
		r.Use(enterprise.VerifyMCPRequest(h.Service))
		r.Use(enterprise.SDKIdentity)
		r.Post("/", h.DataPlaneMCP)
		r.Get("/", h.DataPlaneMCP)
		r.Delete("/", h.DataPlaneMCP)
	})

	return r
}

// RegisterAdminPlaneRoutes constructs the isolated Control/Admin Plane router (default 127.0.0.1:18084).
// All routes except /healthz strictly require Admin Plane EdDSA JWT (aud=veken-mcp-gateway-admin, role=admin)
// plus X-Veken-Workload-Proof. Playground is disabled by default unless VEKEN_MCP_PLAYGROUND_ENABLED=true.
func (router *ApiV1Router) RegisterAdminPlaneRoutes() *chi.Mux {
	h := router.handler
	r := chi.NewRouter()
	r.Use(middleware.RequestID, router.calls.HTTPRequests, middleware.Recoverer)

	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		enterprise.WriteJSON(w, http.StatusOK, map[string]any{
			"status":          "ok",
			"plane":           "admin",
			"enterprise_mode": true,
		})
	})

	playgroundGate := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if !h.Service.EnterpriseCfg.PlaygroundEnabled {
				enterprise.WriteJSON(w, http.StatusForbidden, map[string]any{
					"success": false,
					"code":    "PLAYGROUND_DISABLED",
					"message": "Tool Playground is disabled in enterprise mode",
					"data":    nil,
				})
				return
			}
			next(w, r)
		}
	}

	mountUpstreamAdminV1 := func(r chi.Router) {
		r.Get("/permissions/{resource}", h.Permissions)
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
		r.Post("/tool-tests/execute", playgroundGate(h.ExecuteToolTest))
		r.Get("/tool-tests/tool", playgroundGate(h.TestToolDefinition))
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
		r.HandleFunc("/tasks/*", func(w http.ResponseWriter, r *http.Request) {
			enterprise.WriteJSON(w, http.StatusForbidden, map[string]string{"error": "TasksDisabled"})
		})
	}

	r.Group(func(r chi.Router) {
		r.Use(enterprise.RequireAdminPlaneAuth(h.Service.EnterpriseAuth))

		// Enterprise Admin Plane APIs (proxied from veken-ai-server /api/v1/admin/mcp/* -> /api/admin/*).
		r.Route("/api/admin", func(r chi.Router) {
			r.Route("/enterprise", func(r chi.Router) {
				r.Get("/approvals", h.AdminApprovals)
				r.Get("/approvals/{id}", h.ApprovalReview)
				r.Post("/approvals/{id}/decision", h.DecideApproval)
				r.Get("/audits", h.PolicyAudits)
				r.Get("/audits/summary", h.AuditSummary)
				r.Post("/simulate", h.Simulate)
				r.Get("/servers", h.EnterpriseServers)
				r.Post("/servers", h.EnterpriseRegisterServer)
				r.Put("/servers/{id}/enabled", h.EnterpriseEnableServer)
				r.Get("/tools", h.EnterpriseTools)
				r.Get("/policies", h.EnterprisePolicies)
				r.Put("/policies", h.EnterpriseUpsertPolicy)
				r.Put("/tools/{tool_id}/policy", h.EnterpriseUpsertPolicy)
			})
			r.Route("/v1", mountUpstreamAdminV1)
		})

		// Direct upstream admin path compatibility (still strictly gated by RequireAdminPlaneAuth).
		r.Route("/api/v1", mountUpstreamAdminV1)
	})

	return r
}
