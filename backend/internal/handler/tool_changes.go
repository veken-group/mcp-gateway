package handler

import (
	"context"
	"net/http"
	"time"
)

func (h *Gateway) ToolChange(w http.ResponseWriter, r *http.Request) {
	revisionID, ok := id(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	detail, err := h.Service.ToolChangeDetail(ctx, revisionID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	Write(w, 200, map[string]any{"data": detail})
}
func (h *Gateway) PublishTools(w http.ResponseWriter, r *http.Request) {
	serverID, ok := id(w, r)
	if !ok {
		return
	}
	var command struct {
		RevisionId uint `json:"revisionId"`
	}
	if !decode(w, r, &command) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	server, err := h.Service.PublishTools(ctx, serverID, command.RevisionId)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	Write(w, 200, map[string]any{"data": server})
}
