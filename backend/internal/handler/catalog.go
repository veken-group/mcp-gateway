package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/ronannnn/infra/data/query"
	"github.com/ronannnn/infra/msg"
	"github.com/veken/veken-mcp-gateway/internal/repo"
)

func decodeQueryRequest(w http.ResponseWriter, r *http.Request) (query.Request, bool) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
	if err != nil {
		WriteError(w, r, http.StatusBadRequest, msg.InvalidArgument, "request.invalid_json", "请求体读取失败")
		return query.Request{}, false
	}
	var req query.Request
	if err := json.Unmarshal(body, &req); err != nil {
		if qErr, ok := err.(*query.Error); ok {
			WriteError(w, r, http.StatusBadRequest, msg.InvalidArgument, "query."+qErr.Code, qErr.Message, msg.FieldIssue{Field: qErr.Path, Rule: qErr.Code, Message: qErr.Message, Expected: qErr.Message})
			return query.Request{}, false
		}
		WriteError(w, r, http.StatusBadRequest, msg.InvalidArgument, "request.invalid_json", "查询参数格式有误")
		return query.Request{}, false
	}
	return req, true
}

func serveQuery[T any](h *Gateway, w http.ResponseWriter, r *http.Request, load func(context.Context, query.Request) (*repo.CatalogResult[T], error)) {
	req, ok := decodeQueryRequest(w, r)
	if !ok {
		return
	}
	res, err := load(r.Context(), req)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	Write(w, http.StatusOK, map[string]any{"data": res})
}

func serveMetadata(w http.ResponseWriter, r *http.Request, resource string) {
	meta, ok := repo.ResourceMetadata(resource)
	if !ok {
		WriteError(w, r, http.StatusNotFound, msg.NotFound, "resource.not_found", "未知资源："+resource)
		return
	}
	Write(w, http.StatusOK, map[string]any{"data": meta})
}

func serveExportAll[T any](h *Gateway, w http.ResponseWriter, r *http.Request, stream func(context.Context, query.Request, func(T) error) (int64, error)) {
	req, ok := decodeQueryRequest(w, r)
	if !ok {
		return
	}
	started := false
	encoder := json.NewEncoder(w)
	start := func() {
		if !started {
			w.Header().Set("Content-Type", "application/x-ndjson")
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			started = true
		}
	}
	count, err := stream(r.Context(), req, func(item T) error {
		start()
		controller := http.NewResponseController(w)
		if err := controller.SetWriteDeadline(time.Now().Add(10 * time.Second)); err != nil && !errors.Is(err, http.ErrNotSupported) {
			return err
		}
		if err := encoder.Encode(map[string]any{"type": "item", "data": item}); err != nil {
			return err
		}
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		return nil
	})
	if err != nil {
		if !started {
			h.fail(w, r, err)
			return
		}
		_ = encoder.Encode(map[string]any{"type": "error", "message": "Export interrupted", "count": count})
		return
	}
	start()
	_ = encoder.Encode(map[string]any{"type": "complete", "count": count})
}

func (h *Gateway) Permissions(w http.ResponseWriter, r *http.Request) {
	resource := chi.URLParam(r, "resource")
	perm, ok := repo.ResourcePermissions(resource)
	if !ok {
		WriteError(w, r, http.StatusNotFound, msg.NotFound, "resource.not_found", "未知权限资源："+resource)
		return
	}
	Write(w, http.StatusOK, map[string]any{"data": perm})
}

func (h *Gateway) ServersQuery(w http.ResponseWriter, r *http.Request) {
	serveQuery(h, w, r, h.Service.Repo.ServerQuery)
}
func (h *Gateway) ServersMetadata(w http.ResponseWriter, r *http.Request) {
	serveMetadata(w, r, "mcp-servers")
}
func (h *Gateway) ServersExport(w http.ResponseWriter, r *http.Request) {
	serveExportAll(h, w, r, h.Service.Repo.ServerExport)
}

func (h *Gateway) ToolsQuery(w http.ResponseWriter, r *http.Request) {
	serveQuery(h, w, r, h.Service.Repo.ToolQuery)
}
func (h *Gateway) ToolsMetadata(w http.ResponseWriter, r *http.Request) {
	serveMetadata(w, r, "mcp-tools")
}
func (h *Gateway) ToolsExport(w http.ResponseWriter, r *http.Request) {
	serveExportAll(h, w, r, h.Service.Repo.ToolExport)
}

func (h *Gateway) SyncRecordsQuery(w http.ResponseWriter, r *http.Request) {
	serveQuery(h, w, r, h.Service.Repo.SyncRecordQuery)
}
func (h *Gateway) SyncRecordsMetadata(w http.ResponseWriter, r *http.Request) {
	serveMetadata(w, r, "sync-records")
}
func (h *Gateway) SyncRecordsExport(w http.ResponseWriter, r *http.Request) {
	serveExportAll(h, w, r, h.Service.Repo.SyncRecordExport)
}

func (h *Gateway) ToolChangesQuery(w http.ResponseWriter, r *http.Request) {
	serveQuery(h, w, r, h.Service.Repo.ToolChangeQuery)
}
func (h *Gateway) ToolChangesMetadata(w http.ResponseWriter, r *http.Request) {
	serveMetadata(w, r, "tool-changes")
}
func (h *Gateway) ToolChangesExport(w http.ResponseWriter, r *http.Request) {
	serveExportAll(h, w, r, h.Service.Repo.ToolChangeExport)
}
