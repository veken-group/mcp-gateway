package enterprise

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/veken/veken-mcp-gateway/internal/model"
)

type rpcEnvelope struct {
	JSONRPC        string          `json:"jsonrpc"`
	ID             json.RawMessage `json:"id"`
	Method         string          `json:"method"`
	Params         json.RawMessage `json:"params"`
	InputResponses json.RawMessage `json:"inputResponses"`
	RequestState   json.RawMessage `json:"requestState"`
	Task           json.RawMessage `json:"task"`
}

type rpcToolCallParams struct {
	ProtocolVersion string                     `json:"protocolVersion"`
	InputResponses  json.RawMessage            `json:"inputResponses"`
	RequestState    json.RawMessage            `json:"requestState"`
	URI             string                     `json:"uri"`
	Task            json.RawMessage            `json:"task"`
	Meta            map[string]json.RawMessage `json:"_meta"`
	Name            string                     `json:"name"`
	Arguments       json.RawMessage            `json:"arguments"`
}

// WriteJSON writes a JSON response with no-store caching.
func WriteJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

// RequireDataPlaneAuth enforces EdDSA JWT + X-Veken-Workload-Proof + JWT slug == URL {slug}.
func RequireDataPlaneAuth(auth Authenticator) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if invalidHeaders(r) {
				WriteJSON(w, 400, map[string]string{"error": "HeaderMismatch"})
				return
			}
			if auth == nil {
				WriteJSON(w, http.StatusServiceUnavailable, map[string]any{
					"error":       "EnterpriseAuthUnavailable",
					"reason_code": "AUTH_NOT_CONFIGURED",
					"detail":      "enterprise authenticator is not initialized",
				})
				return
			}
			principal, err := auth.AuthenticateDataPlane(r.Context(), r.Header.Get("Authorization"), r.Header.Get("X-Veken-Workload-Proof"))
			if err != nil {
				WriteJSON(w, http.StatusUnauthorized, map[string]any{
					"error":       "Unauthorized",
					"reason_code": classifyAuthError(err),
					"detail":      err.Error(),
				})
				return
			}
			slug := chi.URLParam(r, "slug")
			if err := VerifyPathSlug(principal, slug); err != nil {
				WriteJSON(w, http.StatusForbidden, map[string]any{
					"error":       "SlugMismatch",
					"reason_code": "SLUG_MISMATCH",
					"detail":      err.Error(),
				})
				return
			}
			serveBoundSession(w, r, principal, next)
		})
	}
}

// RequireAdminPlaneAuth enforces EdDSA JWT (aud=veken-mcp-gateway-admin, roles includes "admin")
// and X-Veken-Workload-Proof for all Admin Plane endpoints.
func RequireAdminPlaneAuth(auth Authenticator) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if invalidHeaders(r) {
				WriteJSON(w, 400, map[string]string{"error": "HeaderMismatch"})
				return
			}
			if auth == nil {
				WriteJSON(w, http.StatusServiceUnavailable, map[string]any{
					"success": false,
					"code":    "UNAVAILABLE",
					"message": "enterprise admin authenticator is not initialized",
					"data":    nil,
				})
				return
			}
			principal, err := auth.AuthenticateAdminPlane(r.Context(), r.Header.Get("Authorization"), r.Header.Get("X-Veken-Workload-Proof"))
			if err != nil {
				status := http.StatusUnauthorized
				code := classifyAuthError(err)
				if errors.Is(err, ErrAdminRoleRequired) {
					status = http.StatusForbidden
					code = "FORBIDDEN"
				}
				WriteJSON(w, status, map[string]any{
					"success": false,
					"code":    code,
					"message": err.Error(),
					"data":    nil,
				})
				return
			}
			next.ServeHTTP(w, r.WithContext(WithPrincipal(r.Context(), principal)))
		})
	}
}

func classifyAuthError(err error) string {
	switch {
	case errors.Is(err, ErrInvalidWorkloadProof):
		return "INVALID_WORKLOAD_PROOF"
	case errors.Is(err, ErrMissingBearerToken):
		return "MISSING_BEARER_TOKEN"
	case errors.Is(err, ErrTokenTTLTooLong):
		return "TOKEN_TTL_EXCEEDED"
	case errors.Is(err, ErrInvalidWorkloadID):
		return "INVALID_WORKLOAD_ID"
	case errors.Is(err, ErrAdminRoleRequired):
		return "ADMIN_ROLE_REQUIRED"
	default:
		return "INVALID_TOKEN"
	}
}

const (
	metaKeyProtocolVersion    = "io.modelcontextprotocol/protocolVersion"
	metaKeyClientCapabilities = "io.modelcontextprotocol/clientCapabilities"
)

var approvalIDPattern = regexp.MustCompile(`^[0-9a-fA-F-]{36}$`)

