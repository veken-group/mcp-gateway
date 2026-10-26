package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"gorm.io/gorm"
)

var (
	ErrVirtualMCPNotFound = errors.New("虚拟 MCP 不存在")
	ErrVirtualMCPDisabled = errors.New("虚拟 MCP 已停用")

	virtualMCPSlugPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,47}$`)
	virtualMCPSlugUnsafe  = regexp.MustCompile(`[^a-z0-9]+`)
)

type ConflictError struct{ Message string }

func (e ConflictError) Error() string { return e.Message }

// DeriveSlug produces the same ASCII-only shape the REST layer validates.
// Non-ASCII names deliberately produce an empty value so the caller must ask
// for an explicit slug instead of silently inventing one.
func DeriveSlug(name string) string {
	value := strings.ToLower(strings.TrimSpace(name))
	value = virtualMCPSlugUnsafe.ReplaceAllString(value, "-")
	value = strings.Trim(value, "-")
	if len(value) > 48 {
		value = strings.TrimRight(value[:48], "-")
	}
	return value
}

func (s *Gateway) ListVirtualMCPs(ctx context.Context, enabledOnly bool) ([]model.VirtualMCPRow, error) {
	return s.Repo.ListVirtualMCPs(ctx, enabledOnly)
}

func (s *Gateway) VirtualMCPDetail(ctx context.Context, id uint) (*model.VirtualMCPDetail, error) {
	detail, err := s.Repo.VirtualMCPDetail(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrVirtualMCPNotFound
	}
	return detail, err
}

func (s *Gateway) VirtualMCPOptions(ctx context.Context) (*model.VirtualMCPOptions, error) {
	return s.Repo.VirtualMCPOptions(ctx)
}

func (s *Gateway) prepareVirtualMCP(ctx context.Context, id uint, in *model.VirtualMCPInput) (*model.VirtualMCP, []model.VirtualMCPSource, []model.VirtualMCPSourceTool, []string, error) {
	if err := s.validateProtection(in.Protection); err != nil {
		return nil, nil, nil, nil, err
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Slug = strings.TrimSpace(in.Slug)
	in.Description = strings.TrimSpace(in.Description)
	if in.Name == "" || len(in.Name) > 100 {
		return nil, nil, nil, nil, ValidationError{"名称必填，且不能超过 100 字节"}
	}
	if len(in.Description) > 2000 {
		return nil, nil, nil, nil, ValidationError{"描述不能超过 2000 字节"}
	}
	var existing *model.VirtualMCP
	if id != 0 {
		var err error
		existing, err = s.Repo.VirtualMCP(ctx, id)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil, nil, nil, ErrVirtualMCPNotFound
		}
		if err != nil {
			return nil, nil, nil, nil, err
		}
		if in.Version == nil {
			return nil, nil, nil, nil, ValidationError{"更新时必须提供版本号"}
		}
		if *in.Version != existing.GetVersion() {
			return nil, nil, nil, nil, ConflictError{"配置已变更，请刷新后重试"}
		}
		if in.Slug != "" && in.Slug != existing.Slug {
			return nil, nil, nil, nil, ValidationError{"slug 创建后不可修改，以保持入口地址稳定"}
		}
	}
	exists, err := s.Repo.VirtualMCPNameExists(ctx, in.Name, id)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	if exists {
		return nil, nil, nil, nil, ConflictError{"虚拟 MCP 名称已被使用"}
	}
	slug := in.Slug
	if id == 0 {
		if slug != "" {
			if !virtualMCPSlugPattern.MatchString(slug) {
				return nil, nil, nil, nil, ValidationError{"slug 需以小写字母开头，仅含小写字母、数字和短横线，最多 48 位"}
			}
			exists, err = s.Repo.VirtualMCPSlugExists(ctx, slug, 0)
			if err != nil {
				return nil, nil, nil, nil, err
			}
			if exists {
				return nil, nil, nil, nil, ConflictError{"slug 已被使用"}
			}
		} else {
			base := DeriveSlug(in.Name)
			if base == "" {
				return nil, nil, nil, nil, ValidationError{"无法从名称生成 slug，请手动填写入口标识"}
			}
			if !virtualMCPSlugPattern.MatchString(base) {
				return nil, nil, nil, nil, ValidationError{"生成的 slug 需以小写字母开头，请手动填写入口标识"}
			}
			slug = base
			for i := 2; ; i++ {
				exists, err = s.Repo.VirtualMCPSlugExists(ctx, slug, 0)
				if err != nil {
					return nil, nil, nil, nil, err
				}
				if !exists {
					break
				}
				if i > 99 {
					return nil, nil, nil, nil, ConflictError{"无法生成可用的 slug，请手动填写"}
				}
				suffix := fmt.Sprintf("-%d", i)
				prefix := base
				if len(prefix)+len(suffix) > 48 {
					prefix = strings.TrimRight(prefix[:48-len(suffix)], "-")
				}
				slug = prefix + suffix
			}
		}
	} else {
		slug = existing.Slug
	}
	enabled := true
	if existing != nil {
		enabled = existing.Enabled
	}
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	existingSources := map[uint]model.VirtualMCPSource{}
	existingTools := map[uint]map[string]struct{}{}
	if id != 0 {
		existingSources, existingTools, err = s.Repo.VirtualMCPExisting(ctx, id)
		if err != nil {
			return nil, nil, nil, nil, err
		}
	}
	sources, selected, warnings, err := s.validateVirtualMCPSources(ctx, in.Sources, existingSources, existingTools)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	value := &model.VirtualMCP{Name: in.Name, Slug: slug, Description: in.Description, Enabled: enabled}
	if existing != nil {
		value.Protection = existing.Protection
	}
	if in.Protection != nil {
		value.Protection = *in.Protection
	}
	if existing != nil {
		value.Id = existing.Id
		value.Version = existing.Version
		value.CreatedAt = existing.CreatedAt
		value.UpdatedAt = existing.UpdatedAt
	}
	return value, sources, selected, warnings, nil
}

func (s *Gateway) validateVirtualMCPSources(ctx context.Context, inputs []model.VirtualMCPSourceInput, existingSources map[uint]model.VirtualMCPSource, existingTools map[uint]map[string]struct{}) ([]model.VirtualMCPSource, []model.VirtualMCPSourceTool, []string, error) {
	if len(inputs) == 0 || len(inputs) > 50 {
		return nil, nil, nil, ValidationError{"请选择 1 至 50 个来源 Server"}
	}
	sources := make([]model.VirtualMCPSource, 0, len(inputs))
	selected := []model.VirtualMCPSourceTool{}
	warnings := []string{}
	warningSet := map[string]bool{}
	seen := map[uint]bool{}
	for _, input := range inputs {
		mode := strings.TrimSpace(input.Mode)
		if mode != model.VirtualMCPSourceModeAll && mode != model.VirtualMCPSourceModeSelected {
			return nil, nil, nil, ValidationError{"来源模式必须为 all 或 selected"}
		}
		if input.ServerId == 0 || seen[input.ServerId] {
			return nil, nil, nil, ValidationError{"来源 Server 无效或重复"}
		}
		seen[input.ServerId] = true
		server, err := s.Repo.Server(ctx, input.ServerId)
		serverExists := true
		namespace := ""
		if errors.Is(err, gorm.ErrRecordNotFound) {
			serverExists = false
			retained, ok := existingSources[input.ServerId]
			if !ok {
				return nil, nil, nil, ValidationError{fmt.Sprintf("来源 Server 不存在（ID %d）", input.ServerId)}
			}
			namespace = retained.ServerNamespace
			message := fmt.Sprintf("来源 Server 已删除（ID %d），保存后保持失效", input.ServerId)
			if !warningSet[message] {
				warningSet[message] = true
				warnings = append(warnings, message)
			}
		} else if err != nil {
			return nil, nil, nil, err
		} else {
			namespace = valueOrEmpty(server.Namespace)
			if !server.Enabled {
				message := fmt.Sprintf("来源 Server 已停用：%s", serverLabel(server))
				if !warningSet[message] {
					warningSet[message] = true
					warnings = append(warnings, message)
				}
			}
		}
		source := model.VirtualMCPSource{ServerId: input.ServerId, ServerNamespace: namespace, Mode: mode}
		if mode == model.VirtualMCPSourceModeAll {
			if len(input.ToolNames) > 0 {
				return nil, nil, nil, ValidationError{"全部工具模式不能指定工具名称"}
			}
			sources = append(sources, source)
			continue
		}
		if len(input.ToolNames) == 0 || len(input.ToolNames) > 5000 {
			return nil, nil, nil, ValidationError{"指定工具模式需选择 1 至 5000 个工具"}
		}
		current := map[string]struct{}{}
		if serverExists {
			tools, err := s.Repo.ServerTools(ctx, input.ServerId)
			if err != nil {
				return nil, nil, nil, err
			}
			for _, tool := range tools {
				current[tool.Name] = struct{}{}
			}
		}
		names := map[string]bool{}
		for _, rawName := range input.ToolNames {
			name := strings.TrimSpace(rawName)
			if name == "" || len(name) > 256 {
				return nil, nil, nil, ValidationError{"工具名称无效"}
			}
			if names[name] {
				return nil, nil, nil, ValidationError{"工具名称重复：" + name}
			}
			names[name] = true
			if _, ok := current[name]; ok {
				selected = append(selected, model.VirtualMCPSourceTool{ServerId: input.ServerId, ToolName: name})
				continue
			}
			if _, retained := existingTools[input.ServerId][name]; retained {
				selected = append(selected, model.VirtualMCPSourceTool{ServerId: input.ServerId, ToolName: name})
				continue
			}
			return nil, nil, nil, ValidationError{"工具已不存在：" + name}
		}
		sources = append(sources, source)
	}
	return sources, selected, warnings, nil
}

func (s *Gateway) SaveVirtualMCP(ctx context.Context, id uint, in model.VirtualMCPInput) (*model.VirtualMCPDetail, error) {
	value, sources, selected, warnings, err := s.prepareVirtualMCP(ctx, id, &in)
	if err != nil {
		return nil, err
	}
	err = s.Repo.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if id == 0 {
			if err := tx.Create(value).Error; err != nil {
				return uniqueConflict(err)
			}
			id = value.Id
		} else {
			version := *in.Version
			result := tx.Model(&model.VirtualMCP{}).
				Where("id = ? AND version = ?", id, version).
				Updates(map[string]any{
					"name":        value.Name,
					"description": value.Description,
					"protection":  protectionJSON(value.Protection),
					"enabled":     value.Enabled,
					"version":     gorm.Expr("version + 1"),
				})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected == 0 {
				return ConflictError{"配置已变更，请刷新后重试"}
			}
			if err := tx.Unscoped().Where("virtual_mcp_id = ?", id).Delete(&model.VirtualMCPSourceTool{}).Error; err != nil {
				return err
			}
			if err := tx.Unscoped().Where("virtual_mcp_id = ?", id).Delete(&model.VirtualMCPSource{}).Error; err != nil {
				return err
			}
		}
		for i := range sources {
			sources[i].VirtualMCPId = id
		}
		for i := range selected {
			selected[i].VirtualMCPId = id
		}
		if len(sources) > 0 {
			if err := tx.Create(&sources).Error; err != nil {
				return err
			}
		}
		if len(selected) > 0 {
			if err := tx.CreateInBatches(&selected, 500).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	detail, err := s.Repo.VirtualMCPDetail(ctx, id)
	if err != nil {
		return nil, err
	}
	detail.Warnings = warnings
	return detail, nil
}

func (s *Gateway) DeleteVirtualMCPs(ctx context.Context, ids []uint) error {
	if len(ids) == 0 {
		return ValidationError{"请选择要删除的虚拟 MCP"}
	}
	return s.Repo.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Unscoped().Where("virtual_mcp_id IN ?", ids).Delete(&model.VirtualMCPSourceTool{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("virtual_mcp_id IN ?", ids).Delete(&model.VirtualMCPSource{}).Error; err != nil {
			return err
		}
		result := tx.Unscoped().Delete(&model.VirtualMCP{}, ids)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != int64(len(ids)) {
			return ErrNotFound
		}
		return nil
	})
}

func (s *Gateway) EnableVirtualMCP(ctx context.Context, id uint, enabled bool) error {
	result := s.Repo.DB.WithContext(ctx).Model(&model.VirtualMCP{}).Where("id = ?", id).Updates(map[string]any{
		"enabled": enabled,
		"version": gorm.Expr("version + 1"),
	})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Gateway) PreviewVirtualMCP(ctx context.Context, in model.VirtualMCPInput) (*model.VirtualMCPPreview, error) {
	if len(in.Sources) == 0 || len(in.Sources) > 50 {
		return nil, ValidationError{"请选择 1 至 50 个来源 Server"}
	}
	seen := map[uint]bool{}
	tools := map[string]model.VirtualMCPPreviewTool{}
	invalid := []model.VirtualMCPInvalid{}
	warnings := []string{}
	warningSet := map[string]bool{}
	invalidSourceCount, invalidToolCount := 0, 0
	for _, source := range in.Sources {
		mode := strings.TrimSpace(source.Mode)
		if mode != model.VirtualMCPSourceModeAll && mode != model.VirtualMCPSourceModeSelected {
			return nil, ValidationError{"来源模式必须为 all 或 selected"}
		}
		if source.ServerId == 0 || seen[source.ServerId] {
			return nil, ValidationError{"来源 Server 无效或重复"}
		}
		seen[source.ServerId] = true
		server, err := s.Repo.Server(ctx, source.ServerId)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			invalidSourceCount++
			message := fmt.Sprintf("来源 Server 不存在（ID %d）", source.ServerId)
			if !warningSet[message] {
				warningSet[message] = true
				warnings = append(warnings, message)
			}
			continue
		}
		if err != nil {
			return nil, err
		}
		serverTools, err := s.Repo.ServerTools(ctx, source.ServerId)
		if err != nil {
			return nil, err
		}
		byName := make(map[string]model.Tool, len(serverTools))
		for _, tool := range serverTools {
			byName[tool.Name] = tool
		}
		if !server.Enabled {
			message := fmt.Sprintf("来源 Server 已停用：%s", serverLabel(server))
			if !warningSet[message] {
				warningSet[message] = true
				warnings = append(warnings, message)
			}
		}
		if mode == model.VirtualMCPSourceModeAll {
			if len(source.ToolNames) > 0 {
				return nil, ValidationError{"全部工具模式不能指定工具名称"}
			}
			for _, tool := range serverTools {
				if server.Enabled && tool.Enabled {
					tools[tool.GatewayName] = model.VirtualMCPPreviewTool{GatewayName: tool.GatewayName, ServerName: serverLabel(server)}
				}
			}
			continue
		}
		if len(source.ToolNames) == 0 || len(source.ToolNames) > 5000 {
			return nil, ValidationError{"指定工具模式需选择 1 至 5000 个工具"}
		}
		names := map[string]bool{}
		for _, rawName := range source.ToolNames {
			name := strings.TrimSpace(rawName)
			if name == "" {
				return nil, ValidationError{"工具名称无效"}
			}
			if names[name] {
				return nil, ValidationError{"工具名称重复：" + name}
			}
			names[name] = true
			tool, ok := byName[name]
			if !ok {
				invalidToolCount++
				invalid = append(invalid, model.VirtualMCPInvalid{ServerId: source.ServerId, ServerName: serverLabel(server), ToolName: name, Reason: "上游工具已删除"})
				continue
			}
			if server.Enabled && tool.Enabled {
				tools[tool.GatewayName] = model.VirtualMCPPreviewTool{GatewayName: tool.GatewayName, ServerName: serverLabel(server)}
			}
		}
	}
	names := make([]string, 0, len(tools))
	for name := range tools {
		names = append(names, name)
	}
	sort.Strings(names)
	limit := len(names)
	truncated := false
	if limit > 200 {
		limit = 200
		truncated = true
	}
	previewTools := make([]model.VirtualMCPPreviewTool, 0, limit)
	for _, name := range names[:limit] {
		previewTools = append(previewTools, tools[name])
	}
	if len(names) == 0 {
		warnings = append(warnings, "当前没有有效工具")
	}
	return &model.VirtualMCPPreview{
		ToolCount:          len(names),
		Truncated:          truncated,
		Tools:              previewTools,
		InvalidSourceCount: invalidSourceCount,
		InvalidToolCount:   invalidToolCount,
		Invalid:            invalid,
		Warnings:           warnings,
	}, nil
}

func (s *Gateway) VirtualMCPServer(ctx context.Context, slug string) (*mcp.Server, *model.VirtualMCP, error) {
	value, err := s.Repo.VirtualMCPBySlug(ctx, slug)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil, ErrVirtualMCPNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	if !value.Enabled {
		return nil, value, ErrVirtualMCPDisabled
	}
	resolved, err := s.Repo.EffectiveVirtualMCPTools(ctx, value.Id)
	if err != nil {
		return nil, nil, err
	}
	instructions := "集团 MCP 工具组合入口。工具名称包含来源 Server 的稳定命名空间。"
	if strings.TrimSpace(value.Description) != "" {
		instructions = value.Description
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "veken-mcp-gateway", Title: value.Name, Description: value.Description, Version: "0.1.0"}, &mcp.ServerOptions{
		SupportedProtocolVersions: []string{model.ProtocolVersion},
		Capabilities:              &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}},
		Instructions:              instructions,
	})
	for _, tool := range resolved {
		var definition mcp.Tool
		if err := json.Unmarshal([]byte(tool.Definition), &definition); err != nil {
			if s.Health != nil && s.Health.log != nil {
				s.Health.log.Errorw("virtual mcp tool definition is invalid", "virtualMcpId", value.Id, "toolId", tool.Id, "error", err)
			}
			continue
		}
		definition.Name = tool.GatewayName
		server.AddTool(&definition, func(ctx context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			current, err := s.Repo.VirtualMCP(ctx, value.Id)
			if err != nil || !current.Enabled {
				return nil, errors.New("虚拟 MCP 已停用")
			}
			callable, sourceServer, ok, err := s.Repo.VirtualMCPToolCallable(ctx, value.Id, tool.ServerId, tool.Name)
			if err != nil {
				return nil, err
			}
			if !ok || !callable.Enabled || !sourceServer.Enabled {
				return nil, errors.New("工具不在当前虚拟 MCP 中或已停用")
			}
			return s.routeToolCall(ctx, request, callable, &sourceServer, current)
		})
	}
	server.AddReceivingMiddleware(s.Calls.Middleware)
	return server, value, nil
}

func uniqueConflict(err error) error {
	if err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed") {
		return ConflictError{"名称或 slug 已被使用"}
	}
	return err
}

func valueOrEmpty(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func serverLabel(server *model.Server) string {
	if server == nil {
		return ""
	}
	if server.Name == nil || *server.Name == "" {
		return fmt.Sprintf("ID %d", server.Id)
	}
	return *server.Name
}
