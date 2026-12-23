package repo

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/veken/veken-mcp-gateway/internal/enterprise"
	"strings"

	"github.com/ronannnn/infra/data/query"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"gorm.io/gorm"
)

var ErrTaskOwner = errors.New("verified task owner required")

// JSON array encoding keeps boundaries unambiguous and excludes legacy empty owners.
func TaskOwner(ctx context.Context) (string, error) {
	p, ok := enterprise.PrincipalFromContext(ctx)
	parts := [4]string{p.TenantID, p.UserID, p.SessionID, p.Slug}
	if !ok {
		return "", ErrTaskOwner
	}
	for _, v := range parts {
		if strings.TrimSpace(v) == "" {
			return "", ErrTaskOwner
		}
	}
	b, err := json.Marshal(parts)
	return string(b), err
}

func (r *Gateway) TaskQuery(ctx context.Context, req query.Request) (*CatalogResult[model.MCPTask], error) {
	owner, err := TaskOwner(ctx)
	if err != nil {
		return nil, err
	}
	return catalogQuery[model.MCPTask](ctx, r.DB, taskSchema, req, func(tx *gorm.DB) *gorm.DB {
		return tx.Model(&model.MCPTask{}).Where("deleted_at IS NULL AND principal_subject = ?", owner)
	})
}

func (r *Gateway) TaskExport(ctx context.Context, req query.Request, emit func(model.MCPTask) error) (int64, error) {
	owner, err := TaskOwner(ctx)
	if err != nil {
		return 0, err
	}
	return catalogExport[model.MCPTask](ctx, r.DB, taskSchema, req, func(tx *gorm.DB) *gorm.DB {
		return tx.Model(&model.MCPTask{}).Where("deleted_at IS NULL AND principal_subject = ?", owner)
	}, nil, emit)
}

func (r *Gateway) CreateTask(ctx context.Context, task *model.MCPTask) error {
	owner, err := TaskOwner(ctx)
	if err != nil || task == nil || task.Scope == "" || task.PrincipalSubject != "" && task.PrincipalSubject != owner {
		return ErrTaskOwner
	}
	task.PrincipalSubject = owner
	return r.DB.WithContext(ctx).Create(task).Error
}

func (r *Gateway) TaskByID(ctx context.Context, taskID string) (*model.MCPTask, error) {
	var task model.MCPTask
	owner, err := TaskOwner(ctx)
	if err != nil {
		return nil, err
	}
	err = r.DB.WithContext(ctx).Where("task_id = ? AND principal_subject = ?", taskID, owner).First(&task).Error
	if err != nil {
		return nil, err
	}
	return &task, nil
}

func (r *Gateway) UpdateTask(ctx context.Context, taskID string, updates map[string]any) error {
	owner, err := TaskOwner(ctx)
	if err != nil {
		return err
	}
	for k := range updates {
		switch k {
		case "status", "status_message", "result_json":
		default:
			return ErrTaskOwner
		}
	}
	result := r.DB.WithContext(ctx).Model(&model.MCPTask{}).Where("task_id = ? AND principal_subject = ?", taskID, owner).Updates(updates)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *Gateway) ListTasks(ctx context.Context, scope, principalSubject string, limit int) ([]model.MCPTask, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	q := r.DB.WithContext(ctx).Model(&model.MCPTask{}).Order("id desc").Limit(limit)
	owner, e := TaskOwner(ctx)
	if e != nil || scope == "" || principalSubject != owner {
		return nil, ErrTaskOwner
	}
	q = q.Where("scope = ? AND principal_subject = ?", scope, owner)
	var out []model.MCPTask
	err := q.Find(&out).Error
	return out, err
}
