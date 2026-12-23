package enterprise

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	AssertionIssuer = "veken-mcp-gateway"
	AssertionTTL    = 60 * time.Second
)

var (
	ErrAssertionKeyNotConfigured = errors.New("L2 trusted_user_assertion requires VEKEN_MCP_ASSERTION_SIGNING_SEED")
	ErrSharedSecretNotAllowed    = errors.New("L1 shared_service env ref must start with allowed prefix")
	ErrSharedSecretMissing       = errors.New("L1 shared_service secret env variable is empty")
	ErrUserDelegatedUnsupported  = errors.New("L3 user_delegated_oauth is not enabled in Phase 1")
	ErrUnsupportedCredentialMode = errors.New("unsupported upstream credential mode")
)

// SanitizeOutboundHeaders strips ALL spoofable identity, forwarding, and caller
// auth headers before mcp-gateway injects its own L1/L2 upstream credentials.
func SanitizeOutboundHeaders(h http.Header) {
	if h == nil {
		return
	}
	for k := range h {
		if ReservedHeader(k) {
			delete(h, k)
		}
	}
}

func ReservedHeader(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	switch lower {
	case "host", "authorization", "proxy-authorization", "cookie", "forwarded", "x-real-ip", "true-client-ip":
		return true
	}
	if strings.HasPrefix(lower, "x-veken-") || strings.HasPrefix(lower, "x-forwarded-") {
		return true
	}
	return false
}

// SharedSecretBinding describes how an L1 shared_service credential maps to an
// outbound HTTP header without hardcoding secrets in DB or code.
type SharedSecretBinding struct {
	HeaderName string // Default: "Authorization"
	Prefix     string // e.g., "Bearer " (optional)
	EnvVarName string // Must start with allowed prefix (default VEKEN_MCP_UPSTREAM_SECRET_)
}

type upstreamAssertionClaims struct {
	jwt.RegisteredClaims
	TenantID      string   `json:"tenant_id,omitempty"`
	EmployeeNo    string   `json:"employee_no,omitempty"`
	DisplayName   string   `json:"display_name,omitempty"`
	DepartmentIDs []string `json:"department_ids,omitempty"`
	Roles         []string `json:"roles,omitempty"`
	InvocationID  string   `json:"invocation_id"`
	UpstreamID    string   `json:"upstream_id"`
}

// GatewayCredentialProvider implements CredentialProvider for L1 shared_service
// and L2 trusted_user_assertion with strict zero-token-passthrough isolation.
type GatewayCredentialProvider struct {
	assertionKey       ed25519.PrivateKey
	sharedSecretPrefix string
	envLookup          func(string) (string, bool)
	bindings           map[string]SharedSecretBinding
	now                func() time.Time
}

func NewGatewayCredentialProvider(cfg Config) (*GatewayCredentialProvider, error) {
	key, err := ParseEd25519Seed(cfg.AssertionSeedBase64)
	if err != nil {
		return nil, err
	}
	prefix := strings.TrimSpace(cfg.SharedSecretPrefix)
	if prefix == "" {
		prefix = DefaultSharedSecretEnv
	}
	return &GatewayCredentialProvider{
		assertionKey:       key,
		sharedSecretPrefix: prefix,
		envLookup:          os.LookupEnv,
		bindings:           map[string]SharedSecretBinding{},
		now:                time.Now,
	}, nil
}

// SetSharedBinding registers an L1 shared-service secret binding for an upstreamID.
func (p *GatewayCredentialProvider) SetSharedBinding(upstreamID string, binding SharedSecretBinding) {
	if p == nil {
		return
	}
	p.bindings[strings.TrimSpace(upstreamID)] = binding
}

// SetEnvLookup overrides env lookup (used in unit tests).
func (p *GatewayCredentialProvider) SetEnvLookup(fn func(string) (string, bool)) {
	if p != nil && fn != nil {
		p.envLookup = fn
	}
}

// AssertionPublicKey returns the Ed25519 public key corresponding to the L2 assertion key (or nil if unconfigured).
func (p *GatewayCredentialProvider) AssertionPublicKey() ed25519.PublicKey {
	if p == nil || len(p.assertionKey) != ed25519.PrivateKeySize {
		return nil
	}
	return p.assertionKey.Public().(ed25519.PublicKey)
}

func (p *GatewayCredentialProvider) ResolveUpstreamHeaders(
	_ context.Context,
	principal Principal,
	upstreamID string,
	mode CredentialMode,
	audience string,
	invocationID string,
) (UpstreamHeaders, error) {
	switch mode {
	case "", CredSharedService:
		return p.resolveSharedService(upstreamID, audience)
	case CredTrustedUserAssertion:
		return p.mintUserAssertion(principal, upstreamID, audience, invocationID)
	case CredUserDelegatedOAuth:
		return UpstreamHeaders{}, ErrUserDelegatedUnsupported
	default:
		return UpstreamHeaders{}, fmt.Errorf("%w: %q", ErrUnsupportedCredentialMode, mode)
	}
}

