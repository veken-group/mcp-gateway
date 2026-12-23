package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/veken/veken-mcp-gateway/internal/enterprise"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"github.com/veken/veken-mcp-gateway/internal/observation"
	"gorm.io/gorm"
)

func (s *Gateway) testTool(ctx context.Context, serverId uint, name string) (*model.Tool, *model.Server, error) {
	if serverId == 0 || name == "" {
		return nil, nil, ValidationError{"请选择来源 Server 和工具"}
	}
	tool, err := s.Repo.TestTool(ctx, serverId, name)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil, ErrNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	server, err := s.Repo.Server(ctx, serverId)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil, ErrNotFound
	}
	return tool, server, err
}

func (s *Gateway) TestToolDefinition(ctx context.Context, serverId uint, name string) (*model.ToolRow, error) {
	tool, server, err := s.testTool(ctx, serverId, name)
	if err != nil {
		return nil, err
	}
	return &model.ToolRow{
		BaseModel: tool.BaseModel, ServerId: tool.ServerId, ServerName: serverLabel(server),
		Name: tool.Name, GatewayName: tool.GatewayName, Enabled: tool.Enabled,
		Available: tool.Enabled && server.Enabled, Definition: json.RawMessage(tool.Definition),
	}, nil
}

// ExecuteToolTest shares admission, connection, execution and observation with MCP calls.
// Schema validation happens before admission and does not fill or remove argument values.
func (s *Gateway) ExecuteToolTest(ctx context.Context, in model.ToolTestInput) (*model.ToolTestOutput, error) {
	tool, _, err := s.testTool(ctx, in.ServerId, in.ToolName)
	if err != nil {
		return nil, err
	}
	var virtual *model.VirtualMCP
	if in.VirtualMCPId > 0 {
		virtual, err = s.Repo.VirtualMCP(ctx, in.VirtualMCPId)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrVirtualMCPNotFound
		}
		if err != nil {
			return nil, err
		}
		ctx = observation.WithVirtualMCP(ctx, observation.VirtualMCPInfo{Id: virtual.Id, Name: virtual.Name, Slug: virtual.Slug})
	}
	out := &model.ToolTestOutput{}
	ctx = observation.WithCallSummary(ctx, &out.Call)
	request := &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Name: tool.GatewayName, Arguments: in.Arguments}}
	result, callErr := s.Calls.Middleware(func(ctx context.Context, _ string, _ mcp.Request) (mcp.Result, error) {
		current, server, err := s.testTool(ctx, in.ServerId, in.ToolName)
		if err != nil {
			return nil, err
		}
		if !server.Enabled || !current.Enabled {
			return nil, ValidationError{"工具或所属 Server 已停用"}
		}
		if virtual != nil {
			latest, err := s.Repo.VirtualMCP(ctx, virtual.Id)
			if err != nil {
				return nil, err
			}
			if !latest.Enabled {
				return nil, ErrVirtualMCPDisabled
			}
			callable, sourceServer, ok, err := s.Repo.VirtualMCPToolCallable(ctx, latest.Id, current.ServerId, current.Name)
			if err != nil {
				return nil, err
			}
			if !ok || !callable.Enabled || !sourceServer.Enabled {
				return nil, ValidationError{"工具不在当前虚拟 MCP 中"}
			}
			current, server, virtual = &callable, &sourceServer, latest
		}
		if err = validateToolTestArguments(current.Definition, in.Arguments); err != nil {
			return nil, err
		}
		if s.EnterpriseCfg.Enabled {
			ep, ok := enterprise.PrincipalFromContext(ctx)
			if !ok {
				return nil, ErrUnauthorized
			}
			slug := ""
			if virtual != nil {
				slug = virtual.Slug
			} else if server.Namespace != nil {
				slug = *server.Namespace
			}
			canon, digest := enterprise.CanonicalizeJSON(in.Arguments)
			inv := enterprise.ToolInvocation{
				VirtualMCPSlug:   slug,
				Namespace:        valueOrEmpty(server.Namespace),
				RawToolName:      current.Name,
				GatewayToolName:  current.GatewayName,
				ToolRevision:     toolFingerprint(*current),
				CanonicalArgs:    canon,
				ArgsDigestSHA256: digest,
			}
			if s.EnterprisePolicies != nil {
				dec, authErr := s.EnterprisePolicies.AuthorizeInvocation(ctx, ep, inv)
				if authErr != nil {
					return nil, authErr
				}
				if !dec.Allowed {
					return nil, ValidationError{Message: fmt.Sprintf("enterprise policy denied (%s): %s", dec.ReasonCode, dec.Detail)}
				}
			}
		}
		return s.routeToolCall(ctx, request, *current, server, virtual)
	})(ctx, "tools/call", request)
	if result != nil {
		out.Result, _ = result.(*mcp.CallToolResult)
	}
	if callErr != nil {
		out.Error = out.Call.ErrorSummary
		if out.Error == "" {
			out.Error = "网关暂不可用，请稍后重试"
		}
		var ve ValidationError
		if errors.As(callErr, &ve) || errors.Is(callErr, ErrVirtualMCPDisabled) {
			out.Error = callErr.Error()
		}
	}
	return out, nil
}

func validateToolTestArguments(definition string, raw json.RawMessage) error {
	var args map[string]any
	if json.Unmarshal(raw, &args) != nil || args == nil {
		return ValidationError{"参数必须是 JSON 对象"}
	}
	var tool struct {
		InputSchema json.RawMessage `json:"inputSchema"`
	}
	if err := json.Unmarshal([]byte(definition), &tool); err != nil {
		return fmt.Errorf("invalid stored tool definition: %w", err)
	}
	var schema jsonschema.Schema
	if err := json.Unmarshal(tool.InputSchema, &schema); err != nil {
		return fmt.Errorf("invalid stored input schema: %w", err)
	}
	resolved, err := schema.Resolve(&jsonschema.ResolveOptions{ValidateDefaults: true})
	if err != nil {
		return fmt.Errorf("resolve stored input schema: %w", err)
	}
	if err = resolved.Validate(args); err != nil {
		return ValidationError{"参数校验失败：" + err.Error()}
	}
	return nil
}
