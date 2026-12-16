package mcpclient

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/veken/veken-mcp-gateway/internal/model"
)

// Error() only exposes a fixed diagnostic. The original cause is never serialized.
type UpstreamError struct {
	Category, Stage, Message string
	Code                     int
	RetryAfter               time.Duration
	cause                    error
}

func (e *UpstreamError) Error() string { return e.Message }
func (e *UpstreamError) Unwrap() error { return e.cause }

type DirectoryError struct{ message string }

func (e *DirectoryError) Error() string { return e.message }

func classifyError(ctx context.Context, err error, status int, stage string, retryAfter time.Duration) *UpstreamError {
	e := &UpstreamError{Category: "protocol", Stage: stage, Message: "上游 MCP 协议交互失败，请检查地址及协议兼容性", Code: status, RetryAfter: retryAfter, cause: err}
	var dns *net.DNSError
	var cert *tls.CertificateVerificationError
	var network net.Error
	var rpc *jsonrpc.Error
	switch {
	case errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled):
		e.Category = "cancelled"
		e.Message = "上游检查已取消"
	case errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded):
		e.Category = "timeout"
		e.Message = "上游响应超时"
	case status == 401 || status == 403:
		e.Category = "upstream_auth"
		e.Message = "上游拒绝凭证，请检查已配置的请求头"
	case status == 429:
		e.Category = "rate_limited"
		e.Message = "上游请求频率受限，请稍后重试"
	case status >= 300 && status < 500:
		e.Category = "endpoint"
		e.Message = "上游 MCP 地址无效或不接受协议请求，请检查最终地址"
	case status >= 500:
		e.Category = "network"
		e.Message = "上游服务返回错误"
	case errors.As(err, &cert):
		e.Category = "tls"
		e.Message = "上游 HTTPS 证书校验失败"
	case errors.As(err, &dns):
		e.Category = "network"
		e.Message = "上游域名解析失败"
	case errors.Is(err, ErrBlockedNetwork):
		e.Category = "security"
		e.Message = "上游地址指向受限内网或本机网络，已被安全策略拦截"
	case errors.As(err, &network):
		e.Category = "network"
		e.Message = "上游网络连接失败"
	case errors.As(err, &rpc):
		e.Code = int(rpc.Code)
		if rpc.Code == jsonrpc.CodeMethodNotFound {
			e.Category = "method_unsupported"
			e.Message = "上游不支持此探测方法"
		}
	}
	return e
}

func parseRetryAfter(value string) time.Duration {
	if seconds, err := strconv.ParseInt(value, 10, 32); err == nil && seconds > 0 {
		return time.Duration(seconds) * time.Second
	}
	if deadline, err := http.ParseTime(value); err == nil {
		if d := time.Until(deadline); d > 0 {
			return d
		}
	}
	return 0
}

// Probe only performs read-only protocol operations on a new short-lived session.
func Probe(ctx context.Context, server *model.Server, method string) (actual, version string, err error) {
	session, transport, err := connect(ctx, server, nil, ctx)
	if err != nil {
		return method, "", err
	}
	defer session.Close()
	version = session.InitializeResult().ProtocolVersion
	actual = method
	if method != "list_tools" {
		actual = "ping"
		pingCtx, pingSpan := startProtocol(ctx, "ping")
		err = session.Ping(UpstreamContext(pingCtx), nil)
		var rpc *jsonrpc.Error
		fallback := method == "auto" && errors.As(err, &rpc) && rpc.Code == jsonrpc.CodeMethodNotFound
		if fallback {
			pingSpan.AddEvent("fallback_to_tools_list")
			endProtocol(pingSpan, nil)
		} else {
			endProtocol(pingSpan, err)
		}
		if err == nil {
			return actual, version, nil
		}
		if !fallback {
			return actual, version, classifyError(ctx, err, int(transport.lastStatus.Load()), actual, time.Duration(transport.retryAfter.Load()))
		}
	}
	actual = "list_tools"
	listCtx, listSpan := startProtocol(ctx, "tools/list")
	_, err = session.ListTools(UpstreamContext(listCtx), nil)
	endProtocol(listSpan, err)
	if err != nil {
		err = classifyError(ctx, err, int(transport.lastStatus.Load()), actual, time.Duration(transport.retryAfter.Load()))
	}
	return
}
