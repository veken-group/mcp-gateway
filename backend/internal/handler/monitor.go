package handler

import (
	"context"
	"errors"
	"github.com/ronannnn/infra/msg"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"net/http"
	"strings"
	"time"
)

func (h *Gateway) Monitor(w http.ResponseWriter, r *http.Request) {
	value, ok := id(w, r)
	if !ok {
		return
	}
	kind := "server"
	if strings.Contains(r.URL.Path, "/virtual-mcps/") {
		kind = "virtual"
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	var result any
	var err error
	switch {
	case r.Method == http.MethodGet:
		result, err = h.Service.MonitorSnapshot(ctx, kind, value, r.URL.Query().Get("toolName"))
	case strings.HasSuffix(r.URL.Path, "/events"):
		var q model.EventQuery
		if !decode(w, r, &q) {
			return
		}
		result, err = h.Service.MonitorEvents(ctx, kind, value, q)
	default:
		var q model.AnalysisQuery
		if !decode(w, r, &q) {
			return
		}
		q, err = h.Service.MonitorQuery(ctx, kind, value, q)
		if err == nil {
			if strings.HasSuffix(r.URL.Path, "/tools") {
				result, err = h.Service.Repo.MonitorTools(ctx, q)
			} else if strings.HasSuffix(r.URL.Path, "/summary") {
				result, err = h.Service.Repo.MonitorCallSummary(ctx, q)
			} else {
				result, err = h.Service.Repo.Analysis(ctx, q, time.Now().UTC())
			}
		}
	}
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			WriteError(w, r, http.StatusServiceUnavailable, msg.DeadlineExceeded, "monitor.timeout", "运行历史查询超时，请缩短时间范围后重试")
			return
		}
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	Write(w, 200, map[string]any{"data": result})
}
