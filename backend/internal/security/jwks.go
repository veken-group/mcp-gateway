package security

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

type jwkKey struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	Use string `json:"use"`
	Alg string `json:"alg"`
	N   string `json:"n"`
	E   string `json:"e"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

type jwksDocument struct {
	Keys []jwkKey `json:"keys"`
}

// JWKSVerifier validates OAuth 2.1 JWT access tokens against an authorization server JWKS endpoint.
type JWKSVerifier struct {
	jwksURL   string
	issuer    string
	audiences []string
	client    *http.Client

	mu          sync.Mutex
	keys        map[string]any
	fetchedAt   time.Time
	lastRefresh time.Time
}

func NewJWKSVerifier(jwksURL, issuer string, audiences []string, hc *http.Client) *JWKSVerifier {
	if hc == nil {
		hc = &http.Client{Timeout: 8 * time.Second}
	}
	var filtered []string
	for _, a := range audiences {
		if t := strings.TrimSpace(a); t != "" {
			filtered = append(filtered, t)
		}
	}
	return &JWKSVerifier{
		jwksURL:   strings.TrimSpace(jwksURL),
		issuer:    strings.TrimSpace(issuer),
		audiences: filtered,
		client:    hc,
		keys:      map[string]any{},
	}
}

func (v *JWKSVerifier) lookupKey(ctx context.Context, kid string) (any, error) {
	v.mu.Lock()
	fresh := time.Since(v.fetchedAt) < 5*time.Minute && len(v.keys) > 0
	if fresh {
		if k, ok := v.keys[kid]; ok {
			v.mu.Unlock()
			return k, nil
		}
		if kid == "" && len(v.keys) == 1 {
			for _, k := range v.keys {
				v.mu.Unlock()
				return k, nil
			}
		}
		if time.Since(v.lastRefresh) < 15*time.Second {
			v.mu.Unlock()
			return nil, errors.New("未找到匹配的签名公钥")
		}
	}
	v.lastRefresh = time.Now()
	v.mu.Unlock()

	if err := v.refresh(ctx); err != nil {
		return nil, err
	}

	v.mu.Lock()
	defer v.mu.Unlock()
	if k, ok := v.keys[kid]; ok {
		return k, nil
	}
	if kid == "" && len(v.keys) == 1 {
		for _, k := range v.keys {
			return k, nil
		}
	}
	return nil, errors.New("未找到匹配的签名公钥")
}

func (v *JWKSVerifier) refresh(ctx context.Context) error {
	if v.jwksURL == "" {
		return errors.New("未配置 jwks-url")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.jwksURL, nil)
	if err != nil {
		return err
	}
	resp, err := v.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("JWKS 请求返回状态码 %d", resp.StatusCode)
	}
	var doc jwksDocument
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		return err
	}
	parsed := make(map[string]any, len(doc.Keys))
	for _, k := range doc.Keys {
		pub, err := parseJWK(k)
		if err != nil {
			continue
		}
		parsed[k.Kid] = pub
	}
	v.mu.Lock()
	v.keys = parsed
	v.fetchedAt = time.Now()
	v.mu.Unlock()
	return nil
}

func parseJWK(k jwkKey) (any, error) {
	switch k.Kty {
	case "RSA":
		nb, err := base64.RawURLEncoding.DecodeString(k.N)
		if err != nil {
			return nil, err
		}
		eb, err := base64.RawURLEncoding.DecodeString(k.E)
		if err != nil {
			return nil, err
		}
		n := new(big.Int).SetBytes(nb)
		e := new(big.Int).SetBytes(eb)
		return &rsa.PublicKey{N: n, E: int(e.Int64())}, nil
	case "EC":
		var curve elliptic.Curve
		switch k.Crv {
		case "P-256":
			curve = elliptic.P256()
		case "P-384":
			curve = elliptic.P384()
		case "P-521":
			curve = elliptic.P521()
		default:
			return nil, fmt.Errorf("unsupported curve %s", k.Crv)
		}
		xb, err := base64.RawURLEncoding.DecodeString(k.X)
		if err != nil {
			return nil, err
		}
		yb, err := base64.RawURLEncoding.DecodeString(k.Y)
		if err != nil {
			return nil, err
		}
		return &ecdsa.PublicKey{
			Curve: curve,
			X:     new(big.Int).SetBytes(xb),
			Y:     new(big.Int).SetBytes(yb),
		}, nil
	default:
		return nil, fmt.Errorf("unsupported kty %s", k.Kty)
	}
}

func (v *JWKSVerifier) Verify(ctx context.Context, rawToken string) (*Principal, error) {
	claims := jwt.MapClaims{}
	opts := []jwt.ParserOption{
		jwt.WithValidMethods([]string{"RS256", "RS384", "RS512", "ES256", "ES384", "ES512"}),
		jwt.WithExpirationRequired(),
	}
	if v.issuer != "" {
		opts = append(opts, jwt.WithIssuer(v.issuer))
	}
	token, err := jwt.ParseWithClaims(rawToken, claims, func(tok *jwt.Token) (any, error) {
		kid, _ := tok.Header["kid"].(string)
		return v.lookupKey(ctx, kid)
	}, opts...)
	if err != nil || !token.Valid {
		return nil, errors.New("访问令牌无效或已过期")
	}

	if len(v.audiences) > 0 {
		audList, err := claims.GetAudience()
		if err != nil || len(audList) == 0 {
			return nil, errors.New("访问令牌缺少受众 aud")
		}
		matched := false
		for _, a := range audList {
			if slices.Contains(v.audiences, a) {
				matched = true
				break
			}
		}
		if !matched {
			return nil, errors.New("访问令牌受众 aud 不匹配当前网关")
		}
	}

	sub, _ := claims.GetSubject()
	name, _ := claims["name"].(string)
	team, _ := claims["team"].(string)
	if team == "" {
		team, _ = claims["dept"].(string)
	}
	scopes := extractJWTScopes(claims)

	claimMap := make(map[string]any, len(claims))
	for k, val := range claims {
		claimMap[k] = val
	}
	return &Principal{
		Kind:    "oauth2",
		Subject: sub,
		Name:    name,
		Owner:   sub,
		Team:    team,
		Scopes:  scopes,
		Claims:  claimMap,
	}, nil
}

func extractJWTScopes(claims jwt.MapClaims) []string {
	var out []string
	if raw, ok := claims["scope"].(string); ok {
		for _, part := range strings.Fields(raw) {
			out = append(out, part)
		}
	}
	switch scp := claims["scp"].(type) {
	case string:
		for _, part := range strings.Fields(scp) {
			if !slices.Contains(out, part) {
				out = append(out, part)
			}
		}
	case []any:
		for _, item := range scp {
			if s, ok := item.(string); ok && s != "" && !slices.Contains(out, s) {
				out = append(out, s)
			}
		}
	}
	return out
}
