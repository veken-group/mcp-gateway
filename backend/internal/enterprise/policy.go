package enterprise

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/veken/veken-mcp-gateway/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// EnterpriseToolPolicy persists explicit per-tool authorization & credential governance.
// Default-deny: any tool without an explicit row having Approved=true is denied.
type EnterpriseToolPolicy struct {
	ID                   uint           `gorm:"primaryKey;autoIncrement" json:"-"`
	ToolID               string         `gorm:"uniqueIndex;not null" json:"tool_id"` // "<slug>:<gateway_name>"
	Slug                 string         `gorm:"index;not null" json:"slug"`
	Namespace            string         `json:"namespace"`
	GatewayName          string         `gorm:"index;not null" json:"gateway_name"`
	RiskLevel            RiskLevel      `gorm:"not null;default:write_high" json:"risk_level"`
	Approved             bool           `gorm:"not null;default:false" json:"approved"`
	AllowedRoles         []string       `gorm:"serializer:json" json:"allowed_roles"`
	AllowedDepartments   []string       `gorm:"serializer:json" json:"allowed_departments"`
	RequiresApproval     bool           `gorm:"not null;default:false" json:"requires_approval"`
	CredentialMode       CredentialMode `gorm:"not null;default:shared_service" json:"credential_mode"`
	CredentialAudience   string         `json:"credential_audience,omitempty"`
	CredentialHeader     string         `json:"credential_header,omitempty"`
	CredentialEnvRef     string         `json:"credential_env_ref,omitempty"`
	ApprovedToolRevision string         `gorm:"not null;default:''" json:"approved_tool_revision"`
	PolicyVersion        int64          `gorm:"not null;default:1;index" json:"policy_version"`
	UpdatedBy            string         `json:"updated_by"`
	UpdatedAt            time.Time      `json:"updated_at"`
}

func (EnterpriseToolPolicy) TableName() string { return "enterprise_tool_policies" }

// PolicyUpsertInput is the Admin Plane request body for creating/updating a tool policy.
type PolicyUpsertInput struct {
	ToolID             string         `json:"tool_id"`
	Slug               string         `json:"slug"`
	Namespace          string         `json:"namespace"`
	GatewayName        string         `json:"gateway_name"`
	RiskLevel          RiskLevel      `json:"risk_level"`
	Approved           *bool          `json:"approved"`
	AllowedRoles       []string       `json:"allowed_roles"`
	AllowedDepartments []string       `json:"allowed_departments"`
	RequiresApproval   *bool          `json:"requires_approval"`
	CredentialMode     CredentialMode `json:"credential_mode"`
	CredentialAudience *string        `json:"credential_audience"`
	CredentialHeader   *string        `json:"credential_header"`
	CredentialEnvRef   *string        `json:"credential_env_ref"`
}

// PolicyStore persists revisions and approval state.
type PolicyStore struct {
	db      *gorm.DB
	builtin string
	keys    *reviewKeys
}

func NewPolicyStore(db *gorm.DB, seedBuiltin bool) (*PolicyStore, error) {
	slug := ""
	if seedBuiltin {
		slug = BuiltinPolicySlug
	}
	return NewConfiguredPolicyStore(db, slug, "")
}
func NewConfiguredPolicyStore(db *gorm.DB, slug, key string) (*PolicyStore, error) {
	if db == nil {
		return nil, errors.New("nil policy database")
	}
	s := &PolicyStore{db: db, builtin: slug}
	if key != "" {
		k, err := newReviewKeys(key)
		if err != nil {
			return nil, err
		}
		s.keys = k
	}
	if _, err := policyVersion(db); err != nil {
		return nil, err
	}
	if slug != "" {
		if err := s.SeedBuiltinPolicies(context.Background()); err != nil {
			return nil, err
		}
	}
	return s, nil
}
func policyVersion(tx *gorm.DB) (int64, error) {
	var v int64
	err := tx.Model(&EnterpriseToolPolicy{}).Select("COALESCE(MAX(policy_version),0)").Scan(&v).Error
	return v, err
}
func (s *PolicyStore) CurrentPolicyVersion() int64 { v, _ := policyVersion(s.db); return v }

