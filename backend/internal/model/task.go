package model

import "github.com/ronannnn/infra/data/entity"

// MCPTask tracks gateway-scoped async tasks across tools/call and tasks/* extensions.
type MCPTask struct {
	entity.Base
	TaskID           string `json:"taskId" gorm:"column:task_id;uniqueIndex;not null"`
	Scope            string `json:"scope" gorm:"column:scope;index"`
	ServerId         uint   `json:"serverId" gorm:"column:server_id;index"`
	Namespace        string `json:"namespace" gorm:"column:namespace"`
	ToolName         string `json:"toolName" gorm:"column:tool_name"`
	UpstreamTaskID   string `json:"upstreamTaskId" gorm:"column:upstream_task_id"`
	PrincipalSubject string `json:"principalSubject" gorm:"column:principal_subject;index"`
	Status           string `json:"status" gorm:"column:status;index"`
	StatusMessage    string `json:"statusMessage" gorm:"column:status_message"`
	TTLMs            int64  `json:"ttlMs" gorm:"column:ttl_ms"`
	PollIntervalMs   int64  `json:"pollIntervalMs" gorm:"column:poll_interval_ms"`
	ResultJSON       string `json:"resultJson,omitempty" gorm:"column:result_json"`
}

func (MCPTask) TableName() string { return "mcp_tasks" }
