package handler

import (
	"net/http"
	"strconv"

	"github.com/ronannnn/infra/msg"
	"github.com/veken/veken-mcp-gateway/internal/model"
)

func testToolIdentity(w http.ResponseWriter, r *http.Request) (uint, string, bool) {
	serverId, err := strconv.ParseUint(r.URL.Query().Get("serverId"), 10, 32)
	name := r.URL.Query().Get("toolName")
	if err != nil || serverId == 0 || name == "" {
		WriteError(w, r, http.StatusBadRequest, msg.InvalidArgument, "request.missing_field", "请选择来源 Server 和工具")
		return 0, "", false
	}
	return uint(serverId), name, true
}
func (h *Gateway) ExecuteToolTest(w http.ResponseWriter, r *http.Request) {
	var in model.ToolTestInput
	if !decode(w, r, &in) {
		return
	}
	result, err := h.Service.ExecuteToolTest(r.Context(), in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	Write(w, 200, map[string]any{"data": result})
}
func (h *Gateway) TestToolDefinition(w http.ResponseWriter, r *http.Request) {
	serverId, name, ok := testToolIdentity(w, r)
	if !ok {
		return
	}
	definition, err := h.Service.TestToolDefinition(r.Context(), serverId, name)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	Write(w, 200, map[string]any{"data": definition})
}
