package repo

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"time"

	"github.com/veken/veken-mcp-gateway/internal/base/infra"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"github.com/veken/veken-mcp-gateway/internal/security"
	"gorm.io/gorm"
)

type Gateway struct {
	DB          *gorm.DB
	HealthCfg   *infra.HealthCheckCfg
	HealthRunId string
}

func NewGateway(database *gorm.DB, healthCfg *infra.HealthCheckCfg) *Gateway {
	return &Gateway{DB: database, HealthCfg: healthCfg, HealthRunId: rand.Text()}
}

func (r *Gateway) Server(ctx context.Context, id uint) (*model.Server, error) {
	var s model.Server
	err := r.DB.WithContext(ctx).First(&s, id).Error
	return &s, err
}
func (r *Gateway) ServerByMCPPath(ctx context.Context, slug string) (*model.Server, error) {
	var server model.Server
	err := r.DB.WithContext(ctx).Where("COALESCE(NULLIF(mcp_alias, ''), namespace) = ?", slug).First(&server).Error
	return &server, err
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
	scopes := make([]string, len(servers))
	for i := range servers {
		scopes[i] = fmt.Sprintf("server:%d", servers[i].Id)
	}
	var entries []model.SearchEntry
	if err := r.DB.WithContext(ctx).Where("scope IN ?", scopes).Find(&entries).Error; err != nil {
		return err
	}
	byScope := make(map[string]model.SearchEntry, len(entries))
	for _, entry := range entries {
		byScope[entry.Scope] = entry
	}
	for i := range servers {
		entry, ok := byScope[scopes[i]]
		servers[i].ToolMode = "direct"
		if ok {
			servers[i].ToolMode = entry.Mode
			servers[i].ToolModeVersion = entry.Version
		}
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
		servers[i].MCPPath = servers[i].EntryPath()
		if servers[i].AuthType == "" {
			servers[i].AuthType = "static_headers"
		}
		if servers[i].TransportType == "" {
			servers[i].TransportType = "streamable_http"
		}
		headers := servers[i].Headers
		if dec, err := security.DefaultCipher().Decrypt(headers); err == nil {
			headers = dec
		}
		servers[i].HasHeaders = headers != "" && headers != "{}" && headers != "null"
		if servers[i].OAuthConfig != "" {
			rawOAuth := servers[i].OAuthConfig
			if dec, err := security.DefaultCipher().Decrypt(rawOAuth); err == nil {
				rawOAuth = dec
			}
			var oauthCfg model.ServerOAuthConfig
			if json.Unmarshal([]byte(rawOAuth), &oauthCfg) == nil {
				servers[i].HasOAuthSecret = oauthCfg.ClientSecret != ""
				oauthCfg.ClientSecret = ""
				servers[i].OAuthView = &oauthCfg
			}
		}
	}
	var summaries []struct {
		Id                  uint
		HealthStatus        string
		HealthDisplayReason string
		LastHealthCheckedAt *time.Time
	}
	fields, args := r.healthSummarySQL(time.Now().UTC())
	if err := r.DB.WithContext(ctx).Table("mcp_servers s").Joins("LEFT JOIN mcp_server_health_states hs ON hs.server_id=s.id").Select("s.id,"+fields, args...).Where("s.id IN ?", ids).Scan(&summaries).Error; err != nil {
		return err
	}
	byID := make(map[uint]int, len(servers))
	for i := range servers {
		byID[servers[i].Id] = i
	}
	for _, v := range summaries {
		i := byID[v.Id]
		servers[i].HealthStatus = v.HealthStatus
		servers[i].HealthDisplayReason = v.HealthDisplayReason
		servers[i].LastHealthCheckedAt = v.LastHealthCheckedAt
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

func (r *Gateway) EnabledServerIDs(ctx context.Context) ([]uint, error) {
	ids := []uint{}
	err := r.DB.WithContext(ctx).Model(&model.Server{}).Where("enabled = ?", true).Order("id ASC").Pluck("id", &ids).Error
	return ids, err
}
