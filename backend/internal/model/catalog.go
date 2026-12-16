package model

import (
	"encoding/json"
	"time"

	"github.com/ronannnn/infra/data/entity"
)

// Catalog views expose queryable, credential-free rows to the native admin table.
type ServerRow struct {
	MCPPath            string `json:"mcpPath"`
	ToolMode           string `json:"toolMode"`
	ToolModeVersion    int64  `json:"toolModeVersion"`
	PublishMode        string `json:"publishMode"`
	PublishedCatalogId uint   `json:"publishedCatalogId"`
	LatestCatalogId    uint   `json:"latestCatalogId"`
	PendingCatalogId   uint   `json:"pendingCatalogId"`

	Protection CallProtection `json:"protection" gorm:"serializer:json"`
	entity.BaseModel
	Name                string     `json:"name"`
	Namespace           string     `json:"namespace"`
	URL                 string     `json:"url"`
	Description         string     `json:"description"`
	Enabled             bool       `json:"enabled"`
	HealthCheckEnabled  bool       `json:"healthCheckEnabled"`
	HealthCheckMethod   string     `json:"healthCheckMethod"`
	HealthStatus        string     `json:"healthStatus"`
	HealthDisplayReason string     `json:"healthDisplayReason"`
	LastHealthCheckedAt *time.Time `json:"lastHealthCheckedAt"`
	Status              string     `json:"status"`
	ProtocolVersion     string     `json:"protocolVersion"`
	LastError           string     `json:"lastError"`
	LastSyncedAt        *time.Time `json:"lastSyncedAt"`
	ToolCount           int        `json:"toolCount"`
	HasHeaders          bool       `json:"hasHeaders"`
	AuthType            string     `json:"authType"`
	TransportType       string     `json:"transportType"`
}

func (ServerRow) TableName() string { return "server_catalog" }

type ToolRow struct {
	entity.BaseModel
	ServerId    uint            `json:"serverId"`
	ServerName  string          `json:"serverName"`
	Name        string          `json:"name"`
	GatewayName string          `json:"gatewayName"`
	Description string          `json:"description"`
	Enabled     bool            `json:"enabled"`
	Available   bool            `json:"available"`
	Definition  json.RawMessage `json:"definition" gorm:"serializer:json"`
}

func (ToolRow) TableName() string { return "tool_catalog" }
