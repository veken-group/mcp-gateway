package security

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/veken/veken-mcp-gateway/internal/model"
)

func TestCipherEncryptDecryptAndPlaintextCompat(t *testing.T) {
	c := NewCipher(rand.Text())
	fixture := `{"Authorization":"Bearer ` + rand.Text() + `"}`
	old := `{"X-Api-Key":"` + rand.Text() + `"}`
	if !c.Enabled() {
		t.Fatal("expected cipher to be enabled")
	}
	enc, err := c.Encrypt(fixture)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(enc, encryptedPrefix) {
		t.Fatalf("expected encrypted prefix, got %q", enc)
	}
	plain, err := c.Decrypt(enc)
	if err != nil || plain != fixture {
		t.Fatalf("decrypt = %q, err = %v", plain, err)
	}

	// Historical plaintext values remain readable.
	legacy, err := c.Decrypt(old)
	if err != nil || legacy != old {
		t.Fatalf("legacy decrypt = %q, err = %v", legacy, err)
	}

	wrong := NewCipher(rand.Text())
	if _, err := wrong.Decrypt(enc); err == nil {
		t.Fatal("expected decryption with wrong key to fail")
	}
}

func TestJWKSVerifierRS256(t *testing.T) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	nStr := base64.RawURLEncoding.EncodeToString(priv.PublicKey.N.Bytes())
	eStr := base64.RawURLEncoding.EncodeToString(big.NewInt(int64(priv.PublicKey.E)).Bytes())
	jwksSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"keys": []map[string]any{{
				"kty": "RSA",
				"kid": "key-1",
				"alg": "RS256",
				"use": "sig",
				"n":   nStr,
				"e":   eStr,
			}},
		})
	}))
	defer jwksSrv.Close()

	verifier := NewJWKSVerifier(jwksSrv.URL, "https://issuer.example.com", []string{"https://mcp.example.com"}, nil)

	sign := func(claims jwt.MapClaims) string {
		tok := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
		tok.Header["kid"] = "key-1"
		s, err := tok.SignedString(priv)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}

	validTok := sign(jwt.MapClaims{
		"iss":   "https://issuer.example.com",
		"aud":   []string{"https://mcp.example.com"},
		"sub":   "user-123",
		"dept":  "ops",
		"scope": "mcp:tools mcp:read",
		"exp":   time.Now().Add(time.Hour).Unix(),
	})
	principal, err := verifier.Verify(context.Background(), validTok)
	if err != nil {
		t.Fatalf("verify failed: %v", err)
	}
	if principal.Subject != "user-123" || principal.Team != "ops" || len(principal.Scopes) != 2 {
		t.Fatalf("unexpected principal: %+v", principal)
	}

	expiredTok := sign(jwt.MapClaims{
		"iss": "https://issuer.example.com",
		"aud": "https://mcp.example.com",
		"sub": "user-123",
		"exp": time.Now().Add(-time.Minute).Unix(),
	})
	if _, err := verifier.Verify(context.Background(), expiredTok); err == nil {
		t.Fatal("expected expired token to fail")
	}

	wrongAudTok := sign(jwt.MapClaims{
		"iss": "https://issuer.example.com",
		"aud": "https://other.example.com",
		"sub": "user-123",
		"exp": time.Now().Add(time.Hour).Unix(),
	})
	if _, err := verifier.Verify(context.Background(), wrongAudTok); err == nil {
		t.Fatal("expected mismatched audience token to fail")
	}
}

func TestPolicyEngineValidateAndEvaluate(t *testing.T) {
	eng := NewPolicyEngine()
	if err := eng.ValidateExpression(`tool.destructive && principal.team != "ops"`); err != nil {
		t.Fatalf("valid expr rejected: %v", err)
	}
	if err := eng.ValidateExpression(`"not-a-bool"`); err == nil {
		t.Fatal("expected non-bool expression to fail validation")
	}
	if err := eng.ValidateExpression(`principal.team == `); err == nil {
		t.Fatal("expected syntax error to fail validation")
	}

	policies := []model.AccessPolicy{
		{Name: "allow-team", Enabled: true, Priority: 50, Effect: "allow", Expression: `principal.claims["dept"] == "eng"`},
		{Name: "deny-destructive", Enabled: true, Priority: 100, Effect: "deny", Expression: `tool.destructive && principal.team != "ops"`},
	}

	ok, _, err := eng.Evaluate(policies, EvalInput{
		Principal:   &Principal{Kind: "oauth2", Team: "backend", Claims: map[string]any{"dept": "eng"}},
		EntryScope:  "global",
		EntryType:   "unified",
		ToolName:    "srv__read",
		Destructive: false,
		Action:      "call",
	})
	if err != nil || !ok {
		t.Fatalf("expected non-destructive eng call allowed, got ok=%v err=%v", ok, err)
	}

	ok, reason, err := eng.Evaluate(policies, EvalInput{
		Principal:   &Principal{Kind: "oauth2", Team: "backend", Claims: map[string]any{"dept": "eng"}},
		EntryScope:  "global",
		EntryType:   "unified",
		ToolName:    "srv__drop",
		Destructive: true,
		Action:      "call",
	})
	if err != nil || ok || !strings.Contains(reason, "deny-destructive") {
		t.Fatalf("expected destructive call denied by policy, got ok=%v reason=%q err=%v", ok, reason, err)
	}
}

func TestOAuthTokenManagerClientCredentials(t *testing.T) {
	var hits atomic.Int32
	tokenSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "tok-" + string(rune('0'+n)),
			"token_type":   "Bearer",
			"expires_in":   3600,
		})
	}))
	defer tokenSrv.Close()

	mgr := NewOAuthTokenManager()
	cfg := model.ServerOAuthConfig{
		TokenURL:     tokenSrv.URL,
		ClientID:     "cid",
		ClientSecret: rand.Text(),
		Scopes:       []string{"mcp:tools"},
	}
	t1, err := mgr.Token(context.Background(), nil, 42, 1, cfg)
	if err != nil || t1 != "tok-1" {
		t.Fatalf("first token = %q, err = %v", t1, err)
	}
	t2, err := mgr.Token(context.Background(), nil, 42, 1, cfg)
	if err != nil || t2 != "tok-1" || hits.Load() != 1 {
		t.Fatalf("expected cached token, got t2=%q hits=%d err=%v", t2, hits.Load(), err)
	}
	mgr.EvictServer(42)
	t3, err := mgr.Token(context.Background(), nil, 42, 1, cfg)
	if err != nil || t3 != "tok-2" || hits.Load() != 2 {
		t.Fatalf("expected refreshed token after evict, got t3=%q hits=%d err=%v", t3, hits.Load(), err)
	}
}

func TestCELRuntimeErrorsDeny(t *testing.T) {
	e := NewPolicyEngine()
	for _, effect := range []string{"allow", "deny"} {
		ok, _, err := e.Evaluate([]model.AccessPolicy{{Enabled: true, Effect: effect, Expression: `principal.claims.absent == "missing"`}}, EvalInput{})
		if err == nil || ok {
			t.Fatal(effect, "failed open")
		}
	}
}
