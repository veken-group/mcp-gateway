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
	"github.com/veken/veken-mcp-gateway/internal/model"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

type headersTransport struct {
	lifetime   context.Context
	base       http.RoundTripper
	headers    http.Header
	lastStatus atomic.Int32
	retryAfter atomic.Int64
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
	requestCtx, cancel := context.WithCancel(req.Context())
	stop := context.AfterFunc(t.lifetime, cancel)
	if t.lifetime.Err() != nil {
		cancel()
	}
	cleanup := func() { stop(); cancel() }
	cloned := req.Clone(requestCtx)
	cloned.Header = req.Header.Clone()
	for k, vs := range t.headers {
		cloned.Header[k] = append([]string(nil), vs...)
	}
	propagation.TraceContext{}.Inject(req.Context(), propagation.HeaderCarrier(cloned.Header))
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

func Connect(ctx, lifetime context.Context, server *model.Server, forwarded http.Header) (*mcp.ClientSession, error) {
	session, _, err := connect(ctx, server, forwarded, lifetime)
	return session, err
}
func connect(ctx context.Context, server *model.Server, forwarded http.Header, lifetime context.Context) (out *mcp.ClientSession, transportOut *headersTransport, returnErr error) {
	ctx, span := startProtocol(ctx, "initialize")
	defer func() { endProtocol(span, returnErr) }()
	ctx = UpstreamContext(ctx)
	headers := http.Header{}
	var stored map[string]string
	if err := json.Unmarshal([]byte(server.Headers), &stored); err != nil && server.Headers != "" {
		return nil, nil, &UpstreamError{Category: "configuration", Stage: "connect", Message: "上游请求头配置损坏"}
	}
	for k, v := range stored {
		headers.Set(k, v)
	}
	// These values have already been checked against the namespaced tool schema by the SDK.
	for k, vs := range forwarded {
		if strings.HasPrefix(strings.ToLower(k), "mcp-param-") {
			headers[k] = vs
		}
	}
	transport := &headersTransport{base: http.DefaultTransport, headers: headers, lifetime: lifetime}
	hc := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	client := mcp.NewClient(&mcp.Implementation{Name: "veken-mcp-gateway", Version: "0.1.0"}, &mcp.ClientOptions{Capabilities: &mcp.ClientCapabilities{}})
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: *server.URL, HTTPClient: hc, MaxRetries: -1, DisableStandaloneSSE: true, MaxEventSize: 8 << 20}, &mcp.ClientSessionOptions{ProtocolVersion: model.ProtocolVersion})
	if err != nil {
		return nil, transport, classifyError(ctx, err, int(transport.lastStatus.Load()), "connect", time.Duration(transport.retryAfter.Load()))
	}
	if !slices.Contains([]string{model.ProtocolVersion, "2025-11-25", "2025-06-18", "2025-03-26"}, session.InitializeResult().ProtocolVersion) {
		session.Close()
		return nil, transport, &UpstreamError{Category: "protocol", Stage: "connect", Message: "上游协商的 MCP 版本不受支持"}
	}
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
