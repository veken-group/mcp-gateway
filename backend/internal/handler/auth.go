package handler

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/ronannnn/infra/msg"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"github.com/veken/veken-mcp-gateway/internal/security"
	"github.com/veken/veken-mcp-gateway/internal/service"
)

func (h *Gateway) RequireMCPAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		principal, err := h.Service.AuthenticateRequest(r.Context(), r)
		if err != nil {
			h.writeUnauthorized(w, r)
			return
		}
		next(w, r.WithContext(security.WithPrincipal(r.Context(), principal)))
	}
}

func (h *Gateway) writeUnauthorized(w http.ResponseWriter, r *http.Request) {
	metaURL := h.protectedResourceMetadataURL(r)
	w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Bearer resource_metadata="%s"`, metaURL))
	WriteError(w, r, http.StatusUnauthorized, msg.Unauthenticated, "auth.unauthorized", "未提供有效的访问密钥或 OAuth2 令牌")
}

func (h *Gateway) protectedResourceMetadataURL(r *http.Request) string {
	base := strings.TrimRight(strings.TrimSpace(h.Service.AuthCfg.ResourceURL), "/")
	if base != "" {
		return base + "/.well-known/oauth-protected-resource"
	}
	scheme := "http"
	if r != nil && r.TLS != nil {
		scheme = "https"
	}
	if r != nil {
		if proto := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")); proto != "" {
			scheme = proto
		}
		if r.Host != "" {
			return fmt.Sprintf("%s://%s/.well-known/oauth-protected-resource", scheme, r.Host)
		}
	}
	return "/.well-known/oauth-protected-resource"
}

func (h *Gateway) ProtectedResourceMetadata(w http.ResponseWriter, r *http.Request) {
	resource := strings.TrimSpace(h.Service.AuthCfg.ResourceURL)
	if resource == "" {
		scheme := "http"
		if r.TLS != nil {
			scheme = "https"
		}
		if proto := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")); proto != "" {
			scheme = proto
		}
		if r.Host != "" {
			resource = fmt.Sprintf("%s://%s", scheme, r.Host)
		}
	}
	authServers := h.Service.AuthCfg.AuthorizationServers
	if authServers == nil {
		authServers = []string{}
	}
	scopes := h.Service.AuthCfg.ScopesSupported
	if scopes == nil {
		scopes = []string{}
	}
	Write(w, http.StatusOK, map[string]any{
		"resource":                 resource,
		"authorization_servers":    authServers,
		"scopes_supported":         scopes,
		"bearer_methods_supported": []string{"header"},
	})
}

// --- API Keys CRUD ---

func (h *Gateway) APIKeysQuery(w http.ResponseWriter, r *http.Request) {
	serveQuery(h, w, r, h.Service.Repo.APIKeyQuery)
}

func (h *Gateway) APIKeysMetadata(w http.ResponseWriter, r *http.Request) {
	serveMetadata(w, r, "api-keys")
}

func (h *Gateway) APIKeysExport(w http.ResponseWriter, r *http.Request) {
	serveExportAll(h, w, r, h.Service.Repo.APIKeyExport)
}

func (h *Gateway) SaveAPIKey(w http.ResponseWriter, r *http.Request) {
	var in model.APIKeyInput
	if !decode(w, r, &in) {
		return
	}
	var recordID uint
	if r.Method == http.MethodPut {
		recordID = in.Id
		if chi.URLParam(r, "id") != "" {
			var ok bool
			recordID, ok = id(w, r)
			if !ok {
				return
			}
		}
		if recordID == 0 {
			WriteError(w, r, http.StatusBadRequest, msg.InvalidArgument, "request.missing_id", "更新时必须提供 id")
			return
		}
	}
	out, err := h.Service.SaveAPIKey(r.Context(), recordID, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	Write(w, http.StatusOK, map[string]any{"data": out})
}

func (h *Gateway) DeleteAPIKey(w http.ResponseWriter, r *http.Request) {
	recordID, ok := id(w, r)
	if !ok {
		return
	}
	if err := h.Service.DeleteAPIKeys(r.Context(), []uint{recordID}); err != nil {
		h.fail(w, r, err)
		return
	}
	Write(w, http.StatusOK, map[string]any{"data": true})
}

func (h *Gateway) BatchDeleteAPIKeys(w http.ResponseWriter, r *http.Request) {
	var command struct {
		Ids []uint `json:"ids"`
	}
	if !decode(w, r, &command) {
		return
	}
	if len(command.Ids) == 0 || len(command.Ids) > 100 {
		h.fail(w, r, service.ValidationError{Message: "请选择 1 至 100 条密钥记录"})
		return
	}
	if err := h.Service.DeleteAPIKeys(r.Context(), command.Ids); err != nil {
		h.fail(w, r, err)
		return
	}
	Write(w, http.StatusOK, map[string]any{"data": true})
}

func (h *Gateway) EnableAPIKey(w http.ResponseWriter, r *http.Request) {
	recordID, ok := id(w, r)
	if !ok {
		return
	}
	var in struct {
		Enabled *bool `json:"enabled"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Enabled == nil {
		WriteError(w, r, http.StatusBadRequest, msg.InvalidArgument, "request.missing_field", "缺少 enabled 字段")
		return
	}
	if err := h.Service.EnableAPIKey(r.Context(), recordID, *in.Enabled); err != nil {
		h.fail(w, r, err)
		return
	}
	Write(w, http.StatusOK, map[string]any{"data": true})
}

