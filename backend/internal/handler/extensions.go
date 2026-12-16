package handler

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/ronannnn/infra/msg"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"github.com/veken/veken-mcp-gateway/internal/openapi"
	"github.com/veken/veken-mcp-gateway/internal/security"
	"github.com/veken/veken-mcp-gateway/internal/service"
)

// --- OpenAPI Preview (#11b) ---

func (h *Gateway) OpenAPIPreview(w http.ResponseWriter, r *http.Request) {
	var in struct {
		URL            string                   `json:"url"`
		OpenAPISpec    string                   `json:"openapiSpec"`
		OpenAPIBaseURL string                   `json:"openapiBaseUrl"`
		Headers        *map[string]string       `json:"headers"`
		AuthType       string                   `json:"authType"`
		OAuthConfig    *model.ServerOAuthConfig `json:"oauthConfig"`
	}
	if !decode(w, r, &in) {
		return
	}
	srv := &model.Server{
		URL:            &in.URL,
		TransportType:  "openapi",
		OpenAPISpec:    in.OpenAPISpec,
		OpenAPIBaseURL: in.OpenAPIBaseURL,
		AuthType:       in.AuthType,
		Headers:        "{}",
	}
	if in.Headers != nil {
		b, _ := json.Marshal(*in.Headers)
		enc, err := security.DefaultCipher().Encrypt(string(b))
		if err != nil {
			h.fail(w, r, err)
			return
		}
		srv.Headers = enc
	}
	if in.OAuthConfig != nil {
		b, _ := json.Marshal(in.OAuthConfig)
		enc, err := security.DefaultCipher().Encrypt(string(b))
		if err != nil {
			h.fail(w, r, err)
			return
		}
		srv.OAuthConfig = enc
	}
	tools, version, err := openapi.DiscoverTools(r.Context(), nil, srv)
	if err != nil {
		h.fail(w, r, service.ValidationError{Message: err.Error()})
		return
	}
	cleanTools := make([]mcp.Tool, 0, len(tools))
	for _, t := range tools {
		cleanTools = append(cleanTools, openapi.StripInternalMeta(t))
	}
	Write(w, http.StatusOK, map[string]any{
		"data": map[string]any{
			"toolCount":       len(cleanTools),
			"protocolVersion": version,
			"tools":           cleanTools,
		},
	})
}

// --- Async Tasks (#10) ---

func (h *Gateway) TasksQuery(w http.ResponseWriter, r *http.Request) {
	serveQuery(h, w, r, h.Service.Repo.TaskQuery)
}

func (h *Gateway) TasksMetadata(w http.ResponseWriter, r *http.Request) {
	serveMetadata(w, r, "tasks")
}

func (h *Gateway) TasksExport(w http.ResponseWriter, r *http.Request) {
	serveExportAll(h, w, r, h.Service.Repo.TaskExport)
}

func (h *Gateway) CancelTask(w http.ResponseWriter, r *http.Request) {
	taskID := strings.TrimSpace(chi.URLParam(r, "taskId"))
	if taskID == "" {
		WriteError(w, r, http.StatusBadRequest, msg.InvalidArgument, "request.invalid", "taskId 不能为空")
		return
	}
	out, err := h.Service.CancelTaskByID(r.Context(), taskID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	Write(w, http.StatusOK, map[string]any{"data": out})
}
