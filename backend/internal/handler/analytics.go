package handler

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/ronannnn/infra/msg"
	"github.com/veken/veken-mcp-gateway/internal/model"
)

func (h *Gateway) Analysis(w http.ResponseWriter, r *http.Request) {
	var q model.AnalysisQuery
	if !decode(w, r, &q) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	result, err := h.Service.Analysis(ctx, q)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			WriteError(w, r, http.StatusServiceUnavailable, msg.DeadlineExceeded, "analysis.timeout", "统计耗时较长，请缩短时间范围或筛选 Server 后重试")
			return
		}
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	Write(w, 200, map[string]any{"data": result})
}
func (h *Gateway) AnalysisOptions(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	result, err := h.Service.Repo.AnalysisOptions(ctx)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	Write(w, 200, map[string]any{"data": result})
}
