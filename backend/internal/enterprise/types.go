package enterprise

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"github.com/veken/veken-mcp-gateway/internal/security"
	"time"
)

// RiskLevel aligns with v3.0 5-tier enterprise tool governance.
type RiskLevel string

const (
	RiskReadPublic    RiskLevel = "read_public"
	RiskReadSensitive RiskLevel = "read_sensitive"
	RiskWriteLow      RiskLevel = "write_low"
	RiskWriteHigh     RiskLevel = "write_high"
	RiskCritical      RiskLevel = "critical"
)

func ValidRiskLevel(r RiskLevel) bool {
	switch r {
	case RiskReadPublic, RiskReadSensitive, RiskWriteLow, RiskWriteHigh, RiskCritical:
		return true
	default:
		return false
	}
}

// CredentialMode defines how mcp-gateway authenticates to an upstream MCP server.
type CredentialMode string

const (
	CredSharedService        CredentialMode = "shared_service"
	CredTrustedUserAssertion CredentialMode = "trusted_user_assertion"
	CredUserDelegatedOAuth   CredentialMode = "user_delegated_oauth"
)

func ValidCredentialMode(m CredentialMode) bool {
	switch m {
	case CredSharedService, CredTrustedUserAssertion, CredUserDelegatedOAuth:
		return true
	default:
		return false
	}
}

// Principal represents the verified caller identity on every MCP HTTP request.
// Matches mcp-gateway-enterprise/interfaces.go plus request-scoped JWT binding fields.
type Principal struct {
	Scope         string    `json:"-"`
	ExpiresAt     time.Time `json:"-"`
	TenantID      string    `json:"tenant_id"`
	UserID        string    `json:"user_id"` // Immutable internal UUID (never employee_no as primary key)
	EmployeeNo    string    `json:"employee_no"`
	DisplayName   string    `json:"display_name"`
	DepartmentIDs []string  `json:"department_ids"`
	Roles         []string  `json:"roles"`
	DeviceID      string    `json:"device_id"`
	SessionID     string    `json:"session_id"`
	AuthzVersion  int64     `json:"authz_version"`
	WorkloadID    string    `json:"workload_id"` // e.g., "capability-proxy" or "admin-bff"
	Slug          string    `json:"slug,omitempty"`
	RunID         string    `json:"run_id,omitempty"`
	TokenID       string    `json:"token_id,omitempty"`
}

func (p Principal) HasRole(role string) bool {
	for _, r := range p.Roles {
		if r == role {
			return true
		}
	}
	return false
}

// ToolInvocation describes the exact parsed MCP request after verifying
// MCP-Protocol-Version / Mcp-Method / Mcp-Name / Body consistency.
type ToolInvocation struct {
	PolicyVersion    int64
	Action           string
	Record           *InvocationRecord
	RequestID        string
	RunID            string
	VirtualMCPSlug   string
	Namespace        string
	RawToolName      string
	GatewayToolName  string
	ToolRevision     string
	RiskLevel        RiskLevel
	CanonicalArgs    []byte // Canonicalized JSON for approval digest binding
	ArgsDigestSHA256 string
	ApprovalID       string
}

// ToolDecision is the deterministic authorization outcome enforced by mcp-gateway.
type ToolDecision struct {
	ToolRevision     string
	Indeterminate    bool
	Allowed          bool
	RequiresApproval bool
	ApprovalID       string
	PolicyVersion    int64
	RiskLevel        RiskLevel
	DataScope        map[string]any // Server-enforced constraints (e.g., allowed departments)
	ReasonCode       string
	Detail           string
}

// Authenticator verifies every incoming HTTP request (both Admin and MCP Data Plane).
type Authenticator interface {
	AuthenticateDataPlane(ctx context.Context, authHeader string, workloadProof string) (Principal, error)
	AuthenticateAdminPlane(ctx context.Context, adminToken string, workloadProof string) (Principal, error)
}

