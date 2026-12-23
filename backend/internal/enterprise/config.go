package enterprise

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultDataAddr        = "127.0.0.1:18083"
	DefaultAdminAddr       = "127.0.0.1:18084"
	DefaultJWTIssuer       = "veken-ai-server"
	EmployeeAudience       = "veken-mcp-gateway-employee"
	DefaultDataAudience    = "veken-mcp-gateway"
	DefaultAdminAudience   = "veken-mcp-gateway-admin"
	DefaultMaxTokenTTL     = 120 * time.Second
	DefaultSharedSecretEnv = "VEKEN_MCP_UPSTREAM_SECRET_"
	BuiltinPolicySlug      = "veken-policy"
	MaxMCPRequestBodyBytes = 2 << 20 // 2 MiB
)

// Config controls enterprise hardening mode (control/data plane separation,
// fail-closed EdDSA JWT + workload proof auth, default-deny ToolAuthorizer,
// L1/L2 credential isolation, SSRF enforcement, and built-in staging policy MCP).
type Config struct {
	bindNetwork             *net.IPNet
	Enabled                 bool     `mapstructure:"enabled"`
	DataAddr                string   `mapstructure:"data-addr"`
	AdminAddr               string   `mapstructure:"admin-addr"`
	AdminJWTPublicKeyBase64 string   `mapstructure:"admin-jwt-public-key"`
	JWTPublicKeyBase64      string   `mapstructure:"jwt-public-key"`
	JWTIssuer               string   `mapstructure:"jwt-issuer"`
	DataAudience            string   `mapstructure:"data-audience"`
	AdminAudience           string   `mapstructure:"admin-audience"`
	MaxTokenTTLSeconds      int      `mapstructure:"max-token-ttl-seconds"`
	WorkloadProof           string   `mapstructure:"workload-proof"`
	AdminWorkloadProof      string   `mapstructure:"admin-workload-proof"`
	AssertionSeedBase64     string   `mapstructure:"assertion-signing-seed"`
	PlaygroundEnabled       bool     `mapstructure:"playground-enabled"`
	BuiltinPolicyEnabled    *bool    `mapstructure:"-"`
	BuiltinSlug             string   `mapstructure:"-"`
	AllowedUpstreamCIDRs    []string `mapstructure:"allowed-upstream-cidrs"`
	SharedSecretPrefix      string   `mapstructure:"shared-secret-env-prefix"`
}

func DefaultConfig() Config {
	builtin := false
	return Config{
		Enabled:              false,
		DataAddr:             DefaultDataAddr,
		AdminAddr:            DefaultAdminAddr,
		JWTIssuer:            DefaultJWTIssuer,
		DataAudience:         DefaultDataAudience,
		AdminAudience:        DefaultAdminAudience,
		MaxTokenTTLSeconds:   int(DefaultMaxTokenTTL.Seconds()),
		PlaygroundEnabled:    false,
		BuiltinPolicyEnabled: &builtin,
		SharedSecretPrefix:   DefaultSharedSecretEnv,
	}
}

