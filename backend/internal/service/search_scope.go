package service

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/veken/veken-mcp-gateway/internal/model"
)

type searchScope struct {
	Label       string
	Description string
	Path        string
	Tools       []model.Tool
	Virtual     *model.VirtualMCP
}

func (g *Gateway) resolveSearchScope(ctx context.Context, scope string, live bool) (*searchScope, error) {
	out := &searchScope{Label: "统一 MCP", Description: "全部启用的 MCP Server 工具", Path: "/mcp"}
	if scope == "global" {
		if live {
			entry, err := g.Repo.SearchEntry(ctx, scope)
			if err != nil {
				return nil, err
			}
			if entry.Disabled {
				return nil, ErrUnifiedMCPDisabled
			}
		}
		tools, err := g.Repo.Tools(ctx, true)
		out.Tools = tools
		return out, err
	}
	parts := strings.Split(scope, ":")
	if len(parts) != 2 {
		return nil, ValidationError{"入口范围无效"}
	}
	id, err := strconv.ParseUint(parts[1], 10, 32)
	if err != nil || id == 0 || fmt.Sprint(id) != parts[1] {
		return nil, ValidationError{"入口范围无效"}
	}
	switch parts[0] {
	case "server":
		server, err := g.Repo.Server(ctx, uint(id))
		if err != nil {
			return nil, monitorError(err)
		}
		if live && !server.Enabled {
			return nil, ValidationError{"Server 已停用"}
		}
		out.Label, out.Description, out.Path = serverLabel(server), valueOrEmpty(server.Description), server.EntryPath()
		out.Tools = []model.Tool{}
		if server.Enabled {
			err = g.Repo.DB.WithContext(ctx).Where("server_id = ? AND enabled = ?", id, true).Order("gateway_name").Find(&out.Tools).Error
		}
		return out, err
	case "virtual":
		v, err := g.Repo.VirtualMCP(ctx, uint(id))
		if err != nil {
			return nil, monitorError(err)
		}
		if live && !v.Enabled {
			return nil, ErrVirtualMCPDisabled
		}
		out.Label, out.Description, out.Path, out.Virtual = v.Name, v.Description, "/mcp/"+v.Slug, v
		out.Tools, err = g.Repo.EffectiveVirtualMCPTools(ctx, v.Id)
		return out, err
	default:
		return nil, ValidationError{"入口范围无效"}
	}
}
func scopeFingerprint(scope *searchScope) string {
	parts := []string{scope.Label, scope.Description}
	for _, t := range scope.Tools {
		parts = append(parts, searchHash(strconv.Itoa(int(t.Id)), t.GatewayName, t.Definition))
	}
	sort.Strings(parts[2:])
	return searchHash(parts...)
}
func defaultSearchDescriptions(scope *searchScope) model.SearchDescriptions {
	label := scope.Label
	if description := strings.TrimSpace(scope.Description); description != "" {
		label += "（" + shortText(description, 600) + "）"
	}
	return model.SearchDescriptions{
		Search:   "搜索 " + label + " 中当前可用的工具。返回简短候选，不包含完整参数。先确认用途，再用 describe_tool 查看定义；匹配不确定时可改写查询。",
		Describe: "查看 " + label + " 中指定工具的最新说明和完整参数 Schema。仅支持本入口工具；使用返回的 definitionHash 执行，定义变化时需重新查看。",
		Execute:  "执行 " + label + " 中已确认的工具。传入 describe_tool 返回的名称、definitionHash 和 arguments；网关重新校验范围、启停状态和参数。写操作前确认用户意图，勿猜测工具或重复执行。",
	}
}
