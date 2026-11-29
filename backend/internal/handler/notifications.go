package handler

import (
	"context"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"github.com/veken/veken-mcp-gateway/internal/service"
	"net/http"
	"strings"
	"time"
)

func (h *Gateway) NotificationSettings(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	scope := r.URL.Query().Get("scope")
	if scope == "" {
		scope = "global"
	}
	var out any
	var err error
	if r.Method == http.MethodPut {
		var input model.NotificationSetting
		if !decode(w, r, &input) {
			return
		}
		input.Scope = scope
		out, err = h.Service.SaveNotificationSettings(ctx, input)
	} else {
		out, err = h.Service.NotificationSettings(ctx, scope)
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	Write(w, 200, map[string]any{"data": out})
}
func (h *Gateway) NotificationRecords(w http.ResponseWriter, r *http.Request) {
	var q model.NotificationQuery
	if !decode(w, r, &q) {
		return
	}
	if q.Page < 1 {
		q.Page = 1
	}
	if q.PageSize < 1 {
		q.PageSize = 20
	}
	if q.Page > 1000000 || q.PageSize > 100 {
		h.fail(w, r, service.ValidationError{Message: "分页范围无效"})
		return
	}
	if q.Kind != "" {
		switch q.Kind {
		case "health", "sync", "circuit", "queue", "toolChange":
		default:
			h.fail(w, r, service.ValidationError{Message: "通知类型无效"})
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	out, err := h.Service.Repo.NotificationPage(ctx, q, strings.Contains(r.URL.Path, "/alerts"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	Write(w, 200, map[string]any{"data": out})
}

func (h *Gateway) NotificationCatalogQuery(w http.ResponseWriter, r *http.Request) {
	serveQuery(h, w, r, h.Service.Repo.NotificationCatalogQuery)
}
func (h *Gateway) NotificationCatalogMetadata(w http.ResponseWriter, r *http.Request) {
	serveMetadata(w, r, "notifications")
}
func (h *Gateway) NotificationCatalogExport(w http.ResponseWriter, r *http.Request) {
	serveExportAll(h, w, r, h.Service.Repo.NotificationCatalogExport)
}
func (h *Gateway) AlertCatalogQuery(w http.ResponseWriter, r *http.Request) {
	serveQuery(h, w, r, h.Service.Repo.AlertCatalogQuery)
}
func (h *Gateway) AlertCatalogMetadata(w http.ResponseWriter, r *http.Request) {
	serveMetadata(w, r, "alerts")
}
func (h *Gateway) AlertCatalogExport(w http.ResponseWriter, r *http.Request) {
	serveExportAll(h, w, r, h.Service.Repo.AlertCatalogExport)
}