// Serialize revision allocation across gateway replicas. SQLite has one writer.
// Every writer holds the same transaction lock through the policy update.
func lockPolicies(tx *gorm.DB) error {
	if tx.Name() == "postgres" {
		return tx.Exec("SELECT pg_advisory_xact_lock(hashtext('enterprise_tool_policies'))").Error
	}
	return nil
}
func ToolFingerprint(t model.Tool) string {
	b, _ := json.Marshal([]string{strconv.Itoa(int(t.ServerId)), t.GatewayName, t.Definition})
	hash := sha256.Sum256(b)
	return hex.EncodeToString(hash[:])
}

// MakeToolID builds the canonical enterprise tool policy key "<slug>:<gateway_name>".
func MakeToolID(slug, gatewayName string) string {
	slug = strings.TrimSpace(slug)
	gatewayName = strings.TrimSpace(gatewayName)
	if slug == "" {
		return gatewayName
	}
	if strings.HasPrefix(gatewayName, slug+":") {
		return gatewayName
	}
	return slug + ":" + gatewayName
}

// Seed only absent demo policies. Never re-enable an existing policy on startup.
func (s *PolicyStore) SeedBuiltinPolicies(ctx context.Context) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockPolicies(tx); err != nil {
			return err
		}
		v, err := policyVersion(tx)
		if err != nil {
			return err
		}
		for _, tool := range BuiltinTools() {
			v++
			pol := EnterpriseToolPolicy{ToolID: MakeToolID(s.builtin, tool.Name), Slug: s.builtin, Namespace: s.builtin, GatewayName: tool.Name, RiskLevel: RiskReadPublic, Approved: true, AllowedRoles: []string{"employee", "admin"}, AllowedDepartments: []string{"*"}, CredentialMode: CredSharedService, PolicyVersion: v, UpdatedBy: "system", ApprovedToolRevision: ToolFingerprint(tool)}
			if tool.Name == "admin_reset_quota" {
				pol.Approved = false
				pol.RequiresApproval = true
				pol.RiskLevel = RiskCritical
				pol.AllowedRoles = []string{"admin"}
				pol.ApprovedToolRevision = ""
			}
			if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "tool_id"}}, DoNothing: true}).Create(&pol).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// ListPolicies returns all persisted enterprise tool policies ordered by tool_id.
func (s *PolicyStore) ListPolicies(ctx context.Context) ([]EnterpriseToolPolicy, error) {
	var rows []EnterpriseToolPolicy
	if err := s.db.WithContext(ctx).Order("tool_id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	for i := range rows {
		if rows[i].AllowedRoles == nil {
			rows[i].AllowedRoles = []string{}
		}
		if rows[i].AllowedDepartments == nil {
			rows[i].AllowedDepartments = []string{}
		}
	}
	return rows, nil
}

// LookupPolicy finds the exact policy for (slug, gatewayName).
// Returns (nil, nil) if unregistered (triggering default-deny).
func (s *PolicyStore) LookupPolicy(ctx context.Context, slug, gatewayName string) (*EnterpriseToolPolicy, error) {
	if s == nil || strings.TrimSpace(slug) == "" {
		return nil, errors.New("missing enterprise policy scope")
	}
	var pol EnterpriseToolPolicy
	err := s.db.WithContext(ctx).Where("slug = ? AND gateway_name = ? AND tool_id = ?", slug, gatewayName, MakeToolID(slug, gatewayName)).First(&pol).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &pol, nil
}

// UpsertPolicy creates or updates an enterprise tool policy and bumps PolicyVersion.
func (s *PolicyStore) UpsertPolicy(ctx context.Context, actor string, in PolicyUpsertInput) (*EnterpriseToolPolicy, error) {
	var out *EnterpriseToolPolicy
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockPolicies(tx); err != nil {
			return err
		}
		local := *s
		local.db = tx
		var e error
		out, e = local.upsertLocked(ctx, actor, in)
		return e
	})
	return out, err
}