func invalidHeaders(r *http.Request) bool {
	for k := range r.Header {
		if strings.HasPrefix(strings.ToLower(k), "mcp-param-") {
			return true
		}
	}
	for _, k := range []string{"Authorization", "X-Veken-Workload-Proof", "X-Veken-Approval-Id", "Mcp-Method", "Mcp-Name", sessionHeader, "MCP-Protocol-Version", "Origin", "Content-Type", "Last-Event-ID"} {
		vs := r.Header.Values(k)
		if len(vs) > 1 || len(vs) == 1 && (vs[0] == "" || strings.Contains(vs[0], ",")) {
			return true
		}
	}
	v := r.Header.Get("X-Veken-Approval-Id")
	return v != "" && !approvalIDPattern.MatchString(v)
}

func RequireEmployeePlaneAuth(a *EdDSAAuthenticator, scope string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if invalidHeaders(r) {
				WriteJSON(w, 400, map[string]string{"error": "HeaderMismatch"})
				return
			}
			raw, err := extractBearer(r.Header.Get("Authorization"))
			if a == nil || err != nil || !constantTimeEqual(a.workloadProof, []byte(r.Header.Get("X-Veken-Workload-Proof"))) {
				WriteJSON(w, 401, map[string]string{"error": "Unauthorized"})
				return
			}
			p, err := a.verifyJWT(raw, EmployeeAudience)
			if err != nil || p.TenantID == "" || p.DeviceID == "" || p.SessionID == "" || p.Slug != "" {
				WriteJSON(w, 401, map[string]string{"error": "Unauthorized"})
				return
			}
			if p.Scope != scope {
				WriteJSON(w, 403, map[string]string{"error": "Forbidden"})
				return
			}
			next.ServeHTTP(w, r.WithContext(WithPrincipal(r.Context(), p)))
		})
	}
}

// Adapt the identity already verified by RequireDataPlaneAuth. The SDK can
// reuse its initial connection context, but supplies TokenInfo on each POST.
func SDKIdentity(next http.Handler) http.Handler {
	return auth.RequireBearerToken(func(ctx context.Context, _ string, _ *http.Request) (*auth.TokenInfo, error) {
		p, ok := PrincipalFromContext(ctx)
		if !ok || !p.CompleteDataIdentity() {
			return nil, auth.ErrInvalidToken
		}
		inv, _ := InvocationFromContext(ctx)
		return &auth.TokenInfo{UserID: p.UserID, Expiration: p.ExpiresAt, Extra: map[string]any{"principal": p, "invocation": inv}}, nil
	}, nil)(next)
}
func FreshIdentity(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		extra := req.GetExtra()
		if extra == nil || extra.TokenInfo == nil {
			return nil, &jsonrpc.Error{Code: -32003, Message: "missing request identity"}
		}
		p, ok := extra.TokenInfo.Extra["principal"].(Principal)
		inv, valid := extra.TokenInfo.Extra["invocation"].(ToolInvocation)
		if !ok || !valid || !p.CompleteDataIdentity() || p.UserID != extra.TokenInfo.UserID || (method == "tools/call" && inv.VirtualMCPSlug != p.Slug) {
			return nil, &jsonrpc.Error{Code: -32003, Message: "invalid request identity"}
		}
		return next(WithInvocation(WithPrincipal(ctx, p), inv), method, req)
	}
}
func PrivateCache(_ context.Context, _ mcp.Request, c *mcp.Cacheable) {
	c.CacheScope = "private"
	c.TTLMs = 0
}

