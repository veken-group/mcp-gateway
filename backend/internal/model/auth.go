package model

import (
	"time"

	"github.com/ronannnn/infra/data/entity"
)

type APIKey struct {
	entity.Base
	Name             string     `json:"name" gorm:"not null"`
	KeyPrefix        string     `json:"keyPrefix" gorm:"index;size:32"`
	KeyHash          string     `json:"-" gorm:"uniqueIndex;size:64"`
	Owner            string     `json:"owner"`
	Team             string     `json:"team"`
	Description      string     `json:"description"`
	Enabled          bool       `json:"enabled" gorm:"default:true"`
	ExpiresAt        *time.Time `json:"expiresAt"`
	LastUsedAt       *time.Time `json:"lastUsedAt"`
	AllowedScopes    []string   `json:"allowedScopes" gorm:"serializer:json"`
	AllowedServerIds []uint     `json:"allowedServerIds" gorm:"serializer:json"`
	AllowedTools     []string   `json:"allowedTools" gorm:"serializer:json"`
	RateLimitRPS     int        `json:"rateLimitRps"`
	MaxConcurrent    int        `json:"maxConcurrent"`
}

func (APIKey) TableName() string { return "mcp_api_keys" }

type APIKeyInput struct {
	Id               uint       `json:"id"`
	Version          *int64     `json:"version"`
	Name             string     `json:"name"`
	Owner            string     `json:"owner"`
	Team             string     `json:"team"`
	Description      string     `json:"description"`
	Enabled          *bool      `json:"enabled"`
	ExpiresAt        *time.Time `json:"expiresAt"`
	AllowedScopes    []string   `json:"allowedScopes"`
	AllowedServerIds []uint     `json:"allowedServerIds"`
	AllowedTools     []string   `json:"allowedTools"`
	RateLimitRPS     int        `json:"rateLimitRps"`
	MaxConcurrent    int        `json:"maxConcurrent"`
}

type APIKeyCreateResult struct {
	APIKey
	SecretKey string `json:"secretKey"`
}

type AccessPolicy struct {
	entity.Base
	Name        string `json:"name" gorm:"uniqueIndex;not null"`
	Description string `json:"description"`
	Enabled     bool   `json:"enabled" gorm:"default:true"`
	Priority    int    `json:"priority" gorm:"default:100"`
	Effect      string `json:"effect" gorm:"default:allow"`
	Scope       string `json:"scope"`
	Expression  string `json:"expression" gorm:"not null"`
}

func (AccessPolicy) TableName() string { return "mcp_access_policies" }

type AccessPolicyInput struct {
	Id          uint   `json:"id"`
	Version     *int64 `json:"version"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Enabled     *bool  `json:"enabled"`
	Priority    *int   `json:"priority"`
	Effect      string `json:"effect"`
	Scope       string `json:"scope"`
	Expression  string `json:"expression"`
}
