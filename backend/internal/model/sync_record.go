package model

import "time"

// Snapshot names preserve history after a Server is renamed or removed.
// No credentials, request headers or tool arguments are recorded.
type ToolSyncRecord struct {
	Id           uint       `json:"id" gorm:"primaryKey"`
	ServerId     uint       `json:"serverId" gorm:"index"`
	ServerName   string     `json:"serverName"`
	Namespace    string     `json:"namespace"`
	Trigger      string     `json:"trigger" gorm:"index"`
	ScheduledDay string     `json:"scheduledDay"`
	ScheduleKey  *string    `json:"-" gorm:"uniqueIndex"`
	Attempt      int        `json:"attempt"`
	Status       string     `json:"status" gorm:"index"`
	StartedAt    time.Time  `json:"startedAt" gorm:"index"`
	FinishedAt   *time.Time `json:"finishedAt" gorm:"index"`
	DurationMs   int64      `json:"durationMs"`
	ToolsBefore  int        `json:"toolsBefore"`
	ToolsAfter   int        `json:"toolsAfter"`
	Added        int        `json:"added"`
	Updated      int        `json:"updated"`
	Removed      int        `json:"removed"`
	ErrorMessage string     `json:"errorMessage"`
}

func (ToolSyncRecord) TableName() string { return "mcp_tool_sync_records" }
