package repo

import (
	"context"
	"errors"
	"time"

	"github.com/ronannnn/infra/model/request/query"
	"github.com/ronannnn/infra/model/response"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"gorm.io/gorm"
)

var ErrHealthSuperseded = errors.New("检查结果已因配置或新观测变化作废")

func (r *Gateway) HealthState(ctx context.Context, id uint) (*model.ServerHealthState, error) {
	state := &model.ServerHealthState{ServerId: id, Status: "unknown"}
	err := r.DB.WithContext(ctx).First(state, "server_id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return state, nil
	}
	return state, err
}

// The read and write share the same short transaction. No network occurs here.
func (r *Gateway) ApplyHealth(ctx context.Context, server *model.Server, sequence uint64, update func(*model.ServerHealthState) *model.ServerHealthEvent) error {
	return r.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var current model.Server
		if err := tx.First(&current, server.Id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrHealthSuperseded
			}
			return err
		}
		if !current.Enabled || !current.HealthCheckEnabled || current.HealthGeneration != server.HealthGeneration {
			return ErrHealthSuperseded
		}
		state := &model.ServerHealthState{ServerId: server.Id, Status: "unknown"}
		err := tx.First(state, "server_id = ?", server.Id).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if state.MonitorRunId != r.HealthRunId || state.HealthGeneration != server.HealthGeneration {
			state = &model.ServerHealthState{ServerId: server.Id, Status: "unknown"}
		} else if state.ObservationSequence >= sequence {
			return ErrHealthSuperseded
		}
		event := update(state)
		state.HealthGeneration = server.HealthGeneration
		state.MonitorRunId = r.HealthRunId
		state.ObservationSequence = sequence
		if err := tx.Save(state).Error; err != nil {
			return err
		}
		if event != nil {
			event.ServerId = server.Id
			event.ServerName = *current.Name
			event.Namespace = *current.Namespace
			event.HealthGeneration = server.HealthGeneration
			return tx.Create(event).Error
		}
		return nil
	})
}

// Config changes never masquerade as recovery. History is retained after deletion.
func ResetServerHealth(tx *gorm.DB, server *model.Server, eventType string) error {
	old := model.ServerHealthState{}
	err := tx.First(&old, "server_id = ?", server.Id).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	state := model.ServerHealthState{ServerId: server.Id, HealthGeneration: server.HealthGeneration, Status: "unknown"}
	if err := tx.Save(&state).Error; err != nil {
		return err
	}
	return tx.Create(&model.ServerHealthEvent{ServerId: server.Id, ServerName: *server.Name, Namespace: *server.Namespace, HealthGeneration: server.HealthGeneration, EventType: eventType, Source: "config", FromStatus: old.Status, ToStatus: "unknown", OccurredAt: time.Now().UTC()}).Error
}

func (r *Gateway) HealthEventPage(ctx context.Context, q query.Query, mode CatalogMode) (*response.PageResult[model.ServerHealthEvent], error) {
	return catalogPage[model.ServerHealthEvent](ctx, r.DB, q, mode, func(tx *gorm.DB) *gorm.DB {
		return tx.Model(&model.ServerHealthEvent{}).Select("id,server_id,server_name,namespace,check_outcome,event_type,source,from_status,to_status,occurred_at,duration_ms,error_category,error_message,unhealthy_since,outage_duration_ms")
	})
}

// Identical display priorities are used by the detail API and SQL-filtered lists.
func (r *Gateway) HealthReason(server *model.Server, state *model.ServerHealthState, now time.Time) string {
	switch {
	case !server.Enabled:
		return "service_disabled"
	case !r.HealthCfg.Enabled || !server.HealthCheckEnabled:
		return "monitor_paused"
	case state.HealthGeneration != server.HealthGeneration:
		return "config_changed"
	case state.MonitorRunId != r.HealthRunId:
		return "new_run"
	case state.LastCheckedAt == nil:
		return "new_run"
	case state.FreshUntil == nil || !state.FreshUntil.After(now):
		return "stale"
	}
	return ""
}
func (r *Gateway) healthSummarySQL(now time.Time) (string, []any) {
	reason := `CASE WHEN s.enabled=0 THEN 'service_disabled' WHEN ?=0 OR s.health_check_enabled=0 THEN 'monitor_paused' WHEN hs.server_id IS NULL OR hs.health_generation<>s.health_generation THEN 'config_changed' WHEN hs.monitor_run_id<>? OR hs.last_checked_at IS NULL THEN 'new_run' WHEN hs.fresh_until IS NULL OR hs.fresh_until<=? THEN 'stale' ELSE '' END`
	args := []any{r.HealthCfg.Enabled, r.HealthRunId, now}
	return `CASE WHEN (` + reason + `)='' THEN COALESCE(hs.status,'unknown') ELSE 'unknown' END AS health_status,` + reason + ` AS health_display_reason,hs.last_checked_at AS last_health_checked_at`, append(append([]any{}, args...), args...)
}
func (r *Gateway) CleanHealthEvents(ctx context.Context, before time.Time) error {
	// Bounded deletion; repeated on later sweeps if the backlog is large.
	return r.DB.WithContext(ctx).Exec("DELETE FROM mcp_server_health_events WHERE id IN (SELECT id FROM mcp_server_health_events WHERE occurred_at < ? ORDER BY id LIMIT 500)", before).Error
}
