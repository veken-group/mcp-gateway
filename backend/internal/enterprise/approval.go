package enterprise

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type ApprovalRequest struct {
	ID             string     `gorm:"primaryKey" json:"id"`
	TenantID       string     `gorm:"not null" json:"-"`
	UserID         string     `gorm:"not null;index:approval_owner" json:"user_id"`
	EmployeeNo     string     `json:"employee_no"`
	DisplayName    string     `json:"display_name"`
	DeviceID       string     `gorm:"not null" json:"-"`
	SessionID      string     `gorm:"not null" json:"-"`
	Slug           string     `gorm:"not null" json:"slug"`
	GatewayName    string     `gorm:"not null" json:"gateway_name"`
	RiskLevel      RiskLevel  `gorm:"not null" json:"risk_level"`
	AuthzVersion   int64      `gorm:"not null" json:"authz_version"`
	PolicyVersion  int64      `gorm:"not null" json:"policy_version"`
	ToolRevision   string     `gorm:"not null" json:"tool_revision"`
	ArgsCiphertext []byte     `gorm:"not null" json:"-"`
	ArgsDigest     string     `gorm:"not null" json:"-"`
	KeyID          string     `gorm:"not null" json:"-"`
	Version        int64      `gorm:"not null;default:1" json:"version"`
	Status         string     `gorm:"not null;index:approval_status_expiry;check:approval_status,status IN ('pending','approved','rejected','consumed','expired')" json:"status"`
	ReviewerID     *string    `gorm:"check:approval_other_reviewer,reviewer_id IS NULL OR reviewer_id <> user_id" json:"reviewer_id"`
	Reason         string     `json:"reason"`
	ReviewerNote   string     `json:"reviewer_note"`
	ExpiresAt      time.Time  `gorm:"not null;index:approval_status_expiry" json:"expires_at"`
	CreatedAt      time.Time  `gorm:"not null;index:approval_owner" json:"created_at"`
	ReviewedAt     *time.Time `json:"reviewed_at"`
	ConsumedAt     *time.Time `json:"consumed_at"`
}

func (ApprovalRequest) TableName() string { return "enterprise_approval_requests" }

var (
	ErrTicketConflict    = errors.New("approval is no longer valid")
	ErrSelfReview        = errors.New("self-review forbidden")
	ErrUnsafeReview      = errors.New("invalid or sensitive review input")
	ErrReviewUnavailable = errors.New("approval service unavailable")
)

type reviewKeys struct {
	aead      cipher.AEAD
	digestKey []byte
	id        string
}

func keyedHash(key, data []byte) []byte {
	h := hmac.New(sha256.New, key)
	h.Write(data)
	return h.Sum(nil)
}
func newReviewKeys(raw string) (*reviewKeys, error) {
	if err := ValidateMasterKey(raw); err != nil {
		return nil, err
	}
	master, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return nil, err
	}
	derive := func(label string) []byte { return keyedHash(master, []byte("mcp/approvals/v1/"+label)) }
	block, err := aes.NewCipher(derive("snapshot"))
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	return &reviewKeys{aead: aead, digestKey: derive("digest"), id: hex.EncodeToString(derive("key-id")[:12])}, nil
}
func (k *reviewKeys) digest(canonical []byte) string {
	return hex.EncodeToString(keyedHash(k.digestKey, canonical))
}

var sensitiveKey = regexp.MustCompile(`(?i)(password|passwd|passphrase|pwd|secret|token|credential|authorization|cookie|apikey|privatekey|accesskey|clientkey|signingkey|sessionid|masterkey|bearer|connectionstring)`)
var sensitiveValue = regexp.MustCompile(`(?i)(bearer\s+|basic\s+[a-z0-9+/=]{8,}|-----BEGIN [A-Z ]*PRIVATE KEY|eyJ[\w-]+\.eyJ[\w-]+\.[\w-]+|://[^/\s]+:[^/\s]+@|(?:api[_-]?key|password|token|secret)\s*[:=]|\b(?:sk-|ghp_|xox[baprs]-)[a-z0-9_-]{10,})`)

