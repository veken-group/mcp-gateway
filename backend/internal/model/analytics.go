package model

import "time"

// Analysis is computed on demand from retained raw records. No aggregate is persisted.
type AnalysisQuery struct {
	VirtualMCPId  uint      `json:"virtualMcpId"`
	From          time.Time `json:"from"`
	To            time.Time `json:"to"`
	ServerIds     []uint    `json:"serverIds"`
	ToolName      string    `json:"toolName"`
	BucketSeconds int64     `json:"bucketSeconds"`
	Compare       bool      `json:"compare"`
}
type CallStats struct {
	Rejected       int64    `json:"rejected"`
	QueueAvgMs     *float64 `json:"queueAvgMs"`
	Total          int64    `json:"total"`
	Success        int64    `json:"success"`
	Failed         int64    `json:"failed"`
	Running        int64    `json:"running"`
	Cancelled      int64    `json:"cancelled"`
	Interrupted    int64    `json:"interrupted"`
	InputRequired  int64    `json:"inputRequired"`
	SuccessRate    *float64 `json:"successRate"`
	LatencySamples int64    `json:"latencySamples"`
	AvgMs          *float64 `json:"avgMs"`
	P50Ms          *float64 `json:"p50Ms"`
	P90Ms          *float64 `json:"p90Ms"`
	P95Ms          *float64 `json:"p95Ms"`
	P99Ms          *float64 `json:"p99Ms"`
	ConnectAvgMs   *float64 `json:"connectAvgMs"`
	ExecuteAvgMs   *float64 `json:"executeAvgMs"`
}
type CallGroup struct {
	Key        string `json:"key"`
	ServerId   uint   `json:"serverId"`
	ServerName string `json:"serverName"`
	ToolName   string `json:"toolName"`
	CallStats  `gorm:"embedded"`
}
type CallPoint struct {
	At    time.Time `json:"at"`
	Until time.Time `json:"until"`
	CallStats
}
type ErrorPoint struct {
	At time.Time `json:"at"`
	ErrorGroup
}
type ErrorGroup struct {
	Status    string `json:"status"`
	ErrorType string `json:"errorType"`
	Count     int64  `json:"count"`
}
type LatencyBand struct {
	Label string `json:"label"`
	MinMs int64  `json:"minMs"`
	MaxMs *int64 `json:"maxMs"`
	Count int64  `json:"count"`
}
type ProbeStats struct {
	Samples      int64    `json:"samples"`
	Success      int64    `json:"success"`
	Failed       int64    `json:"failed"`
	SuccessRate  *float64 `json:"successRate"`
	AvgMs        *float64 `json:"avgMs"`
	LegacyEvents int64    `json:"legacyEvents"`
}
type ProbePoint struct {
	At    time.Time `json:"at"`
	Until time.Time `json:"until"`
	ProbeStats
}
type HealthServerAnalysis struct {
	ServerId      uint   `json:"serverId"`
	ServerName    string `json:"serverName"`
	CurrentStatus string `json:"currentStatus"`
	CurrentReason string `json:"currentReason"`
	ProbeStats
	OutageMs int64 `json:"outageMs"`
	Outages  int64 `json:"outages"`
}
type Outage struct {
	ServerId         uint       `json:"serverId"`
	ServerName       string     `json:"serverName"`
	StartedAt        time.Time  `json:"startedAt"`
	EndedAt          *time.Time `json:"endedAt"`
	EndReason        string     `json:"endReason"`
	WindowDurationMs int64      `json:"windowDurationMs"`
}
type HealthAnalysis struct {
	ProbeStats
	Current     map[string]int64       `json:"current"`
	Servers     []HealthServerAnalysis `json:"servers"`
	Trend       []ProbePoint           `json:"trend"`
	Outages     []Outage               `json:"outages"`
	OutageCount int64                  `json:"outageCount"`
	OutageMs    int64                  `json:"outageMs"`
	Recoveries  int64                  `json:"recoveries"`
	MTTRMs      *float64               `json:"mttrMs"`
	Sources     []NamedCount           `json:"sources"`
}
type NamedCount struct {
	Name  string `json:"name"`
	Count int64  `json:"count"`
}
type SyncStats struct {
	Total       int64    `json:"total"`
	Success     int64    `json:"success"`
	Failed      int64    `json:"failed"`
	Running     int64    `json:"running"`
	SuccessRate *float64 `json:"successRate"`
	AvgMs       *float64 `json:"avgMs"`
	Added       int64    `json:"added"`
	Updated     int64    `json:"updated"`
	Removed     int64    `json:"removed"`
}
type SyncPoint struct {
	At    time.Time `json:"at"`
	Until time.Time `json:"until"`
	SyncStats
}
type SyncAnalysis struct {
	SyncStats
	Trend   []SyncPoint  `json:"trend"`
	Sources []NamedCount `json:"sources"`
}
type AnalysisPeriod struct {
	ErrorTrend []ErrorPoint   `json:"errorTrend"`
	Hourly     []NamedCount   `json:"hourly"`
	From       time.Time      `json:"from"`
	To         time.Time      `json:"to"`
	Calls      CallStats      `json:"calls"`
	Trend      []CallPoint    `json:"trend"`
	Servers    []CallGroup    `json:"servers"`
	Tools      []CallGroup    `json:"tools"`
	Errors     []ErrorGroup   `json:"errors"`
	Latency    []LatencyBand  `json:"latency"`
	Health     HealthAnalysis `json:"health"`
	Sync       SyncAnalysis   `json:"sync"`
}
type AnalysisCoverage struct {
	CallsSince        *time.Time `json:"callsSince"`
	HealthSince       *time.Time `json:"healthSince"`
	SyncSince         *time.Time `json:"syncSince"`
	ProbeSamplesSince *time.Time `json:"probeSamplesSince"`
}
type AnalysisResult struct {
	GeneratedAt time.Time        `json:"generatedAt"`
	Query       AnalysisQuery    `json:"query"`
	Coverage    AnalysisCoverage `json:"coverage"`
	Current     AnalysisPeriod   `json:"current"`
	Previous    *AnalysisPeriod  `json:"previous"`
}
type AnalysisServerOption struct {
	Id      uint   `json:"id"`
	Name    string `json:"name"`
	Deleted bool   `json:"deleted"`
}
type AnalysisToolOption struct {
	Name     string `json:"name"`
	ServerId uint   `json:"serverId"`
}
type AnalysisOptions struct {
	Servers []AnalysisServerOption `json:"servers"`
	Tools   []AnalysisToolOption   `json:"tools"`
}
