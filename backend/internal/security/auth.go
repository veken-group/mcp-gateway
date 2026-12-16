package security

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"

	"github.com/veken/veken-mcp-gateway/internal/model"
)

// Principal describes the authenticated caller on /mcp* routes.
type Principal struct {
	Kind   string
	Subject string
	Name   string
	Owner  string
	Team   string
	Scopes []string
	Claims map[string]any
	APIKey *model.APIKey
}

type principalKey struct{}

func WithPrincipal(ctx context.Context, p *Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

func PrincipalFromContext(ctx context.Context) (*Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(*Principal)
	return p, ok && p != nil
}

func (p *Principal) ToMap() map[string]any {
	if p == nil {
		return map[string]any{
			"kind":          "anonymous",
			"authenticated": false,
			"subject":       "",
			"name":          "",
			"owner":         "",
			"team":          "",
			"scopes":        []string{},
			"claims":        map[string]any{},
		}
	}
	scopes := p.Scopes
	if scopes == nil {
		scopes = []string{}
	}
	claims := p.Claims
	if claims == nil {
		claims = map[string]any{}
	}
	return map[string]any{
		"kind":          p.Kind,
		"authenticated": p.Kind != "" && p.Kind != "anonymous",
		"subject":       p.Subject,
		"name":          p.Name,
		"owner":         p.Owner,
		"team":          p.Team,
		"scopes":        scopes,
		"claims":        claims,
	}
}

func GenerateAPIKey() (plaintext, prefix, hash string, err error) {
	buf := make([]byte, 24)
	if _, err = rand.Read(buf); err != nil {
		return "", "", "", err
	}
	plaintext = "vkn_" + hex.EncodeToString(buf)
	prefix = plaintext[:12]
	hash = HashAPIKey(plaintext)
	return plaintext, prefix, hash, nil
}

func HashAPIKey(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func MatchesToolPattern(pattern, toolName string) bool {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" {
		return false
	}
	if pattern == "*" || pattern == toolName {
		return true
	}
	if strings.HasSuffix(pattern, "*") {
		prefix := strings.TrimSuffix(pattern, "*")
		return strings.HasPrefix(toolName, prefix)
	}
	return false
}

func CheckAPIKeyAccess(key *model.APIKey, scope string, serverID uint, toolName string) bool {
	if key == nil || !key.Enabled {
		return false
	}
	if len(key.AllowedScopes) > 0 && !slices.Contains(key.AllowedScopes, "*") && !slices.Contains(key.AllowedScopes, scope) {
		return false
	}
	if serverID > 0 && len(key.AllowedServerIds) > 0 && !slices.Contains(key.AllowedServerIds, serverID) {
		return false
	}
	if toolName != "" && len(key.AllowedTools) > 0 {
		matched := false
		for _, pattern := range key.AllowedTools {
			if MatchesToolPattern(pattern, toolName) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}