func (s *PolicyStore) upsertLocked(ctx context.Context, actor string, in PolicyUpsertInput) (*EnterpriseToolPolicy, error) {
	toolID := strings.TrimSpace(in.ToolID)
	slug := strings.TrimSpace(in.Slug)
	gwName := strings.TrimSpace(in.GatewayName)
	if toolID == "" && slug != "" && gwName != "" {
		toolID = MakeToolID(slug, gwName)
	}
	if toolID == "" {
		return nil, errors.New("tool_id (or slug + gateway_name) is required")
	}
	if slug == "" || gwName == "" {
		if left, right, ok := strings.Cut(toolID, ":"); ok {
			if slug == "" {
				slug = left
			}
			if gwName == "" {
				gwName = right
			}
		}
	}
	if slug == "" || gwName == "" {
		return nil, errors.New("tool_id must follow '<slug>:<gateway_name>' format")
	}

	if strings.ContainsAny(slug+gwName, ":") || toolID != MakeToolID(slug, gwName) {
		return nil, errors.New("tool id does not match policy")
	}
	if in.CredentialHeader != nil && ReservedHeader(*in.CredentialHeader) && !strings.EqualFold(strings.TrimSpace(*in.CredentialHeader), "Authorization") {
		return nil, ErrSharedSecretNotAllowed
	}
	var existing EnterpriseToolPolicy
	found := true
	err := s.db.WithContext(ctx).Where("tool_id = ?", toolID).First(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		found = false
		existing = EnterpriseToolPolicy{
			ToolID:             toolID,
			Slug:               slug,
			Namespace:          strings.TrimSpace(in.Namespace),
			GatewayName:        gwName,
			RiskLevel:          RiskWriteHigh,
			Approved:           false,
			AllowedRoles:       []string{"admin"},
			AllowedDepartments: []string{},
			RequiresApproval:   false,
			CredentialMode:     CredSharedService,
		}
	} else if err != nil {
		return nil, err
	}

	if in.Namespace != "" {
		existing.Namespace = strings.TrimSpace(in.Namespace)
	}
	if existing.Namespace == "" {
		if ns, _, ok := strings.Cut(gwName, "__"); ok {
			existing.Namespace = ns
		} else {
			existing.Namespace = slug
		}
	}
	if in.RiskLevel != "" {
		if !ValidRiskLevel(in.RiskLevel) {
			return nil, fmt.Errorf("invalid risk_level %q", in.RiskLevel)
		}
		existing.RiskLevel = in.RiskLevel
	}
	if in.Approved != nil {
		existing.Approved = *in.Approved
	}
	if in.AllowedRoles != nil {
		existing.AllowedRoles = nonNilSlice(in.AllowedRoles)
	}
	if in.AllowedDepartments != nil {
		existing.AllowedDepartments = nonNilSlice(in.AllowedDepartments)
	}
	if in.RequiresApproval != nil {
		existing.RequiresApproval = *in.RequiresApproval
	}
	if in.CredentialMode != "" {
		if !ValidCredentialMode(in.CredentialMode) {
			return nil, fmt.Errorf("invalid credential_mode %q", in.CredentialMode)
		}
		existing.CredentialMode = in.CredentialMode
	}
	if in.CredentialAudience != nil {
		existing.CredentialAudience = strings.TrimSpace(*in.CredentialAudience)
	}
	if in.CredentialHeader != nil {
		existing.CredentialHeader = strings.TrimSpace(*in.CredentialHeader)
	}
	if in.CredentialEnvRef != nil {
		existing.CredentialEnvRef = strings.TrimSpace(*in.CredentialEnvRef)
	}

	prevVer := existing.PolicyVersion
	v, err := policyVersion(s.db)
	if err != nil {
		return nil, err
	}
	if in.Approved != nil && *in.Approved {
		revision, err := s.observedRevision(slug, gwName)
		if err != nil {
			return nil, err
		}
		existing.ApprovedToolRevision = revision
	}
	existing.PolicyVersion = v + 1
	existing.UpdatedBy = strings.TrimSpace(actor)
	if existing.UpdatedBy == "" {
		existing.UpdatedBy = "admin"
	}
	existing.UpdatedAt = time.Now().UTC()

	if !found {
		if err := s.db.WithContext(ctx).Create(&existing).Error; err != nil {
			return nil, err
		}
	} else {
		// Do not restore a stale approval after a concurrent target change.
		result := s.db.WithContext(ctx).Model(&existing).Where("policy_version = ?", prevVer).Select("*").Updates(&existing)
		if result.Error != nil {
			return nil, result.Error
		}
		if result.RowsAffected != 1 {
			return nil, errors.New("policy changed during update")
		}
	}
	return &existing, nil
}

