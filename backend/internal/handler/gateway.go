package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/ronannnn/infra/data/query"
	"github.com/ronannnn/infra/msg"
	"github.com/veken/veken-mcp-gateway/internal/model"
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

func WriteError(w http.ResponseWriter, r *http.Request, status int, kind msg.Kind, reason, message string, fields ...msg.FieldIssue) {
	errBody := map[string]any{
		"kind":    string(kind),
		"reason":  reason,
		"message": message,
	}
	if len(fields) > 0 {
		errBody["fields"] = fields
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"success":   false,
		"showType":  0,
		"requestId": middleware.GetReqID(r.Context()),
		"error":     errBody,
	})
}

func (h *Gateway) fail(w http.ResponseWriter, r *http.Request, err error) {
	status := http.StatusInternalServerError
	kind := msg.Internal
	reason := "server.internal"
	message := "操作失败，请稍后重试"
	var fields []msg.FieldIssue
	var ve service.ValidationError
	var ce service.ConflictError
	var qErr *query.Error
	switch {
	case errors.Is(err, service.ErrNotFound), errors.Is(err, service.ErrVirtualMCPNotFound):
		status = http.StatusNotFound
		kind = msg.NotFound
		reason = "resource.not_found"
		message = err.Error()
	case errors.Is(err, service.ErrConflict):
		status = http.StatusConflict
		kind = msg.Conflict
		reason = "resource.version_conflict"
		message = err.Error()
	case errors.As(err, &ce):
		status = http.StatusConflict
		kind = msg.Conflict
		reason = "resource.conflict"
		message = err.Error()
	case errors.Is(err, service.ErrVirtualMCPDisabled), errors.Is(err, service.ErrUnifiedMCPDisabled):
		status = http.StatusForbidden
		kind = msg.PermissionDenied
		reason = "permission.denied"
		message = err.Error()
	case errors.As(err, &ve):
		status = http.StatusBadRequest
		kind = msg.InvalidArgument
		reason = "request.invalid"
		message = err.Error()
	case errors.As(err, &qErr):
		status = http.StatusBadRequest
		kind = msg.InvalidArgument
		reason = "query." + qErr.Code
		message = qErr.Message
		if qErr.Code == "forbidden" {
			status = http.StatusForbidden
			kind = msg.PermissionDenied
		} else if qErr.Code == "budget" {
			kind = msg.ResourceExhausted
		}
		fields = []msg.FieldIssue{{Field: qErr.Path, Rule: qErr.Code, Message: qErr.Message, Expected: qErr.Message}}
	default:
		h.Log.Errorw("management request failed", "error", err)
	}
	WriteError(w, r, status, kind, reason, message, fields...)
}
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		WriteError(w, r, http.StatusBadRequest, msg.InvalidArgument, "request.invalid_json", "请求格式有误，请检查填写内容")
		return false
	}
	if d.Decode(new(any)) != io.EOF {
		WriteError(w, r, http.StatusBadRequest, msg.InvalidArgument, "request.trailing_json", "请求只能包含一个 JSON 对象")
		return false
	}
	return true
}
func id(w http.ResponseWriter, r *http.Request) (uint, bool) {
	v, e := strconv.ParseUint(chi.URLParam(r, "id"), 10, 32)
	if e != nil || v == 0 {
		WriteError(w, r, http.StatusBadRequest, msg.InvalidArgument, "request.invalid_id", "记录 ID 无效")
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
		h.fail(w, r, err)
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
			h.fail(w, r, service.ValidationError{Message: "更新时必须提供 id"})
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
		h.fail(w, r, err)
		return
	}
	Write(w, 200, map[string]any{"data": v})
}

func (h *Gateway) BatchDelete(w http.ResponseWriter, r *http.Request) {
	var command struct {
		Ids []uint `json:"ids"`
	}
	if !decode(w, r, &command) {
		return
	}
	if len(command.Ids) == 0 || len(command.Ids) > 100 {
		h.fail(w, r, service.ValidationError{Message: "请选择 1 至 100 条服务记录"})
		return
	}
	seen := map[uint]bool{}
	for _, id := range command.Ids {
		if id == 0 || seen[id] {
			h.fail(w, r, service.ValidationError{Message: "记录 ID 无效或重复"})
			return
		}
		seen[id] = true
	}
	if err := h.Service.BatchDelete(r.Context(), command.Ids); err != nil {
		h.fail(w, r, err)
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
		h.fail(w, r, err)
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
			h.fail(w, r, err)
			return
		}
		WriteError(w, r, http.StatusUnprocessableEntity, msg.BusinessRule, "server.test_failed", err.Error())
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
		h.fail(w, r, err)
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
		WriteError(w, r, http.StatusBadRequest, msg.InvalidArgument, "request.missing_field", "缺少 enabled 字段")
		return
	}
	if err := h.Service.Enable(r.Context(), recordID, *in.Enabled, strings.Contains(r.URL.Path, "/tools/")); err != nil {
		h.fail(w, r, err)
		return
	}
	Write(w, 200, map[string]any{"data": true})
}
func (h *Gateway) Tools(w http.ResponseWriter, r *http.Request) {
	tools, err := h.Service.Repo.Tools(r.Context(), false)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	servers, err := h.Service.Repo.ListServers(r.Context())
	if err != nil {
		h.fail(w, r, err)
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
			h.fail(w, r, err)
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
	if r.Method == http.MethodPost {
		ver := strings.TrimSpace(r.Header.Get("MCP-Protocol-Version"))
		if ver != "" && !slices.Contains(model.SupportedProtocolVersions, ver) {
			Write(w, 400, map[string]any{"jsonrpc": "2.0", "error": map[string]any{"code": mcp.CodeUnsupportedProtocolVersion, "message": "Unsupported protocol version", "data": map[string]any{"supported": model.SupportedProtocolVersions, "requested": ver}}})
			return false
		}
	}
	return true
}

func (h *Gateway) serveCachedMCP(w http.ResponseWriter, r *http.Request, stateless, stateful http.Handler) {
	if r.Method == http.MethodPost && strings.TrimSpace(r.Header.Get("MCP-Protocol-Version")) == model.ProtocolVersion && r.Header.Get("Mcp-Session-Id") == "" {
		stateless.ServeHTTP(w, r)
		return
	}
	stateful.ServeHTTP(w, r)
}

func (h *Gateway) serveMCP(w http.ResponseWriter, r *http.Request) {
	if !h.checkProtocol(w, r) {
		return
	}
	stateless, stateful, err := h.Service.GlobalMCPHandlers(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.serveCachedMCP(w, r, stateless, stateful)
}
