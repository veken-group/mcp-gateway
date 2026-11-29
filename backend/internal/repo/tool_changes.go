package repo

import (
	"context"

	"github.com/ronannnn/infra/data/query"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"gorm.io/gorm"
)

func (r *Gateway) toolChangeSource(tx *gorm.DB) *gorm.DB {
	return tx.Model(&model.ToolCatalogRevision{}).Select("id,server_id,server_name,namespace,sync_record_id,detected_at,published_at,status,baseline,added,updated,removed,notification_status,notification_attempts,notification_error")
}

func (r *Gateway) ToolChangeQuery(ctx context.Context, req query.Request) (*CatalogResult[model.ToolCatalogRevision], error) {
	return catalogQuery[model.ToolCatalogRevision](ctx, r.DB, toolChangeSchema, req, r.toolChangeSource)
}

func (r *Gateway) ToolChangeExport(ctx context.Context, req query.Request, emit func(model.ToolCatalogRevision) error) (int64, error) {
	return catalogExport[model.ToolCatalogRevision](ctx, r.DB, toolChangeSchema, req, r.toolChangeSource, nil, emit)
}
