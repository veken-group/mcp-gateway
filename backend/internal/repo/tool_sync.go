package repo

import (
	"context"
	"fmt"
	"github.com/veken/veken-mcp-gateway/internal/model"
)

func (r *Gateway) ScheduledSyncSucceeded(ctx context.Context, id uint, round string) (bool, error) {
	var count int64
	err := r.DB.WithContext(ctx).Model(&model.ToolSyncRecord{}).Where("server_id = ? AND schedule_key LIKE ? AND trigger = ? AND status = ?", id, fmt.Sprintf("%d:%s:%%", id, round), "scheduled", "success").Count(&count).Error
	return count > 0, err
}
