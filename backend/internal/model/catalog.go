package model

import (
	"encoding/json"
	infraModel "github.com/ronannnn/infra/model"
	"time"
)

// Catalog views expose queryable, credential-free rows to the native admin table.
type ServerRow struct {
	infraModel.BaseModel
	Name            string     `json:"name"`
	Namespace       string     `json:"namespace"`
	URL             string     `json:"url"`
	Description     string     `json:"description"`
	Enabled         bool       `json:"enabled"`
	Status          string     `json:"status"`
	ProtocolVersion string     `json:"protocolVersion"`
	LastError       string     `json:"lastError"`
	LastSyncedAt    *time.Time `json:"lastSyncedAt"`
	ToolCount       int        `json:"toolCount"`
	HasHeaders      bool       `json:"hasHeaders"`
}

func (ServerRow) TableName() string { return "server_catalog" }

type ToolRow struct {
	infraModel.BaseModel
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
