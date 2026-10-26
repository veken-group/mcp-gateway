package model

import "time"

// Circuit events are append-only, including explicit process reset boundaries.
type CircuitEvent struct {
	ServerName string    `json:"serverName"`
	CallId     string    `json:"callId"`
	Id         uint      `json:"id" gorm:"primaryKey"`
	ServerId   uint      `json:"serverId" gorm:"index:circuit_server_time,priority:1"`
	RunId      string    `json:"-" gorm:"index"`
	Kind       string    `json:"kind"`
	OccurredAt time.Time `json:"occurredAt" gorm:"index:circuit_server_time,priority:2"`
}

func (CircuitEvent) TableName() string { return "mcp_circuit_events" }

type RuntimeEvent struct {
	StartedAt  *time.Time `json:"startedAt" gorm:"-"`
	Details    string     `json:"details"`
	Key        string     `json:"key"`
	Kind       string     `json:"kind"`
	ServerId   uint       `json:"serverId"`
	ServerName string     `json:"serverName"`
	OccurredAt time.Time  `json:"occurredAt" gorm:"-"`
	EndedAt    *time.Time `json:"endedAt" gorm:"-"`
	Status     string     `json:"status"`
	ErrorType  string     `json:"errorType"`
	Summary    string     `json:"summary"`
	CallId     string     `json:"callId"`
	RecordId   uint       `json:"recordId"`
	DurationMs int64      `json:"durationMs"`
}
type EventQuery struct {
	SummaryOnly   bool `json:"summaryOnly"`
	ExcludeCalls  bool `json:"excludeCalls"`
	IntervalsOnly bool `json:"intervalsOnly"`
	AnalysisQuery
	Kind     string `json:"kind"`
	Page     int    `json:"page"`
	PageSize int    `json:"pageSize"`
}
type EventPoint struct {
	At    time.Time `json:"at"`
	Kind  string    `json:"kind"`
	Count int64     `json:"count"`
}
type EventPage struct {
	GeneratedAt        time.Time      `json:"generatedAt"`
	Items              []RuntimeEvent `json:"items"`
	Total              int64          `json:"total"`
	Trend              []EventPoint   `json:"trend"`
	IntervalsTruncated bool           `json:"intervalsTruncated"`
	Intervals          []RuntimeEvent `json:"intervals"`
}
type RuntimeSource struct {
	HealthDisplayReason string               `json:"healthDisplayReason"`
	ServerId            uint                 `json:"serverId"`
	Name                string               `json:"name"`
	Enabled             bool                 `json:"enabled"`
	HealthStatus        string               `json:"healthStatus"`
	LastHealthCheckedAt *time.Time           `json:"lastHealthCheckedAt"`
	SyncStatus          string               `json:"syncStatus"`
	LastSyncedAt        *time.Time           `json:"lastSyncedAt"`
	Circuit             string               `json:"circuit"`
	RetryAt             *time.Time           `json:"retryAt"`
	Active              int                  `json:"active"`
	Queued              int                  `json:"queued"`
	Policy              CallProtectionPolicy `json:"policy"`
}
type RuntimeSnapshot struct {
	GeneratedAt      time.Time            `json:"generatedAt"`
	ProcessStartedAt time.Time            `json:"processStartedAt"`
	Active           int                  `json:"active"`
	Queued           int                  `json:"queued"`
	Total            int64                `json:"total"`
	Policy           CallProtectionPolicy `json:"policy"`
	Sources          []RuntimeSource      `json:"sources"`
}

// Numeric-only statistics, independent of on-demand trend/ranking queries.
type MonitorCallSummary struct {
	AllTime  CallStats `json:"allTime"`
	Selected CallStats `json:"selected"`
}

type MonitorToolSummary struct {
	ToolName    string   `json:"toolName"`
	ServerId    uint     `json:"serverId"`
	Current     bool     `json:"current"`
	Total       int64    `json:"total"`
	SuccessRate *float64 `json:"successRate"`
	Failed      int64    `json:"failed"`
	Rejected    int64    `json:"rejected"`
	P95Ms       *float64 `json:"p95Ms"`
}
