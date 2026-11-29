package repo

import (
	"context"
	"errors"
	"github.com/ronannnn/infra/data/query"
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

func (r *Gateway) NotificationCatalogQuery(ctx context.Context, req query.Request) (*CatalogResult[model.Notification], error) {
	return catalogQuery[model.Notification](ctx, r.DB, notificationSchema, req, func(tx *gorm.DB) *gorm.DB { return tx.Model(&model.Notification{}) })
}
func (r *Gateway) NotificationCatalogExport(ctx context.Context, req query.Request, emit func(model.Notification) error) (int64, error) {
	return catalogExport[model.Notification](ctx, r.DB, notificationSchema, req, func(tx *gorm.DB) *gorm.DB { return tx.Model(&model.Notification{}) }, nil, emit)
}
func (r *Gateway) AlertCatalogQuery(ctx context.Context, req query.Request) (*CatalogResult[model.AlertTableRow], error) {
	return catalogQuery[model.AlertTableRow](ctx, r.DB, alertSchema, req, func(tx *gorm.DB) *gorm.DB { return tx.Model(&model.AlertState{}).Select("*, key AS id") })
}
func (r *Gateway) AlertCatalogExport(ctx context.Context, req query.Request, emit func(model.AlertTableRow) error) (int64, error) {
	return catalogExport[model.AlertTableRow](ctx, r.DB, alertSchema, req, func(tx *gorm.DB) *gorm.DB { return tx.Model(&model.AlertState{}).Select("*, key AS id") }, nil, emit)
}
