package service

import (
	"context"
	"errors"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"github.com/veken/veken-mcp-gateway/internal/repo"
	"gorm.io/gorm"
	"time"
)

func (g *Gateway) MonitorSnapshot(ctx context.Context, kind string, id uint, toolName ...string) (*model.RuntimeSnapshot, error) {
	q, servers, err := g.Repo.MonitorScope(ctx, kind, id)
	if err != nil {
		return nil, monitorError(err)
	}
	g.initProtection()
	out := &model.RuntimeSnapshot{GeneratedAt: time.Now().UTC(), ProcessStartedAt: g.processStartedAt, Sources: []model.RuntimeSource{}, Policy: g.CallProtectionDefaults()}
	if kind == "server" {
		out.Policy = servers[0].Protection.Resolve(out.Policy)
	} else {
		var v model.VirtualMCP
		if err := g.Repo.DB.WithContext(ctx).First(&v, id).Error; err != nil {
			return nil, monitorError(err)
		}
		out.Policy = v.Protection.Resolve(out.Policy)
	}
	keyKind := kind
	if kind != "server" {
		keyKind = "virtual"
	}
	out.Active, out.Queued = g.limiter.Snapshot(repo.ScopeKey(keyKind, id))
	calls := g.Repo.DB.WithContext(ctx).Model(&model.ToolCallRecord{})
	if len(toolName) > 0 && toolName[0] != "" {
		if len(toolName[0]) > 256 {
			return nil, ValidationError{"工具名称过长"}
		}
		out.Active, out.Queued = g.limiter.ToolSnapshot(repo.ScopeKey(keyKind, id), toolName[0])
		calls = calls.Where("gateway_tool_name=?", toolName[0])
	}
	if q.VirtualMCPId > 0 {
		calls = calls.Where("virtual_mcp_id=?", id)
	} else {
		calls = calls.Where("server_id=?", id)
	}
	if err := calls.Count(&out.Total).Error; err != nil {
		return nil, err
	}
	for _, s := range servers {
		c, at := g.breakers.Snapshot(s.Id)
		a, w := g.limiter.Snapshot(repo.ScopeKey("server", s.Id))
		out.Sources = append(out.Sources, model.RuntimeSource{ServerId: s.Id, Name: *s.Name, Enabled: s.Enabled, HealthStatus: s.HealthStatus, HealthDisplayReason: s.HealthDisplayReason, LastHealthCheckedAt: s.LastHealthCheckedAt, SyncStatus: s.Status, LastSyncedAt: s.LastSyncedAt, Circuit: c, RetryAt: at, Active: a, Queued: w, Policy: s.Protection.Resolve(g.CallProtectionDefaults())})
	}
	return out, nil
}
func monitorError(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrNotFound
	}
	return err
}
func (g *Gateway) MonitorQuery(ctx context.Context, kind string, id uint, q model.AnalysisQuery) (model.AnalysisQuery, error) {
	scope, _, err := g.Repo.MonitorScope(ctx, kind, id)
	if err != nil {
		return q, monitorError(err)
	}
	q.ServerIds = nil
	q.VirtualMCPId = 0
	q, err = g.normalizeAnalysis(q)
	if err != nil {
		return q, err
	}
	q.ServerIds = scope.ServerIds
	q.VirtualMCPId = scope.VirtualMCPId
	return q, nil
}
func (g *Gateway) MonitorEvents(ctx context.Context, kind string, id uint, q model.EventQuery) (*model.EventPage, error) {
	var err error
	q.AnalysisQuery, err = g.MonitorQuery(ctx, kind, id, q.AnalysisQuery)
	if err != nil {
		return nil, err
	}
	switch q.Kind {
	case "", "anomaly", "call", "circuit", "health", "sync":
	default:
		return nil, ValidationError{"事件类型无效"}
	}
	if q.Page < 1 {
		q.Page = 1
	}
	if q.PageSize < 1 {
		q.PageSize = 20
	}
	if q.PageSize > 100 || q.Page > 1000000 {
		return nil, ValidationError{"分页范围无效"}
	}
	return g.Repo.RuntimeEvents(ctx, q)
}
