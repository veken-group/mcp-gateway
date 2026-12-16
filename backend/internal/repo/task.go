package repo

import (
	"context"

	"github.com/ronannnn/infra/data/query"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"gorm.io/gorm"
)

func (r *Gateway) TaskQuery(ctx context.Context, req query.Request) (*CatalogResult[model.MCPTask], error) {
	return catalogQuery[model.MCPTask](ctx, r.DB, taskSchema, req, func(tx *gorm.DB) *gorm.DB {
		return tx.Model(&model.MCPTask{}).Where("deleted_at IS NULL")
	})
}

func (r *Gateway) TaskExport(ctx context.Context, req query.Request, emit func(model.MCPTask) error) (int64, error) {
	return catalogExport[model.MCPTask](ctx, r.DB, taskSchema, req, func(tx *gorm.DB) *gorm.DB {
		return tx.Model(&model.MCPTask{}).Where("deleted_at IS NULL")
	}, nil, emit)
}

func (r *Gateway) CreateTask(ctx context.Context, task *model.MCPTask) error {
	return r.DB.WithContext(ctx).Create(task).Error
}

func (r *Gateway) TaskByID(ctx context.Context, taskID string) (*model.MCPTask, error) {
	var task model.MCPTask
	err := r.DB.WithContext(ctx).Where("task_id = ?", taskID).First(&task).Error
	if err != nil {
		return nil, err
	}
	return &task, nil
}

func (r *Gateway) UpdateTask(ctx context.Context, taskID string, updates map[string]any) error {
	return r.DB.WithContext(ctx).Model(&model.MCPTask{}).Where("task_id = ?", taskID).Updates(updates).Error
}

func (r *Gateway) ListTasks(ctx context.Context, scope, principalSubject string, limit int) ([]model.MCPTask, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	q := r.DB.WithContext(ctx).Model(&model.MCPTask{}).Order("id desc").Limit(limit)
	if scope != "" {
		q = q.Where("scope = ?", scope)
	}
	if principalSubject != "" {
		q = q.Where("principal_subject = ?", principalSubject)
	}
	var out []model.MCPTask
	err := q.Find(&out).Error
	return out, err
}
