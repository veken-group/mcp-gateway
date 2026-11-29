package repo

import (
	"context"
	"errors"
	"sort"

	"github.com/ronannnn/infra/data/query"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"gorm.io/gorm"
)

type virtualMCPData struct {
	sources       map[uint][]model.VirtualMCPSource
	servers       map[uint]model.Server
	toolsByServer map[uint][]model.Tool
	selected      map[uint]map[uint]map[string]struct{}
}

func (r *Gateway) VirtualMCP(ctx context.Context, id uint) (*model.VirtualMCP, error) {
	var value model.VirtualMCP
	err := r.DB.WithContext(ctx).First(&value, id).Error
	return &value, err
}

func (r *Gateway) VirtualMCPBySlug(ctx context.Context, slug string) (*model.VirtualMCP, error) {
	var value model.VirtualMCP
	err := r.DB.WithContext(ctx).Where("slug = ?", slug).First(&value).Error
	return &value, err
}

func (r *Gateway) VirtualMCPNameExists(ctx context.Context, name string, excludeId uint) (bool, error) {
	q := r.DB.WithContext(ctx).Model(&model.VirtualMCP{}).Where("name = ?", name)
	if excludeId > 0 {
		q = q.Where("id <> ?", excludeId)
	}
	var count int64
	if err := q.Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

func (r *Gateway) VirtualMCPSlugExists(ctx context.Context, slug string, excludeId uint) (bool, error) {
	q := r.DB.WithContext(ctx).Unscoped().Model(&model.VirtualMCP{}).Where("slug = ?", slug)
	if excludeId > 0 {
		q = q.Where("id <> ?", excludeId)
	}
	var count int64
	if err := q.Count(&count).Error; err != nil {
		return false, err
	}
	if count > 0 {
		return true, nil
	}
	if err := r.DB.WithContext(ctx).Unscoped().Model(&model.Server{}).Where("COALESCE(NULLIF(mcp_alias, ''), namespace) = ?", slug).Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

func (r *Gateway) VirtualMCPExisting(ctx context.Context, id uint) (map[uint]model.VirtualMCPSource, map[uint]map[string]struct{}, error) {
	sources := []model.VirtualMCPSource{}
	if err := r.DB.WithContext(ctx).Where("virtual_mcp_id = ?", id).Order("id ASC").Find(&sources).Error; err != nil {
		return nil, nil, err
	}
	byServer := make(map[uint]model.VirtualMCPSource, len(sources))
	for _, source := range sources {
		byServer[source.ServerId] = source
	}
	selected := []model.VirtualMCPSourceTool{}
	if err := r.DB.WithContext(ctx).Where("virtual_mcp_id = ?", id).Find(&selected).Error; err != nil {
		return nil, nil, err
	}
	toolsByServer := make(map[uint]map[string]struct{})
	for _, tool := range selected {
		names := toolsByServer[tool.ServerId]
		if names == nil {
			names = map[string]struct{}{}
			toolsByServer[tool.ServerId] = names
		}
		names[tool.ToolName] = struct{}{}
	}
	return byServer, toolsByServer, nil
}

func (r *Gateway) ServerTools(ctx context.Context, serverId uint) ([]model.Tool, error) {
	tools := []model.Tool{}
	err := r.DB.WithContext(ctx).Where("server_id = ?", serverId).Order("name ASC").Find(&tools).Error
	return tools, err
}

func (r *Gateway) ListVirtualMCPs(ctx context.Context, enabledOnly bool) ([]model.VirtualMCPRow, error) {
	rows := []model.VirtualMCPRow{}
	q := r.DB.WithContext(ctx).Table("mcp_virtual_mcps").Where("deleted_at IS NULL").Order("id DESC")
	if enabledOnly {
		q = q.Where("enabled = ?", true)
	}
	if err := q.Find(&rows).Error; err != nil {
		return nil, err
	}
	ptrs := make([]*model.VirtualMCPRow, len(rows))
	for i := range rows {
		ptrs[i] = &rows[i]
	}
	if err := r.populateVirtualMCPCounts(ctx, ptrs); err != nil {
		return nil, err
	}
	return rows, nil
}

func (r *Gateway) virtualMCPSource(tx *gorm.DB) *gorm.DB {
	return tx.Table("mcp_virtual_mcps v").
		Select("v.id,v.created_at,v.updated_at,v.deleted_at,v.version,v.created_by,v.updated_by,v.name,v.slug,v.description,v.enabled,v.protection").
		Where("v.deleted_at IS NULL")
}

func (r *Gateway) VirtualMCPQuery(ctx context.Context, req query.Request) (*CatalogResult[model.VirtualMCPRow], error) {
	page, err := catalogQuery[model.VirtualMCPRow](ctx, r.DB, virtualMCPSchema, req, r.virtualMCPSource)
	if err != nil {
		return nil, err
	}
	if err := r.populateVirtualMCPRowCounts(ctx, page.Items); err != nil {
		return nil, err
	}
	return page, nil
}

func (r *Gateway) VirtualMCPExport(ctx context.Context, req query.Request, emit func(model.VirtualMCPRow) error) (int64, error) {
	return catalogExport[model.VirtualMCPRow](ctx, r.DB, virtualMCPSchema, req, r.virtualMCPSource, func(rows []model.VirtualMCPRow) error {
		return r.populateVirtualMCPRowCounts(ctx, rows)
	}, emit)
}

func (r *Gateway) populateVirtualMCPRowCounts(ctx context.Context, rows []model.VirtualMCPRow) error {
	if len(rows) == 0 {
		return nil
	}
	ptrs := make([]*model.VirtualMCPRow, len(rows))
	for i := range rows {
		ptrs[i] = &rows[i]
	}
	return r.populateVirtualMCPCounts(ctx, ptrs)
}

func (r *Gateway) loadVirtualMCPData(ctx context.Context, ids []uint) (*virtualMCPData, error) {
	data := &virtualMCPData{
		sources:       make(map[uint][]model.VirtualMCPSource),
		servers:       make(map[uint]model.Server),
		toolsByServer: make(map[uint][]model.Tool),
		selected:      make(map[uint]map[uint]map[string]struct{}),
	}
	if len(ids) == 0 {
		return data, nil
	}
	sources := []model.VirtualMCPSource{}
	if err := r.DB.WithContext(ctx).Where("virtual_mcp_id IN ?", ids).Order("id ASC").Find(&sources).Error; err != nil {
		return nil, err
	}
	serverSet := make(map[uint]struct{})
	for _, source := range sources {
		data.sources[source.VirtualMCPId] = append(data.sources[source.VirtualMCPId], source)
		serverSet[source.ServerId] = struct{}{}
	}
	if len(serverSet) > 0 {
		serverIds := make([]uint, 0, len(serverSet))
		for id := range serverSet {
			serverIds = append(serverIds, id)
		}
		servers := []model.Server{}
		if err := r.DB.WithContext(ctx).Where("id IN ?", serverIds).Find(&servers).Error; err != nil {
			return nil, err
		}
		for _, server := range servers {
			data.servers[server.Id] = server
		}
		tools := []model.Tool{}
		if err := r.DB.WithContext(ctx).Where("server_id IN ?", serverIds).Order("gateway_name ASC").Find(&tools).Error; err != nil {
			return nil, err
		}
		for _, tool := range tools {
			data.toolsByServer[tool.ServerId] = append(data.toolsByServer[tool.ServerId], tool)
		}
	}
	selected := []model.VirtualMCPSourceTool{}
	if err := r.DB.WithContext(ctx).Where("virtual_mcp_id IN ?", ids).Find(&selected).Error; err != nil {
		return nil, err
	}
	for _, tool := range selected {
		byServer := data.selected[tool.VirtualMCPId]
		if byServer == nil {
			byServer = make(map[uint]map[string]struct{})
			data.selected[tool.VirtualMCPId] = byServer
		}
		names := byServer[tool.ServerId]
		if names == nil {
			names = make(map[string]struct{})
			byServer[tool.ServerId] = names
		}
		names[tool.ToolName] = struct{}{}
	}
	return data, nil
}

func (d *virtualMCPData) count(id uint) (configured, effective, invalidSource, invalidTool int) {
	for _, source := range d.sources[id] {
		server, exists := d.servers[source.ServerId]
		if source.Mode == model.VirtualMCPSourceModeAll {
			if !exists {
				invalidSource++
				continue
			}
			tools := d.toolsByServer[source.ServerId]
			configured += len(tools)
			if server.Enabled {
				for _, tool := range tools {
					if tool.Enabled {
						effective++
					}
				}
			}
			continue
		}
		names := d.selected[id][source.ServerId]
		configured += len(names)
		if !exists {
			invalidSource++
			continue
		}
		byName := make(map[string]model.Tool, len(d.toolsByServer[source.ServerId]))
		for _, tool := range d.toolsByServer[source.ServerId] {
			byName[tool.Name] = tool
		}
		for name := range names {
			tool, ok := byName[name]
			if !ok {
				invalidTool++
				continue
			}
			if server.Enabled && tool.Enabled {
				effective++
			}
		}
	}
	return
}

func (r *Gateway) populateVirtualMCPCounts(ctx context.Context, rows []*model.VirtualMCPRow) error {
	if len(rows) == 0 {
		return nil
	}
	ids := make([]uint, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.Id)
	}
	data, err := r.loadVirtualMCPData(ctx, ids)
	if err != nil {
		return err
	}
	for _, row := range rows {
		configured, effective, invalidSource, invalidTool := data.count(row.Id)
		row.SourceCount = len(data.sources[row.Id])
		row.ConfiguredToolCount = configured
		row.EffectiveToolCount = effective
		row.InvalidCount = invalidSource + invalidTool
	}
	return nil
}

func (r *Gateway) VirtualMCPDetail(ctx context.Context, id uint) (*model.VirtualMCPDetail, error) {
	var base model.VirtualMCPRow
	if err := r.DB.WithContext(ctx).Table("mcp_virtual_mcps").Where("id = ? AND deleted_at IS NULL", id).Take(&base).Error; err != nil {
		return nil, err
	}
	data, err := r.loadVirtualMCPData(ctx, []uint{id})
	if err != nil {
		return nil, err
	}
	configured, effective, invalidSource, invalidTool := data.count(id)
	base.SourceCount = len(data.sources[id])
	base.ConfiguredToolCount = configured
	base.EffectiveToolCount = effective
	base.InvalidCount = invalidSource + invalidTool
	detail := &model.VirtualMCPDetail{
		VirtualMCPRow:      base,
		InvalidSourceCount: invalidSource,
		InvalidToolCount:   invalidTool,
		Sources:            make([]model.VirtualMCPSourceView, 0, len(data.sources[id])),
	}
	for _, source := range data.sources[id] {
		server, exists := data.servers[source.ServerId]
		namespace := source.ServerNamespace
		view := model.VirtualMCPSourceView{
			ServerId:        source.ServerId,
			ServerNamespace: namespace,
			ServerExists:    exists,
			Mode:            source.Mode,
			Tools:           []model.VirtualMCPToolSelection{},
		}
		if exists {
			view.ServerName = serverDisplayName(server)
			view.ServerEnabled = server.Enabled
			if server.Namespace != nil && *server.Namespace != "" {
				namespace = *server.Namespace
				view.ServerNamespace = namespace
			}
		}
		if source.Mode == model.VirtualMCPSourceModeAll {
			view.ToolCount = len(data.toolsByServer[source.ServerId])
			detail.Sources = append(detail.Sources, view)
			continue
		}
		names := make([]string, 0, len(data.selected[id][source.ServerId]))
		for name := range data.selected[id][source.ServerId] {
			names = append(names, name)
		}
		sort.Strings(names)
		view.ToolCount = len(names)
		byName := make(map[string]model.Tool, len(data.toolsByServer[source.ServerId]))
		for _, tool := range data.toolsByServer[source.ServerId] {
			byName[tool.Name] = tool
		}
		for _, name := range names {
			tool, ok := byName[name]
			gatewayName := model.GatewayName(namespace, name)
			if ok {
				gatewayName = tool.GatewayName
			}
			view.Tools = append(view.Tools, model.VirtualMCPToolSelection{
				Name:        name,
				GatewayName: gatewayName,
				Enabled:     ok && tool.Enabled,
				Available:   ok && exists && server.Enabled && tool.Enabled,
				Exists:      ok,
			})
		}
		detail.Sources = append(detail.Sources, view)
	}
	return detail, nil
}

func (r *Gateway) VirtualMCPOptions(ctx context.Context) (*model.VirtualMCPOptions, error) {
	servers := []model.Server{}
	if err := r.DB.WithContext(ctx).Order("name ASC").Find(&servers).Error; err != nil {
		return nil, err
	}
	tools := []model.Tool{}
	if len(servers) > 0 {
		ids := make([]uint, 0, len(servers))
		for _, server := range servers {
			ids = append(ids, server.Id)
		}
		if err := r.DB.WithContext(ctx).Where("server_id IN ?", ids).Order("name ASC").Find(&tools).Error; err != nil {
			return nil, err
		}
	}
	byServer := make(map[uint][]model.VirtualMCPOptionTool)
	for _, tool := range tools {
		byServer[tool.ServerId] = append(byServer[tool.ServerId], model.VirtualMCPOptionTool{Name: tool.Name, GatewayName: tool.GatewayName, Enabled: tool.Enabled})
	}
	result := &model.VirtualMCPOptions{Servers: make([]model.VirtualMCPOptionServer, 0, len(servers))}
	for _, server := range servers {
		options := byServer[server.Id]
		if options == nil {
			options = []model.VirtualMCPOptionTool{}
		}
		result.Servers = append(result.Servers, model.VirtualMCPOptionServer{
			Id:        server.Id,
			Name:      serverDisplayName(server),
			Namespace: serverNamespace(server),
			Enabled:   server.Enabled,
			Tools:     options,
		})
	}
	return result, nil
}

func (r *Gateway) virtualMCPToolSource(id uint) func(*gorm.DB) *gorm.DB {
	return func(tx *gorm.DB) *gorm.DB {
		return tx.Table("mcp_tools t").
			Joins("JOIN mcp_servers s ON s.id = t.server_id AND s.deleted_at IS NULL").
			Joins("JOIN mcp_virtual_mcp_sources vs ON vs.virtual_mcp_id = ? AND vs.server_id = t.server_id", id).
			Select("t.id,t.server_id,s.name AS server_name,s.namespace,t.name,t.gateway_name,COALESCE(json_extract(t.definition,'$.description'),'') AS description,t.enabled,s.enabled AS server_enabled,CASE WHEN s.enabled AND t.enabled THEN 1 ELSE 0 END AS available").
			Where("t.deleted_at IS NULL").
			Where("(vs.mode = ? OR EXISTS (SELECT 1 FROM mcp_virtual_mcp_source_tools st WHERE st.virtual_mcp_id = vs.virtual_mcp_id AND st.server_id = vs.server_id AND st.tool_name = t.name))", model.VirtualMCPSourceModeAll)
	}
}

func populateVirtualMCPToolReasons(rows []model.VirtualMCPToolRow) {
	for i := range rows {
		switch {
		case !rows[i].ServerEnabled:
			rows[i].Reason = "来源 Server 已停用"
		case !rows[i].Enabled:
			rows[i].Reason = "工具已停用"
		}
	}
}

func (r *Gateway) VirtualMCPToolQuery(ctx context.Context, id uint, req query.Request) (*CatalogResult[model.VirtualMCPToolRow], error) {
	page, err := catalogQuery[model.VirtualMCPToolRow](ctx, r.DB, virtualMCPToolSchema, req, r.virtualMCPToolSource(id))
	if err != nil {
		return nil, err
	}
	populateVirtualMCPToolReasons(page.Items)
	return page, nil
}

func (r *Gateway) VirtualMCPToolExport(ctx context.Context, id uint, req query.Request, emit func(model.VirtualMCPToolRow) error) (int64, error) {
	return catalogExport[model.VirtualMCPToolRow](ctx, r.DB, virtualMCPToolSchema, req, r.virtualMCPToolSource(id), func(rows []model.VirtualMCPToolRow) error {
		populateVirtualMCPToolReasons(rows)
		return nil
	}, emit)
}

// EffectiveVirtualMCPTools returns only tools that are currently callable.
func (r *Gateway) EffectiveVirtualMCPTools(ctx context.Context, id uint) ([]model.Tool, error) {
	tools := []model.Tool{}
	err := r.DB.WithContext(ctx).Table("mcp_tools t").Select("t.*").
		Joins("JOIN mcp_servers s ON s.id = t.server_id AND s.deleted_at IS NULL AND s.enabled = ?", true).
		Joins("JOIN mcp_virtual_mcp_sources vs ON vs.virtual_mcp_id = ? AND vs.server_id = t.server_id", id).
		Where("t.deleted_at IS NULL AND t.enabled = ?", true).
		Where("(vs.mode = ? OR (vs.mode = ? AND EXISTS (SELECT 1 FROM mcp_virtual_mcp_source_tools st WHERE st.virtual_mcp_id = vs.virtual_mcp_id AND st.server_id = vs.server_id AND st.tool_name = t.name)))", model.VirtualMCPSourceModeAll, model.VirtualMCPSourceModeSelected).
		Order("t.gateway_name ASC").Find(&tools).Error
	return tools, err
}

// VirtualMCPToolCallable verifies membership, not just tool existence. The
// caller still checks the enabled flags on the returned rows.
func (r *Gateway) VirtualMCPToolCallable(ctx context.Context, virtualMcpId, serverId uint, toolName string) (model.Tool, model.Server, bool, error) {
	var tool model.Tool
	if err := r.DB.WithContext(ctx).Where("server_id = ? AND name = ?", serverId, toolName).First(&tool).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return tool, model.Server{}, false, nil
		}
		return tool, model.Server{}, false, err
	}
	var server model.Server
	if err := r.DB.WithContext(ctx).First(&server, serverId).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return tool, server, false, nil
		}
		return tool, server, false, err
	}
	var source model.VirtualMCPSource
	if err := r.DB.WithContext(ctx).Where("virtual_mcp_id = ? AND server_id = ?", virtualMcpId, serverId).First(&source).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return tool, server, false, nil
		}
		return tool, server, false, err
	}
	if source.Mode != model.VirtualMCPSourceModeAll {
		var count int64
		if err := r.DB.WithContext(ctx).Model(&model.VirtualMCPSourceTool{}).Where("virtual_mcp_id = ? AND server_id = ? AND tool_name = ?", virtualMcpId, serverId, toolName).Count(&count).Error; err != nil {
			return tool, server, false, err
		}
		if count == 0 {
			return tool, server, false, nil
		}
	}
	return tool, server, true, nil
}

func serverDisplayName(server model.Server) string {
	if server.Name == nil {
		return ""
	}
	return *server.Name
}

func serverNamespace(server model.Server) string {
	if server.Namespace == nil {
		return ""
	}
	return *server.Namespace
}
