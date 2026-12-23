package model

import "time"

// Observations are separate from Server's optimistic edit version.
type ServerHealthState struct {
	ServerId            uint       `json:"serverId" gorm:"primaryKey;autoIncrement:false"`
	HealthGeneration    uint64     `json:"-"`
	MonitorRunId        string     `json:"-"`
	ObservationSequence uint64     `json:"-"`
	Status              string     `json:"observedHealthStatus"`
	LastCheckedAt       *time.Time `json:"lastCheckedAt"`
	LastHealthyAt       *time.Time `json:"lastHealthyAt"`
	DurationMs          int64      `json:"durationMs"`
	Method              string     `json:"method"`
	ProtocolVersion     string     `json:"protocolVersion"`
	ConsecutiveFailures int        `json:"consecutiveFailures"`
	RecoverySuccesses   int        `json:"recoverySuccesses"`
	FirstFailureAt      *time.Time `json:"firstFailureAt"`
	UnhealthySince      *time.Time `json:"unhealthySince"`
	ErrorCategory       string     `json:"errorCategory"`
	ErrorCode           int        `json:"errorCode"`
	ErrorMessage        string     `json:"errorMessage"`
	NextCheckAt         *time.Time `json:"nextCheckAt"`
	FreshUntil          *time.Time `json:"freshUntil"`
	UpdatedAt           time.Time  `json:"updatedAt"`
}

func (ServerHealthState) TableName() string { return "mcp_server_health_states" }

type ServerHealthEvent struct {
	RecoveryStartedAt *time.Time `json:"recoveryStartedAt"`
	CheckOutcome      string     `json:"checkOutcome"`
	Id                uint       `json:"id" gorm:"primaryKey"`
	ServerId          uint       `json:"serverId" gorm:"index:health_server_time,priority:1"`
	ServerName        string     `json:"serverName"`
	Namespace         string     `json:"namespace"`
	HealthGeneration  uint64     `json:"-"`
	EventType         string     `json:"eventType"`
	Source            string     `json:"source"`
	FromStatus        string     `json:"fromStatus"`
	ToStatus          string     `json:"toStatus"`
	OccurredAt        time.Time  `json:"occurredAt" gorm:"index:health_server_time,priority:2;index"`
	DurationMs        int64      `json:"durationMs"`
	ErrorCategory     string     `json:"errorCategory"`
	ErrorMessage      string     `json:"errorMessage"`
	UnhealthySince    *time.Time `json:"unhealthySince"`
	OutageDurationMs  *int64     `json:"outageDurationMs"`
}

func (ServerHealthEvent) TableName() string { return "mcp_server_health_events" }

type HealthView struct {
	HealthyIntervalSeconds int64 `json:"healthyIntervalSeconds"`
	SyncIntervalSeconds    int64 `json:"syncIntervalSeconds"`
	ServerHealthState
	HealthStatus        string `json:"healthStatus"`
	HealthDisplayReason string `json:"healthDisplayReason"`
	RecoveryThreshold   int    `json:"recoveryThreshold"`
	CheckOutcome        string `json:"checkOutcome,omitempty"`
	Shared              bool   `json:"shared"`
}