// ToolAuthorizer performs real-time filtering for tools/list and strict enforcement for tools/call.
type ToolAuthorizer interface {
	FilterVisibleTools(ctx context.Context, p Principal, slug string, toolIDs []string) (allowedIDs []string, err error)
	EvaluateInvocation(ctx context.Context, p Principal, inv ToolInvocation) (ToolDecision, error)
	CheckApproval(ctx context.Context, p Principal, inv ToolInvocation) (bool, error)
	DispatchInvocation(ctx context.Context, p Principal, inv ToolInvocation) error
	RecordDecision(ctx context.Context, p Principal, inv ToolInvocation, dec ToolDecision) error
}

// UpstreamHeaders represents credentials/assertions injected by mcp-gateway on the final hop.
// Any client-supplied X-Veken-User-* headers MUST be stripped before applying these.
type UpstreamHeaders struct {
	Headers   map[string]string
	ExpiresAt time.Time
}

// CredentialProvider resolves L1/L2/L3 upstream credentials without token passthrough.
type CredentialProvider interface {
	ResolveUpstreamHeaders(ctx context.Context, p Principal, upstreamID string, mode CredentialMode, audience string, invocationID string) (UpstreamHeaders, error)
}

type principalCtxKey struct{}
type invocationCtxKey struct{}
type upstreamHeadersCtxKey struct{}

func WithPrincipal(ctx context.Context, p Principal) context.Context {
	ctx = security.WithPrincipal(ctx, p.SecurityPrincipal())
	return context.WithValue(ctx, principalCtxKey{}, p)
}

func (p Principal) SecurityPrincipal() *security.Principal {
	return &security.Principal{Kind: "enterprise", Subject: p.UserID, Name: p.DisplayName, Scopes: p.Roles, Claims: map[string]any{
		"sub": p.UserID, "user_id": p.UserID, "tenant_id": p.TenantID, "employee_no": p.EmployeeNo, "display_name": p.DisplayName, "department_ids": p.DepartmentIDs, "roles": p.Roles, "device_id": p.DeviceID, "session_id": p.SessionID, "authz_version": p.AuthzVersion,
	}}
}

func PrincipalFromContext(ctx context.Context) (Principal, bool) {
	if ctx == nil {
		return Principal{}, false
	}
	p, ok := ctx.Value(principalCtxKey{}).(Principal)
	return p, ok
}

func WithInvocation(ctx context.Context, inv ToolInvocation) context.Context {
	return context.WithValue(ctx, invocationCtxKey{}, inv)
}

func InvocationFromContext(ctx context.Context) (ToolInvocation, bool) {
	if ctx == nil {
		return ToolInvocation{}, false
	}
	inv, ok := ctx.Value(invocationCtxKey{}).(ToolInvocation)
	return inv, ok
}

func WithUpstreamHeaders(ctx context.Context, h UpstreamHeaders) context.Context {
	return context.WithValue(ctx, upstreamHeadersCtxKey{}, h)
}

func UpstreamHeadersFromContext(ctx context.Context) (UpstreamHeaders, bool) {
	if ctx == nil {
		return UpstreamHeaders{}, false
	}
	h, ok := ctx.Value(upstreamHeadersCtxKey{}).(UpstreamHeaders)
	return h, ok
}

// CanonicalizeJSON deterministically encodes a JSON payload with sorted keys
// and returns both the canonical bytes and its lowercase hex SHA-256 digest.
func CanonicalizeJSON(raw []byte) ([]byte, string) {
	if len(raw) == 0 {
		canonical := []byte("{}")
		sum := sha256.Sum256(canonical)
		return canonical, hex.EncodeToString(sum[:])
	}
	var decoded any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&decoded); err != nil {
		sum := sha256.Sum256(raw)
		return raw, hex.EncodeToString(sum[:])
	}
	canonical, err := json.Marshal(decoded)
	if err != nil {
		sum := sha256.Sum256(raw)
		return raw, hex.EncodeToString(sum[:])
	}
	sum := sha256.Sum256(canonical)
	return canonical, hex.EncodeToString(sum[:])
}