// --- Access Policies CRUD ---

func (h *Gateway) AccessPoliciesQuery(w http.ResponseWriter, r *http.Request) {
	serveQuery(h, w, r, h.Service.Repo.AccessPolicyQuery)
}

func (h *Gateway) AccessPoliciesMetadata(w http.ResponseWriter, r *http.Request) {
	serveMetadata(w, r, "access-policies")
}

func (h *Gateway) AccessPoliciesExport(w http.ResponseWriter, r *http.Request) {
	serveExportAll(h, w, r, h.Service.Repo.AccessPolicyExport)
}

func (h *Gateway) ValidateAccessPolicy(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Expression string `json:"expression"`
	}
	if !decode(w, r, &in) {
		return
	}
	if err := h.Service.ValidatePolicyExpression(in.Expression); err != nil {
		h.fail(w, r, service.ValidationError{Message: err.Error()})
		return
	}
	Write(w, http.StatusOK, map[string]any{"data": map[string]any{"valid": true}})
}

func (h *Gateway) SaveAccessPolicy(w http.ResponseWriter, r *http.Request) {
	var in model.AccessPolicyInput
	if !decode(w, r, &in) {
		return
	}
	var recordID uint
	if r.Method == http.MethodPut {
		recordID = in.Id
		if chi.URLParam(r, "id") != "" {
			var ok bool
			recordID, ok = id(w, r)
			if !ok {
				return
			}
		}
		if recordID == 0 {
			WriteError(w, r, http.StatusBadRequest, msg.InvalidArgument, "request.missing_id", "更新时必须提供 id")
			return
		}
	}
	out, err := h.Service.SaveAccessPolicy(r.Context(), recordID, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	Write(w, http.StatusOK, map[string]any{"data": out})
}

func (h *Gateway) DeleteAccessPolicy(w http.ResponseWriter, r *http.Request) {
	recordID, ok := id(w, r)
	if !ok {
		return
	}
	if err := h.Service.DeleteAccessPolicies(r.Context(), []uint{recordID}); err != nil {
		h.fail(w, r, err)
		return
	}
	Write(w, http.StatusOK, map[string]any{"data": true})
}

func (h *Gateway) BatchDeleteAccessPolicies(w http.ResponseWriter, r *http.Request) {
	var command struct {
		Ids []uint `json:"ids"`
	}
	if !decode(w, r, &command) {
		return
	}
	if len(command.Ids) == 0 || len(command.Ids) > 100 {
		h.fail(w, r, service.ValidationError{Message: "请选择 1 至 100 条策略记录"})
		return
	}
	if err := h.Service.DeleteAccessPolicies(r.Context(), command.Ids); err != nil {
		h.fail(w, r, err)
		return
	}
	Write(w, http.StatusOK, map[string]any{"data": true})
}

func (h *Gateway) EnableAccessPolicy(w http.ResponseWriter, r *http.Request) {
	recordID, ok := id(w, r)
	if !ok {
		return
	}
	var in struct {
		Enabled *bool `json:"enabled"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Enabled == nil {
		WriteError(w, r, http.StatusBadRequest, msg.InvalidArgument, "request.missing_field", "缺少 enabled 字段")
		return
	}
	if err := h.Service.EnableAccessPolicy(r.Context(), recordID, *in.Enabled); err != nil {
		h.fail(w, r, err)
		return
	}
	Write(w, http.StatusOK, map[string]any{"data": true})
}
