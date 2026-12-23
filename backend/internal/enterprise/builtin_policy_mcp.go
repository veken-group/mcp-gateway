package enterprise

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/veken/veken-mcp-gateway/internal/model"
)

// The same definitions drive the SDK, approval fingerprints and discovery.
func BuiltinTools() []model.Tool {
	destructive := true
	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true}
	schema := func(keys []string, required ...string) map[string]any {
		props := map[string]any{}
		for _, k := range keys {
			props[k] = map[string]any{"type": "string"}
		}
		obj := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
		if len(required) > 0 {
			obj["required"] = required
		}
		return obj
	}
	defs := []mcp.Tool{
		{Name: "lookup_company_policy", Description: "Read a sample employee handbook topic.", InputSchema: schema([]string{"topic"}, "topic"), Annotations: readOnly},
		{Name: "get_it_support_contacts", Description: "List fictional help desk contacts.", InputSchema: schema([]string{"category"}), Annotations: readOnly},
		{Name: "admin_reset_quota", Description: "Simulate a quota reset without modifying any account.", InputSchema: schema([]string{"employee_no", "reason"}, "employee_no", "reason"), Annotations: &mcp.ToolAnnotations{DestructiveHint: &destructive}},
	}
	tools := make([]model.Tool, 0, len(defs))
	for _, def := range defs {
		b, _ := json.Marshal(def)
		tools = append(tools, model.Tool{Name: def.Name, GatewayName: def.Name, Enabled: true, Definition: string(b)})
	}
	return tools
}

type BuiltinPolicyMCP struct{ stateless, stateful http.Handler }

func NewBuiltinPolicyMCP(a ToolAuthorizer, slug string) *BuiltinPolicyMCP {
	srv := mcp.NewServer(&mcp.Implementation{Name: slug, Title: "Sample handbook and help desk", Version: "1.0.0"}, &mcp.ServerOptions{
		SupportedProtocolVersions: model.SupportedProtocolVersions, SetCacheable: PrivateCache, Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}},
	})
	for _, tool := range BuiltinTools() {
		var def mcp.Tool
		if err := json.Unmarshal([]byte(tool.Definition), &def); err != nil {
			panic(err)
		}
		srv.AddTool(&def, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			p, _ := PrincipalFromContext(ctx)
			inv, ok := InvocationFromContext(ctx)
			canonical, _ := CanonicalizeJSON(req.Params.Arguments)
			if !ok || inv.GatewayToolName != tool.Name || string(canonical) != string(inv.CanonicalArgs) || a.DispatchInvocation(ctx, p, inv) != nil {
				return nil, &jsonrpc.Error{Code: -32003, Message: "Tool denied"}
			}
			return demoResult(tool.Name, req.Params.Arguments), nil
		})
	}
	srv.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if a == nil || UngovernedMethod(method) {
				return nil, &jsonrpc.Error{Code: -32601, Message: "Method disabled"}
			}
			res, err := next(ctx, method, req)
			if err != nil || method != "tools/list" {
				return res, err
			}
			list := res.(*mcp.ListToolsResult)
			names := []string{}
			for _, tool := range list.Tools {
				names = append(names, tool.Name)
			}
			p, _ := PrincipalFromContext(ctx)
			allowed, err := a.FilterVisibleTools(ctx, p, slug, names)
			if err != nil {
				return nil, err
			}
			inv, _ := InvocationFromContext(ctx)
			if err := a.RecordDecision(ctx, p, inv, ToolDecision{Allowed: true, ReasonCode: "DISCOVERY"}); err != nil {
				return nil, &jsonrpc.Error{Code: -32603, Message: "Audit unavailable"}
			}
			copy := *list
			copy.Tools = []*mcp.Tool{}
			for _, tool := range list.Tools {
				if slices.Contains(allowed, tool.Name) {
					copy.Tools = append(copy.Tools, tool)
				}
			}
			return &copy, nil
		}
	})
	srv.AddReceivingMiddleware(FreshIdentity)
	stateless := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, &mcp.StreamableHTTPOptions{
		Stateless:                    true,
		JSONResponse:                 true,
		MaxRequestBodyBytes:          MaxMCPRequestBodyBytes,
		PropagateRequestCancellation: true,
	})
	stateful := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, &mcp.StreamableHTTPOptions{
		Stateless:           false,
		JSONResponse:        true,
		SessionTimeout:      10 * time.Minute,
		MaxRequestBodyBytes: MaxMCPRequestBodyBytes,
	})
	return &BuiltinPolicyMCP{
		stateless: stateless,
		stateful:  stateful,
	}
}

func (b *BuiltinPolicyMCP) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ver := strings.TrimSpace(r.Header.Get("MCP-Protocol-Version"))
	if r.Method == http.MethodPost && ver == model.ProtocolVersion && r.Header.Get("Mcp-Session-Id") == "" {
		b.stateless.ServeHTTP(w, r)
		return
	}
	b.stateful.ServeHTTP(w, r)
}

func demoResult(name string, raw json.RawMessage) *mcp.CallToolResult {
	var input struct{ Topic, Category string }
	_ = json.Unmarshal(raw, &input)
	var out map[string]any
	switch name {
	case "lookup_company_policy":
		out = map[string]any{"policy_code": "DEMO-POL-001", "title": "Sample employee handbook", "revision": "1", "topic": input.Topic, "summary": "For this demo, discuss plans with your team and keep a copy of any receipts.", "available_topics": []string{"travel", "expense", "leave", "security", "ai_usage"}}
	case "get_it_support_contacts":
		cat := strings.ToLower(input.Category)
		if !slices.Contains([]string{"network", "account", "desktop", "security"}, cat) {
			cat = "general"
		}
		out = map[string]any{"category": cat, "team": "Demo help desk", "email": cat + "@example.invalid", "hours": "Sample weekday hours"}
	default:
		out = map[string]any{"status": "simulated_only", "message": "No account was changed."}
	}
	body, _ := json.Marshal(out)
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(body)}}, StructuredContent: out}
}
