package observation

import (
	"context"
	"errors"
	"strconv"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/veken/veken-mcp-gateway/internal/mcpclient"
	"github.com/veken/veken-mcp-gateway/internal/protection"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

func errorInfo(err error) (status, kind, summary string, code int64) {
	status, kind, summary = "gateway_error", "protocol", "网关未取得正常工具结果"
	if errors.Is(err, errRejected) {
		kind = "invalid_request"
		summary = "工具请求未通过协议校验"
	}
	var rpc *jsonrpc.Error
	if errors.As(err, &rpc) {
		code = rpc.Code
	}
	var upstream *mcpclient.UpstreamError
	if errors.As(err, &upstream) {
		kind = upstream.Category
		if kind == "timeout" {
			status = "timeout"
		} else if kind == "cancelled" {
			status = "cancelled"
		}
		summary = upstream.Message
	}
	if errors.Is(err, context.DeadlineExceeded) {
		status, kind, summary = "timeout", "timeout", "上游响应超时，执行结果未知"
	} else if errors.Is(err, context.Canceled) {
		status, kind, summary = "cancelled", "cancelled", "调用已取消，执行结果未知"
	}
	var limited *protection.Error
	if errors.As(err, &limited) {
		kind, summary = limited.Kind, limited.Message
		status = "rejected"
		if kind == "queue_timeout" {
			status = "timeout"
		}
	}
	return
}
func EndUpstream(span trace.Span, result *mcp.CallToolResult, err error) {
	defer span.End()
	if err != nil {
		_, kind, summary, code := errorInfo(err)
		if code != 0 {
			kind = strconv.FormatInt(code, 10)
			span.SetAttributes(attribute.String("rpc.response.status_code", kind))
		}
		span.SetAttributes(attribute.String("error.type", kind))
		span.SetStatus(codes.Error, summary)
	} else if result != nil && result.IsError {
		span.SetAttributes(attribute.String("error.type", "tool_error"))
		span.SetStatus(codes.Error, "上游工具返回执行错误")
	}
}