// FilterVisibleTools strips every tool not explicitly approved & allowed for Principal p.
func (s *PolicyStore) FilterVisibleTools(ctx context.Context, p Principal, slug string, toolIDs []string) ([]string, error) {
	if s == nil || slug == "" || len(toolIDs) == 0 {
		return []string{}, nil
	}
	lookupKeys := make([]string, 0, len(toolIDs))
	for _, id := range toolIDs {
		lookupKeys = append(lookupKeys, MakeToolID(slug, id))
	}
	var rows []EnterpriseToolPolicy
	if err := s.db.WithContext(ctx).Where("slug = ? AND tool_id IN ?", slug, lookupKeys).Find(&rows).Error; err != nil {
		return nil, err
	}
	byID := make(map[string]EnterpriseToolPolicy, len(rows))
	for _, r := range rows {
		byID[r.ToolID] = r
	}
	allowed := make([]string, 0, len(toolIDs))
	for _, id := range toolIDs {
		pol, ok := byID[MakeToolID(slug, id)]

		if !ok || pol.GatewayName != id || pol.ApprovedToolRevision == "" || p.Slug != "" && p.Slug != slug {
			continue // default-deny: unregistered tools are never visible
		}
		if decision := evaluatePolicyVisibility(p, pol); decision.Allowed {
			allowed = append(allowed, id)
		}
	}
	return allowed, nil
}

// EvaluateInvocation has no side effects. A ticket never changes the policy verdict.
func (s *PolicyStore) EvaluateInvocation(ctx context.Context, p Principal, inv ToolInvocation) (ToolDecision, error) {
	pol, err := s.LookupPolicy(ctx, inv.VirtualMCPSlug, inv.GatewayToolName)
	if err != nil {
		return ToolDecision{Indeterminate: true, ReasonCode: "POLICY_LOOKUP_ERROR"}, err
	}
	return EvaluateInvocation(p, inv, pol), nil
}

// EvaluateInvocation is the pure policy check shared by catalog snapshots and live requests.
func EvaluateInvocation(p Principal, inv ToolInvocation, pol *EnterpriseToolPolicy) ToolDecision {
	if pol == nil || pol.Slug != inv.VirtualMCPSlug || pol.GatewayName != inv.GatewayToolName || p.Slug != "" && p.Slug != inv.VirtualMCPSlug {
		return ToolDecision{ReasonCode: "TOOL_UNREGISTERED_DEFAULT_DENY", RiskLevel: RiskWriteHigh}
	}
	d := evaluatePolicyVisibility(p, *pol)
	d.ToolRevision = inv.ToolRevision
	if !d.Allowed {
		return d
	}
	if inv.ToolRevision == "" || pol.ApprovedToolRevision != inv.ToolRevision {
		d.Allowed = false
		d.ReasonCode = "TOOL_REVISION_MISMATCH"
	} else if pol.RequiresApproval {
		d.Allowed = false
		d.RequiresApproval = true
		d.ReasonCode = "APPROVAL_REQUIRED"
	}
	return d
}

// Retained for callers that only need the policy verdict.
func (s *PolicyStore) AuthorizeInvocation(ctx context.Context, p Principal, inv ToolInvocation) (ToolDecision, error) {
	return s.EvaluateInvocation(ctx, p, inv)
}

