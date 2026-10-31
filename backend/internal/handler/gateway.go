package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"github.com/veken/veken-mcp-gateway/internal/repo"
	"github.com/veken/veken-mcp-gateway/internal/service"
	"go.uber.org/zap"
)

type Gateway struct {
	Service *service.Gateway
	Log     *zap.SugaredLogger
}

func NewGateway(svc *service.Gateway, log *zap.SugaredLogger) *Gateway {
	return &Gateway{Service: svc, Log: log}
}

func Write(w http.ResponseWriter, status int, data any) {
	if value, ok := data.(map[string]any); ok {
		if _, rpc := value["jsonrpc"]; !rpc {
			value["success"] = status >= 200 && status < 300
			value["showType"] = 0
			if _, exists := value["code"]; !exists {
				value["code"] = 0
				if status >= 400 {
					value["code"] = status
				}
			}
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(data)
}
func (h *Gateway) fail(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	message := "操作失败，请稍后重试"
	var ve service.ValidationError
	var ce service.ConflictError
	var qe repo.QueryError
	switch {
	case errors.Is(err, service.ErrNotFound):
		status = 404
		message = err.Error()
	case errors.Is(err, service.ErrVirtualMCPNotFound):
		status = 404
		message = err.Error()
	case errors.Is(err, service.ErrConflict):
		status = 409
		message = err.Error()
	case errors.Is(err, service.ErrVirtualMCPDisabled), errors.Is(err, service.ErrUnifiedMCPDisabled):
		status = 403
		message = err.Error()
	case errors.As(err, &ce):
		status = 409
		message = err.Error()
	case errors.As(err, &ve):
		status = 400
		message = err.Error()
	case errors.As(err, &qe):
		status = 400
		message = err.Error()
	default:
		h.Log.Errorw("management request failed", "error", err)
	}
	Write(w, status, map[string]any{"code": status, "message": message})
}
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		Write(w, 400, map[string]any{"message": "请求格式有误，请检查填写内容"})
		return false
	}
	if d.Decode(new(any)) != io.EOF {
		Write(w, 400, map[string]any{"message": "请求只能包含一个 JSON 对象"})
		return false
	}
	return true
}
func id(w http.ResponseWriter, r *http.Request) (uint, bool) {
	v, e := strconv.ParseUint(chi.URLParam(r, "id"), 10, 32)
	if e != nil || v == 0 {
		Write(w, 400, map[string]any{"message": "记录 ID 无效"})
		return 0, false
	}
	return uint(v), true
}
func (h *Gateway) CallProtectionDefaults(w http.ResponseWriter, r *http.Request) {
	Write(w, 200, map[string]any{"data": h.Service.CallProtectionDefaults()})
}
func (h *Gateway) ListServers(w http.ResponseWriter, r *http.Request) {
	v, err := h.Service.Repo.ListServers(r.Context())
	if err != nil {
		h.fail(w, err)
		return
	}
	Write(w, 200, map[string]any{"data": v})
}
func (h *Gateway) Save(w http.ResponseWriter, r *http.Request) {
	var in model.ServerInput
	if !decode(w, r, &in) {
		return
	}
	var serverID uint
	if r.Method == http.MethodPut {
		serverID = in.Id
		if serverID == 0 && chi.URLParam(r, "id") == "" {
			h.fail(w, service.ValidationError{Message: "更新时必须提供 id"})
			return
		}
	}
	if chi.URLParam(r, "id") != "" {
		var ok bool
		serverID, ok = id(w, r)
		if !ok {
			return
		}
	}
	v, err := h.Service.Save(r.Context(), serverID, in)
	if err != nil {
		h.fail(w, err)
		return
	}
	Write(w, 200, map[string]any{"data": v})
}

