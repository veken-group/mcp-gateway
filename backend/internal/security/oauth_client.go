package security

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"sync"

	"github.com/veken/veken-mcp-gateway/internal/model"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/clientcredentials"
)

type oauthKey struct {
	serverID   uint
	generation uint64
	configHash string
}

type cachedSource struct {
	source oauth2.TokenSource
}

// OAuthTokenManager caches per-server client_credentials token sources bound to SSRF-safe HTTP clients.
type OAuthTokenManager struct {
	mu      sync.Mutex
	sources map[oauthKey]cachedSource
}

func NewOAuthTokenManager() *OAuthTokenManager {
	return &OAuthTokenManager{sources: map[oauthKey]cachedSource{}}
}

var defaultOAuthManager = NewOAuthTokenManager()

func DefaultOAuthManager() *OAuthTokenManager {
	return defaultOAuthManager
}

func (m *OAuthTokenManager) EvictServer(serverID uint) {
	if m == nil || serverID == 0 {
		return
	}
	m.mu.Lock()
	for k := range m.sources {
		if k.serverID == serverID {
			delete(m.sources, k)
		}
	}
	m.mu.Unlock()
}

func (m *OAuthTokenManager) Token(ctx context.Context, hc *http.Client, serverID uint, generation uint64, cfg model.ServerOAuthConfig) (string, error) {
	if cfg.TokenURL == "" || cfg.ClientID == "" {
		return "", errors.New("上游 OAuth2 配置缺少 tokenUrl 或 clientId")
	}
	if hc != nil {
		ctx = context.WithValue(ctx, oauth2.HTTPClient, hc)
	}
	raw, _ := json.Marshal(cfg)
	sum := sha256.Sum256(raw)
	key := oauthKey{
		serverID:   serverID,
		generation: generation,
		configHash: hex.EncodeToString(sum[:]),
	}

	m.mu.Lock()
	entry, ok := m.sources[key]
	if !ok {
		cc := &clientcredentials.Config{
			ClientID:     cfg.ClientID,
			ClientSecret: cfg.ClientSecret,
			TokenURL:     cfg.TokenURL,
			Scopes:       append([]string(nil), cfg.Scopes...),
		}
		if cfg.Audience != "" {
			cc.EndpointParams = url.Values{"audience": []string{cfg.Audience}}
		}
		// Reuse a base context so cached refresh timers don't retain a dead request context;
		// TokenSource calls inside requests should use the passed hc with per-request deadlines via hc if needed,
		// or construct fresh token requests respecting ctx cancellation cleanly.
		entry = cachedSource{source: oauth2.ReuseTokenSource(nil, &ctxTokenSource{hc: hc, cc: cc})}
		if serverID != 0 {
			m.sources[key] = entry
		} // previews must never share tokens
	}
	m.mu.Unlock()

	tok, err := entry.source.Token()
	if err != nil {
		return "", err
	}
	return tok.AccessToken, nil
}

type ctxTokenSource struct {
	hc *http.Client
	cc *clientcredentials.Config
}

func (s *ctxTokenSource) Token() (*oauth2.Token, error) {
	ctx := context.Background()
	if s.hc != nil {
		ctx = context.WithValue(ctx, oauth2.HTTPClient, s.hc)
	}
	return s.cc.Token(ctx)
}
