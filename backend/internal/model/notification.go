package model

import "time"

// Nil fields inherit the global policy; explicit false/empty values are retained.
type NotificationPolicy struct {
	Enabled         *bool     `json:"enabled"`
	Recipients      *[]string `json:"recipients"`
	Health          *bool     `json:"health"`
	Sync            *bool     `json:"sync"`
	Circuit         *bool     `json:"circuit"`
	Queue           *bool     `json:"queue"`
	ToolChange      *bool     `json:"toolChange"`
	Recovery        *bool     `json:"recovery"`
	QueueSeconds    *int      `json:"queueSeconds"`
	RepeatSeconds   *int      `json:"repeatSeconds"`
	RecoverySeconds *int      `json:"recoverySeconds"`
}

func (p NotificationPolicy) Resolve(base NotificationPolicy) NotificationPolicy {
	if p.Enabled != nil {
		base.Enabled = p.Enabled
	}
	if p.Recipients != nil {
		base.Recipients = p.Recipients
	}
	if p.Health != nil {
		base.Health = p.Health
	}
	if p.Sync != nil {
		base.Sync = p.Sync
	}
	if p.Circuit != nil {
		base.Circuit = p.Circuit
	}
	if p.Queue != nil {
		base.Queue = p.Queue
	}
	if p.ToolChange != nil {
		base.ToolChange = p.ToolChange
	}
	if p.Recovery != nil {
		base.Recovery = p.Recovery
	}
	if p.QueueSeconds != nil {
		base.QueueSeconds = p.QueueSeconds
	}
	if p.RepeatSeconds != nil {
		base.RepeatSeconds = p.RepeatSeconds
	}
	if p.RecoverySeconds != nil {
		base.RecoverySeconds = p.RecoverySeconds
	}
	return base
}
func DefaultNotificationPolicy(enabled bool, recipients []string) NotificationPolicy {
	yes := true
	queue, repeat, recovery := 60, 1800, 60
	if recipients == nil {
		recipients = []string{}
	}
	return NotificationPolicy{Enabled: &enabled, Recipients: &recipients, Health: &yes, Sync: &yes, Circuit: &yes, Queue: &yes, ToolChange: &yes, Recovery: &yes, QueueSeconds: &queue, RepeatSeconds: &repeat, RecoverySeconds: &recovery}
}

type NotificationSetting struct {
	RecipientsEdited bool               `json:"-"`
	Scope            string             `json:"scope" gorm:"primaryKey"`
	Version          uint64             `json:"version"`
	Policy           NotificationPolicy `json:"policy" gorm:"serializer:json"`
	UpdatedAt        time.Time          `json:"updatedAt"`
}

func (NotificationSetting) TableName() string { return "mcp_notification_settings" }

type NotificationSettingsView struct {
	NotificationSetting
	Effective   NotificationPolicy `json:"effective"`
	Global      NotificationPolicy `json:"global"`
	SMTPEnabled bool               `json:"smtpEnabled"`
}

// One row per observed problem. New episodes reuse the row with an incremented generation.
type AlertState struct {
	Key          string     `json:"key" gorm:"primaryKey"`
	Scope        string     `json:"scope" gorm:"index"`
	Kind         string     `json:"kind"`
	Name         string     `json:"name"`
	Status       string     `json:"status" gorm:"index"`
	Generation   uint64     `json:"generation"`
	StartedAt    time.Time  `json:"startedAt"`
	ResolvedAt   *time.Time `json:"resolvedAt"`
	ClearSince   *time.Time `json:"-"`
	LastQueuedAt *time.Time `json:"-"`
	Summary      string     `json:"summary"`
	RunID        string     `json:"-"`
}

func (AlertState) TableName() string { return "mcp_alert_states" }

type Notification struct {
	Id         uint       `json:"id" gorm:"primaryKey"`
	DedupeKey  string     `json:"-" gorm:"uniqueIndex"`
	AlertKey   string     `json:"alertKey" gorm:"index"`
	Generation uint64     `json:"generation"`
	Scope      string     `json:"scope" gorm:"index"`
	Name       string     `json:"name"`
	Kind       string     `json:"kind" gorm:"index"`
	Phase      string     `json:"phase"`
	Subject    string     `json:"subject"`
	Body       string     `json:"body"`
	Recipients []string   `json:"recipients" gorm:"serializer:json"`
	Status     string     `json:"status" gorm:"index:notification_due,priority:1"`
	Attempts   int        `json:"attempts"`
	Error      string     `json:"error"`
	CreatedAt  time.Time  `json:"createdAt"`
	NextAt     time.Time  `json:"-" gorm:"index:notification_due,priority:2"`
	SentAt     *time.Time `json:"sentAt"`
	RevisionId uint       `json:"revisionId" gorm:"index"`
}

func (Notification) TableName() string { return "mcp_notifications" }

type NotificationCursor struct {
	Stream string `gorm:"primaryKey"`
	LastID uint
	Since  time.Time
}

func (NotificationCursor) TableName() string { return "mcp_notification_cursors" }

type NotificationReceipt struct {
	Key string `gorm:"primaryKey"`
}

func (NotificationReceipt) TableName() string { return "mcp_notification_receipts" }

type NotificationQuery struct {
	Page     int    `json:"page"`
	PageSize int    `json:"pageSize"`
	Scope    string `json:"scope"`
	Status   string `json:"status"`
	Kind     string `json:"kind"`
}

// A stable string ID lets the shared catalog/table pipeline address alert rows.
type AlertTableRow struct {
	AlertState
	Id string `json:"id"`
}
