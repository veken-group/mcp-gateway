package mcpclient

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"time"
)

type headersTransport struct {
	base       http.RoundTripper
	headers    http.Header
	lastStatus atomic.Int32
}

type upstreamContext struct{ context.Context }

func (upstreamContext) Value(any) any { return nil }

// UpstreamContext preserves cancellation and deadlines while keeping the SDK's
// incoming transport metadata out of the independently negotiated upstream leg.
func UpstreamContext(ctx context.Context) context.Context { return upstreamContext{ctx} }

func (t *headersTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	cloned := req.Clone(req.Context())
	cloned.Header = req.Header.Clone()
	for k, vs := range t.headers {
		cloned.Header[k] = append([]string(nil), vs...)
	}
	response, err := t.base.RoundTrip(cloned)
	if response != nil {
		t.lastStatus.Store(int32(response.StatusCode))
	}
	return response, err
}
func Connect(ctx context.Context, server *model.Server, forwarded http.Header) (*mcp.ClientSession, error) {
	ctx = UpstreamContext(ctx)
	headers := http.Header{}
	var stored map[string]string
	if err := json.Unmarshal([]byte(server.Headers), &stored); err != nil && server.Headers != "" {
		return nil, errors.New("上游请求头配置损坏")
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
	transport := &headersTransport{base: http.DefaultTransport, headers: headers}
	hc := &http.Client{Timeout: 30 * time.Second, Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	client := mcp.NewClient(&mcp.Implementation{Name: "veken-mcp-gateway", Version: "0.1.0"}, &mcp.ClientOptions{Capabilities: &mcp.ClientCapabilities{}})
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: *server.URL, HTTPClient: hc, MaxRetries: -1, DisableStandaloneSSE: true, MaxEventSize: 8 << 20}, &mcp.ClientSessionOptions{ProtocolVersion: model.ProtocolVersion})
	if err != nil {
		return nil, connectionError(ctx, err, int(transport.lastStatus.Load()))
	}
	if !slices.Contains([]string{model.ProtocolVersion, "2025-11-25", "2025-06-18", "2025-03-26"}, session.InitializeResult().ProtocolVersion) {
		session.Close()
		return nil, fmt.Errorf("上游协商的 MCP 版本 %s 不受支持；需使用 2025-03-26 或更新版本的 Streamable HTTP 服务", session.InitializeResult().ProtocolVersion)
	}
	return session, nil
}
func DiscoverTools(ctx context.Context, server *model.Server) ([]*mcp.Tool, string, error) {
	ctx = UpstreamContext(ctx)
	session, err := Connect(ctx, server, nil)
	if err != nil {
		return nil, "", err
	}
	defer session.Close()
	version := session.InitializeResult().ProtocolVersion
	tools := []*mcp.Tool{}
	seen := map[string]bool{}
	cursor := ""
	for pages := 0; pages < 100; pages++ {
		result, err := session.ListTools(ctx, &mcp.ListToolsParams{Cursor: cursor})
		if err != nil {
			return nil, version, errors.New("已连接上游，但读取 tools/list 失败，请检查上游工具列表响应")
		}
		for _, tool := range result.Tools {
			if seen[tool.Name] {
				return nil, version, fmt.Errorf("上游返回重复工具名：%s", tool.Name)
			}
			seen[tool.Name] = true
			if len(tools) >= 5000 {
				return nil, version, errors.New("单个 Server 的工具数量超过 5000")
			}
			// Validate registration using the same SDK rules used by the gateway.
			if err := validate(tool); err != nil {
				return nil, version, err
			}
			tools = append(tools, tool)
		}
		if result.NextCursor == "" {
			return tools, version, nil
		}
		if result.NextCursor == cursor {
			return nil, version, errors.New("上游分页游标未前进")
		}
		cursor = result.NextCursor
	}
	return nil, version, errors.New("上游工具分页超过 100 页")
}

// Keep diagnostics actionable without returning arbitrary upstream bodies, URLs,
// session identifiers, or credentials to the management API.
func connectionError(ctx context.Context, err error, status int) error {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return errors.New("连接上游超时，请检查网络及服务响应速度")
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return errors.New("上游连接已取消")
	}
	var dns *net.DNSError
	if errors.As(err, &dns) {
		return errors.New("无法解析上游域名，请检查地址或 DNS 设置")
	}
	var cert *tls.CertificateVerificationError
	if errors.As(err, &cert) {
		return errors.New("上游 HTTPS 证书校验失败，请检查证书和域名")
	}
	switch status {
	case 401:
		return errors.New("上游返回 HTTP 401：需要认证，请配置有效的上游请求头")
	case 403:
		return errors.New("上游返回 HTTP 403：访问被拒绝，请检查凭证及访问策略")
	case 404:
		return errors.New("上游返回 HTTP 404：MCP 地址不存在，请检查完整路径")
	case 405:
		return errors.New("上游返回 HTTP 405：该地址不接受 MCP POST 请求，请确认使用 Streamable HTTP 入口")
	case 429:
		return errors.New("上游返回 HTTP 429：请求过于频繁，请稍后重试")
	}
	if status >= 300 && status < 400 {
		return fmt.Errorf("上游返回 HTTP %d 重定向，请直接填写最终 MCP 地址", status)
	}
	if status >= 400 {
		return fmt.Errorf("上游返回 HTTP %d，连接或协议协商失败；请确认该地址支持 Streamable HTTP", status)
	}
	var network net.Error
	if errors.As(err, &network) {
		return errors.New("网络连接失败，请检查上游地址及网络可达性")
	}
	return errors.New("上游连接或协议协商失败，请确认地址为有效的 Streamable HTTP MCP 入口")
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
