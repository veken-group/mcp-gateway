package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/veken/veken-mcp-gateway/internal/enterprise"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"github.com/veken/veken-mcp-gateway/internal/service"
)

func writeEnterpriseOK(w http.ResponseWriter, data any) {
	enterprise.WriteJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"code":    "OK",
		"message": "",
		"data":    data,
	})
}

func writeEnterpriseErr(w http.ResponseWriter, status int, code, message string) {
	enterprise.WriteJSON(w, status, map[string]any{
		"success": false,
		"code":    code,
		"message": message,
		"data":    nil,
	})
}

// DataPlaneMCP serves /mcp/{slug} on the isolated Data Plane listener.
func (h *Gateway) DataPlaneMCP(w http.ResponseWriter, r *http.Request) {
	slug := strings.TrimSpace(chi.URLParam(r, "slug"))
	if h.Service.EnterpriseCfg.ReservedSlug(slug) {
		if slug != h.Service.EnterpriseCfg.PolicySlug() || h.Service.BuiltinPolicyMCP == nil {
			http.NotFound(w, r)
			return
		}
		h.Service.BuiltinPolicyMCP.ServeHTTP(w, r)
		return
	}
	h.NamedMCP(w, r)
}

// EnterpriseServers handles GET /api/admin/enterprise/servers.
func (h *Gateway) EnterpriseServers(w http.ResponseWriter, r *http.Request) {
	servers, err := h.Service.Repo.ListServers(r.Context())
	if err != nil {
		writeEnterpriseErr(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	tools, err := h.Service.Repo.Tools(r.Context(), false)
	if err != nil {
		writeEnterpriseErr(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	policies, err := h.Service.EnterprisePolicies.ListPolicies(r.Context())
	if err != nil {
		writeEnterpriseErr(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	polByID := make(map[string]enterprise.EnterpriseToolPolicy, len(policies))
	for _, pol := range policies {
		polByID[pol.ToolID] = pol
	}

	items := make([]map[string]any, 0, len(servers)+1)
	if h.Service.EnterpriseCfg.IsBuiltinPolicyEnabled() {
		builtinTools := enterprise.BuiltinTools()
		approvedCount := 0
		for _, bt := range builtinTools {
			if pol, ok := polByID[enterprise.MakeToolID(h.Service.EnterpriseCfg.PolicySlug(), bt.GatewayName)]; ok && pol.Approved {
				approvedCount++
			}
		}
		items = append(items, map[string]any{
			"id":                  "builtin:" + h.Service.EnterpriseCfg.PolicySlug(),
			"server_id":           0,
			"slug":                h.Service.EnterpriseCfg.PolicySlug(),
			"name":                "Sample handbook and help desk",
			"namespace":           h.Service.EnterpriseCfg.PolicySlug(),
			"url":                 "builtin://" + h.Service.EnterpriseCfg.PolicySlug(),
			"transport_type":      "streamable_http",
			"credential_mode":     string(enterprise.CredSharedService),
			"enabled":             true,
			"built_in":            true,
			"status":              "healthy",
			"tool_count":          len(builtinTools),
			"approved_tool_count": approvedCount,
		})
	}

	toolCountByServer := map[uint]int{}
	approvedByServer := map[uint]int{}
	nsByServer := map[uint]string{}
	for _, s := range servers {
		if s.Namespace != nil {
			nsByServer[s.Id] = strings.TrimPrefix(s.EntryPath(), "/mcp/")
		}
	}
	for _, t := range tools {
		toolCountByServer[t.ServerId]++
		ns := nsByServer[t.ServerId]
		if pol, ok := polByID[enterprise.MakeToolID(ns, t.GatewayName)]; ok && pol.Approved {
			approvedByServer[t.ServerId]++
		}
	}

	for _, s := range servers {
		ns := ""
		if s.Namespace != nil {
			ns = *s.Namespace
		}
		slug := ns
		if s.MCPAlias != nil && *s.MCPAlias != "" {
			slug = *s.MCPAlias
		}
		name := ""
		if s.Name != nil {
			name = *s.Name
		}
		u := ""
		if s.URL != nil {
			u = *s.URL
		}
		items = append(items, map[string]any{
			"id":                  strconv.FormatUint(uint64(s.Id), 10),
			"server_id":           s.Id,
			"slug":                slug,
			"name":                name,
			"namespace":           ns,
			"url":                 u,
			"transport_type":      s.TransportType,
			"credential_mode":     string(enterprise.CredSharedService),
			"enabled":             s.Enabled,
			"built_in":            false,
			"status":              s.Status,
			"tool_count":          toolCountByServer[s.Id],
			"approved_tool_count": approvedByServer[s.Id],
		})
	}

	writeEnterpriseOK(w, map[string]any{"items": items})
}

// EnterpriseRegisterServer handles POST /api/admin/enterprise/servers with SSRF validation.
func (h *Gateway) EnterpriseRegisterServer(w http.ResponseWriter, r *http.Request) {
	var in model.ServerInput
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	if err := dec.Decode(&in); err != nil {
		writeEnterpriseErr(w, http.StatusBadRequest, "BAD_REQUEST", "invalid server payload")
		return
	}
	saved, err := h.Service.Save(r.Context(), 0, in)
	if err != nil {
		var ve service.ValidationError
		if errors.As(err, &ve) {
			writeEnterpriseErr(w, http.StatusBadRequest, "VALIDATION_ERROR", ve.Error())
			return
		}
		if errors.Is(err, service.ErrConflict) {
			writeEnterpriseErr(w, http.StatusConflict, "CONFLICT", err.Error())
			return
		}
		writeEnterpriseErr(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeEnterpriseOK(w, map[string]any{"server": saved})
}

// EnterpriseEnableServer handles PUT /api/admin/enterprise/servers/{id}/enabled.
func (h *Gateway) EnterpriseEnableServer(w http.ResponseWriter, r *http.Request) {
	rawID := chi.URLParam(r, "id")
	parsed, err := strconv.ParseUint(rawID, 10, 32)
	if err != nil || parsed == 0 {
		writeEnterpriseErr(w, http.StatusBadRequest, "BAD_REQUEST", "invalid server id")
		return
	}
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil || body.Enabled == nil {
		writeEnterpriseErr(w, http.StatusBadRequest, "BAD_REQUEST", "missing enabled boolean field")
		return
	}
	if err := h.Service.Enable(r.Context(), uint(parsed), *body.Enabled, false); err != nil {
		if errors.Is(err, service.ErrNotFound) {
			writeEnterpriseErr(w, http.StatusNotFound, "NOT_FOUND", err.Error())
			return
		}
		writeEnterpriseErr(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeEnterpriseOK(w, map[string]any{"server_id": uint(parsed), "enabled": *body.Enabled})
}

// EnterpriseTools handles GET /api/admin/enterprise/tools (optional ?slug=&server_id=).
func (h *Gateway) EnterpriseTools(w http.ResponseWriter, r *http.Request) {
	filterSlug := strings.TrimSpace(r.URL.Query().Get("slug"))
	filterServerID := strings.TrimSpace(r.URL.Query().Get("server_id"))

	servers, err := h.Service.Repo.ListServers(r.Context())
	if err != nil {
		writeEnterpriseErr(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	tools, err := h.Service.Repo.Tools(r.Context(), false)
	if err != nil {
		writeEnterpriseErr(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	policies, err := h.Service.EnterprisePolicies.ListPolicies(r.Context())
	if err != nil {
		writeEnterpriseErr(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	polByID := make(map[string]enterprise.EnterpriseToolPolicy, len(policies))
	for _, pol := range policies {
		polByID[pol.ToolID] = pol
	}

	items := []map[string]any{}
	currentVersion := h.Service.EnterprisePolicies.CurrentPolicyVersion()
	if h.Service.EnterpriseCfg.IsBuiltinPolicyEnabled() && (filterSlug == "" || filterSlug == h.Service.EnterpriseCfg.PolicySlug()) && (filterServerID == "" || filterServerID == "0") {
		for _, bt := range enterprise.BuiltinTools() {
			var desc struct{ Description string }
			_ = json.Unmarshal([]byte(bt.Definition), &desc)
			toolID := enterprise.MakeToolID(h.Service.EnterpriseCfg.PolicySlug(), bt.GatewayName)
			pol, hasPol := polByID[toolID]
			items = append(items, formatEnterpriseToolRow(toolID, h.Service.EnterpriseCfg.PolicySlug(), h.Service.EnterpriseCfg.PolicySlug(), bt.Name, bt.GatewayName, desc.Description, true, true, pol, hasPol, currentVersion))
		}
	}

	serverByID := make(map[uint]model.Server, len(servers))
	for _, s := range servers {
		serverByID[s.Id] = s
	}
	for _, t := range tools {
		srv, ok := serverByID[t.ServerId]
		if !ok {
			continue
		}
		ns := ""
		if srv.Namespace != nil {
			ns = *srv.Namespace
		}
		slug := ns
		if srv.MCPAlias != nil && *srv.MCPAlias != "" {
			slug = *srv.MCPAlias
		}
		if filterSlug != "" && slug != filterSlug {
			continue
		}
		if filterServerID != "" && strconv.FormatUint(uint64(t.ServerId), 10) != filterServerID {
			continue
		}
		var def struct {
			Description string `json:"description"`
		}
		_ = json.Unmarshal([]byte(t.Definition), &def)
		toolID := enterprise.MakeToolID(slug, t.GatewayName)
		pol, hasPol := polByID[toolID]

		items = append(items, formatEnterpriseToolRow(toolID, slug, ns, t.Name, t.GatewayName, def.Description, false, t.Enabled && srv.Enabled, pol, hasPol, currentVersion))
	}

	writeEnterpriseOK(w, map[string]any{"items": items})
}

func formatEnterpriseToolRow(toolID, slug, ns, rawName, gwName, desc string, builtIn, enabled bool, pol enterprise.EnterpriseToolPolicy, hasPol bool, currentVer int64) map[string]any {
	risk := enterprise.RiskWriteHigh
	approved := false
	roles := []string{}
	depts := []string{}
	reqApproval := false
	credMode := enterprise.CredSharedService
	ver := currentVer
	if hasPol {
		risk = pol.RiskLevel
		approved = pol.Approved
		if pol.AllowedRoles != nil {
			roles = pol.AllowedRoles
		}
		if pol.AllowedDepartments != nil {
			depts = pol.AllowedDepartments
		}
		reqApproval = pol.RequiresApproval
		if pol.CredentialMode != "" {
			credMode = pol.CredentialMode
		}
		ver = pol.PolicyVersion
	}
	return map[string]any{
		"tool_id":                toolID,
		"slug":                   slug,
		"namespace":              ns,
		"raw_name":               rawName,
		"gateway_name":           gwName,
		"description":            desc,
		"built_in":               builtIn,
		"enabled":                enabled,
		"risk_level":             string(risk),
		"approved":               approved,
		"allowed_roles":          roles,
		"allowed_departments":    depts,
		"requires_approval":      reqApproval,
		"credential_mode":        string(credMode),
		"policy_version":         ver,
		"approved_tool_revision": pol.ApprovedToolRevision,
	}
}

// EnterprisePolicies handles GET /api/admin/enterprise/policies.
func (h *Gateway) EnterprisePolicies(w http.ResponseWriter, r *http.Request) {
	policies, err := h.Service.EnterprisePolicies.ListPolicies(r.Context())
	if err != nil {
		writeEnterpriseErr(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeEnterpriseOK(w, map[string]any{
		"default_deny":   true,
		"policy_version": h.Service.EnterprisePolicies.CurrentPolicyVersion(),
		"items":          policies,
	})
}

// EnterpriseUpsertPolicy handles PUT /api/admin/enterprise/policies and
// PUT /api/admin/enterprise/tools/{tool_id}/policy.
func (h *Gateway) EnterpriseUpsertPolicy(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		writeEnterpriseErr(w, http.StatusBadRequest, "BAD_REQUEST", "failed to read body")
		return
	}
	var in enterprise.PolicyUpsertInput
	if err := json.Unmarshal(raw, &in); err != nil || !enterprise.UniqueJSON(raw) {
		writeEnterpriseErr(w, http.StatusBadRequest, "BAD_REQUEST", "invalid JSON policy payload")
		return
	}
	if paramID := strings.TrimSpace(chi.URLParam(r, "tool_id")); paramID != "" && in.ToolID == "" {
		if unescaped, uerr := url.PathUnescape(paramID); uerr == nil {
			in.ToolID = unescaped
		} else {
			in.ToolID = paramID
		}
	}
	actor := "admin"
	if p, ok := enterprise.PrincipalFromContext(r.Context()); ok {
		if p.EmployeeNo != "" {
			actor = p.EmployeeNo
		} else if p.UserID != "" {
			actor = p.UserID
		}
	}
	updated, err := h.Service.EnterprisePolicies.UpsertPolicy(r.Context(), actor, in)
	if err != nil {
		writeEnterpriseErr(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		return
	}
	writeEnterpriseOK(w, map[string]any{
		"policy":         updated,
		"policy_version": h.Service.EnterprisePolicies.CurrentPolicyVersion(),
	})
}
