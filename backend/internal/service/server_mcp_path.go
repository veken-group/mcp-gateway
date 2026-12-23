package service

import (
	"context"
	"strings"

	"github.com/veken/veken-mcp-gateway/internal/model"
)

func (g *Gateway) assignServerMCPPath(ctx context.Context, server *model.Server, id uint, in model.ServerInput) error {
	path := server.EntryPath()
	if id == 0 || in.MCPPath != nil {
		path = "/mcp/" + in.Namespace
		if in.MCPPath != nil && strings.TrimSpace(*in.MCPPath) != "" {
			path = strings.TrimSpace(*in.MCPPath)
		}
	}
	slug, ok := strings.CutPrefix(path, "/mcp/")
	if g.EnterpriseCfg.ReservedSlug(slug) {
		return ConflictError{"reserved demo endpoint"}
	}
	if !ok || !virtualMCPSlugPattern.MatchString(slug) {
		return ValidationError{"入口路径格式须为 /mcp/标识，标识以小写字母开头，可含小写字母、数字和短横线，最多 48 位"}
	}
	var count int64
	if err := g.Repo.DB.WithContext(ctx).Unscoped().Model(&model.Server{}).
		Where("COALESCE(NULLIF(mcp_alias, ''), namespace) = ? AND id <> ?", slug, id).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return ConflictError{"入口路径已被其他 Server 使用"}
	}
	if err := g.Repo.DB.WithContext(ctx).Unscoped().Model(&model.VirtualMCP{}).Where("slug = ?", slug).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return ConflictError{"入口路径已被虚拟 MCP 使用"}
	}
	server.MCPAlias = &slug
	return nil
}
