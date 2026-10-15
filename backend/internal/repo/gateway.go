package repo

import (
	"context"
	infraRepo "github.com/ronannnn/infra/repo"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"gorm.io/gorm"
)

type Gateway struct {
	DB      *gorm.DB
	Servers infraRepo.DefaultCrudRepo[model.Server]
}

func NewGateway(database *gorm.DB) *Gateway {
	return &Gateway{DB: database, Servers: infraRepo.NewDefaultCrudRepo[model.Server](infraRepo.RepoParams{})}
}

func (r *Gateway) Server(ctx context.Context, id uint) (*model.Server, error) {
	var s model.Server
	err := r.DB.WithContext(ctx).First(&s, id).Error
	return &s, err
}
func (r *Gateway) ListServers(ctx context.Context) ([]model.Server, error) {
	servers := []model.Server{}
	err := r.DB.WithContext(ctx).Order("id desc").Find(&servers).Error
	if err != nil {
		return nil, err
	}
	if err := r.populateServerViews(ctx, servers); err != nil {
		return nil, err
	}
	return servers, nil
}
func (r *Gateway) ServerView(ctx context.Context, id uint) (*model.Server, error) {
	server, err := r.Server(ctx, id)
	if err != nil {
		return nil, err
	}
	views := []model.Server{*server}
	if err := r.populateServerViews(ctx, views); err != nil {
		return nil, err
	}
	return &views[0], nil
}
func (r *Gateway) populateServerViews(ctx context.Context, servers []model.Server) error {
	if len(servers) == 0 {
		return nil
	}
	ids := make([]uint, len(servers))
	for i := range servers {
		ids[i] = servers[i].Id
	}
	var counts []struct {
		ServerId uint
		Total    int
	}
	if err := r.DB.WithContext(ctx).Model(&model.Tool{}).Select("server_id, COUNT(*) AS total").Where("server_id IN ?", ids).Group("server_id").Scan(&counts).Error; err != nil {
		return err
	}
	byServer := make(map[uint]int, len(counts))
	for _, count := range counts {
		byServer[count.ServerId] = count.Total
	}
	for i := range servers {
		servers[i].ToolCount = byServer[servers[i].Id]
		headers := servers[i].Headers
		servers[i].HasHeaders = headers != "" && headers != "{}" && headers != "null"
	}
	return nil
}

func (r *Gateway) Tools(ctx context.Context, active bool) ([]model.Tool, error) {
	tools := []model.Tool{}
	q := r.DB.WithContext(ctx).Model(&model.Tool{})
	if active {
		q = q.Where("mcp_tools.enabled = ? AND server_id IN (SELECT id FROM mcp_servers WHERE enabled = ? AND deleted_at IS NULL)", true, true)
	}
	err := q.Order("gateway_name asc").Find(&tools).Error
	return tools, err
}
