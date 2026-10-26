package model

import "time"

// ToolCallRow is the searchable summary; content is fetched only for a detail request.
type ToolCallRow struct {
	Id                uint       `json:"id" gorm:"primaryKey"`
	CallId            string     `json:"callId" gorm:"uniqueIndex;size:64"`
	ServerId          uint       `json:"serverId" gorm:"index:call_server_time,priority:1"`
	ServerName        string     `json:"serverName"`
	Namespace         string     `json:"namespace"`
	VirtualMCPId      uint       `json:"virtualMcpId" gorm:"index:call_virtual_mcp_time,priority:1"`
	VirtualMCPName    string     `json:"virtualMcpName"`
	VirtualMCPSlug    string     `json:"virtualMcpSlug"`
	GatewayToolName   string     `json:"gatewayToolName"`
	UpstreamToolName  string     `json:"upstreamToolName"`
	StartedAt         time.Time  `json:"startedAt" gorm:"index;index:call_server_time,priority:2;index:call_virtual_mcp_time,priority:2"`
	FinishedAt        *time.Time `json:"finishedAt"`
	TimingVersion     int        `json:"timingVersion"`
	QueueDurationMs   int64      `json:"queueDurationMs"`
	QueueStarted      bool       `json:"queueStarted"`
	ConnectStarted    bool       `json:"connectStarted"`
	ExecuteStarted    bool       `json:"executeStarted"`
	DurationMs        int64      `json:"durationMs"`
	ConnectDurationMs int64      `json:"connectDurationMs"`
	ExecuteDurationMs int64      `json:"executeDurationMs"`
	Status            string     `json:"status" gorm:"index"`
	Phase             string     `json:"phase"`
	ErrorType         string     `json:"errorType"`
	ErrorSummary      string     `json:"errorSummary"`
	ErrorCode         int64      `json:"errorCode"`
	OutcomeKnown      bool       `json:"outcomeKnown"`
	TraceId           string     `json:"traceId" gorm:"index"`
	SpanId            string     `json:"spanId"`
	ParentSpanId      string     `json:"parentSpanId"`
	TraceSampled      bool       `json:"traceSampled"`
	UserAgent         string     `json:"userAgent"`
}

func (ToolCallRow) TableName() string { return "mcp_tool_call_records" }

type ToolCallRecord struct {
	ToolCallRow        `gorm:"embedded"`
	Arguments          string `json:"arguments"`
	Result             string `json:"result"`
	ArgumentsCaptured  bool   `json:"argumentsCaptured"`
	ResultCaptured     bool   `json:"resultCaptured"`
	ArgumentsTruncated bool   `json:"argumentsTruncated"`
	ResultTruncated    bool   `json:"resultTruncated"`
}

func (ToolCallRecord) TableName() string { return "mcp_tool_call_records" }
