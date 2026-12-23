package openapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/veken/veken-mcp-gateway/internal/enterprise"
	"github.com/veken/veken-mcp-gateway/internal/mcpclient"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"github.com/veken/veken-mcp-gateway/internal/security"
)

const (
	maxSpecBytes     = 4 << 20
	maxResponseBytes = 2 << 20
)

// DiscoverTools parses inline OpenAPISpec or fetches it from server.URL and projects operations to MCP tools.
func DiscoverTools(ctx context.Context, base http.RoundTripper, server *model.Server) ([]*mcp.Tool, string, error) {
	if server == nil {
		return nil, "", fmt.Errorf("服务配置为空")
	}
	sourceURL := ""
	if server.URL != nil {
		sourceURL = strings.TrimSpace(*server.URL)
	}
	if strings.TrimSpace(server.OpenAPISpec) != "" {
		return ParseSpec([]byte(server.OpenAPISpec), sourceURL, server.OpenAPIBaseURL)
	}
	if sourceURL == "" {
		return nil, "", fmt.Errorf("OpenAPI 规范地址不能为空")
	}
	hc := newHTTPClient(base, 20*time.Second)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, sourceURL, nil)
	if err != nil {
		return nil, "", err
	}
	if err := applyServerAuthHeaders(ctx, hc, server, req.Header, nil); err != nil {
		return nil, "", err
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxSpecBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(body) > maxSpecBytes {
		return nil, "", fmt.Errorf("OpenAPI 规范文件超过 4 MiB 上限")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("获取 OpenAPI 规范失败，HTTP 状态码 %d", resp.StatusCode)
	}
	return ParseSpec(body, sourceURL, server.OpenAPIBaseURL)
}

// Execute invokes the HTTP REST endpoint corresponding to an OpenAPI-projected MCP tool.
func Execute(ctx context.Context, base http.RoundTripper, server *model.Server, def mcp.Tool, arguments any, forwarded http.Header) (*mcp.CallToolResult, error) {
	meta, err := ExtractOperationMeta(def)
	if err != nil {
		return nil, err
	}
	if server == nil || server.URL == nil || !enterprise.SameOrigin(*server.URL, meta.BaseURL) || !strings.HasPrefix(meta.Path, "/") {
		return nil, fmt.Errorf("unapproved OpenAPI target")
	}
	args, err := decodeArguments(arguments)
	if err != nil {
		return nil, err
	}

	targetPath := meta.Path
	usedKeys := map[string]bool{}
	for _, p := range meta.PathParams {
		val, exists := args[p]
		if !exists || val == nil {
			return nil, fmt.Errorf("缺少路径参数 %s", p)
		}
		targetPath = strings.ReplaceAll(targetPath, "{"+p+"}", url.PathEscape(fmt.Sprint(val)))
		usedKeys[p] = true
	}

	baseURL := strings.TrimRight(meta.BaseURL, "/")
	if server.OpenAPIBaseURL != "" {
		baseURL = strings.TrimRight(server.OpenAPIBaseURL, "/")
	}
	parsed, err := url.Parse(baseURL + targetPath)
	if err != nil {
		return nil, fmt.Errorf("构造请求地址失败: %w", err)
	}
	if !enterprise.SameOrigin(*server.URL, parsed.String()) {
		return nil, fmt.Errorf("unapproved OpenAPI origin")
	}
	q := parsed.Query()
	for _, qp := range meta.QueryParams {
		usedKeys[qp] = true
		if val, exists := args[qp]; exists && val != nil {
			q.Set(qp, fmt.Sprint(val))
		}
	}
	parsed.RawQuery = q.Encode()

	var bodyReader io.Reader
	if meta.HasBody {
		var payload any
		if meta.BodyWrapped {
			payload = args["body"]
			usedKeys["body"] = true
		} else {
			bodyObj := map[string]any{}
			for k, v := range args {
				if !usedKeys[k] && !slices.Contains(meta.HeaderParams, k) {
					bodyObj[k] = v
				}
			}
			payload = bodyObj
		}
		if payload != nil {
			rawJSON, err := json.Marshal(payload)
			if err != nil {
				return nil, err
			}
			bodyReader = bytes.NewReader(rawJSON)
		}
	}

	req, err := http.NewRequestWithContext(ctx, meta.Method, parsed.String(), bodyReader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json, text/plain;q=0.9, */*;q=0.8")
	if bodyReader != nil {
		mime := meta.BodyMIME
		if mime == "" || mime == "*/*" {
			mime = "application/json"
		}
		req.Header.Set("Content-Type", mime)
	}
	hc := newHTTPClient(base, 30*time.Second)
	for _, hp := range meta.HeaderParams {
		if enterprise.ReservedHeader(hp) {
			return nil, fmt.Errorf("reserved OpenAPI header")
		}
		if val, ok := args[hp]; ok && val != nil {
			req.Header.Set(hp, fmt.Sprint(val))
		}
	}
	if err := applyServerAuthHeaders(ctx, hc, server, req.Header, forwarded); err != nil {
		return nil, err
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, err
	}

	text := string(respBytes)
	result := &mcp.CallToolResult{
		IsError: resp.StatusCode >= 400,
		Content: []mcp.Content{&mcp.TextContent{Text: text}},
	}
	if len(respBytes) > 0 && strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "json") {
		var structured map[string]any
		if json.Unmarshal(respBytes, &structured) == nil && structured != nil {
			result.StructuredContent = structured
		}
	}
	return result, nil
}

