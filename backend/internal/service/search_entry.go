package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/veken/veken-mcp-gateway/internal/enterprise"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"github.com/veken/veken-mcp-gateway/internal/openapi"
)

func (g *Gateway) entryMCPServer(ctx context.Context, scope string) (*mcp.Server, error) {
	resolved, err := g.resolveSearchScope(ctx, scope, true)
	if err != nil {
		return nil, err
	}
	entry, err := g.Repo.SearchEntry(ctx, scope)
	if err != nil {
		return nil, err
	}
	instructions := resolved.Description
	if entry.Mode == "search" {
		instructions += "。本入口使用按需搜索模式：先 search_tools，再 describe_tool，最后 execute_tool。不要猜测工具名称；搜索结果是候选，写操作前确认用户意图。"
	}
	hub := g.newSubscriptionHub(scope)
	opts := &mcp.ServerOptions{
		SupportedProtocolVersions: model.SupportedProtocolVersions,
		Capabilities:              g.buildEntryCapabilities(),
		Instructions:              instructions,
		CompletionHandler: func(cbCtx context.Context, req *mcp.CompleteRequest) (*mcp.CompleteResult, error) {
			return g.handleComplete(cbCtx, scope, req)
		},
		SubscribeHandler:   hub.subscribe,
		UnsubscribeHandler: hub.unsubscribe,
	}
	if g.EnterpriseCfg.Enabled {
		opts.SetCacheable = enterprise.PrivateCache
		opts.CompletionHandler = nil
		opts.SubscribeHandler = nil
		opts.UnsubscribeHandler = nil
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "veken-mcp-gateway", Title: resolved.Label, Description: resolved.Description, Version: "0.1.0"}, opts)
	hub.server = server
	toolIndex := make(map[string]model.Tool, len(resolved.Tools))
	if entry.Mode == "search" {
		for _, tool := range resolved.Tools {
			toolIndex[tool.GatewayName] = tool
		}
		if err := g.addSearchMetaTools(ctx, server, scope); err != nil {
			return nil, err
		}
	} else {
		for _, tool := range resolved.Tools {
			var definition mcp.Tool
			if err := json.Unmarshal([]byte(tool.Definition), &definition); err != nil {
				if resolved.Virtual != nil {
					if g.Health != nil && g.Health.log != nil {
						g.Health.log.Errorw("virtual mcp tool definition is invalid", "virtualMcpId", resolved.Virtual.Id, "toolId", tool.Id)
					}
					continue
				}
				return nil, err
			}
			definition = openapi.StripInternalMeta(&definition)
			ns, _, _ := strings.Cut(tool.GatewayName, "__")
			RewriteToolAppsMeta(ns, &definition)
			definition.Name = tool.GatewayName
			toolIndex[tool.GatewayName] = tool
			server.AddTool(&definition, func(ctx context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				current, source, virtual, err := g.resolveSearchTool(ctx, scope, tool.GatewayName)
				if err != nil {
					return nil, err
				}
				return g.routeToolCall(ctx, request, *current, source, virtual)
			})
		}
	}
	g.registerExtensions(server, scope, toolIndex, entry.Mode == "search")
	if g.EnterpriseCfg.Enabled {
		server.AddReceivingMiddleware(g.discoveryAudit)
		server.AddReceivingMiddleware(enterprise.FreshIdentity)
	}
	return server, nil
}
func (g *Gateway) ServerMCPServer(ctx context.Context, id uint) (*mcp.Server, error) {
	return g.entryMCPServer(ctx, fmt.Sprintf("server:%d", id))
}