func redact(v any) (any, bool) {
	unsafe := false
	switch x := v.(type) {
	case map[string]any:
		for key, val := range x {
			normalized := strings.Map(func(c rune) rune {
				if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' {
					return c
				}
				return -1
			}, key)
			if sensitiveKey.MatchString(normalized) {
				x[key] = "[redacted]"
				unsafe = true
				continue
			}
			clean, bad := redact(val)
			x[key] = clean
			unsafe = unsafe || bad
		}
	case []any:
		for i, val := range x {
			clean, bad := redact(val)
			x[i] = clean
			unsafe = unsafe || bad
		}
	case string:
		if sensitiveValue.MatchString(x) {
			return "[redacted]", true
		}
	}
	return v, unsafe
}
func reviewObject(raw []byte) (map[string]any, bool) {
	var obj map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if !UniqueJSON(raw) || dec.Decode(&obj) != nil || obj == nil {
		return nil, true
	}
	_, unsafe := redact(obj)
	return obj, unsafe
}
func (r *ApprovalRequest) aad() []byte {
	b, _ := json.Marshal([]any{r.ID, r.TenantID, r.UserID, r.SessionID, r.DeviceID, r.Slug, r.GatewayName, r.AuthzVersion, r.PolicyVersion, r.ToolRevision, r.ArgsDigest})
	return b
}
func dbNow(tx *gorm.DB) any {
	if tx.Name() == "postgres" {
		return gorm.Expr("clock_timestamp()")
	}
	return time.Now().UTC()
}
func deadline(tx *gorm.DB, minutes int) any {
	if tx.Name() == "postgres" {
		return gorm.Expr("clock_timestamp() + (? * interval '1 minute')", minutes)
	}
	return time.Now().UTC().Add(time.Duration(minutes) * time.Minute)
}
func (s *PolicyStore) CreateApproval(ctx context.Context, p Principal, inv ToolInvocation, d ToolDecision, reason string) (*ApprovalRequest, error) {
	if s.keys == nil {
		return nil, ErrReviewUnavailable
	}
	if !d.RequiresApproval || d.ReasonCode != "APPROVAL_REQUIRED" || d.ToolRevision == "" || d.PolicyVersion == 0 || p.SessionID == "" || p.UserID == "" {
		return nil, ErrTicketConflict
	}
	if _, bad := reviewObject(inv.CanonicalArgs); bad || len(reason) > 2048 || sensitiveValue.MatchString(reason) {
		return nil, ErrUnsafeReview
	}
	row := ApprovalRequest{ID: uuid.NewString(), TenantID: p.TenantID, UserID: p.UserID, EmployeeNo: p.EmployeeNo, DisplayName: p.DisplayName, DeviceID: p.DeviceID, SessionID: p.SessionID, Slug: inv.VirtualMCPSlug, GatewayName: inv.GatewayToolName, RiskLevel: d.RiskLevel, AuthzVersion: p.AuthzVersion, PolicyVersion: d.PolicyVersion, ToolRevision: d.ToolRevision, ArgsDigest: s.keys.digest(inv.CanonicalArgs), KeyID: s.keys.id, Version: 1, Status: "pending", Reason: reason}
	row.ArgsCiphertext = s.keys.aead.Seal(nil, nil, inv.CanonicalArgs, row.aad())
	tx := s.db.WithContext(ctx)
	row.CreatedAt = time.Now().UTC()
	if tx.Name() == "postgres" {
		if err := tx.Raw("SELECT clock_timestamp()").Row().Scan(&row.CreatedAt); err != nil {
			return nil, err
		}
	}
	row.ExpiresAt = row.CreatedAt.Add(30 * time.Minute)
	return &row, tx.Create(&row).Error
}
func (s *PolicyStore) expire(ctx context.Context, tenant string) error {
	tx := s.db.WithContext(ctx)
	return tx.Model(&ApprovalRequest{}).Where("tenant_id=? AND status IN ? AND expires_at <= ?", tenant, []string{"pending", "approved"}, dbNow(tx)).Updates(map[string]any{"status": "expired", "version": gorm.Expr("version+1")}).Error
}

