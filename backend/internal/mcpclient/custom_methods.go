package mcpclient

import (
	"encoding/json"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// SkillsListParams implements params for io.modelcontextprotocol/skills skills/list.
type SkillsListParams struct {
	mcp.ParamsBase
	Cursor string `json:"cursor,omitempty"`
}

// SkillSummary describes an individual skill returned by skills/list.
type SkillSummary struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	URI         string         `json:"uri,omitempty"`
	SHA256      string         `json:"sha256,omitempty"`
	Version     string         `json:"version,omitempty"`
	Meta        map[string]any `json:"_meta,omitempty"`
}

// SkillsListResult implements result for io.modelcontextprotocol/skills skills/list.
type SkillsListResult struct {
	mcp.ResultBase
	Skills     []SkillSummary `json:"skills"`
	NextCursor string         `json:"nextCursor,omitempty"`
}

// SkillsGetParams implements params for io.modelcontextprotocol/skills skills/get.
type SkillsGetParams struct {
	mcp.ParamsBase
	Name string `json:"name,omitempty"`
	URI  string `json:"uri,omitempty"`
}

// SkillFile represents an auxiliary file bundled with a skill.
type SkillFile struct {
	Path    string `json:"path"`
	Content string `json:"content,omitempty"`
	URI     string `json:"uri,omitempty"`
	SHA256  string `json:"sha256,omitempty"`
}

// SkillsGetResult implements result for io.modelcontextprotocol/skills skills/get.
type SkillsGetResult struct {
	mcp.ResultBase
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	URI         string         `json:"uri,omitempty"`
	SHA256      string         `json:"sha256,omitempty"`
	Content     string         `json:"content,omitempty"`
	Files       []SkillFile    `json:"files,omitempty"`
	Extra       map[string]any `json:"metadata,omitempty"`
}

// TaskGetParams implements params for io.modelcontextprotocol/tasks tasks/get.
type TaskGetParams struct {
	mcp.ParamsBase
	TaskID string `json:"taskId"`
}

// TaskResultParams implements params for io.modelcontextprotocol/tasks tasks/result.
type TaskResultParams struct {
	mcp.ParamsBase
	TaskID string `json:"taskId"`
}

// TaskCancelParams implements params for io.modelcontextprotocol/tasks tasks/cancel.
type TaskCancelParams struct {
	mcp.ParamsBase
	TaskID string `json:"taskId"`
}

// TaskListParams implements params for io.modelcontextprotocol/tasks tasks/list.
type TaskListParams struct {
	mcp.ParamsBase
	Cursor string `json:"cursor,omitempty"`
}

// TaskInfo describes an MCP task status snapshot.
type TaskInfo struct {
	mcp.ResultBase
	TaskID        string `json:"taskId"`
	Status        string `json:"status"`
	StatusMessage string `json:"statusMessage,omitempty"`
	CreatedAt     string `json:"createdAt,omitempty"`
	LastUpdatedAt string `json:"lastUpdatedAt,omitempty"`
	TTL           int64  `json:"ttl,omitempty"`
	PollInterval  int64  `json:"pollInterval,omitempty"`
	Namespace     string `json:"namespace,omitempty"`
	ToolName      string `json:"toolName,omitempty"`
}

// TaskListResult implements result for tasks/list.
type TaskListResult struct {
	mcp.ResultBase
	Tasks      []TaskInfo `json:"tasks"`
	NextCursor string     `json:"nextCursor,omitempty"`
}

// TaskResultResponse wraps arbitrary upstream tasks/result payloads.
type TaskResultResponse struct {
	mcp.ResultBase
	TaskID     string          `json:"taskId,omitempty"`
	Status     string          `json:"status,omitempty"`
	Result     json.RawMessage `json:"result,omitempty"`
	Content    []any           `json:"content,omitempty"`
	IsError    bool            `json:"isError,omitempty"`
	Structured any             `json:"structuredContent,omitempty"`
}

// RegisterCustomClientMethods registers optional Skills and Tasks MCP extension RPC methods.
func RegisterCustomClientMethods(client *mcp.Client) {
	if client == nil {
		return
	}
	_ = mcp.AddSendingCustomMethod[*SkillsListParams, *SkillsListResult](client, "skills/list")
	_ = mcp.AddSendingCustomMethod[*SkillsGetParams, *SkillsGetResult](client, "skills/get")
	_ = mcp.AddSendingCustomMethod[*TaskGetParams, *TaskInfo](client, "tasks/get")
	_ = mcp.AddSendingCustomMethod[*TaskResultParams, *TaskResultResponse](client, "tasks/result")
	_ = mcp.AddSendingCustomMethod[*TaskCancelParams, *TaskInfo](client, "tasks/cancel")
	_ = mcp.AddSendingCustomMethod[*TaskListParams, *TaskListResult](client, "tasks/list")
}