func (h *Gateway) Catalog(w http.ResponseWriter, r *http.Request) {
	switch {
	case strings.Contains(r.URL.Path, "/tool-changes/"):
		serveCatalog(h, w, r, h.Service.Repo.ToolChangePage)
	case strings.Contains(r.URL.Path, "/sync-records/"):
		serveCatalog(h, w, r, h.Service.Repo.SyncRecordPage)
	case strings.Contains(r.URL.Path, "/servers/"):
		serveCatalog(h, w, r, h.Service.Repo.ServerPage)
	default:
		serveCatalog(h, w, r, h.Service.Repo.ToolPage)
	}
}
func (h *Gateway) BatchDelete(w http.ResponseWriter, r *http.Request) {
	var command struct {
		Ids []uint `json:"ids"`
	}
	if !decode(w, r, &command) {
		return
	}
	if len(command.Ids) == 0 || len(command.Ids) > 100 {
		h.fail(w, service.ValidationError{Message: "请选择 1 至 100 条服务记录"})
		return
	}
	seen := map[uint]bool{}
	for _, id := range command.Ids {
		if id == 0 || seen[id] {
			h.fail(w, service.ValidationError{Message: "记录 ID 无效或重复"})
			return
		}
		seen[id] = true
	}
	if err := h.Service.BatchDelete(r.Context(), command.Ids); err != nil {
		h.fail(w, err)
		return
	}
	Write(w, 200, map[string]any{"data": true})
}
func (h *Gateway) Sync(w http.ResponseWriter, r *http.Request) {
	serverID, ok := id(w, r)
	if !ok {
		return
	}
	v, err := h.Service.Sync(r.Context(), serverID)
	if err != nil {
		h.fail(w, err)
		return
	}
	Write(w, 200, map[string]any{"data": v})
}
func (h *Gateway) Test(w http.ResponseWriter, r *http.Request) {
	var in struct {
		model.ServerInput
		Id uint `json:"id"`
	}
	if !decode(w, r, &in) {
		return
	}
	count, version, err := h.Service.Test(r.Context(), in.Id, in.ServerInput)
	if err != nil {
		var ve service.ValidationError
		if errors.As(err, &ve) || errors.Is(err, service.ErrNotFound) {
			h.fail(w, err)
			return
		}
		Write(w, 422, map[string]any{"message": err.Error()})
		return
	}
	Write(w, 200, map[string]any{"data": map[string]any{"toolCount": count, "protocolVersion": version}})
}
func (h *Gateway) Delete(w http.ResponseWriter, r *http.Request) {
	serverID, ok := id(w, r)
	if !ok {
		return
	}
	if err := h.Service.Delete(r.Context(), serverID); err != nil {
		h.fail(w, err)
		return
	}
	Write(w, 200, map[string]any{"data": true})
}
func (h *Gateway) Enable(w http.ResponseWriter, r *http.Request) {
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
		Write(w, 400, map[string]any{"message": "缺少 enabled 字段"})
		return
	}
	if err := h.Service.Enable(r.Context(), recordID, *in.Enabled, strings.Contains(r.URL.Path, "/tools/")); err != nil {
		h.fail(w, err)
		return
	}
	Write(w, 200, map[string]any{"data": true})
}
func (h *Gateway) Tools(w http.ResponseWriter, r *http.Request) {
	tools, err := h.Service.Repo.Tools(r.Context(), false)
	if err != nil {
		h.fail(w, err)
		return
	}
	servers, err := h.Service.Repo.ListServers(r.Context())
	if err != nil {
		h.fail(w, err)
		return
	}
	byID := map[uint]model.Server{}
	for _, s := range servers {
		byID[s.Id] = s
	}
	result := []any{}
	for _, t := range tools {
		server, ok := byID[t.ServerId]
		if !ok {
			continue
		}
		var definition any
		if err = json.Unmarshal([]byte(t.Definition), &definition); err != nil {
			h.fail(w, err)
			return
		}
		result = append(result, map[string]any{"id": t.Id, "serverId": t.ServerId, "serverName": server.Name, "name": t.Name, "gatewayName": t.GatewayName, "enabled": t.Enabled, "available": t.Enabled && server.Enabled, "definition": definition})
	}
	Write(w, 200, map[string]any{"data": result})
}
func (h *Gateway) MCP(w http.ResponseWriter, r *http.Request) {
	h.Service.Calls.HTTP(http.HandlerFunc(h.serveMCP)).ServeHTTP(w, r)
}

// checkProtocol writes the MCP protocol error and returns false when unsupported.
func (h *Gateway) checkProtocol(w http.ResponseWriter, r *http.Request) bool {
	if r.Method == http.MethodPost && r.Header.Get("MCP-Protocol-Version") != model.ProtocolVersion {
		Write(w, 400, map[string]any{"jsonrpc": "2.0", "error": map[string]any{"code": mcp.CodeUnsupportedProtocolVersion, "message": "Unsupported protocol version", "data": map[string]any{"supported": []string{model.ProtocolVersion}, "requested": r.Header.Get("MCP-Protocol-Version")}}})
		return false
	}
	return true
}

func (h *Gateway) streamMCP(w http.ResponseWriter, r *http.Request, server *mcp.Server) {
	mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true, MaxRequestBodyBytes: 1 << 20, PropagateRequestCancellation: true}).ServeHTTP(w, r)
}

func (h *Gateway) serveMCP(w http.ResponseWriter, r *http.Request) {
	if !h.checkProtocol(w, r) {
		return
	}
	server, err := h.Service.MCPServer(r.Context())
	if err != nil {
		h.fail(w, err)
		return
	}
	h.streamMCP(w, r, server)
}
