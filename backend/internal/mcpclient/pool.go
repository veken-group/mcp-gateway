package mcpclient

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/veken/veken-mcp-gateway/internal/model"
)

const (
	maxIdleSessionsPerKey = 4
	sessionIdleTTL        = 2 * time.Minute
)

type poolKey struct {
	serverID      uint
	healthGen     uint64
	transportType string
	url           string
	headersHash   string
	capHash       string
}

type pooledSession struct {
	session   *mcp.ClientSession
	idleSince time.Time
}

// Pool caches healthy upstream MCP ClientSessions and shares a pooled http.Transport.
type Pool struct {
	mu            sync.Mutex
	policy        NetworkPolicy
	baseTransport *http.Transport
	idle          map[poolKey][]pooledSession
	closed        bool
}

// NewPool creates a session pool using the supplied NetworkPolicy.
func NewPool(policy NetworkPolicy) *Pool {
	return &Pool{
		policy:        policy,
		baseTransport: policy.NewHTTPTransport(),
		idle:          map[poolKey][]pooledSession{},
	}
}

// SetPolicy replaces the pool's NetworkPolicy and evicts all cached sessions.
func (p *Pool) SetPolicy(policy NetworkPolicy) {
	p.mu.Lock()
	oldTransport := p.baseTransport
	var toClose []*mcp.ClientSession
	for k, list := range p.idle {
		for _, item := range list {
			toClose = append(toClose, item.session)
		}
		delete(p.idle, k)
	}
	p.policy = policy
	p.baseTransport = policy.NewHTTPTransport()
	p.mu.Unlock()
	for _, s := range toClose {
		_ = s.Close()
	}
	if oldTransport != nil {
		oldTransport.CloseIdleConnections()
	}
}

func makePoolKey(server *model.Server, opts ConnectOptions) poolKey {
	url := ""
	if server.URL != nil {
		url = *server.URL
	}
	h := sha256.New()
	h.Write([]byte(server.Headers))
	h.Write([]byte{0})
	h.Write([]byte(server.AuthType))
	h.Write([]byte{0})
	h.Write([]byte(server.OAuthConfig))
	h.Write([]byte{0})
	allowed := allowedParamHeaderSet(server.AllowedParamHeaders)
	if len(allowed) > 0 && opts.ForwardedHeaders != nil {
		var keys []string
		for k := range opts.ForwardedHeaders {
			lower := strings.ToLower(k)
			if strings.HasPrefix(lower, "mcp-param-") && allowed[lower] {
				keys = append(keys, lower)
			}
		}
		slices.Sort(keys)
		for _, k := range keys {
			h.Write([]byte(k))
			h.Write([]byte{0})
			for _, v := range opts.ForwardedHeaders.Values(k) {
				h.Write([]byte(v))
				h.Write([]byte{0})
			}
		}
	}
	capBytes, _ := json.Marshal(opts.ClientCapabilities)
	capSum := sha256.Sum256(capBytes)
	return poolKey{
		serverID:      server.Id,
		healthGen:     server.HealthGeneration,
		transportType: server.TransportType,
		url:           url,
		headersHash:   hex.EncodeToString(h.Sum(nil)),
		capHash:       hex.EncodeToString(capSum[:]),
	}
}

// Acquire returns a connected ClientSession and a release callback.
// Callers must pass healthy=true when the session can be returned to the pool.
func (p *Pool) Acquire(ctx context.Context, server *model.Server, opts ConnectOptions) (*mcp.ClientSession, func(healthy bool), error) {
	// Never pool upstream sessions carrying per-request/per-user enterprise assertions.
	if opts.DisablePooling || len(opts.EnterpriseHeaders) > 0 {
		sess, err := p.ConnectUncached(ctx, context.Background(), server, opts)
		if err != nil {
			return nil, func(bool) {}, err
		}
		var once sync.Once
		return sess, func(bool) {
			once.Do(func() { _ = sess.Close() })
		}, nil
	}
	key := makePoolKey(server, opts)
	var reused *mcp.ClientSession
	var expired []*mcp.ClientSession

	p.mu.Lock()
	transport := p.baseTransport
	if !p.closed {
		list := p.idle[key]
		now := time.Now()
		for len(list) > 0 {
			last := list[len(list)-1]
			list = list[:len(list)-1]
			if now.Sub(last.idleSince) <= sessionIdleTTL {
				reused = last.session
				break
			}
			expired = append(expired, last.session)
		}
		if len(list) == 0 {
			delete(p.idle, key)
		} else {
			p.idle[key] = list
		}
	}
	p.mu.Unlock()

	for _, s := range expired {
		_ = s.Close()
	}

	if reused == nil {
		session, _, err := connectWithTransport(ctx, transport, server, opts, context.Background())
		if err != nil {
			return nil, func(bool) {}, err
		}
		reused = session
	}

	var once sync.Once
	release := func(healthy bool) {
		once.Do(func() {
			if !healthy {
				_ = reused.Close()
				return
			}
			p.mu.Lock()
			defer p.mu.Unlock()
			if p.closed || len(p.idle[key]) >= maxIdleSessionsPerKey {
				go func() { _ = reused.Close() }()
				return
			}
			p.idle[key] = append(p.idle[key], pooledSession{session: reused, idleSince: time.Now()})
		})
	}
	return reused, release, nil
}

// ConnectUncached establishes a dedicated upstream session using the pool's
// SSRF-protected transport without returning it to the idle cache.
func (p *Pool) ConnectUncached(ctx, lifetime context.Context, server *model.Server, opts ConnectOptions) (*mcp.ClientSession, error) {
	p.mu.Lock()
	transport := p.baseTransport
	p.mu.Unlock()
	if lifetime == nil {
		lifetime = context.Background()
	}
	session, _, err := connectWithTransport(ctx, transport, server, opts, lifetime)
	return session, err
}

// HTTPTransport returns the pool's SSRF-protected HTTP transport.
func (p *Pool) HTTPTransport() *http.Transport {
	if p == nil {
		return DefaultHTTPTransport()
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.baseTransport
}

// EvictServer closes and removes all idle sessions belonging to serverID.
func (p *Pool) EvictServer(serverID uint) {
	if p == nil || serverID == 0 {
		return
	}
	var toClose []*mcp.ClientSession
	p.mu.Lock()
	for k, list := range p.idle {
		if k.serverID == serverID {
			for _, item := range list {
				toClose = append(toClose, item.session)
			}
			delete(p.idle, k)
		}
	}
	p.mu.Unlock()
	for _, s := range toClose {
		_ = s.Close()
	}
}

// Close closes all pooled idle sessions and underlying idle HTTP connections.
func (p *Pool) Close() {
	if p == nil {
		return
	}
	var toClose []*mcp.ClientSession
	p.mu.Lock()
	p.closed = true
	transport := p.baseTransport
	for k, list := range p.idle {
		for _, item := range list {
			toClose = append(toClose, item.session)
		}
		delete(p.idle, k)
	}
	p.mu.Unlock()
	for _, s := range toClose {
		_ = s.Close()
	}
	if transport != nil {
		transport.CloseIdleConnections()
	}
}