func (s *PolicyStore) observedRevision(slug, name string) (string, error) {
	if slug == s.builtin {
		for _, t := range BuiltinTools() {
			if t.Name == name {
				return ToolFingerprint(t), nil
			}
		}
		return "", errors.New("unknown demo tool")
	}
	var t model.Tool
	if err := s.db.Where("gateway_name=?", name).First(&t).Error; err != nil {
		return "", errors.New("unknown tool")
	}
	var server model.Server
	if err := s.db.First(&server, t.ServerId).Error; err != nil {
		return "", err
	}
	if server.LatestCatalogId != 0 {
		var latest model.ToolCatalogRevision
		if err := s.db.Where("id=? AND server_id=?", server.LatestCatalogId, t.ServerId).First(&latest).Error; err != nil {
			return "", err
		}
		for _, item := range latest.Snapshot {
			if item.Name == t.Name {
				t.Definition = string(item.Definition)
				return ToolFingerprint(t), nil
			}
		}
		return "", errors.New("tool removed from latest observation")
	}
	return ToolFingerprint(t), nil
}

func evaluatePolicyVisibility(p Principal, pol EnterpriseToolPolicy) ToolDecision {
	if !pol.Approved {
		return ToolDecision{
			Allowed:          false,
			RequiresApproval: pol.RequiresApproval,
			PolicyVersion:    pol.PolicyVersion,
			RiskLevel:        pol.RiskLevel,
			ReasonCode:       "TOOL_NOT_APPROVED",
			Detail:           fmt.Sprintf("tool %q is currently denied by enterprise governance policy", pol.GatewayName),
		}
	}
	if !matchesAllowlist(p.Roles, pol.AllowedRoles) {
		return ToolDecision{
			Allowed:       false,
			PolicyVersion: pol.PolicyVersion,
			RiskLevel:     pol.RiskLevel,
			ReasonCode:    "ROLE_NOT_ALLOWED",
			Detail:        fmt.Sprintf("caller roles do not satisfy policy for tool %q", pol.GatewayName),
		}
	}
	if !matchesAllowlist(p.DepartmentIDs, pol.AllowedDepartments) {
		return ToolDecision{
			Allowed:       false,
			PolicyVersion: pol.PolicyVersion,
			RiskLevel:     pol.RiskLevel,
			ReasonCode:    "DEPARTMENT_NOT_ALLOWED",
			Detail:        fmt.Sprintf("caller department is not permitted for tool %q", pol.GatewayName),
		}
	}
	return ToolDecision{
		Allowed:       true,
		PolicyVersion: pol.PolicyVersion,
		RiskLevel:     pol.RiskLevel,
		ReasonCode:    "ALLOWED",
	}
}

func matchesAllowlist(callerValues, allowed []string) bool {
	if len(allowed) == 0 {
		return false // fail closed
	}
	if slices.Contains(allowed, "*") {
		return true
	}
	for _, v := range callerValues {
		if slices.Contains(allowed, v) {
			return true
		}
	}
	return false
}

// Revoke across every virtual slug, in the same transaction as a binding change.
func RevokeServerApprovals(tx *gorm.DB, namespace string) error {
	prefix := namespace + "__"
	return revoke(tx, "target-change", "namespace = ? OR slug = ? OR substr(gateway_name,1,?) = ?", namespace, namespace, len(prefix), prefix)
}

func FreezeTools(tx *gorm.DB, names []string) error {
	if len(names) == 0 {
		return nil
	}
	return revoke(tx, "schema-drift", "gateway_name IN ?", names)
}
func revoke(tx *gorm.DB, actor, where string, args ...any) error {
	if err := lockPolicies(tx); err != nil {
		return err
	}
	v, err := policyVersion(tx)
	if err != nil {
		return err
	}
	return tx.Model(&EnterpriseToolPolicy{}).Where("approved = ?", true).Where(where, args...).Updates(map[string]any{"approved": false, "policy_version": v + 1, "updated_by": actor}).Error
}
