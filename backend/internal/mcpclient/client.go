package mcpclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/veken/veken-mcp-gateway/internal/enterprise"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"github.com/veken/veken-mcp-gateway/internal/security"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

type headersTransport struct {
	lifetime context.Context
	// SDK cancellation notifications can use detached contexts. While the
	// session is negotiating they must still obey the connect deadline.
	handshake         atomic.Pointer[context.Context]
	base              http.RoundTripper
	headers           http.Header
	enterpriseHeaders http.Header
	origin            string
	serverID          uint
	generation        uint64
	oauthCfg          *model.ServerOAuthConfig
	oauthHTTPClient   *http.Client
	lastStatus        atomic.Int32
	retryAfter        atomic.Int64
}

type upstreamContext struct{ context.Context }

func (upstreamContext) Value(any) any { return nil }

// UpstreamContext preserves cancellation and deadlines while keeping the SDK's
// incoming transport metadata out of the independently negotiated upstream leg.
func UpstreamContext(ctx context.Context) context.Context {
	clean := trace.ContextWithSpan(upstreamContext{ctx}, trace.SpanFromContext(ctx))
	if tracer, ok := ctx.Value(tracerKey{}).(trace.Tracer); ok {
		clean = WithTracer(clean, tracer)
	}
	return clean
}

func (t *headersTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if !enterprise.SameOrigin(t.origin, req.URL.String()) {
		return nil, errors.New("unapproved upstream origin")
	}
	if handshake := t.handshake.Load(); handshake != nil {
		if err := (*handshake).Err(); err != nil {
			if req.Body != nil {
				_ = req.Body.Close()
			}
			return nil, err
		}
	}
	requestCtx, cancel := context.WithCancel(req.Context())
	var stop func() bool
	if t.lifetime != nil {
		stop = context.AfterFunc(t.lifetime, cancel)
		if t.lifetime.Err() != nil {
			cancel()
		}
	}
	cleanup := func() {
		if stop != nil {
			stop()
		}
		cancel()
	}
	cloned := req.Clone(requestCtx)
	cloned.Header = req.Header.Clone()
	cloned.Host = cloned.URL.Host
	for k, vs := range t.headers {
		if enterprise.ReservedHeader(k) {
			cleanup()
			return nil, errors.New("reserved static header")
		}
		cloned.Header[k] = append([]string(nil), vs...)
	}
	propagation.TraceContext{}.Inject(req.Context(), propagation.HeaderCarrier(cloned.Header))
	var oauth func() (string, error)
	if t.oauthCfg != nil {
		oauth = func() (string, error) {
			return security.DefaultOAuthManager().Token(requestCtx, t.oauthHTTPClient, t.serverID, t.generation, *t.oauthCfg)
		}
	}
	if err := enterprise.ApplyCredentials(cloned.Header, t.enterpriseHeaders, oauth); err != nil {
		cleanup()
		t.lastStatus.Store(http.StatusUnauthorized)
		return nil, fmt.Errorf("upstream credentials: %w", err)
	}
	response, err := t.base.RoundTrip(cloned)
	if err != nil {
		cleanup()
	} else {
		response.Body = &lifetimeBody{ReadCloser: response.Body, cleanup: cleanup}
	}
	if response != nil {
		t.lastStatus.Store(int32(response.StatusCode))
		t.retryAfter.Store(int64(parseRetryAfter(response.Header.Get("Retry-After"))))
	}
	return response, err
}

type lifetimeBody struct {
	io.ReadCloser
	once    sync.Once
	cleanup func()
}

func (b *lifetimeBody) Close() error { err := b.ReadCloser.Close(); b.once.Do(b.cleanup); return err }

// ConnectOptions configures optional per-connection forwarding and client capabilities.
type ConnectOptions struct {
	ForwardedHeaders       http.Header
	EnterpriseHeaders      http.Header
	DisablePooling         bool
	ClientCapabilities     *mcp.ClientCapabilities
	DisableMultiRoundTrip  bool
	ProgressHandler        func(context.Context, *mcp.ProgressNotificationClientRequest)
	ResourceUpdatedHandler func(context.Context, *mcp.ResourceUpdatedNotificationRequest)
}

