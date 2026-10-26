package model

import (
	infraModel "github.com/ronannnn/infra/model"
	"net/http"
)

const (
	VirtualMCPSourceModeAll      = "all"
	VirtualMCPSourceModeSelected = "selected"
)

// VirtualMCP is a named, published /mcp/{slug} endpoint. The endpoint is a
// curated view over tools that remain owned by their source MCP Server.
type VirtualMCP struct {
	Protection CallProtection `json:"protection" gorm:"serializer:json"`
	infraModel.Base
	Name        string `json:"name" gorm:"not null;uniqueIndex"`
	Slug        string `json:"slug" gorm:"not null;uniqueIndex"`
	Description string `json:"description"`
	Enabled     bool   `json:"enabled"`
}

func (VirtualMCP) TableName() string { return "mcp_virtual_mcps" }
func (m VirtualMCP) WithOprFromReq(r *http.Request) infraModel.Crudable {
	m.OprBy = infraModel.GetOprFromReq(r)
	return m
}
func (m VirtualMCP) WithUpdaterFromReq(r *http.Request) infraModel.Crudable {
	m.OprBy = infraModel.GetUpdaterFromReq(r)
	return m
}

// ServerNamespace is a display snapshot used after a source Server is removed.
// Resolution still uses ServerId; namespace is never used as an identity key.
type VirtualMCPSource struct {
	Id              uint   `json:"id" gorm:"primaryKey;autoIncrement"`
	VirtualMCPId    uint   `json:"virtualMcpId" gorm:"not null;uniqueIndex:virtual_source;index"`
	ServerId        uint   `json:"serverId" gorm:"not null;uniqueIndex:virtual_source"`
	ServerNamespace string `json:"serverNamespace"`
	Mode            string `json:"mode" gorm:"not null"`
}

func (VirtualMCPSource) TableName() string { return "mcp_virtual_mcp_sources" }

// VirtualMCPSourceTool stores selected upstream tool names, not mcp_tools ids.
// A tool that disappears and later returns matches again by name.
type VirtualMCPSourceTool struct {
	Id           uint   `json:"id" gorm:"primaryKey;autoIncrement"`
	VirtualMCPId uint   `json:"virtualMcpId" gorm:"not null;uniqueIndex:virtual_source_tool;index"`
	ServerId     uint   `json:"serverId" gorm:"not null;uniqueIndex:virtual_source_tool"`
	ToolName     string `json:"toolName" gorm:"not null;uniqueIndex:virtual_source_tool"`
}

func (VirtualMCPSourceTool) TableName() string { return "mcp_virtual_mcp_source_tools" }

type VirtualMCPSourceInput struct {
	ServerId  uint     `json:"serverId"`
	Mode      string   `json:"mode"`
	ToolNames []string `json:"toolNames"`
}

type VirtualMCPInput struct {
	Protection  *CallProtection         `json:"protection"`
	Id          uint                    `json:"id"`
	Version     *int64                  `json:"version"`
	Name        string                  `json:"name"`
	Slug        string                  `json:"slug"`
	Description string                  `json:"description"`
	Enabled     *bool                   `json:"enabled"`
	Sources     []VirtualMCPSourceInput `json:"sources"`
}

// VirtualMCPRow is the admin catalog row. Count fields are filled after
// pagination so they stay out of the dynamic-query column allow-list.
type VirtualMCPRow struct {
	Protection CallProtection `json:"protection" gorm:"serializer:json"`
	infraModel.BaseModel
	Name                string `json:"name"`
	Slug                string `json:"slug"`
	Description         string `json:"description"`
	Enabled             bool   `json:"enabled"`
	SourceCount         int    `json:"sourceCount" gorm:"-"`
	ConfiguredToolCount int    `json:"configuredToolCount" gorm:"-"`
	EffectiveToolCount  int    `json:"effectiveToolCount" gorm:"-"`
	InvalidCount        int    `json:"invalidCount" gorm:"-"`
}

func (VirtualMCPRow) TableName() string { return "virtual_mcp_catalog" }

type VirtualMCPToolRow struct {
	Id            uint   `json:"id"`
	ServerId      uint   `json:"serverId"`
	ServerName    string `json:"serverName"`
	Namespace     string `json:"namespace"`
	Name          string `json:"name"`
	GatewayName   string `json:"gatewayName"`
	Description   string `json:"description"`
	Enabled       bool   `json:"enabled"`
	Available     bool   `json:"available"`
	ServerEnabled bool   `json:"-" gorm:"column:server_enabled"`
	Reason        string `json:"reason" gorm:"-"`
}

func (VirtualMCPToolRow) TableName() string { return "virtual_mcp_tools" }

type VirtualMCPToolSelection struct {
	Name        string `json:"name"`
	GatewayName string `json:"gatewayName"`
	Enabled     bool   `json:"enabled"`
	Available   bool   `json:"available"`
	Exists      bool   `json:"exists"`
}

type VirtualMCPSourceView struct {
	ServerId        uint                      `json:"serverId"`
	ServerName      string                    `json:"serverName"`
	ServerNamespace string                    `json:"serverNamespace"`
	ServerEnabled   bool                      `json:"serverEnabled"`
	ServerExists    bool                      `json:"serverExists"`
	Mode            string                    `json:"mode"`
	ToolCount       int                       `json:"toolCount"`
	Tools           []VirtualMCPToolSelection `json:"tools"`
}

type VirtualMCPDetail struct {
	VirtualMCPRow
	InvalidSourceCount int                    `json:"invalidSourceCount"`
	InvalidToolCount   int                    `json:"invalidToolCount"`
	Sources            []VirtualMCPSourceView `json:"sources"`
	Warnings           []string               `json:"warnings,omitempty"`
}

type VirtualMCPOptionTool struct {
	Name        string `json:"name"`
	GatewayName string `json:"gatewayName"`
	Enabled     bool   `json:"enabled"`
}

type VirtualMCPOptionServer struct {
	Id        uint                   `json:"id"`
	Name      string                 `json:"name"`
	Namespace string                 `json:"namespace"`
	Enabled   bool                   `json:"enabled"`
	Tools     []VirtualMCPOptionTool `json:"tools"`
}

type VirtualMCPOptions struct {
	Servers []VirtualMCPOptionServer `json:"servers"`
}

type VirtualMCPPreviewTool struct {
	GatewayName string `json:"gatewayName"`
	ServerName  string `json:"serverName"`
}

type VirtualMCPInvalid struct {
	ServerId   uint   `json:"serverId"`
	ServerName string `json:"serverName"`
	ToolName   string `json:"toolName"`
	Reason     string `json:"reason"`
}

type VirtualMCPPreview struct {
	ToolCount          int                     `json:"toolCount"`
	Truncated          bool                    `json:"truncated"`
	Tools              []VirtualMCPPreviewTool `json:"tools"`
	InvalidSourceCount int                     `json:"invalidSourceCount"`
	InvalidToolCount   int                     `json:"invalidToolCount"`
	Invalid            []VirtualMCPInvalid     `json:"invalid"`
	Warnings           []string                `json:"warnings"`
}
