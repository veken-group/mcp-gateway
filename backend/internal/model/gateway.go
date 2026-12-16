package model

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
	"time"

	"github.com/ronannnn/infra/data/entity"
)

const ProtocolVersion = "2026-07-28"

var SupportedProtocolVersions = []string{ProtocolVersion, "2025-11-25", "2025-06-18", "2025-03-26"}

var gatewayToolNamePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

// GatewayName keeps tool names stable across the unified and virtual endpoints.
// Plain names remain readable; other names use an injective UTF-8 hex encoding.
func GatewayName(namespace, name string) string {
	encoded := name
	if !gatewayToolNamePattern.MatchString(name) || strings.HasPrefix(name, "u_") || strings.HasPrefix(name, "h_") {
		encoded = "u_" + hex.EncodeToString([]byte(name))
	}
	result := namespace + "__" + encoded
	if len(result) > 128 {
		sum := sha256.Sum256([]byte(name))
		result = namespace + "__h_" + hex.EncodeToString(sum[:])
	}
	return result
}

type ServerOAuthConfig struct {
	TokenURL     string   `json:"tokenUrl"`
	ClientID     string   `json:"clientId"`
	ClientSecret string   `json:"clientSecret,omitempty"`
	Scopes       []string `json:"scopes,omitempty"`
	Audience     string   `json:"audience,omitempty"`
}

type Server struct {
	MCPAlias           *string `json:"-" gorm:"uniqueIndex"`
	MCPPath            string  `json:"mcpPath" gorm:"-"`
	ToolMode           string  `json:"toolMode" gorm:"-"`
	ToolModeVersion    int64   `json:"toolModeVersion" gorm:"-"`
	PublishMode        string  `json:"publishMode" gorm:"default:auto"`
	PublishedCatalogId uint    `json:"publishedCatalogId"`
	LatestCatalogId    uint    `json:"latestCatalogId"`
	PendingCatalogId   uint    `json:"pendingCatalogId"`

	Protection          CallProtection `json:"protection" gorm:"serializer:json"`
	AllowedParamHeaders []string       `json:"allowedParamHeaders" gorm:"serializer:json"`
	entity.Base
	Name                *string    `json:"name"`
	Namespace           *string    `json:"namespace" gorm:"uniqueIndex;not null"`
	URL                 *string    `json:"url"`
	Description         *string    `json:"description"`
	Enabled             bool       `json:"enabled"`
	HealthCheckEnabled  bool       `json:"healthCheckEnabled" gorm:"default:true"`
	HealthCheckMethod   string     `json:"healthCheckMethod" gorm:"default:auto"`
	HealthGeneration    uint64     `json:"-" gorm:"default:1"`
	HealthStatus        string     `json:"healthStatus" gorm:"-"`
	HealthDisplayReason string     `json:"healthDisplayReason" gorm:"-"`
	LastHealthCheckedAt *time.Time `json:"lastHealthCheckedAt" gorm:"-"`
	Headers             string             `json:"-"`
	AuthType            string             `json:"authType" gorm:"default:static_headers"`
	TransportType       string             `json:"transportType" gorm:"column:transport_type;default:streamable_http"`
	OpenAPISpec         string             `json:"openapiSpec,omitempty" gorm:"column:openapi_spec"`
	OpenAPIBaseURL      string             `json:"openapiBaseUrl,omitempty" gorm:"column:openapi_base_url"`
	OAuthConfig         string             `json:"-" gorm:"column:oauth_config"`
	OAuthView           *ServerOAuthConfig `json:"oauthConfig,omitempty" gorm:"-"`
	HasOAuthSecret      bool               `json:"hasOAuthSecret" gorm:"-"`
	Status              string     `json:"status"`
	ProtocolVersion     string     `json:"protocolVersion"`
	LastError           string     `json:"lastError"`
	LastSyncedAt        *time.Time `json:"lastSyncedAt"`
	ToolCount           int        `json:"toolCount" gorm:"-"`
	HasHeaders          bool       `json:"hasHeaders" gorm:"-"`
}

func (Server) TableName() string { return "mcp_servers" }
func (m Server) EntryPath() string {
	if m.MCPAlias != nil && *m.MCPAlias != "" {
		return "/mcp/" + *m.MCPAlias
	}
	if m.Namespace != nil {
		return "/mcp/" + *m.Namespace
	}
	return ""
}

type Tool struct {
	entity.Base
	ServerId    uint   `json:"serverId" gorm:"uniqueIndex:server_tool"`
	Name        string `json:"name" gorm:"uniqueIndex:server_tool"`
	GatewayName string `json:"gatewayName" gorm:"uniqueIndex"`
	Definition  string `json:"-"`
	Enabled     bool   `json:"enabled"`
}

func (Tool) TableName() string { return "mcp_tools" }

// Headers is optional on update: omitted keeps credentials, {} clears them.
type ServerInput struct {
	MCPPath            *string            `json:"mcpPath"`
	ToolMode           *string            `json:"toolMode"`
	ToolModeVersion    *int64             `json:"toolModeVersion"`
	PublishMode        *string            `json:"publishMode"`
	Protection          *CallProtection    `json:"protection"`
	AllowedParamHeaders *[]string          `json:"allowedParamHeaders"`
	Id                 uint               `json:"id"`
	Version            *int64             `json:"version"`
	Name               string             `json:"name"`
	Namespace          string             `json:"namespace"`
	URL                string             `json:"url"`
	Description        string             `json:"description"`
	Enabled            *bool              `json:"enabled"`
	HealthCheckEnabled *bool              `json:"healthCheckEnabled"`
	HealthCheckMethod  *string            `json:"healthCheckMethod"`
	Headers             *map[string]string `json:"headers"`
	AuthType            *string            `json:"authType"`
	TransportType       *string            `json:"transportType"`
	OpenAPISpec         *string            `json:"openapiSpec"`
	OpenAPIBaseURL      *string            `json:"openapiBaseUrl"`
	OAuthConfig         *ServerOAuthConfig `json:"oauthConfig"`
}
