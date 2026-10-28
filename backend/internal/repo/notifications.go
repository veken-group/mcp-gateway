package repo

import (
	"context"
	"errors"
	"github.com/ronannnn/infra/model/request/query"
	"github.com/ronannnn/infra/model/response"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"gorm.io/gorm"
)

func NotificationPolicy(tx *gorm.DB, scope string) (model.NotificationPolicy, error) {
	var global model.NotificationSetting
	if err := tx.First(&global, "scope=?", "global").Error; err != nil {
		return model.NotificationPolicy{}, err
	}
	base := global.Policy.Resolve(model.DefaultNotificationPolicy(false, nil))
	if scope == "global" {
		return base, nil
	}
	var local model.NotificationSetting
	err := tx.First(&local, "scope=?", scope).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return base, nil
	}
	return local.Policy.Resolve(base), err
}
func (r *Gateway) NotificationPage(ctx context.Context, q model.NotificationQuery, alerts bool) (any, error) {
	var total int64
	db := r.DB.WithContext(ctx)
	if alerts {
		db = db.Model(&model.AlertState{})
	} else {
		db = db.Model(&model.Notification{})
	}
	if q.Scope != "" {
		db = db.Where("scope=?", q.Scope)
	}
	if q.Kind != "" {
		db = db.Where("kind=?", q.Kind)
	}
	if q.Status != "" {
		db = db.Where("status=?", q.Status)
	}
	if err := db.Count(&total).Error; err != nil {
		return nil, err
	}
	page := map[string]any{"total": total}
	if alerts {
		items := []model.AlertState{}
		err := db.Order("started_at DESC, key").Limit(q.PageSize).Offset((q.Page - 1) * q.PageSize).Find(&items).Error
		page["items"] = items
		return page, err
	}
	items := []model.Notification{}
	err := db.Order("id DESC").Limit(q.PageSize).Offset((q.Page - 1) * q.PageSize).Find(&items).Error
	page["items"] = items
	return page, err
}

func (r *Gateway) NotificationCatalog(ctx context.Context, q query.Query, mode CatalogMode) (*response.PageResult[model.Notification], error) {
	return catalogPage[model.Notification](ctx, r.DB, q, mode, func(tx *gorm.DB) *gorm.DB { return tx.Model(&model.Notification{}) }, "dedupeKey", "nextAt")
}
func (r *Gateway) AlertCatalog(ctx context.Context, q query.Query, mode CatalogMode) (*response.PageResult[model.AlertTableRow], error) {
	return catalogPage[model.AlertTableRow](ctx, r.DB, q, mode, func(tx *gorm.DB) *gorm.DB { return tx.Model(&model.AlertState{}).Select("*, key AS id") }, "clearSince", "lastQueuedAt", "runID")
}
