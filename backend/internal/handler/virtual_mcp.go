package handler

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/ronannnn/infra/data/query"
	"github.com/ronannnn/infra/msg"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"github.com/veken/veken-mcp-gateway/internal/observation"
	"github.com/veken/veken-mcp-gateway/internal/repo"
	"github.com/veken/veken-mcp-gateway/internal/service"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
	"gorm.io/gorm"
)

func (h *Gateway) VirtualMCPsQuery(w http.ResponseWriter, r *http.Request) {
	serveQuery(h, w, r, h.Service.Repo.VirtualMCPQuery)
}
func (h *Gateway) VirtualMCPsMetadata(w http.ResponseWriter, r *http.Request) {
	serveMetadata(w, r, "virtual-mcps")
}
func (h *Gateway) VirtualMCPsExport(w http.ResponseWriter, r *http.Request) {
	serveExportAll(h, w, r, h.Service.Repo.VirtualMCPExport)
}

func (h *Gateway) ListVirtualMCPs(w http.ResponseWriter, r *http.Request) {
	rows, err := h.Service.ListVirtualMCPs(r.Context(), strings.EqualFold(r.URL.Query().Get("enabled"), "true"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	Write(w, 200, map[string]any{"data": rows})
}

func (h *Gateway) VirtualMCPDetail(w http.ResponseWriter, r *http.Request) {
	recordID, ok := id(w, r)
	if !ok {
		return
	}
	detail, err := h.Service.VirtualMCPDetail(r.Context(), recordID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	Write(w, 200, map[string]any{"data": detail})
}

func (h *Gateway) VirtualMCPOptions(w http.ResponseWriter, r *http.Request) {
	options, err := h.Service.VirtualMCPOptions(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	Write(w, 200, map[string]any{"data": options})
}

func (h *Gateway) PreviewVirtualMCP(w http.ResponseWriter, r *http.Request) {
	var in model.VirtualMCPInput
	if !decode(w, r, &in) {
		return
	}
	preview, err := h.Service.PreviewVirtualMCP(r.Context(), in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	Write(w, 200, map[string]any{"data": preview})
}

func (h *Gateway) SaveVirtualMCP(w http.ResponseWriter, r *http.Request) {
	var in model.VirtualMCPInput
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
	detail, err := h.Service.SaveVirtualMCP(r.Context(), recordID, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	Write(w, 200, map[string]any{"data": detail})
}

func (h *Gateway) DeleteVirtualMCP(w http.ResponseWriter, r *http.Request) {
	recordID, ok := id(w, r)
	if !ok {
		return
	}
	if err := h.Service.DeleteVirtualMCPs(r.Context(), []uint{recordID}); err != nil {
		h.fail(w, r, err)
		return
	}
	Write(w, 200, map[string]any{"data": true})
}

func (h *Gateway) BatchDeleteVirtualMCP(w http.ResponseWriter, r *http.Request) {
	var command struct {
		Ids []uint `json:"ids"`
	}
	if !decode(w, r, &command) {
		return
	}
	if len(command.Ids) == 0 || len(command.Ids) > 100 {
		h.fail(w, r, service.ValidationError{Message: "请选择 1 至 100 个虚拟 MCP"})
		return
	}
	seen := map[uint]bool{}
	for _, recordID := range command.Ids {
		if recordID == 0 || seen[recordID] {
			h.fail(w, r, service.ValidationError{Message: "记录 ID 无效或重复"})
			return
		}
		seen[recordID] = true
	}
	if err := h.Service.DeleteVirtualMCPs(r.Context(), command.Ids); err != nil {
		h.fail(w, r, err)
		return
	}
	Write(w, 200, map[string]any{"data": true})
}

func (h *Gateway) EnableVirtualMCP(w http.ResponseWriter, r *http.Request) {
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
	if err := h.Service.EnableVirtualMCP(r.Context(), recordID, *in.Enabled); err != nil {
		h.fail(w, r, err)
		return
	}
	Write(w, 200, map[string]any{"data": true})
}

func (h *Gateway) VirtualMCPToolsQuery(w http.ResponseWriter, r *http.Request) {
	virtualMCPId, ok := id(w, r)
	if !ok {
		return
	}
	if _, err := h.Service.VirtualMCPDetail(r.Context(), virtualMCPId); err != nil {
		h.fail(w, r, err)
		return
	}
	serveQuery(h, w, r, func(ctx context.Context, req query.Request) (*repo.CatalogResult[model.VirtualMCPToolRow], error) {
		return h.Service.Repo.VirtualMCPToolQuery(ctx, virtualMCPId, req)
	})
}

func (h *Gateway) VirtualMCPToolsMetadata(w http.ResponseWriter, r *http.Request) {
	serveMetadata(w, r, "virtual-mcp-tools")
}

func (h *Gateway) VirtualMCPToolsExport(w http.ResponseWriter, r *http.Request) {
	virtualMCPId, ok := id(w, r)
	if !ok {
		return
	}
	if _, err := h.Service.VirtualMCPDetail(r.Context(), virtualMCPId); err != nil {
		h.fail(w, r, err)
		return
	}
	serveExportAll(h, w, r, func(ctx context.Context, req query.Request, emit func(model.VirtualMCPToolRow) error) (int64, error) {
		return h.Service.Repo.VirtualMCPToolExport(ctx, virtualMCPId, req, emit)
	})
}

func (h *Gateway) VirtualMCP(w http.ResponseWriter, r *http.Request) {
	slug := chi.URLParam(r, "slug")
	span := trace.SpanFromContext(r.Context())
	if slug != "" {
		span.SetAttributes(attribute.String("veken.mcp.virtual_mcp.requested_slug", truncateText(slug, 64)))
	}
	value, err := h.Service.Repo.VirtualMCPBySlug(r.Context(), slug)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		writeMCPError(w, http.StatusNotFound, -32601, "虚拟 MCP 不存在")
		return
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	span.SetAttributes(
		attribute.Int("veken.mcp.virtual_mcp.id", int(value.Id)),
		attribute.String("veken.mcp.virtual_mcp.slug", value.Slug),
		attribute.String("veken.mcp.virtual_mcp.name", value.Name),
	)
	if !value.Enabled {
		writeMCPError(w, http.StatusForbidden, -32000, "虚拟 MCP 已停用")
		return
	}
	ctx := observation.WithVirtualMCP(r.Context(), observation.VirtualMCPInfo{Id: value.Id, Name: value.Name, Slug: value.Slug})
	h.Service.Calls.HTTP(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !h.checkProtocol(w, r) {
			return
		}
		stateless, stateful, _, err := h.Service.VirtualMCPHandlers(r.Context(), slug)
		if errors.Is(err, service.ErrVirtualMCPNotFound) {
			writeMCPError(w, http.StatusNotFound, -32601, "虚拟 MCP 不存在")
			return
		}
		if errors.Is(err, service.ErrVirtualMCPDisabled) {
			writeMCPError(w, http.StatusForbidden, -32000, "虚拟 MCP 已停用")
			return
		}
		if err != nil {
			h.fail(w, r, err)
			return
		}
		h.serveCachedMCP(w, r, stateless, stateful)
	})).ServeHTTP(w, r.WithContext(ctx))
}

// writeMCPError keeps transport-level failures in a JSON-RPC error envelope.
func writeMCPError(w http.ResponseWriter, status, code int, message string) {
	Write(w, status, map[string]any{"jsonrpc": "2.0", "id": nil, "error": map[string]any{"code": code, "message": message}})
}

func truncateText(value string, max int) string {
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	return string(runes[:max])
}
