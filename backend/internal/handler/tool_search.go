package handler

import (
	"errors"
	"github.com/go-chi/chi/v5"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"github.com/veken/veken-mcp-gateway/internal/service"
	"gorm.io/gorm"
	"net/http"
	"strings"
)

func (h *Gateway) SearchSettings(w http.ResponseWriter, r *http.Request) {
	var result *model.SearchSettings
	var err error
	if r.Method == http.MethodGet {
		result, err = h.Service.SearchSettings(r.Context())
	} else {
		var in model.SearchSettingsInput
		if !decode(w, r, &in) {
			return
		}
		result, err = h.Service.SaveSearchSettings(r.Context(), in)
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	Write(w, 200, map[string]any{"data": result})
}
func (h *Gateway) SearchEntry(w http.ResponseWriter, r *http.Request) {
	var result *model.SearchEntryView
	var err error
	if r.Method == http.MethodGet {
		result, err = h.Service.SearchEntry(r.Context(), r.URL.Query().Get("scope"))
	} else {
		var in service.SearchEntryCommand
		if !decode(w, r, &in) {
			return
		}
		action := "mode"
		if strings.HasSuffix(r.URL.Path, "/draft") {
			action = "draft"
		}
		if strings.HasSuffix(r.URL.Path, "/publish") {
			action = "publish"
		}
		result, err = h.Service.UpdateSearchEntry(r.Context(), action, in)
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	Write(w, 200, map[string]any{"data": result})
}
func (h *Gateway) SearchProfile(w http.ResponseWriter, r *http.Request) {
	toolID, ok := id(w, r)
	if !ok {
		return
	}
	var result *model.SearchProfileView
	var err error
	if r.Method == http.MethodGet {
		result, err = h.Service.SearchProfile(r.Context(), toolID)
	} else {
		var in service.SearchProfileCommand
		if !decode(w, r, &in) {
			return
		}
		action := "draft"
		if strings.HasSuffix(r.URL.Path, "/publish") {
			action = "publish"
		}
		result, err = h.Service.UpdateSearchProfile(r.Context(), toolID, action, in)
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	Write(w, 200, map[string]any{"data": result})
}
func (h *Gateway) SearchIndex(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Scope  string `json:"scope"`
		Force  bool   `json:"force"`
		Cursor int    `json:"cursor"`
	}
	if !decode(w, r, &in) {
		return
	}
	result, err := h.Service.IndexSearchToolsBatch(r.Context(), in.Scope, in.Force, in.Cursor)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	Write(w, 200, map[string]any{"data": result})
}
func (h *Gateway) SearchPreview(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Scope    string `json:"scope"`
		Query    string `json:"query"`
		Limit    int    `json:"limit"`
		Strategy string `json:"strategy"`
		Rerank   *bool  `json:"rerank"`
	}
	if !decode(w, r, &in) {
		return
	}
	result, err := h.Service.SearchToolsWithOptions(r.Context(), in.Scope, in.Query, in.Limit, in.Strategy, in.Rerank)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	Write(w, 200, map[string]any{"data": result})
}
func (h *Gateway) ServerMCP(w http.ResponseWriter, r *http.Request) {
	serverID, ok := id(w, r)
	if !ok {
		return
	}
	h.serveServerMCP(w, r, serverID)
}
func (h *Gateway) serveServerMCP(w http.ResponseWriter, r *http.Request, serverID uint) {
	h.Service.Calls.HTTP(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !h.checkProtocol(w, r) {
			return
		}
		stateless, stateful, err := h.Service.ServerMCPHandlers(r.Context(), serverID)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		h.serveCachedMCP(w, r, stateless, stateful)
	})).ServeHTTP(w, r)
}

// NamedMCP resolves stable, human-readable paths without changing tool ownership.
func (h *Gateway) NamedMCP(w http.ResponseWriter, r *http.Request) {
	slug := chi.URLParam(r, "slug")
	server, err := h.Service.Repo.ServerByMCPPath(r.Context(), slug)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		h.VirtualMCP(w, r)
		return
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	_, virtualErr := h.Service.Repo.VirtualMCPBySlug(r.Context(), slug)
	if virtualErr == nil {
		writeMCPError(w, http.StatusConflict, -32600, "入口路径冲突，请为 Server 配置其他路径")
		return
	}
	if !errors.Is(virtualErr, gorm.ErrRecordNotFound) {
		h.fail(w, r, virtualErr)
		return
	}
	h.serveServerMCP(w, r, server.Id)
}

func (h *Gateway) ToolSearchIndex(w http.ResponseWriter, r *http.Request) {
	toolID, ok := id(w, r)
	if !ok {
		return
	}
	result, err := h.Service.ToolSearchIndex(r.Context(), toolID, r.Method == http.MethodPost)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	Write(w, http.StatusOK, map[string]any{"data": result})
}

func (h *Gateway) TestSearchProvider(w http.ResponseWriter, r *http.Request) {
	var in service.SearchProviderTestInput
	if !decode(w, r, &in) {
		return
	}
	result, err := h.Service.TestSearchProvider(r.Context(), in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	Write(w, http.StatusOK, map[string]any{"data": result})
}
