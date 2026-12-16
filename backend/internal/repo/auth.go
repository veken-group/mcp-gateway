package repo

import (
	"context"
	"time"

	"github.com/ronannnn/infra/data/query"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"gorm.io/gorm"
)

func (r *Gateway) APIKeyQuery(ctx context.Context, req query.Request) (*CatalogResult[model.APIKey], error) {
	return catalogQuery[model.APIKey](ctx, r.DB, apiKeySchema, req, func(tx *gorm.DB) *gorm.DB {
		return tx.Model(&model.APIKey{}).Where("deleted_at IS NULL")
	})
}

func (r *Gateway) APIKeyExport(ctx context.Context, req query.Request, emit func(model.APIKey) error) (int64, error) {
	return catalogExport[model.APIKey](ctx, r.DB, apiKeySchema, req, func(tx *gorm.DB) *gorm.DB {
		return tx.Model(&model.APIKey{}).Where("deleted_at IS NULL")
	}, nil, emit)
}

func (r *Gateway) AccessPolicyQuery(ctx context.Context, req query.Request) (*CatalogResult[model.AccessPolicy], error) {
	return catalogQuery[model.AccessPolicy](ctx, r.DB, accessPolicySchema, req, func(tx *gorm.DB) *gorm.DB {
		return tx.Model(&model.AccessPolicy{}).Where("deleted_at IS NULL")
	})
}

func (r *Gateway) AccessPolicyExport(ctx context.Context, req query.Request, emit func(model.AccessPolicy) error) (int64, error) {
	return catalogExport[model.AccessPolicy](ctx, r.DB, accessPolicySchema, req, func(tx *gorm.DB) *gorm.DB {
		return tx.Model(&model.AccessPolicy{}).Where("deleted_at IS NULL")
	}, nil, emit)
}

func (r *Gateway) FindAPIKeyByHash(ctx context.Context, hash string) (*model.APIKey, error) {
	var key model.APIKey
	if err := r.DB.WithContext(ctx).Where("key_hash = ?", hash).First(&key).Error; err != nil {
		return nil, err
	}
	return &key, nil
}

func (r *Gateway) TouchAPIKeyLastUsed(ctx context.Context, id uint) error {
	now := time.Now().UTC()
	return r.DB.WithContext(ctx).Model(&model.APIKey{}).Where("id = ?", id).UpdateColumn("last_used_at", &now).Error
}

func (r *Gateway) ListEnabledAccessPolicies(ctx context.Context) ([]model.AccessPolicy, error) {
	var items []model.AccessPolicy
	err := r.DB.WithContext(ctx).Where("enabled = ?", true).Order("priority DESC, id ASC").Find(&items).Error
	return items, err
}