// ApplyEnv overlays VEKEN_MCP_* environment variables on top of TOML defaults.
func (c *Config) ApplyEnv() error {
	if c.DataAddr == "" {
		c.DataAddr = DefaultDataAddr
	}
	if c.AdminAddr == "" {
		c.AdminAddr = DefaultAdminAddr
	}
	if c.JWTIssuer == "" {
		c.JWTIssuer = DefaultJWTIssuer
	}
	if c.DataAudience == "" {
		c.DataAudience = DefaultDataAudience
	}
	if c.AdminAudience == "" {
		c.AdminAudience = DefaultAdminAudience
	}
	if c.MaxTokenTTLSeconds <= 0 {
		c.MaxTokenTTLSeconds = int(DefaultMaxTokenTTL.Seconds())
	}
	if c.SharedSecretPrefix == "" {
		c.SharedSecretPrefix = DefaultSharedSecretEnv
	}
	disabled := false
	c.BuiltinPolicyEnabled = &disabled
	c.BuiltinSlug = strings.TrimSpace(os.Getenv("VEKEN_MCP_BUILTIN_POLICY_SLUG"))
	if !regexp.MustCompile(`^[a-z][a-z0-9-]{0,47}$`).MatchString(c.PolicySlug()) {
		return errors.New("invalid VEKEN_MCP_BUILTIN_POLICY_SLUG")
	}

	if v, ok := os.LookupEnv("VEKEN_MCP_ENTERPRISE_MODE"); ok && strings.TrimSpace(v) != "" {
		parsed, err := strconv.ParseBool(strings.TrimSpace(v))
		if err != nil {
			return fmt.Errorf("VEKEN_MCP_ENTERPRISE_MODE: %w", err)
		}
		c.Enabled = parsed
	}
	if v := strings.TrimSpace(os.Getenv("VEKEN_MCP_DATA_ADDR")); v != "" {
		c.DataAddr = v
	}
	if v := strings.TrimSpace(os.Getenv("VEKEN_MCP_ADMIN_ADDR")); v != "" {
		c.AdminAddr = v
	}
	if name, ok := os.LookupEnv("VEKEN_MCP_BIND_IFACE"); ok {
		if !c.Enabled {
			return errors.New("VEKEN_MCP_BIND_IFACE requires enterprise mode")
		}
		if err := c.BindInterface(strings.TrimSpace(name)); err != nil {
			return err
		}
	}
	if v, ok := os.LookupEnv("VEKEN_MCP_ADMIN_JWT_PUBLIC_KEY"); ok {
		c.AdminJWTPublicKeyBase64 = strings.TrimSpace(v)
	}
	if v := strings.TrimSpace(os.Getenv("VEKEN_MCP_JWT_PUBLIC_KEY")); v != "" {
		c.JWTPublicKeyBase64 = v
	}
	if v := strings.TrimSpace(os.Getenv("VEKEN_MCP_JWT_ISSUER")); v != "" {
		c.JWTIssuer = v
	}
	if v := strings.TrimSpace(os.Getenv("VEKEN_MCP_DATA_AUDIENCE")); v != "" {
		c.DataAudience = v
	}
	if v := strings.TrimSpace(os.Getenv("VEKEN_MCP_ADMIN_AUDIENCE")); v != "" {
		c.AdminAudience = v
	}
	if v := strings.TrimSpace(os.Getenv("VEKEN_MCP_MAX_TOKEN_TTL_SECONDS")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 10 || n > 120 {
			return fmt.Errorf("VEKEN_MCP_MAX_TOKEN_TTL_SECONDS must be between 10 and 120")
		}
		c.MaxTokenTTLSeconds = n
	}
	if v := strings.TrimSpace(os.Getenv("VEKEN_MCP_WORKLOAD_PROOF")); v != "" {
		c.WorkloadProof = v
	}
	if v := strings.TrimSpace(os.Getenv("VEKEN_MCP_ADMIN_WORKLOAD_PROOF")); v != "" {
		c.AdminWorkloadProof = v
	}
	if v := strings.TrimSpace(os.Getenv("VEKEN_MCP_ASSERTION_SIGNING_SEED")); v != "" {
		c.AssertionSeedBase64 = v
	}
	if v, ok := os.LookupEnv("VEKEN_MCP_PLAYGROUND_ENABLED"); ok && strings.TrimSpace(v) != "" {
		parsed, err := strconv.ParseBool(strings.TrimSpace(v))
		if err != nil {
			return fmt.Errorf("VEKEN_MCP_PLAYGROUND_ENABLED: %w", err)
		}
		c.PlaygroundEnabled = parsed
	}
	if v, ok := os.LookupEnv("VEKEN_MCP_BUILTIN_POLICY_ENABLED"); ok && strings.TrimSpace(v) != "" {
		parsed, err := strconv.ParseBool(strings.TrimSpace(v))
		if err != nil {
			return fmt.Errorf("VEKEN_MCP_BUILTIN_POLICY_ENABLED: %w", err)
		}
		c.BuiltinPolicyEnabled = &parsed
	}
	if v, ok := os.LookupEnv("VEKEN_MCP_ALLOWED_UPSTREAM_CIDRS"); ok {
		c.AllowedUpstreamCIDRs = parseCSV(v)
	}
	if v := strings.TrimSpace(os.Getenv("VEKEN_MCP_SHARED_SECRET_ENV_PREFIX")); v != "" {
		c.SharedSecretPrefix = v
	}
	return nil
}

func parseCSV(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		trimmed := strings.TrimSpace(part)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func (c Config) IsBuiltinPolicyEnabled() bool {
	return c.BuiltinPolicyEnabled != nil && *c.BuiltinPolicyEnabled
}
func (c Config) PolicySlug() string {
	if c.BuiltinSlug != "" {
		return c.BuiltinSlug
	}
	return BuiltinPolicySlug
}
func (c Config) ReservedSlug(slug string) bool {
	return slug == BuiltinPolicySlug || slug == c.PolicySlug()
}

func (c Config) EffectiveAdminWorkloadProof() string {
	return strings.TrimSpace(c.AdminWorkloadProof)
}

func (c Config) MaxTokenTTL() time.Duration {
	if c.MaxTokenTTLSeconds <= 0 {
		return DefaultMaxTokenTTL
	}
	return time.Duration(c.MaxTokenTTLSeconds) * time.Second
}

// ParseEd25519PublicKey decodes a 32-byte Ed25519 public key from base64 (std or raw).
func ParseEd25519PublicKey(raw string) (ed25519.PublicKey, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, errors.New("missing VEKEN_MCP_JWT_PUBLIC_KEY")
	}
	decoded, err := decodeBase64Flexible(trimmed)
	if err != nil {
		return nil, fmt.Errorf("invalid base64 VEKEN_MCP_JWT_PUBLIC_KEY: %w", err)
	}
	if invalidSecret(trimmed) || uniform(decoded) || len(decoded) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("VEKEN_MCP_JWT_PUBLIC_KEY must decode to %d bytes, got %d", ed25519.PublicKeySize, len(decoded))
	}
	return ed25519.PublicKey(decoded), nil
}