func newHTTPClient(base http.RoundTripper, timeout time.Duration) *http.Client {
	if base == nil {
		base = mcpclient.DefaultHTTPTransport()
	}
	return &http.Client{
		Transport: base,
		Timeout:   timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func applyServerAuthHeaders(ctx context.Context, hc *http.Client, server *model.Server, dst http.Header, forwarded http.Header) error {

	if server.Headers != "" {
		dec, err := security.DefaultCipher().Decrypt(server.Headers)
		if err != nil {
			return fmt.Errorf("解密上游请求头失败: %w", err)
		}
		var stored map[string]string
		if err := json.Unmarshal([]byte(dec), &stored); err != nil {
			return err
		} else {
			for k, v := range stored {
				if enterprise.ReservedHeader(k) {
					return fmt.Errorf("reserved static header")
				}
				dst.Set(k, v)
			}
		}
	}
	allowed := map[string]bool{}
	for _, h := range server.AllowedParamHeaders {
		lower := strings.ToLower(strings.TrimSpace(h))
		if strings.HasPrefix(lower, "mcp-param-") {
			allowed[lower] = true
		}
	}
	for k, vs := range forwarded {
		lower := strings.ToLower(k)
		if strings.HasPrefix(lower, "mcp-param-") && allowed[lower] {
			dst[k] = append([]string(nil), vs...)
		}
	}
	managed := http.Header{}
	if up, ok := enterprise.UpstreamHeadersFromContext(ctx); ok {
		for k, v := range up.Headers {
			managed.Set(k, v)
		}
	}
	var oauth func() (string, error)
	if server.AuthType == "oauth2_client_credentials" {
		oauth = func() (string, error) {
			dec, err := security.DefaultCipher().Decrypt(server.OAuthConfig)
			if err != nil {
				return "", err
			}
			var cfg model.ServerOAuthConfig
			if err := json.Unmarshal([]byte(dec), &cfg); err != nil {
				return "", err
			}
			return security.DefaultOAuthManager().Token(ctx, hc, server.Id, server.HealthGeneration, cfg)
		}
	}
	return enterprise.ApplyCredentials(dst, managed, oauth)
}

func decodeArguments(raw any) (map[string]any, error) {
	if raw == nil {
		return map[string]any{}, nil
	}
	switch v := raw.(type) {
	case map[string]any:
		return v, nil
	case json.RawMessage:
		if len(bytes.TrimSpace(v)) == 0 {
			return map[string]any{}, nil
		}
		var out map[string]any
		dec := json.NewDecoder(bytes.NewReader(v))
		dec.UseNumber()
		if err := dec.Decode(&out); err != nil {
			return nil, err
		}
		return out, nil
	default:
		b, err := json.Marshal(raw)
		if err != nil {
			return nil, err
		}
		var out map[string]any
		if err := json.Unmarshal(b, &out); err != nil {
			return nil, err
		}
		return out, nil
	}
}
