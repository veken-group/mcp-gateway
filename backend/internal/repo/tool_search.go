package repo

import (
	"context"
	"errors"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrSearchRevision = errors.New("搜索配置已变更，请刷新后重试")

// SaveSearchRevision never silently overwrites a concurrent draft or publish.
// value must contain the next version; callers supply the version they read.
func SaveSearchRevision(ctx context.Context, db *gorm.DB, value any, expected int64) error {
	q := db.WithContext(ctx)
	var result *gorm.DB
	if expected == 0 {
		result = q.Clauses(clause.OnConflict{DoNothing: true}).Create(value)
	} else {
		result = q.Model(value).Where("version = ?", expected).Select("*").Updates(value)
	}
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrSearchRevision
	}
	return nil
}

func (r *Gateway) SearchConfig(ctx context.Context) (model.SearchConfig, error) {
	out := model.SearchConfig{Scope: "global"}
	err := r.DB.WithContext(ctx).First(&out, "scope = ?", "global").Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = nil
	}
	return out, err
}

func (r *Gateway) SearchEntry(ctx context.Context, scope string) (model.SearchEntry, error) {
	out := model.SearchEntry{Scope: scope, Mode: "direct"}
	err := r.DB.WithContext(ctx).First(&out, "scope = ?", scope).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = nil
	}
	return out, err
}

func (r *Gateway) SearchProfile(ctx context.Context, toolID uint) (model.SearchProfile, error) {
	out := model.SearchProfile{ToolID: toolID}
	err := r.DB.WithContext(ctx).First(&out, "tool_id = ?", toolID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = nil
	}
	return out, err
}
