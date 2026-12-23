package enterprise

import (
	"context"
	"crypto/ed25519"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

var (
	ErrInvalidWorkloadProof = errors.New("invalid or missing X-Veken-Workload-Proof")
	ErrMissingBearerToken   = errors.New("missing Authorization Bearer token")
	ErrInvalidToken         = errors.New("invalid or expired EdDSA JWT")
	ErrTokenTTLTooLong      = errors.New("JWT lifetime exceeds maximum enterprise TTL")
	ErrInvalidWorkloadID    = errors.New("JWT workload_id does not match required plane workload")
	ErrAdminRoleRequired    = errors.New("admin role is required for Admin Plane access")
	ErrSlugMismatch         = errors.New("JWT slug claim does not match requested MCP endpoint")
)

type enterpriseJWTClaims struct {
	jwt.RegisteredClaims
	WorkloadID    string          `json:"workload_id"`
	TenantID      string          `json:"tenant_id"`
	EmployeeNo    string          `json:"employee_no"`
	DisplayName   string          `json:"display_name"`
	DepartmentIDs []string        `json:"department_ids"`
	Roles         []string        `json:"roles"`
	DeviceID      string          `json:"device_id"`
	SessionID     string          `json:"session_id"`
	AuthzVersion  int64           `json:"authz_version"`
	Slug          json.RawMessage `json:"slug"`
	RunID         string          `json:"run_id"`
	Scope         string          `json:"scope"`
}

// EdDSAAuthenticator implements Authenticator using strict Ed25519 EdDSA JWT
// verification combined with constant-time X-Veken-Workload-Proof verification.
type EdDSAAuthenticator struct {
	pubKey, adminPubKey ed25519.PublicKey
	issuer              string
	dataAudience        string
	adminAudience       string
	workloadProof       []byte
	adminWorkloadProof  []byte
	maxTTL              time.Duration
	now                 func() time.Time
}

func NewEdDSAAuthenticator(cfg Config) (*EdDSAAuthenticator, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	pub, err := ParseEd25519PublicKey(cfg.JWTPublicKeyBase64)
	if err != nil {
		return nil, err
	}
	admin, err := ParseEd25519PublicKey(cfg.AdminJWTPublicKeyBase64)
	if err != nil {
		return nil, err
	}
	return &EdDSAAuthenticator{adminPubKey: admin,
		pubKey:             pub,
		issuer:             strings.TrimSpace(cfg.JWTIssuer),
		dataAudience:       strings.TrimSpace(cfg.DataAudience),
		adminAudience:      strings.TrimSpace(cfg.AdminAudience),
		workloadProof:      []byte(strings.TrimSpace(cfg.WorkloadProof)),
		adminWorkloadProof: []byte(cfg.EffectiveAdminWorkloadProof()),
		maxTTL:             cfg.MaxTokenTTL(),
		now:                time.Now,
	}, nil
}

func (a *EdDSAAuthenticator) AuthenticateDataPlane(_ context.Context, authHeader string, workloadProof string) (Principal, error) {
	if !constantTimeEqual(a.workloadProof, []byte(strings.TrimSpace(workloadProof))) {
		return Principal{}, ErrInvalidWorkloadProof
	}
	rawToken, err := extractBearer(authHeader)
	if err != nil {
		return Principal{}, err
	}
	p, err := a.verifyJWT(rawToken, a.dataAudience)
	if err != nil {
		return Principal{}, err
	}
	if !p.CompleteDataIdentity() || p.AuthzVersion <= 0 || p.Slug == "*" {
		return Principal{}, ErrInvalidToken
	}
	if p.WorkloadID != "capability-proxy" {
		return Principal{}, fmt.Errorf("%w: got %q, want capability-proxy", ErrInvalidWorkloadID, p.WorkloadID)
	}
	return p, nil
}

func (a *EdDSAAuthenticator) AuthenticateAdminPlane(_ context.Context, adminToken string, workloadProof string) (Principal, error) {
	if !constantTimeEqual(a.adminWorkloadProof, []byte(strings.TrimSpace(workloadProof))) {
		return Principal{}, ErrInvalidWorkloadProof
	}
	rawToken, err := extractBearer(adminToken)
	if err != nil {
		return Principal{}, err
	}
	p, err := a.verifyJWT(rawToken, a.adminAudience)
	if err != nil {
		return Principal{}, err
	}
	if p.WorkloadID != "admin-bff" {
		return Principal{}, fmt.Errorf("%w: got %q, want admin-bff", ErrInvalidWorkloadID, p.WorkloadID)
	}
	if !p.HasRole("admin") {
		return Principal{}, ErrAdminRoleRequired
	}
	return p, nil
}

// VerifyPathSlug enforces that the JWT slug claim strictly matches /mcp/{slug}.
func VerifyPathSlug(p Principal, pathSlug string) error {
	expected := strings.TrimSpace(p.Slug)
	actual := strings.TrimSpace(pathSlug)
	if expected == "" || actual == "" || !constantTimeEqual([]byte(expected), []byte(actual)) {
		return fmt.Errorf("%w: token slug=%q path slug=%q", ErrSlugMismatch, expected, actual)
	}
	return nil
}

func (a *EdDSAAuthenticator) verifyJWT(rawToken, expectedAudience string) (Principal, error) {
	claims := &enterpriseJWTClaims{}
	opts := []jwt.ParserOption{
		jwt.WithValidMethods([]string{jwt.SigningMethodEdDSA.Alg()}),
		jwt.WithIssuer(a.issuer),
		jwt.WithAudience(expectedAudience),
		jwt.WithExpirationRequired(),
		jwt.WithIssuedAt(),

		jwt.WithTimeFunc(a.now),
	}
	token, err := jwt.ParseWithClaims(rawToken, claims, func(tok *jwt.Token) (any, error) {
		if tok.Method == nil || tok.Method.Alg() != jwt.SigningMethodEdDSA.Alg() {
			return nil, fmt.Errorf("unexpected signing method: %v", tok.Header["alg"])
		}
		if expectedAudience == a.adminAudience {
			return a.adminPubKey, nil
		}
		return a.pubKey, nil
	}, opts...)
	if err != nil || !token.Valid {
		return Principal{}, fmt.Errorf("%w: %v", ErrInvalidToken, err)
	}
	if len(claims.Audience) != 1 {
		return Principal{}, ErrInvalidToken
	}
	if strings.TrimSpace(claims.Subject) == "" {
		return Principal{}, fmt.Errorf("%w: missing sub claim", ErrInvalidToken)
	}
	if claims.IssuedAt == nil || claims.ExpiresAt == nil {
		return Principal{}, fmt.Errorf("%w: missing iat/exp", ErrInvalidToken)
	}
	lifetime := claims.ExpiresAt.Time.Sub(claims.IssuedAt.Time)
	if lifetime <= 0 || lifetime > a.maxTTL {
		return Principal{}, fmt.Errorf("%w: lifetime=%s max=%s", ErrTokenTTLTooLong, lifetime, a.maxTTL)
	}
	var slug string
	if claims.Slug != nil && json.Unmarshal(claims.Slug, &slug) != nil {
		return Principal{}, ErrInvalidToken
	}
	if expectedAudience == EmployeeAudience && (claims.Slug != nil || claims.Scope == "" || claims.AuthzVersion <= 0 || claims.WorkloadID != "capability-proxy") {
		return Principal{}, ErrInvalidToken
	}
	return Principal{
		Scope: claims.Scope, ExpiresAt: claims.ExpiresAt.Time,
		TenantID:      claims.TenantID,
		UserID:        claims.Subject,
		EmployeeNo:    claims.EmployeeNo,
		DisplayName:   claims.DisplayName,
		DepartmentIDs: nonNilSlice(claims.DepartmentIDs),
		Roles:         nonNilSlice(claims.Roles),
		DeviceID:      claims.DeviceID,
		SessionID:     claims.SessionID,
		AuthzVersion:  claims.AuthzVersion,
		WorkloadID:    claims.WorkloadID,
		Slug:          slug,
		RunID:         claims.RunID,
		TokenID:       claims.ID,
	}, nil
}

func extractBearer(authHeader string) (string, error) {
	trimmed := strings.TrimSpace(authHeader)
	if len(trimmed) <= 7 || !strings.EqualFold(trimmed[:7], "Bearer ") {
		return "", ErrMissingBearerToken
	}
	tok := strings.TrimSpace(trimmed[7:])
	if tok == "" {
		return "", ErrMissingBearerToken
	}
	return tok, nil
}

func constantTimeEqual(a, b []byte) bool {
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	return subtle.ConstantTimeCompare(a, b) == 1
}

func nonNilSlice(in []string) []string {
	if in == nil {
		return []string{}
	}
	out := make([]string, 0, len(in))
	for _, item := range in {
		if t := strings.TrimSpace(item); t != "" {
			out = append(out, t)
		}
	}
	return out
}
