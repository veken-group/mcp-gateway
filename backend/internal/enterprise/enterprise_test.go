package enterprise_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/golang-jwt/jwt/v5"
	"github.com/veken/veken-mcp-gateway/internal/enterprise"
	"github.com/veken/veken-mcp-gateway/internal/mcpclient"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func genEd25519Keypair(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey, string, string) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return pub, priv, base64.StdEncoding.EncodeToString(pub), base64.StdEncoding.EncodeToString(priv.Seed())
}

func signEnterpriseJWT(t *testing.T, priv ed25519.PrivateKey, claims jwt.MapClaims) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodEdDSA, claims)
	s, err := tok.SignedString(priv)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestConfigFailClosedValidation(t *testing.T) {
	_, _, pubB64, seedB64 := genEd25519Keypair(t)

	valid := enterprise.DefaultConfig()
	valid.Enabled = true
	valid.JWTPublicKeyBase64 = pubB64
	_, _, valid.AdminJWTPublicKeyBase64, _ = genEd25519Keypair(t)
	valid.WorkloadProof = rand.Text() + rand.Text()
	valid.AdminWorkloadProof = rand.Text() + rand.Text()
	valid.AssertionSeedBase64 = seedB64
	if err := valid.Validate(); err != nil {
		t.Fatalf("expected valid config, got %v", err)
	}

	cases := []struct {
		name   string
		mutate func(*enterprise.Config)
	}{
		{"missing admin key", func(c *enterprise.Config) { c.AdminJWTPublicKeyBase64 = "" }},
		{"identical keys", func(c *enterprise.Config) { c.AdminJWTPublicKeyBase64 = c.JWTPublicKeyBase64 }},
		{"missing admin proof", func(c *enterprise.Config) { c.AdminWorkloadProof = "" }},
		{"identical proofs", func(c *enterprise.Config) { c.AdminWorkloadProof = c.WorkloadProof }},
		{"ttl", func(c *enterprise.Config) { c.MaxTokenTTLSeconds = 121 }},
		{"missing pubkey", func(c *enterprise.Config) { c.JWTPublicKeyBase64 = "" }},
		{"bad pubkey length", func(c *enterprise.Config) { c.JWTPublicKeyBase64 = base64.StdEncoding.EncodeToString([]byte("short")) }},
		{"missing workload proof", func(c *enterprise.Config) { c.WorkloadProof = "" }},
		{"same port data/admin", func(c *enterprise.Config) { c.AdminAddr = c.DataAddr }},
		{"unbound data interface", func(c *enterprise.Config) { c.DataAddr = ":18083" }},
		{"unbound admin interface", func(c *enterprise.Config) { c.AdminAddr = "[::]:18084" }},
		{"same audience", func(c *enterprise.Config) { c.AdminAudience = c.DataAudience }},
		{"bad assertion seed", func(c *enterprise.Config) { c.AssertionSeedBase64 = "not-valid-seed" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := valid
			tc.mutate(&cfg)
			if err := cfg.Validate(); err == nil {
				t.Fatalf("expected fail-closed error for %s", tc.name)
			}
		})
	}
}