func (s *PolicyStore) Approvals(ctx context.Context, tenant, user, status, cursor string, limit int) ([]ApprovalRequest, error) {
	if err := s.expire(ctx, tenant); err != nil {
		return nil, err
	}
	q := s.db.WithContext(ctx).Where("tenant_id=?", tenant)
	if user != "" {
		q = q.Where("user_id=?", user)
	}
	if status != "" {
		q = q.Where("status=?", status)
	}
	if cursor != "" {
		q = q.Where("(created_at,id) < (SELECT created_at,id FROM enterprise_approval_requests WHERE id=? AND tenant_id=?)", cursor, tenant)
	}
	rows := []ApprovalRequest{}
	err := q.Omit("args_ciphertext", "args_digest", "key_id").Order("created_at desc,id desc").Limit(limit).Find(&rows).Error
	return rows, err
}
func (s *PolicyStore) Review(ctx context.Context, tenant, id string) (*ApprovalRequest, map[string]any, error) {
	if err := s.expire(ctx, tenant); err != nil {
		return nil, nil, err
	}
	var row ApprovalRequest
	if err := s.db.WithContext(ctx).Where("tenant_id=? AND id=?", tenant, id).First(&row).Error; err != nil {
		return nil, nil, err
	}
	if s.keys == nil || row.KeyID != s.keys.id {
		return nil, nil, ErrReviewUnavailable
	}
	raw, err := s.keys.aead.Open(nil, nil, row.ArgsCiphertext, row.aad())
	if err != nil || !hmac.Equal([]byte(row.ArgsDigest), []byte(s.keys.digest(raw))) {
		return nil, nil, ErrReviewUnavailable
	}
	obj, _ := reviewObject(raw)
	if obj == nil {
		return nil, nil, ErrReviewUnavailable
	}
	return &row, obj, nil
}
func (s *PolicyStore) Decide(ctx context.Context, p Principal, id, decision, note string, version int64) (*ApprovalRequest, error) {
	if decision != "approve" && decision != "reject" || len(note) > 2048 || sensitiveValue.MatchString(note) || version < 1 {
		return nil, ErrUnsafeReview
	}
	if err := s.expire(ctx, p.TenantID); err != nil {
		return nil, err
	}
	tx := s.db.WithContext(ctx)
	var row ApprovalRequest
	if err := tx.Where("tenant_id=? AND id=?", p.TenantID, id).First(&row).Error; err != nil {
		return nil, err
	}
	if row.UserID == p.UserID {
		return nil, ErrSelfReview
	}
	fields := map[string]any{"reviewer_id": p.UserID, "reviewed_at": dbNow(tx), "reviewer_note": note, "version": gorm.Expr("version+1"), "status": "rejected"}
	if decision == "approve" {
		fields["status"] = "approved"
		fields["expires_at"] = deadline(tx, 10)
	}
	result := tx.Model(&row).Clauses(clause.Returning{}).Where("tenant_id=? AND user_id<>? AND version=? AND status='pending' AND expires_at>?", p.TenantID, p.UserID, version, dbNow(tx)).Updates(fields)
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected != 1 {
		return nil, ErrTicketConflict
	}
	return &row, nil
}

func (s *PolicyStore) matchingApproval(tx *gorm.DB, p Principal, inv ToolInvocation) *gorm.DB {
	return tx.Where("id=? AND status='approved' AND tenant_id=? AND user_id=? AND device_id=? AND session_id=? AND slug=? AND gateway_name=?", inv.ApprovalID, p.TenantID, p.UserID, p.DeviceID, p.SessionID, inv.VirtualMCPSlug, inv.GatewayToolName).
		Where("authz_version=? AND policy_version=? AND tool_revision=? AND args_digest=? AND expires_at>?", p.AuthzVersion, inv.PolicyVersion, inv.ToolRevision, s.keys.digest(inv.CanonicalArgs), dbNow(tx))
}

// CheckApproval avoids connecting to an upstream for an already invalid
// ticket. This is only a preflight. The guarded UPDATE remains authoritative.
func (s *PolicyStore) CheckApproval(ctx context.Context, p Principal, inv ToolInvocation) (bool, error) {
	if s.keys == nil {
		return false, ErrReviewUnavailable
	}
	var n int64
	err := s.matchingApproval(s.db.WithContext(ctx).Model(&ApprovalRequest{}), p, inv).Count(&n).Error
	return n == 1, err
}

// ConsumeApproval is called only inside the transaction writing the final allow audit.
func (s *PolicyStore) ConsumeApproval(tx *gorm.DB, p Principal, inv ToolInvocation) error {
	if s.keys == nil || inv.ApprovalID == "" {
		return ErrTicketConflict
	}
	var row ApprovalRequest
	result := tx.Model(&row).Clauses(clause.Returning{Columns: []clause.Column{{Name: "id"}}}).
		Scopes(func(q *gorm.DB) *gorm.DB { return s.matchingApproval(q, p, inv) }).
		Updates(map[string]any{"status": "consumed", "consumed_at": dbNow(tx), "version": gorm.Expr("version+1")})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 || row.ID != inv.ApprovalID {
		return ErrTicketConflict
	}
	return nil
}
