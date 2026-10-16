package repo

import (
	"context"
	"time"

	"github.com/ronannnn/infra/model/request/query"
	"github.com/ronannnn/infra/model/response"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (r *Gateway) StartSyncRecord(ctx context.Context, record *model.ToolSyncRecord) (bool, error) {
	result := r.DB.WithContext(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "schedule_key"}}, DoNothing: true}).Create(record)
	return result.RowsAffected == 1, result.Error
}

// Called during dependency construction, before this process accepts requests.
// The application currently supports a single gateway process per SQLite DB.
func (r *Gateway) RecoverSyncRecords(ctx context.Context) error {
	now := time.Now().UTC()
	return r.DB.WithContext(ctx).Model(&model.ToolSyncRecord{}).Where("status = ?", "running").Updates(map[string]any{"status": "interrupted", "finished_at": now, "duration_ms": gorm.Expr("MAX(0, CAST((julianday(?) - julianday(started_at)) * 86400000 AS INTEGER))", now), "error_message": "进程在同步完成前退出"}).Error
}
func (r *Gateway) SyncRecordPage(ctx context.Context, q query.Query, mode CatalogMode) (*response.PageResult[model.ToolSyncRecord], error) {
	return catalogPage[model.ToolSyncRecord](ctx, r.DB, q, mode, func(tx *gorm.DB) *gorm.DB {
		return tx.Model(&model.ToolSyncRecord{}).Select("id,server_id,server_name,namespace,trigger,scheduled_day,attempt,status,started_at,finished_at,duration_ms,tools_before,tools_after,added,updated,removed,error_message")
	})
}