func TestEdDSAAuthenticatorPlanesAndSlugBinding(t *testing.T) {
	pub, priv, pubB64, _ := genEd25519Keypair(t)
	cfg := enterprise.DefaultConfig()
	cfg.Enabled = true
	cfg.JWTPublicKeyBase64 = pubB64
	_, adminPriv, adminPub, _ := genEd25519Keypair(t)
	cfg.AdminJWTPublicKeyBase64 = adminPub
	cfg.WorkloadProof = rand.Text() + rand.Text()
	cfg.AdminWorkloadProof = rand.Text() + rand.Text()

	auth, err := enterprise.NewEdDSAAuthenticator(cfg)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()

	dataTok := signEnterpriseJWT(t, priv, jwt.MapClaims{
		"iss":            "veken-ai-server",
		"aud":            []string{"veken-mcp-gateway"},
		"sub":            "user-uuid-1",
		"iat":            now.Unix(),
		"exp":            now.Add(2 * time.Minute).Unix(),
		"jti":            "jti-1",
		"workload_id":    "capability-proxy",
		"tenant_id":      "veken",
		"employee_no":    "E1008",
		"display_name":   "王芳",
		"department_ids": []string{"dept_fin"},
		"roles":          []string{"employee", "finance"},
		"device_id":      "dev-1",
		"session_id":     "sess-1",
		"authz_version":  int64(7),
		"slug":           "veken-policy",
		"run_id":         "run-1",
	})

	p, err := auth.AuthenticateDataPlane(context.Background(), "Bearer "+dataTok, cfg.WorkloadProof)
	if err != nil {
		t.Fatalf("valid data plane token failed: %v", err)
	}
	if p.UserID != "user-uuid-1" || p.EmployeeNo != "E1008" || p.AuthzVersion != 7 || p.Slug != "veken-policy" {
		t.Fatalf("unexpected principal: %+v", p)
	}
	if err := enterprise.VerifyPathSlug(p, "veken-policy"); err != nil {
		t.Fatalf("expected matching slug to pass: %v", err)
	}
	if err := enterprise.VerifyPathSlug(p, "other-slug"); !errors.Is(err, enterprise.ErrSlugMismatch) {
		t.Fatalf("expected ErrSlugMismatch, got %v", err)
	}

	for _, aud := range [][]string{{cfg.DataAudience, cfg.AdminAudience}, {cfg.DataAudience, cfg.DataAudience}} {
		claims := jwt.MapClaims{"iss": cfg.JWTIssuer, "aud": aud, "sub": "user", "tenant_id": "t", "device_id": "d", "session_id": "s", "slug": "a", "workload_id": "capability-proxy", "iat": now.Unix(), "exp": now.Add(time.Minute).Unix()}
		if _, err := auth.AuthenticateDataPlane(t.Context(), "Bearer "+signEnterpriseJWT(t, priv, claims), cfg.WorkloadProof); err == nil {
			t.Fatal("accepted multiple audiences")
		}
	}
	wrongPlane := signEnterpriseJWT(t, priv, jwt.MapClaims{"iss": cfg.JWTIssuer, "aud": cfg.AdminAudience, "sub": "user", "workload_id": "admin-bff", "roles": []string{"admin"}, "iat": now.Unix(), "exp": now.Add(time.Minute).Unix()})
	if _, err := auth.AuthenticateAdminPlane(t.Context(), "Bearer "+wrongPlane, cfg.AdminWorkloadProof); err == nil {
		t.Fatal("data key accepted on admin plane")
	}
	// Wrong workload proof must fail.
	if _, err := auth.AuthenticateDataPlane(context.Background(), "Bearer "+dataTok, "wrong"); !errors.Is(err, enterprise.ErrInvalidWorkloadProof) {
		t.Fatalf("expected ErrInvalidWorkloadProof, got %v", err)
	}

	// Data token must be rejected on Admin Plane (audience isolation).
	if _, err := auth.AuthenticateAdminPlane(context.Background(), "Bearer "+dataTok, cfg.AdminWorkloadProof); err == nil {
		t.Fatal("expected data plane token to be rejected on admin plane")
	}

	// Alg confusion attack (HS256 signed with raw public key bytes) must fail.
	hsTok, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"iss":         "veken-ai-server",
		"aud":         []string{"veken-mcp-gateway"},
		"sub":         "attacker",
		"iat":         now.Unix(),
		"exp":         now.Add(2 * time.Minute).Unix(),
		"workload_id": "capability-proxy",
		"slug":        "veken-policy",
	}).SignedString([]byte(pub))
	if _, err := auth.AuthenticateDataPlane(context.Background(), "Bearer "+hsTok, cfg.WorkloadProof); err == nil {
		t.Fatal("expected HS256 alg-confusion token to be rejected")
	}

	// Excessive TTL must fail.
	longTok := signEnterpriseJWT(t, priv, jwt.MapClaims{
		"iss":         "veken-ai-server",
		"aud":         []string{"veken-mcp-gateway"},
		"sub":         "user-uuid-1",
		"iat":         now.Unix(),
		"exp":         now.Add(121 * time.Second).Unix(),
		"workload_id": "capability-proxy",
		"slug":        "veken-policy",
	})
	if _, err := auth.AuthenticateDataPlane(context.Background(), "Bearer "+longTok, cfg.WorkloadProof); !errors.Is(err, enterprise.ErrTokenTTLTooLong) {
		t.Fatalf("expected ErrTokenTTLTooLong, got %v", err)
	}

	// Admin token without admin role must fail with ErrAdminRoleRequired.
	nonAdminTok := signEnterpriseJWT(t, adminPriv, jwt.MapClaims{
		"iss":         "veken-ai-server",
		"aud":         []string{"veken-mcp-gateway-admin"},
		"sub":         "user-uuid-2",
		"iat":         now.Unix(),
		"exp":         now.Add(2 * time.Minute).Unix(),
		"workload_id": "admin-bff",
		"roles":       []string{"employee"},
	})
	if _, err := auth.AuthenticateAdminPlane(context.Background(), "Bearer "+nonAdminTok, cfg.AdminWorkloadProof); !errors.Is(err, enterprise.ErrAdminRoleRequired) {
		t.Fatalf("expected ErrAdminRoleRequired, got %v", err)
	}

	// Valid Admin token must succeed on Admin Plane and fail on Data Plane.
	adminTok := signEnterpriseJWT(t, adminPriv, jwt.MapClaims{
		"iss":         "veken-ai-server",
		"aud":         []string{"veken-mcp-gateway-admin"},
		"sub":         "admin-uuid-1",
		"employee_no": "E1001",
		"iat":         now.Unix(),
		"exp":         now.Add(2 * time.Minute).Unix(),
		"workload_id": "admin-bff",
		"roles":       []string{"employee", "admin"},
	})
	ap, err := auth.AuthenticateAdminPlane(context.Background(), "Bearer "+adminTok, cfg.AdminWorkloadProof)
	if err != nil || !ap.HasRole("admin") {
		t.Fatalf("valid admin token failed: %+v, err=%v", ap, err)
	}
	if _, err := auth.AuthenticateDataPlane(context.Background(), "Bearer "+adminTok, cfg.WorkloadProof); err == nil {
		t.Fatal("expected admin plane token to be rejected on data plane")
	}
}

