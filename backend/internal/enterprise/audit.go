package enterprise

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Shared by the HTTP and SDK contexts of a single request. A second dispatch
// is always denied, even if a transport retries the same handler.
type InvocationRecord struct{ Done atomic.Bool }

type PolicyAudit struct {
	ID            uint64    `gorm:"primaryKey;autoIncrement" json:"id"`
	TenantID      string    `gorm:"not null" json:"-"`
	UserID        string    `gorm:"index;not null" json:"user_id"`
	Slug          string    `gorm:"index" json:"slug"`
	GatewayName   string    `json:"gateway_name"`
	Action        string    `gorm:"not null" json:"action"`
	Decision      string    `gorm:"index;not null" json:"decision"`
	ReasonCode    string    `gorm:"not null" json:"reason_code"`
	RiskLevel     RiskLevel `json:"risk_level"`
	AuthzVersion  int64     `json:"authz_version"`
	PolicyVersion int64     `json:"policy_version"`
	ToolRevision  string    `json:"tool_revision"`
	CreatedAt     time.Time `gorm:"index;not null" json:"created_at"`
}

func (PolicyAudit) TableName() string { return "enterprise_policy_audits" }
func (d ToolDecision) Decision() string {
	switch {
	case d.Indeterminate:
		return "indeterminate"
	case d.Allowed:
		return "allow"
	case d.ReasonCode == "APPROVAL_REQUIRED":
		return "approval_required"
	default:
		return "deny"
	}
}
func audit(tx *gorm.DB, p Principal, inv ToolInvocation, d ToolDecision) error {
	// Unregistered names are arbitrary caller input.
	name := inv.GatewayToolName
	if inv.ToolRevision == "" {
		name = ""
	}
	return tx.Create(&PolicyAudit{TenantID: p.TenantID, UserID: p.UserID, Slug: inv.VirtualMCPSlug, GatewayName: name, Action: inv.Action, Decision: d.Decision(), ReasonCode: d.ReasonCode, RiskLevel: inv.RiskLevel, AuthzVersion: p.AuthzVersion, PolicyVersion: inv.PolicyVersion, ToolRevision: inv.ToolRevision}).Error
}
func (s *PolicyStore) RecordDecision(ctx context.Context, p Principal, inv ToolInvocation, d ToolDecision) error {
	if inv.Record != nil && !inv.Record.Done.CompareAndSwap(false, true) {
		return ErrTicketConflict
	}
	return audit(s.db.WithContext(ctx), p, inv, d)
}
func (s *PolicyStore) CommitInvocation(ctx context.Context, p Principal, inv ToolInvocation, d ToolDecision) error {
	if inv.Record == nil || !inv.Record.Done.CompareAndSwap(false, true) {
		return ErrTicketConflict
	}
	tx := s.db.WithContext(ctx)
	denied := false
	err := tx.Transaction(func(t *gorm.DB) error {
		var current EnterpriseToolPolicy
		if err := t.Clauses(clause.Locking{Strength: "SHARE"}).Where("slug=? AND gateway_name=? AND tool_id=?", inv.VirtualMCPSlug, inv.GatewayToolName, MakeToolID(inv.VirtualMCPSlug, inv.GatewayToolName)).First(&current).Error; err != nil {
			return err
		}
		if d.Indeterminate || current.PolicyVersion != inv.PolicyVersion || d.PolicyVersion != inv.PolicyVersion || !current.Approved || current.ApprovedToolRevision != inv.ToolRevision || d.ToolRevision != inv.ToolRevision {
			d.Allowed = false
			d.ReasonCode = "AUTHORIZATION_CHANGED"
			denied = true
		} else if current.RequiresApproval && d.ReasonCode == "APPROVAL_REQUIRED" {
			if err := s.ConsumeApproval(t, p, inv); err != nil {
				if !errors.Is(err, ErrTicketConflict) {
					return err
				}
				denied = true
				d.ReasonCode = "INVALID_APPROVAL"
			} else {
				d.Allowed = true
				d.ReasonCode = "ALLOWED_WITH_APPROVAL"
			}
		} else if !d.Allowed || current.RequiresApproval {
			denied = true
			d.Allowed = false
		}
		return audit(t, p, inv, d)
	})
	if err != nil {
		return err
	}
	if denied {
		return ErrTicketConflict
	}
	return nil
}