func VerifyMCPRequest(a ToolAuthorizer) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			bad := func() { WriteJSON(w, 400, map[string]string{"error": "HeaderMismatch"}) }
			if invalidHeaders(r) {
				bad()
				return
			}
			version := r.Header.Get("MCP-Protocol-Version")
			session := r.Header.Get(sessionHeader) != ""
			if r.Method != http.MethodPost {
				if !session || version == model.ProtocolVersion || !slices.Contains(model.SupportedProtocolVersions, version) || r.Header.Get("Mcp-Method") != "" || r.Header.Get("Mcp-Name") != "" {
					bad()
					return
				}
				next.ServeHTTP(w, r)
				return
			}
			body, err := io.ReadAll(io.LimitReader(r.Body, MaxMCPRequestBodyBytes+1))
			if len(body) > MaxMCPRequestBodyBytes {
				WriteJSON(w, 413, map[string]string{"error": "PayloadTooLarge"})
				return
			}
			var env rpcEnvelope
			var params rpcToolCallParams
			if err != nil || !UniqueJSON(body) || json.Unmarshal(body, &env) != nil || env.JSONRPC != "2.0" || env.Method == "" || (len(env.Params) > 0 && json.Unmarshal(env.Params, &params) != nil) {
				bad()
				return
			}
			if env.Method == "initialize" {
				if session || params.ProtocolVersion == "" || params.ProtocolVersion >= model.ProtocolVersion || version != "" && version != params.ProtocolVersion {
					bad()
					return
				}
				version = params.ProtocolVersion
				r.Header.Set("MCP-Protocol-Version", version)
			} else if version == "" {
				bad()
				return
			}
			if !slices.Contains(model.SupportedProtocolVersions, version) {
				WriteJSON(w, 400, map[string]any{"jsonrpc": "2.0", "id": env.ID, "error": map[string]any{"code": mcp.CodeUnsupportedProtocolVersion, "message": "Unsupported protocol version", "data": map[string]any{"supported": model.SupportedProtocolVersions, "requested": version}}})
				return
			}
			modern := version == model.ProtocolVersion
			if modern && session || !modern && !session && env.Method != "initialize" {
				bad()
				return
			}
			method, name := r.Header.Get("Mcp-Method"), r.Header.Get("Mcp-Name")
			expected := params.Name
			if env.Method == "resources/read" {
				expected = params.URI
			}
			named := env.Method == "tools/call" || env.Method == "resources/read" || env.Method == "prompts/get"
			if (modern || method != "") && method != env.Method || named && (strings.TrimSpace(expected) == "" || (modern || name != "") && name != expected) || !named && name != "" {
				bad()
				return
			}
			if UngovernedMethod(env.Method) || env.Task != nil || env.InputResponses != nil || env.RequestState != nil ||
				params.Task != nil || params.InputResponses != nil || params.RequestState != nil ||
				params.Meta["inputResponses"] != nil || params.Meta["requestState"] != nil || params.Meta["task"] != nil ||
				params.Meta["io.modelcontextprotocol/tasks"] != nil || params.Meta["io.modelcontextprotocol/related-task"] != nil {
				WriteJSON(w, 403, map[string]any{"jsonrpc": "2.0", "id": env.ID, "error": map[string]any{"code": -32601, "message": "Method not enabled"}})
				return
			}
			if modern {
				var metaVersion string
				var caps map[string]json.RawMessage
				if json.Unmarshal(params.Meta[metaKeyProtocolVersion], &metaVersion) != nil || metaVersion != version || json.Unmarshal(params.Meta[metaKeyClientCapabilities], &caps) != nil || caps == nil {
					bad()
					return
				}
			} else if params.Meta[metaKeyProtocolVersion] != nil || env.Method == "server/discover" {
				bad()
				return
			}
			accept := strings.ToLower(r.Header.Get("Accept"))
			if accept == "" || accept == "*/*" || !strings.Contains(accept, "text/event-stream") && strings.Contains(accept, "application/json") {
				r.Header.Set("Accept", "application/json, text/event-stream")
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
			ctx := r.Context()
			p, ok := PrincipalFromContext(ctx)
			if env.Method == "tools/list" || env.Method == "tools/call" {
				if !ok || !p.CompleteDataIdentity() || a == nil {
					WriteJSON(w, 403, map[string]string{"error": "ToolDenied"})
					return
				}
				inv := ToolInvocation{RequestID: middleware.GetReqID(ctx), RunID: p.RunID, VirtualMCPSlug: p.Slug, Action: env.Method, Record: &InvocationRecord{}}
				if env.Method == "tools/call" {
					target, args := params.Name, params.Arguments
					if target == "execute_tool" {
						var inner rpcToolCallParams
						if json.Unmarshal(args, &inner) != nil || inner.Name == "" || inner.Arguments == nil {
							bad()
							return
						}
						target, args = inner.Name, inner.Arguments
					}
					if len(args) > 0 && args[0] != '{' || strings.TrimSpace(target) != target || len(target) > 256 {
						bad()
						return
					}
					inv.GatewayToolName = target
					inv.CanonicalArgs, inv.ArgsDigestSHA256 = CanonicalizeJSON(args)
					inv.ApprovalID = r.Header.Get("X-Veken-Approval-Id")
					if params.Name != "describe_tool" && params.Name != "search_tools" {
						d, e := a.EvaluateInvocation(ctx, p, inv)
						inv.ToolRevision, inv.PolicyVersion, inv.RiskLevel = d.ToolRevision, d.PolicyVersion, d.RiskLevel
						ticketOK := false
						if e == nil && d.ReasonCode == "APPROVAL_REQUIRED" && inv.ApprovalID != "" {
							ticketOK, e = a.CheckApproval(ctx, p, inv)
							if !ticketOK {
								d.ReasonCode = "INVALID_APPROVAL"
							}
						}
						if e != nil || !d.Allowed && !ticketOK {
							if e != nil {
								d.Indeterminate = true
								d.Allowed = false
							}
							if a.RecordDecision(ctx, p, inv, d) != nil || e != nil {
								WriteJSON(w, 503, map[string]string{"error": "AuthorizationUnavailable"})
								return
							}
							WriteJSON(w, 403, map[string]any{"error": "ToolDenied", "reason_code": d.ReasonCode, "risk_level": d.RiskLevel, "requires_approval": d.RequiresApproval, "policy_version": d.PolicyVersion})
							return
						}
					}
					// Invalid SDK calls and failed routing never passed the dispatch gate.
					defer func() {
						if !inv.Record.Done.Load() {
							auditCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
							defer cancel()
							_ = a.RecordDecision(auditCtx, p, inv, ToolDecision{ReasonCode: "NOT_DISPATCHED"})
						}
					}()
				}
				ctx = WithInvocation(ctx, inv)
			}
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}
func UngovernedMethod(method string) bool {
	group, _, _ := strings.Cut(method, "/")
	switch group {
	case "tasks", "resources", "prompts", "skills", "completion":
		return true
	}
	return false
}
