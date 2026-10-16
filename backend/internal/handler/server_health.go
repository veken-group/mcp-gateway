package handler

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/ronannnn/infra/model/request/query"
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
		h.healthFail(w, err)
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
		h.healthFail(w, err)
		return
	}
	Write(w, 200, map[string]any{"data": view})
}
func (h *Gateway) healthFail(w http.ResponseWriter, err error) {
	status, code, message := 503, "HEALTH_CHECK_UNAVAILABLE", "健康检查暂不可用，请稍后重试"
	switch {
	case errors.Is(err, service.ErrNotFound):
		status = 404
		code = "SERVER_NOT_FOUND"
		message = err.Error()
	case errors.Is(err, service.ErrHealthPaused):
		status = 409
		code = "HEALTH_CHECK_PAUSED"
		message = err.Error()
	case errors.Is(err, repo.ErrHealthSuperseded):
		status = 409
		code = "HEALTH_CHECK_SUPERSEDED"
		message = err.Error()
	case errors.Is(err, service.ErrHealthBusy):
		status = 429
		code = "HEALTH_CHECK_BUSY"
		message = err.Error()
		w.Header().Set("Retry-After", "1")
	case errors.Is(err, service.ErrHealthCooldown):
		status = 429
		code = "HEALTH_CHECK_COOLDOWN"
		message = err.Error()
		w.Header().Set("Retry-After", strconv.Itoa(max(1, int(math.Ceil(h.Service.Repo.HealthCfg.ManualCooldown.Seconds())))))
	default:
		h.Log.Errorw("health management request failed")
	}
	Write(w, status, map[string]any{"code": code, "message": message})
}
func (h *Gateway) HealthEvents(w http.ResponseWriter, r *http.Request) {
	var q query.Query
	if !decode(w, r, &q) {
		return
	}
	mode := repo.CatalogCountList
	if strings.HasSuffix(r.URL.Path, "/list") {
		mode = repo.CatalogList
	} else if strings.HasSuffix(r.URL.Path, "/count") {
		mode = repo.CatalogCount
	}
	page, err := h.Service.Repo.HealthEventPage(r.Context(), q, mode)
	if err != nil {
		h.fail(w, err)
		return
	}
	if mode == repo.CatalogCount {
		Write(w, 200, map[string]any{"data": page.Total})
	} else {
		Write(w, 200, map[string]any{"data": page})
	}
}
