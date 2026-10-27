package repo

import (
	"context"
	"github.com/veken/veken-mcp-gateway/internal/model"
)

func (r *Gateway) TestTool(ctx context.Context, serverId uint, name string) (*model.Tool, error) {
	var tool model.Tool
	err := r.DB.WithContext(ctx).Where("server_id = ? AND name = ?", serverId, name).First(&tool).Error
	return &tool, err
}
