package handler

import (
	"errors"
	"net/http"

	"github.com/veken/veken-mcp-gateway/internal/model"
	"github.com/veken/veken-mcp-gateway/internal/service"
	"gorm.io/gorm"
)

func (h *Gateway) ToolCalls(w http.ResponseWriter, r *http.Request) {
	serveCatalog(h, w, r, h.Service.Repo.ToolCallPage)
}

func (h *Gateway) ToolCallDetail(w http.ResponseWriter, r *http.Request) {
	recordID, ok := id(w, r)
	if !ok {
		return
	}
	var record model.ToolCallRecord
	err := h.Service.Repo.DB.WithContext(r.Context()).First(&record, recordID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = service.ErrNotFound
	}
	if err != nil {
		h.fail(w, err)
		return
	}
	Write(w, 200, map[string]any{"data": record})
}