// ParseEd25519Seed decodes a 32-byte Ed25519 private seed from base64.
func ParseEd25519Seed(raw string) (ed25519.PrivateKey, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	decoded, err := decodeBase64Flexible(trimmed)
	if err != nil {
		return nil, fmt.Errorf("invalid base64 VEKEN_MCP_ASSERTION_SIGNING_SEED: %w", err)
	}
	if invalidSecret(trimmed) || uniform(decoded) || len(decoded) != ed25519.SeedSize {
		return nil, fmt.Errorf("VEKEN_MCP_ASSERTION_SIGNING_SEED must decode to %d bytes, got %d", ed25519.SeedSize, len(decoded))
	}
	return ed25519.NewKeyFromSeed(decoded), nil
}

func decodeBase64Flexible(s string) ([]byte, error) {
	if b, err := base64.StdEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	if b, err := base64.RawStdEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	if b, err := base64.URLEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	return base64.RawURLEncoding.DecodeString(s)
}

// Validate fails closed if enterprise mode is enabled with missing or invalid security inputs.
func (c Config) Validate() error {
	if !c.Enabled {
		return nil
	}
	dataHost, dataPort, err := net.SplitHostPort(c.DataAddr)
	if err != nil || dataPort == "" {
		return fmt.Errorf("enterprise data-addr %q must be host:port", c.DataAddr)
	}
	adminHost, adminPort, err := net.SplitHostPort(c.AdminAddr)
	if err != nil || adminPort == "" {
		return fmt.Errorf("enterprise admin-addr %q must be host:port", c.AdminAddr)
	}
	// ApplyEnv resolves the configured interface before listener validation.
	for _, host := range []string{dataHost, adminHost} {
		ip := net.ParseIP(host)
		if ip == nil || !ip.IsLoopback() && (c.bindNetwork == nil || !c.bindNetwork.IP.Equal(ip)) {
			return errors.New("enterprise listeners require loopback or VEKEN_MCP_BIND_IFACE")
		}
	}
	if dataPort == adminPort && dataHost == adminHost {
		return fmt.Errorf("enterprise data-addr (%s) and admin-addr (%s) must listen on distinct ports", c.DataAddr, c.AdminAddr)
	}
	if c.MaxTokenTTLSeconds < 0 || c.MaxTokenTTLSeconds > 120 {
		return errors.New("max token TTL must not exceed 120s")
	}
	data, err := ParseEd25519PublicKey(c.JWTPublicKeyBase64)
	if err != nil {
		return err
	}
	admin, err := ParseEd25519PublicKey(c.AdminJWTPublicKeyBase64)
	if err != nil || data.Equal(admin) {
		return errors.New("independent VEKEN_MCP_ADMIN_JWT_PUBLIC_KEY required")
	}
	for _, proof := range []string{c.WorkloadProof, c.AdminWorkloadProof} {
		if len(proof) < 32 || proof != strings.TrimSpace(proof) || invalidSecret(proof) {
			return errors.New("independent VEKEN_MCP_WORKLOAD_PROOF and VEKEN_MCP_ADMIN_WORKLOAD_PROOF of 32+ characters required")
		}
	}
	if c.AdminWorkloadProof == c.WorkloadProof {
		return errors.New("identical workload proofs")
	}
	if strings.TrimSpace(c.JWTIssuer) == "" {
		return errors.New("enterprise fail-closed: jwt-issuer must not be empty")
	}
	if strings.TrimSpace(c.DataAudience) == "" || strings.TrimSpace(c.AdminAudience) == "" {
		return errors.New("enterprise fail-closed: data-audience and admin-audience must not be empty")
	}
	if strings.TrimSpace(c.DataAudience) == EmployeeAudience || strings.TrimSpace(c.AdminAudience) == EmployeeAudience || strings.TrimSpace(c.DataAudience) == strings.TrimSpace(c.AdminAudience) {
		return errors.New("enterprise fail-closed: data-audience and admin-audience must be distinct")
	}
	if strings.TrimSpace(c.AssertionSeedBase64) != "" {
		if _, err := ParseEd25519Seed(c.AssertionSeedBase64); err != nil {
			return fmt.Errorf("enterprise fail-closed: %w", err)
		}
	}
	return nil
}

func invalidSecret(s string) bool {
	t := strings.ToLower(s)
	return strings.ContainsAny(t, "<>\r\n") || strings.Contains(t, "change_me") || strings.Contains(t, "replace") || strings.Contains(t, "example")
}
func uniform(b []byte) bool {
	for _, v := range b {
		if v != b[0] {
			return false
		}
	}
	return true
}
func ValidateMasterKey(raw string) error {
	b, err := base64.StdEncoding.DecodeString(raw)
	if err != nil || len(b) < 32 || uniform(b) || invalidSecret(raw) {
		return errors.New("GATEWAY_MASTER_KEY must be base64 of at least 32 random bytes")
	}
	return nil
}