func TestPolicyStoreDefaultDenyAndRoleDeptGovernance(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "policy.db")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if sqlDB, err := db.DB(); err == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}
	if err := db.AutoMigrate(&enterprise.EnterpriseToolPolicy{}, &model.Server{}, &model.Tool{}); err != nil {
		t.Fatal(err)
	}
	store, err := enterprise.NewPolicyStore(db, true)
	if err != nil {
		t.Fatal(err)
	}
	emp := enterprise.Principal{UserID: "u1", Roles: []string{"employee"}, DepartmentIDs: []string{"dept_fin"}}
	hr := enterprise.Principal{UserID: "u2", Roles: []string{"employee"}, DepartmentIDs: []string{"dept_hr"}}

	visible, err := store.FilterVisibleTools(context.Background(), emp, enterprise.BuiltinPolicySlug, []string{
		"lookup_company_policy", "get_it_support_contacts", "admin_reset_quota", "unregistered_tool",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(visible, []string{"lookup_company_policy", "get_it_support_contacts"}) {
		t.Fatalf("unexpected visible tools: %v", visible)
	}

	dec, err := store.AuthorizeInvocation(context.Background(), emp, enterprise.ToolInvocation{
		VirtualMCPSlug:  enterprise.BuiltinPolicySlug,
		GatewayToolName: "admin_reset_quota",
	})
	if err != nil || dec.Allowed || dec.ReasonCode != "TOOL_NOT_APPROVED" || dec.RiskLevel != enterprise.RiskCritical {
		t.Fatalf("expected TOOL_NOT_APPROVED/critical, got %+v err=%v", dec, err)
	}

	dec, err = store.AuthorizeInvocation(context.Background(), emp, enterprise.ToolInvocation{
		VirtualMCPSlug:  "upstream-crm",
		GatewayToolName: "crm__delete_customer",
	})
	if err != nil || dec.Allowed || dec.ReasonCode != "TOOL_UNREGISTERED_DEFAULT_DENY" {
		t.Fatalf("expected default-deny on unregistered tool, got %+v err=%v", dec, err)
	}

	// Approve a department-scoped tool via UpsertPolicy.
	ns, name, url := "fin", "Finance", "https://finance.example.invalid"
	server := model.Server{Namespace: &ns, Name: &name, URL: &url, Enabled: true}
	if err := db.Create(&server).Error; err != nil {
		t.Fatal(err)
	}
	tool := model.Tool{ServerId: server.Id, GatewayName: "fin__query_ledger", Name: "query_ledger", Enabled: true, Definition: `{"name":"query_ledger","inputSchema":{"type":"object"}}`}
	if err := db.Create(&tool).Error; err != nil {
		t.Fatal(err)
	}
	approved := true
	_, err = store.UpsertPolicy(context.Background(), "E1001", enterprise.PolicyUpsertInput{
		ToolID:             "finance-mcp:fin__query_ledger",
		RiskLevel:          enterprise.RiskReadSensitive,
		Approved:           &approved,
		AllowedRoles:       []string{"employee"},
		AllowedDepartments: []string{"dept_fin"},
	})
	if err != nil {
		t.Fatal(err)
	}
	decFin, _ := store.AuthorizeInvocation(context.Background(), emp, enterprise.ToolInvocation{
		VirtualMCPSlug:  "finance-mcp",
		GatewayToolName: "fin__query_ledger", ToolRevision: enterprise.ToolFingerprint(tool),
	})
	if !decFin.Allowed {
		t.Fatalf("expected finance user to be allowed, got %+v", decFin)
	}
	decHR, _ := store.AuthorizeInvocation(context.Background(), hr, enterprise.ToolInvocation{
		VirtualMCPSlug:  "finance-mcp",
		GatewayToolName: "fin__query_ledger", ToolRevision: enterprise.ToolFingerprint(tool),
	})
	if decHR.Allowed || decHR.ReasonCode != "DEPARTMENT_NOT_ALLOWED" {
		t.Fatalf("expected HR user to be denied by dept policy, got %+v", decHR)
	}
}

func TestCredentialProviderL1L2AndHeaderSanitization(t *testing.T) {
	pub, _, _, seedB64 := genEd25519Keypair(t)
	cfg := enterprise.DefaultConfig()
	cfg.AssertionSeedBase64 = seedB64

	creds, err := enterprise.NewGatewayCredentialProvider(cfg)
	if err != nil {
		t.Fatal(err)
	}
	fixtureKey := rand.Text()
	creds.SetEnvLookup(func(k string) (string, bool) {
		if k == "VEKEN_MCP_UPSTREAM_SECRET_ERP" {
			return fixtureKey, true
		}
		return "", false
	})

	// Anti-spoofing header sanitization.
	h := http.Header{
		"Authorization":           {"Bearer " + rand.Text()},
		"X-Veken-User-Id":         {"spoofed-root"},
		"X-Veken-User-Roles":      {"superadmin"},
		"X-Veken-Workload-Proof":  {rand.Text()},
		"X-Forwarded-For":         {"192.0.2.1"},
		"X-Forwarded-User":        {"evil"},
		"X-Real-Ip":               {"127.0.0.1"},
		"Cookie":                  {"sid=abc"},
		"Content-Type":            {"application/json"},
		"Mcp-Param-Tenant-Region": {"cn-east"},
	}
	enterprise.SanitizeOutboundHeaders(h)
	for _, forbidden := range []string{"Authorization", "X-Veken-User-Id", "X-Veken-User-Roles", "X-Veken-Workload-Proof", "X-Forwarded-For", "X-Forwarded-User", "X-Real-Ip", "Cookie"} {
		if h.Get(forbidden) != "" {
			t.Fatalf("header %s was not stripped", forbidden)
		}
	}
	if h.Get("Content-Type") != "application/json" || h.Get("Mcp-Param-Tenant-Region") != "cn-east" {
		t.Fatalf("safe headers unexpectedly modified: %+v", h)
	}

	// L1 shared_service.
	l1, err := creds.ResolveSharedHeader("X-ERP-Key", "VEKEN_MCP_UPSTREAM_SECRET_ERP")
	if err != nil || l1.Headers["X-ERP-Key"] != fixtureKey {
		t.Fatalf("unexpected L1 result: %+v err=%v", l1, err)
	}
	if _, err := creds.ResolveSharedHeader("Authorization", "PATH"); !errors.Is(err, enterprise.ErrSharedSecretNotAllowed) {
		t.Fatalf("expected non-prefixed env var to be rejected, got %v", err)
	}

	// L2 trusted_user_assertion (fresh 60s EdDSA JWT, zero token passthrough).
	principal := enterprise.Principal{
		TenantID:      "veken",
		UserID:        "uuid-user-42",
		EmployeeNo:    "E2042",
		DisplayName:   "张三",
		DepartmentIDs: []string{"dept_rd"},
		Roles:         []string{"employee", "rd_engineer"},
	}
	l2, err := creds.ResolveUpstreamHeaders(context.Background(), principal, "erp-mcp", enterprise.CredTrustedUserAssertion, "https://erp.example.invalid/mcp", "inv-99")
	if err != nil {
		t.Fatalf("L2 mint failed: %v", err)
	}
	rawAuth := l2.Headers["Authorization"]
	if !strings.HasPrefix(rawAuth, "Bearer ") {
		t.Fatalf("expected Bearer assertion JWT, got %q", rawAuth)
	}
	tokenStr := strings.TrimPrefix(rawAuth, "Bearer ")
	parsedClaims := jwt.MapClaims{}
	tok, err := jwt.ParseWithClaims(tokenStr, parsedClaims, func(tok *jwt.Token) (any, error) {
		return pub, nil
	}, jwt.WithValidMethods([]string{"EdDSA"}), jwt.WithIssuer(enterprise.AssertionIssuer), jwt.WithAudience("https://erp.example.invalid/mcp"))
	if err != nil || !tok.Valid {
		t.Fatalf("L2 assertion JWT verification failed: %v", err)
	}
	if parsedClaims["sub"] != "uuid-user-42" || parsedClaims["employee_no"] != "E2042" || parsedClaims["invocation_id"] != "inv-99" {
		t.Fatalf("unexpected L2 claims: %+v", parsedClaims)
	}
	expFloat, _ := parsedClaims["exp"].(float64)
	iatFloat, _ := parsedClaims["iat"].(float64)
	if int(expFloat-iatFloat) != 60 {
		t.Fatalf("expected 60s L2 assertion TTL, got %v", expFloat-iatFloat)
	}
}

func TestSSRFValidateURLAndAllowlist(t *testing.T) {
	strict, err := mcpclient.ParseNetworkPolicy(true, []string{"127.0.0.2/32:8818", "https://127.0.0.3:8818"})
	if err != nil {
		t.Fatal(err)
	}
	blockedURLs := []string{"http://127.0.0.2:8819/mcp", "http://127.0.0.3:8818/mcp",
		"http://127.0.0.1:8080/mcp",
		"http://[::1]:8080/mcp",
		"http://localhost:8080/mcp",
		"http://169.254.169.254/latest/meta-data",
		"http://[fd00::1]/mcp",
		"http://100.64.0.1/mcp",
		"http://127.0.0.50/mcp",
		"file:///etc/passwd",
		"gopher://127.0.0.1:6379",
		"http://user:" + rand.Text() + "@127.0.0.2:8818/mcp",
	}
	for _, u := range blockedURLs {
		if err := strict.ValidateURL(context.Background(), u); !errors.Is(err, mcpclient.ErrBlockedNetwork) {
			t.Fatalf("URL %q: expected ErrBlockedNetwork, got %v", u, err)
		}
	}
	allowedURLs := []string{
		"http://127.0.0.2:8818/mcp",
		"https://127.0.0.3:8818/mcp",
	}
	for _, u := range allowedURLs {
		if err := strict.ValidateURL(context.Background(), u); err != nil {
			t.Fatalf("URL %q: expected allowlisted URL to pass, got %v", u, err)
		}
	}
}