func allowedParamHeaderSet(headers []string) map[string]bool {
	if len(headers) == 0 {
		return nil
	}
	out := make(map[string]bool, len(headers))
	for _, h := range headers {
		lower := strings.ToLower(strings.TrimSpace(h))
		if strings.HasPrefix(lower, "mcp-param-") {
			out[lower] = true
		}
	}
	return out
}

func Connect(ctx, lifetime context.Context, server *model.Server, forwarded http.Header) (*mcp.ClientSession, error) {
	return ConnectWithOptions(ctx, lifetime, server, ConnectOptions{ForwardedHeaders: forwarded})
}

func ConnectWithOptions(ctx, lifetime context.Context, server *model.Server, opts ConnectOptions) (*mcp.ClientSession, error) {
	session, _, err := connectWithTransport(ctx, DefaultHTTPTransport(), server, opts, lifetime)
	return session, err
}

func connect(ctx context.Context, server *model.Server, forwarded http.Header, lifetime context.Context) (*mcp.ClientSession, *headersTransport, error) {
	return connectWithTransport(ctx, DefaultHTTPTransport(), server, ConnectOptions{ForwardedHeaders: forwarded}, lifetime)
}

func connectWithTransport(ctx context.Context, base http.RoundTripper, server *model.Server, opts ConnectOptions, lifetime context.Context) (out *mcp.ClientSession, transportOut *headersTransport, returnErr error) {
	ctx, span := startProtocol(ctx, "initialize")
	defer func() { endProtocol(span, returnErr) }()
	ctx = UpstreamContext(ctx)
	headers := http.Header{}
	var stored map[string]string
	decryptedHeaders, decErr := security.DefaultCipher().Decrypt(server.Headers)
	if decErr != nil {
		return nil, nil, &UpstreamError{Category: "configuration", Stage: "connect", Message: decErr.Error(), cause: decErr}
	}
	if err := json.Unmarshal([]byte(decryptedHeaders), &stored); err != nil && decryptedHeaders != "" {
		return nil, nil, &UpstreamError{Category: "configuration", Stage: "connect", Message: "上游请求头配置损坏"}
	}
	for k, v := range stored {
		headers.Set(k, v)
	}
	if base == nil {
		base = DefaultHTTPTransport()
	}
	var oauthCfg *model.ServerOAuthConfig
	if server.AuthType == "oauth2_client_credentials" {
		decryptedOAuth, err := security.DefaultCipher().Decrypt(server.OAuthConfig)
		if err != nil {
			return nil, nil, &UpstreamError{Category: "configuration", Stage: "connect", Message: err.Error(), cause: err}
		}
		var parsed model.ServerOAuthConfig
		if err := json.Unmarshal([]byte(decryptedOAuth), &parsed); err != nil {
			return nil, nil, &UpstreamError{Category: "configuration", Stage: "connect", Message: "上游 OAuth2 配置损坏", cause: err}
		}
		oauthCfg = &parsed
	}
	// Only forward explicitly allowlisted mcp-param-* headers after schema validation.
	allowedParams := allowedParamHeaderSet(server.AllowedParamHeaders)
	for k, vs := range opts.ForwardedHeaders {
		lower := strings.ToLower(k)
		if strings.HasPrefix(lower, "mcp-param-") && allowedParams[lower] {
			headers[k] = vs
		}
	}
	oauthHC := &http.Client{Transport: base, Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	transport := &headersTransport{origin: *server.URL, base: base, headers: headers, enterpriseHeaders: opts.EnterpriseHeaders.Clone(), lifetime: lifetime, serverID: server.Id, generation: server.HealthGeneration, oauthCfg: oauthCfg, oauthHTTPClient: oauthHC}
	transport.handshake.Store(&ctx)
	hc := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	caps := opts.ClientCapabilities
	if caps == nil {
		caps = &mcp.ClientCapabilities{}
	}
	clientOpts := &mcp.ClientOptions{
		Capabilities:                caps,
		ProgressNotificationHandler: opts.ProgressHandler,
		ResourceUpdatedHandler:      opts.ResourceUpdatedHandler,
	}
	if opts.DisableMultiRoundTrip {
		clientOpts.MultiRoundTrip = &mcp.MultiRoundTripOptions{Disabled: true}
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "veken-mcp-gateway", Version: "0.1.0"}, clientOpts)
	RegisterCustomClientMethods(client)

	transportType := strings.TrimSpace(strings.ToLower(server.TransportType))
	disableStandaloneSSE := opts.ProgressHandler == nil && opts.ResourceUpdatedHandler == nil
	connectStreamable := func() (*mcp.ClientSession, error) {
		return client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: *server.URL, HTTPClient: hc, MaxRetries: -1, DisableStandaloneSSE: disableStandaloneSSE, MaxEventSize: 8 << 20}, &mcp.ClientSessionOptions{ProtocolVersion: model.ProtocolVersion})
	}
	connectSSE := func() (*mcp.ClientSession, error) {
		if lifetime == nil {
			lifetime = context.Background()
		}
		sseCtx, sseCancel := context.WithCancel(UpstreamContext(lifetime))
		initDone := make(chan struct{})
		stopInit := context.AfterFunc(ctx, func() {
			select {
			case <-initDone:
			default:
				sseCancel()
			}
		})
		s, err := client.Connect(sseCtx, &mcp.SSEClientTransport{Endpoint: *server.URL, HTTPClient: hc, MaxEventSize: 8 << 20}, &mcp.ClientSessionOptions{ProtocolVersion: "2024-11-05"})
		close(initDone)
		stopInit()
		if err != nil {
			sseCancel()
		}
		return s, err
	}

	var session *mcp.ClientSession
	var err error
	usedSSE := false
	switch transportType {
	case "sse":
		usedSSE = true
		session, err = connectSSE()
	case "auto":
		session, err = connectStreamable()
		if err != nil && ctx.Err() == nil {
			usedSSE = true
			session, err = connectSSE()
		}
	default:
		session, err = connectStreamable()
	}
	if err != nil {
		return nil, transport, classifyError(ctx, err, int(transport.lastStatus.Load()), "connect", time.Duration(transport.retryAfter.Load()))
	}
	negotiated := session.InitializeResult().ProtocolVersion
	supported := slices.Contains(model.SupportedProtocolVersions, negotiated) || (usedSSE && negotiated == "2024-11-05")
	if !supported {
		session.Close()
		return nil, transport, &UpstreamError{Category: "protocol", Stage: "connect", Message: "上游协商的 MCP 版本不受支持"}
	}
	transport.handshake.Store(nil)
	return session, transport, nil
}
func DiscoverTools(ctx context.Context, server *model.Server) ([]*mcp.Tool, string, error) {
	ctx = UpstreamContext(ctx)
	session, transport, err := connect(ctx, server, nil, ctx)
	if err != nil {
		return nil, "", err
	}
	defer session.Close()
	version := session.InitializeResult().ProtocolVersion
	tools := []*mcp.Tool{}
	seen := map[string]bool{}
	cursor := ""
	for pages := 0; pages < 100; pages++ {
		pageCtx, pageSpan := startProtocol(ctx, "tools/list")
		result, err := session.ListTools(pageCtx, &mcp.ListToolsParams{Cursor: cursor})
		pageSpan.SetAttributes(attribute.Int("mcp.page.index", pages))
		endProtocol(pageSpan, err)
		if err != nil {
			return nil, version, classifyError(ctx, err, int(transport.lastStatus.Load()), "list_tools", time.Duration(transport.retryAfter.Load()))
		}
		for _, tool := range result.Tools {
			if seen[tool.Name] {
				return nil, version, fmt.Errorf("上游返回重复工具名：%s", tool.Name)
			}
			seen[tool.Name] = true
			if len(tools) >= 5000 {
				return nil, version, errors.New("单个 Server 的工具数量超过 5000")
			}
			tools = append(tools, tool)
		}
		if result.NextCursor == "" {
			for _, tool := range tools {
				if err := validate(tool); err != nil {
					return nil, version, &DirectoryError{message: err.Error()}
				}
			}
			return tools, version, nil
		}
		if result.NextCursor == cursor {
			return nil, version, errors.New("上游分页游标未前进")
		}
		cursor = result.NextCursor
	}
	return nil, version, errors.New("上游工具分页超过 100 页")
}

func validate(t *mcp.Tool) (err error) {
	defer func() {
		if recover() != nil {
			err = fmt.Errorf("工具 %s 的 Schema 不符合 MCP 规范", t.Name)
		}
	}()
	s := mcp.NewServer(&mcp.Implementation{Name: "validator", Version: "1"}, nil)
	s.AddTool(t, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) { return nil, nil })
	return nil
}
