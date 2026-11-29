package handler

import (
	"errors"
	"math"
	"net/http"
	"strconv"

	"github.com/ronannnn/infra/msg"
	"github.com/veken/veken-mcp-gateway/internal/repo"
	"github.com/veken/veken-mcp-gateway/internal/service"
)

func (h *Gateway) HealthView(w http.ResponseWriter, r *http.Request) {
	serverID, ok := id(w, r)
	if !ok {
		return
	}
	view, err := h.Service.Health.View(r.Context(), serverID)
	if err != nil {
		h.healthFail(w, r, err)
		return
	}
	Write(w, 200, map[string]any{"data": view})
}
func (h *Gateway) HealthCheck(w http.ResponseWriter, r *http.Request) {
	serverID, ok := id(w, r)
	if !ok {
		return
	}
	view, err := h.Service.Health.Check(r.Context(), serverID)
	if err != nil {
		h.healthFail(w, r, err)
		return
	}
	Write(w, 200, map[string]any{"data": view})
}
func (h *Gateway) healthFail(w http.ResponseWriter, r *http.Request, err error) {
	status, kind, reason, message := http.StatusServiceUnavailable, msg.Unavailable, "health_check.unavailable", "健康检查暂不可用，请稍后重试"
	switch {
	case errors.Is(err, service.ErrNotFound):
		status, kind, reason, message = http.StatusNotFound, msg.NotFound, "resource.not_found", err.Error()
	case errors.Is(err, service.ErrHealthPaused):
		status, kind, reason, message = http.StatusConflict, msg.Conflict, "health_check.paused", err.Error()
	case errors.Is(err, repo.ErrHealthSuperseded):
		status, kind, reason, message = http.StatusConflict, msg.Conflict, "health_check.superseded", err.Error()
	case errors.Is(err, service.ErrHealthBusy):
		status, kind, reason, message = http.StatusTooManyRequests, msg.RateLimited, "health_check.busy", err.Error()
		w.Header().Set("Retry-After", "1")
	case errors.Is(err, service.ErrHealthCooldown):
		status, kind, reason, message = http.StatusTooManyRequests, msg.RateLimited, "health_check.cooldown", err.Error()
		w.Header().Set("Retry-After", strconv.Itoa(max(1, int(math.Ceil(h.Service.Repo.HealthCfg.ManualCooldown.Seconds())))))
	default:
		h.Log.Errorw("health management request failed")
	}
	WriteError(w, r, status, kind, reason, message)
}
func (h *Gateway) HealthEventsQuery(w http.ResponseWriter, r *http.Request) {
	serveQuery(h, w, r, h.Service.Repo.HealthEventQuery)
}
func (h *Gateway) HealthEventsMetadata(w http.ResponseWriter, r *http.Request) {
	serveMetadata(w, r, "health-events")
}
func (h *Gateway) HealthEventsExport(w http.ResponseWriter, r *http.Request) {
	serveExportAll(h, w, r, h.Service.Repo.HealthEventExport)
}
