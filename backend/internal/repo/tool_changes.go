package repo

import (
	"context"
	"github.com/ronannnn/infra/model/request/query"
	"github.com/ronannnn/infra/model/response"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"gorm.io/gorm"
)

func (r *Gateway) ToolChangePage(ctx context.Context, q query.Query, mode CatalogMode) (*response.PageResult[model.ToolCatalogRevision], error) {
	return catalogPage[model.ToolCatalogRevision](ctx, r.DB, q, mode, func(tx *gorm.DB) *gorm.DB {
		return tx.Model(&model.ToolCatalogRevision{}).Select("id,server_id,server_name,namespace,sync_record_id,detected_at,published_at,status,baseline,added,updated,removed,notification_status,notification_attempts,notification_error")
	}, "snapshot", "changes", "notificationNextAt", "notificationPublished")
}