// ResolveSharedHeader resolves an explicit L1 header + env var binding.
func (p *GatewayCredentialProvider) ResolveSharedHeader(headerName, envVarName string) (UpstreamHeaders, error) {
	if ReservedHeader(headerName) && !strings.EqualFold(headerName, "Authorization") {
		return UpstreamHeaders{}, ErrSharedSecretNotAllowed
	}
	envVarName = strings.TrimSpace(envVarName)
	if envVarName == "" {
		return UpstreamHeaders{Headers: map[string]string{}}, nil
	}
	if !strings.HasPrefix(envVarName, p.sharedSecretPrefix) {
		return UpstreamHeaders{}, fmt.Errorf("%w: %q must start with %q", ErrSharedSecretNotAllowed, envVarName, p.sharedSecretPrefix)
	}
	val, ok := p.envLookup(envVarName)
	if !ok || strings.TrimSpace(val) == "" {
		return UpstreamHeaders{}, fmt.Errorf("%w: %s", ErrSharedSecretMissing, envVarName)
	}
	if strings.TrimSpace(headerName) == "" {
		headerName = "Authorization"
	}
	headerVal := strings.TrimSpace(val)
	if strings.EqualFold(headerName, "Authorization") && !strings.Contains(headerVal, " ") {
		headerVal = "Bearer " + headerVal
	}
	return UpstreamHeaders{
		Headers: map[string]string{
			headerName: headerVal,
		},
		ExpiresAt: p.now().Add(5 * time.Minute),
	}, nil
}

func (p *GatewayCredentialProvider) resolveSharedService(upstreamID, envRef string) (UpstreamHeaders, error) {
	if binding, ok := p.bindings[strings.TrimSpace(upstreamID)]; ok {
		if binding.EnvVarName == "" {
			return UpstreamHeaders{Headers: map[string]string{}}, nil
		}
		if !strings.HasPrefix(binding.EnvVarName, p.sharedSecretPrefix) {
			return UpstreamHeaders{}, fmt.Errorf("%w: %q must start with %q", ErrSharedSecretNotAllowed, binding.EnvVarName, p.sharedSecretPrefix)
		}
		val, exists := p.envLookup(binding.EnvVarName)
		if !exists || strings.TrimSpace(val) == "" {
			return UpstreamHeaders{}, fmt.Errorf("%w: %s", ErrSharedSecretMissing, binding.EnvVarName)
		}
		headerName := binding.HeaderName
		if ReservedHeader(headerName) && !strings.EqualFold(headerName, "Authorization") {
			return UpstreamHeaders{}, ErrSharedSecretNotAllowed
		}
		if strings.TrimSpace(headerName) == "" {
			headerName = "Authorization"
		}
		return UpstreamHeaders{
			Headers: map[string]string{
				headerName: binding.Prefix + strings.TrimSpace(val),
			},
			ExpiresAt: p.now().Add(5 * time.Minute),
		}, nil
	}
	if strings.TrimSpace(envRef) != "" && strings.HasPrefix(strings.TrimSpace(envRef), p.sharedSecretPrefix) {
		return p.ResolveSharedHeader("Authorization", envRef)
	}
	// If no env binding is configured, upstream server's encrypted static headers are used by mcpclient.
	return UpstreamHeaders{Headers: map[string]string{}}, nil
}

func (p *GatewayCredentialProvider) mintUserAssertion(
	principal Principal,
	upstreamID string,
	audience string,
	invocationID string,
) (UpstreamHeaders, error) {
	if len(p.assertionKey) != ed25519.PrivateKeySize {
		return UpstreamHeaders{}, ErrAssertionKeyNotConfigured
	}
	aud := strings.TrimSpace(audience)
	if aud == "" {
		aud = "upstream:" + strings.TrimSpace(upstreamID)
	}
	if aud == DefaultDataAudience || aud == DefaultAdminAudience {
		return UpstreamHeaders{}, fmt.Errorf("refusing to mint upstream assertion with gateway audience %q", aud)
	}
	if strings.TrimSpace(invocationID) == "" {
		invocationID = randomHex(12)
	}
	now := p.now().UTC()
	exp := now.Add(AssertionTTL)
	claims := upstreamAssertionClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    AssertionIssuer,
			Subject:   principal.UserID,
			Audience:  jwt.ClaimStrings{aud},
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(exp),
			ID:        randomHex(16),
		},
		TenantID:      principal.TenantID,
		EmployeeNo:    principal.EmployeeNo,
		DisplayName:   principal.DisplayName,
		DepartmentIDs: nonNilSlice(principal.DepartmentIDs),
		Roles:         nonNilSlice(principal.Roles),
		InvocationID:  invocationID,
		UpstreamID:    upstreamID,
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodEdDSA, claims)
	signed, err := tok.SignedString(p.assertionKey)
	if err != nil {
		return UpstreamHeaders{}, fmt.Errorf("sign L2 upstream assertion: %w", err)
	}
	return UpstreamHeaders{
		Headers: map[string]string{
			"Authorization":            "Bearer " + signed,
			"X-Veken-Assertion-Issuer": AssertionIssuer,
		},
		ExpiresAt: exp,
	}, nil
}

func randomHex(n int) string {
	buf := make([]byte, n)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}

// ApplyCredentials is the only final authentication step on both outbound transports.
// An explicit provider decision supersedes the server's OAuth client credentials.
func ApplyCredentials(dst, managed http.Header, oauthToken func() (string, error)) error {
	SanitizeOutboundHeaders(dst)
	if len(managed) != 0 {
		for k, values := range managed {
			if ReservedHeader(k) && !strings.EqualFold(k, "Authorization") && !strings.EqualFold(k, "X-Veken-Assertion-Issuer") {
				return ErrSharedSecretNotAllowed
			}
			dst[http.CanonicalHeaderKey(k)] = append([]string(nil), values...)
		}
		return nil
	}
	if oauthToken != nil {
		tok, err := oauthToken()
		if err != nil {
			return err
		}
		if tok == "" {
			return errors.New("empty upstream token")
		}
		dst.Set("Authorization", "Bearer "+tok)
	}
	return nil
}