func (g *Gateway) resolveSearchTool(ctx context.Context, scope, name string) (*model.Tool, *model.Server, *model.VirtualMCP, error) {
	resolved, err := g.resolveSearchScope(ctx, scope, true)
	if err != nil {
		return nil, nil, nil, err
	}
	for _, t := range resolved.Tools {
		if t.GatewayName != name {
			continue
		}
		server, err := g.Repo.Server(ctx, t.ServerId)
		if err != nil {
			return nil, nil, nil, err
		}
		if !server.Enabled || !t.Enabled {
			break
		}
		return &t, server, resolved.Virtual, nil
	}
	return nil, nil, nil, ValidationError{"工具不在当前入口中、已移除或已停用，请重新搜索"}
}
func (g *Gateway) DescribeSearchTool(ctx context.Context, scope, name string) (any, error) {
	tool, server, _, err := g.resolveSearchTool(ctx, scope, name)
	if err != nil {
		return nil, err
	}
	var def mcp.Tool
	if err := json.Unmarshal([]byte(tool.Definition), &def); err != nil {
		return nil, err
	}
	def = openapi.StripInternalMeta(&def)
	if server.Namespace != nil {
		RewriteToolAppsMeta(*server.Namespace, &def)
	}
	def.Name = tool.GatewayName
	if authErr := g.AuthorizeTool(ctx, scope, server.Id, *server.Namespace, tool.GatewayName, tool.Name, def.Annotations, "list"); authErr != nil {
		return nil, authErr
	}
	return map[string]any{"tool": def, "definitionHash": toolFingerprint(*tool)}, nil
}
func searchToolResult(value any) (*mcp.CallToolResult, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(raw)}}}, nil
}
func searchObjectSchema(properties map[string]any, required ...string) map[string]any {
	return map[string]any{"type": "object", "properties": properties, "required": required, "additionalProperties": false}
}
func (g *Gateway) addSearchMetaTools(ctx context.Context, server *mcp.Server, scope string) error {
	entry, err := g.searchEntryView(ctx, scope, false)
	if err != nil {
		return err
	}
	str := func(description string) any { return map[string]any{"type": "string", "description": description} }
	defs := []mcp.Tool{
		{Name: "search_tools", Description: entry.Effective.Search, InputSchema: searchObjectSchema(map[string]any{"query": str("业务对象、操作和来源，可用中文或工具原名"), "limit": map[string]any{"type": "integer", "minimum": 1, "maximum": 10, "default": 5}}, "query"), Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		{Name: "describe_tool", Description: entry.Effective.Describe, InputSchema: searchObjectSchema(map[string]any{"name": str("搜索返回的完整工具名称")}, "name"), Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		{Name: "execute_tool", Description: entry.Effective.Execute, InputSchema: searchObjectSchema(map[string]any{"name": str("已查看详情的完整工具名称"), "definitionHash": str("describe_tool 返回的版本指纹"), "arguments": map[string]any{"type": "object", "description": "符合目标工具 inputSchema 的参数"}}, "name", "definitionHash", "arguments")},
	}
	for _, definition := range defs {
		server.AddTool(&definition, func(ctx context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			// Validate the advertised schema explicitly: raw SDK handlers don't do it.
			if err := validateToolTestArguments(searchJSON(definition), request.Params.Arguments); err != nil {
				return nil, err
			}
			var in struct {
				Query          string          `json:"query"`
				Limit          int             `json:"limit"`
				Name           string          `json:"name"`
				DefinitionHash string          `json:"definitionHash"`
				Arguments      json.RawMessage `json:"arguments"`
			}
			if err := json.Unmarshal(request.Params.Arguments, &in); err != nil {
				return nil, ValidationError{"参数格式无效"}
			}
			current, err := g.Repo.SearchEntry(ctx, scope)
			if err != nil {
				return nil, err
			}
			if current.Mode != "search" {
				return nil, ValidationError{"入口已切换模式，请刷新工具列表"}
			}
			switch definition.Name {
			case "search_tools":
				v, err := g.SearchTools(ctx, scope, in.Query, in.Limit)
				if err != nil {
					return nil, err
				}
				return searchToolResult(v)
			case "describe_tool":
				v, err := g.DescribeSearchTool(ctx, scope, in.Name)
				if err != nil {
					return nil, err
				}
				return searchToolResult(v)
			case "execute_tool":
				tool, source, virtual, err := g.resolveSearchTool(ctx, scope, in.Name)
				if err != nil {
					return nil, err
				}
				if toolFingerprint(*tool) != in.DefinitionHash {
					return nil, ValidationError{"工具定义已变化，请重新调用 describe_tool"}
				}
				if err := validateToolTestArguments(tool.Definition, in.Arguments); err != nil {
					return nil, err
				}
				// Preserve transport metadata and protocol continuation fields.
				forward := *request
				params := *request.Params
				params.Name, params.Arguments = in.Name, in.Arguments
				forward.Params = &params
				return g.routeToolCall(ctx, &forward, *tool, source, virtual)
			}
			return nil, fmt.Errorf("unknown meta tool")
		})
	}
	return nil
}
