package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/veken/veken-mcp-gateway/internal/enterprise"
	"gorm.io/gorm"
)

func enterpriseBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, enterprise.MaxMCPRequestBodyBytes))
	if err != nil || !enterprise.UniqueJSON(b) || json.Unmarshal(b, dst) != nil || !strings.HasPrefix(strings.TrimSpace(string(b)), "{") {
		writeEnterpriseErr(w, 400, "BAD_REQUEST", "Invalid JSON object")
		return false
	}
	return true
}
func governanceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, enterprise.ErrSelfReview):
		writeEnterpriseErr(w, 403, "SELF_REVIEW", "Cannot review your own request")
	case errors.Is(err, enterprise.ErrTicketConflict):
		writeEnterpriseErr(w, 409, "CONFLICT", "Approval is expired, decided or stale")
	case errors.Is(err, enterprise.ErrUnsafeReview):
		writeEnterpriseErr(w, 400, "BAD_REQUEST", "Invalid or sensitive approval input")
	case errors.Is(err, gorm.ErrRecordNotFound):
		writeEnterpriseErr(w, 404, "NOT_FOUND", "Approval not found")
	default:
		writeEnterpriseErr(w, 503, "UNAVAILABLE", "Governance service unavailable")
	}
}
func page(w http.ResponseWriter, r *http.Request) (int, string, bool) {
	limit := 50
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 200 {
			writeEnterpriseErr(w, 400, "BAD_REQUEST", "Invalid limit")
			return 0, "", false
		}
		limit = n
	}
	return limit, r.URL.Query().Get("cursor"), true
}
func listResponse(w http.ResponseWriter, items any, next string) {
	writeEnterpriseOK(w, map[string]any{"items": items, "next_cursor": next})
}
func (h *Gateway) EmployeeEndpoints(w http.ResponseWriter, r *http.Request) {
	limit, cursor, ok := page(w, r)
	if !ok {
		return
	}
	p, _ := enterprise.PrincipalFromContext(r.Context())
	entries, _, err := h.Service.EnterpriseCatalog(r.Context(), p, "", false)
	if err != nil {
		governanceError(w, err)
		return
	}
	// The cursor is the last visible slug, in ascending binary order.
	for len(entries) > 0 && entries[0].Slug <= cursor {
		entries = entries[1:]
	}
	next := ""
	if len(entries) > limit {
		entries = entries[:limit]
		next = entries[limit-1].Slug
	}
	err = h.Service.RecordDecision(r.Context(), p, enterprise.ToolInvocation{Action: "endpoints:read"}, enterprise.ToolDecision{Allowed: true, ReasonCode: "DISCOVERY"})
	if err != nil {
		governanceError(w, err)
		return
	}
	writeEnterpriseOK(w, map[string]any{"items": entries, "next_cursor": next, "cacheScope": "private"})
}

func (h *Gateway) Simulate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Roles       []string `json:"roles"`
		Departments []string `json:"department_ids"`
		Slug        string   `json:"slug"`
	}
	if !enterpriseBody(w, r, &in) {
		return
	}
	if in.Roles == nil || in.Departments == nil {
		writeEnterpriseErr(w, 400, "BAD_REQUEST", "roles and department_ids must be arrays")
		return
	}
	actor, _ := enterprise.PrincipalFromContext(r.Context())
	p := enterprise.Principal{TenantID: actor.TenantID, Roles: in.Roles, DepartmentIDs: in.Departments}
	_, rows, err := h.Service.EnterpriseCatalog(r.Context(), p, in.Slug, true)
	if err != nil {
		governanceError(w, err)
		return
	}
	writeEnterpriseOK(w, map[string]any{"items": rows})
}

func (h *Gateway) CreateApproval(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Slug        string          `json:"slug"`
		GatewayName string          `json:"gateway_name"`
		Arguments   json.RawMessage `json:"arguments"`
		Reason      string          `json:"reason"`
	}
	if !enterpriseBody(w, r, &in) {
		return
	}
	if in.Slug == "" || in.GatewayName == "" || len(in.Arguments) == 0 || in.Arguments[0] != '{' {
		governanceError(w, enterprise.ErrUnsafeReview)
		return
	}
	p, _ := enterprise.PrincipalFromContext(r.Context())
	args, _ := enterprise.CanonicalizeJSON(in.Arguments)
	inv := enterprise.ToolInvocation{VirtualMCPSlug: in.Slug, GatewayToolName: in.GatewayName, CanonicalArgs: args}
	d, err := h.Service.EvaluateInvocation(r.Context(), p, inv)
	if err != nil {
		governanceError(w, err)
		return
	}
	if d.ReasonCode != "APPROVAL_REQUIRED" {
		if d.Allowed {
			writeEnterpriseErr(w, 400, "APPROVAL_NOT_REQUIRED", "Tool does not require approval")
		} else {
			writeEnterpriseErr(w, 403, d.ReasonCode, "Tool or arguments denied")
		}
		return
	}
	row, err := h.Service.EnterprisePolicies.CreateApproval(r.Context(), p, inv, d, in.Reason)
	if err != nil {
		governanceError(w, err)
		return
	}
	enterprise.WriteJSON(w, 201, map[string]any{"success": true, "code": "OK", "message": "", "data": map[string]any{"approval": row}})
}

func (h *Gateway) MyApprovals(w http.ResponseWriter, r *http.Request)    { h.approvalList(w, r, true) }
func (h *Gateway) AdminApprovals(w http.ResponseWriter, r *http.Request) { h.approvalList(w, r, false) }
func (h *Gateway) approvalList(w http.ResponseWriter, r *http.Request, mine bool) {
	limit, cursor, ok := page(w, r)
	if !ok {
		return
	}
	p, _ := enterprise.PrincipalFromContext(r.Context())
	user := ""
	if mine {
		user = p.UserID
	}
	status := r.URL.Query().Get("status")
	switch status {
	case "", "pending", "approved", "rejected", "consumed", "expired":
	default:
		writeEnterpriseErr(w, 400, "BAD_REQUEST", "Invalid status")
		return
	}
	rows, err := h.Service.EnterprisePolicies.Approvals(r.Context(), p.TenantID, user, status, cursor, limit+1)
	if err != nil {
		governanceError(w, err)
		return
	}
	next := ""
	if len(rows) > limit {
		rows = rows[:limit]
		next = rows[limit-1].ID
	}
	listResponse(w, rows, next)
}
func (h *Gateway) ApprovalReview(w http.ResponseWriter, r *http.Request) {
	p, _ := enterprise.PrincipalFromContext(r.Context())
	row, args, err := h.Service.EnterprisePolicies.Review(r.Context(), p.TenantID, chi.URLParam(r, "id"))
	if err != nil {
		governanceError(w, err)
		return
	}
	writeEnterpriseOK(w, map[string]any{"approval": row, "arguments": args})
}
func (h *Gateway) DecideApproval(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Decision        string `json:"decision"`
		Note            string `json:"note"`
		ExpectedVersion int64  `json:"expected_version"`
	}
	if !enterpriseBody(w, r, &in) {
		return
	}
	p, _ := enterprise.PrincipalFromContext(r.Context())
	row, err := h.Service.EnterprisePolicies.Decide(r.Context(), p, chi.URLParam(r, "id"), in.Decision, in.Note, in.ExpectedVersion)
	if err != nil {
		governanceError(w, err)
		return
	}
	writeEnterpriseOK(w, map[string]any{"approval": row})
}
func (h *Gateway) auditQuery(r *http.Request) *gorm.DB {
	p, _ := enterprise.PrincipalFromContext(r.Context())
	return h.Service.Repo.DB.WithContext(r.Context()).Model(&enterprise.PolicyAudit{}).Where("tenant_id=?", p.TenantID)
}

func (h *Gateway) PolicyAudits(w http.ResponseWriter, r *http.Request) {
	limit, cursor, ok := page(w, r)
	if !ok {
		return
	}
	q := h.auditQuery(r)
	if cursor != "" {
		id, err := strconv.ParseUint(cursor, 10, 63)
		if err != nil || id == 0 {
			writeEnterpriseErr(w, 400, "BAD_REQUEST", "Invalid cursor")
			return
		}
		q = q.Where("id < ?", id)
	}
	for _, field := range []string{"decision", "slug", "user_id"} {
		if value := r.URL.Query().Get(field); value != "" {
			q = q.Where(field+" = ?", value)
		}
	}
	rows := []enterprise.PolicyAudit{}
	if err := q.Order("id DESC").Limit(limit + 1).Find(&rows).Error; err != nil {
		governanceError(w, err)
		return
	}
	next := ""
	if len(rows) > limit {
		rows = rows[:limit]
		next = strconv.FormatUint(rows[limit-1].ID, 10)
	}
	listResponse(w, rows, next)
}
func (h *Gateway) AuditSummary(w http.ResponseWriter, r *http.Request) {
	var from, to time.Time
	for k, out := range map[string]*time.Time{"from": &from, "to": &to} {
		if raw := r.URL.Query().Get(k); raw != "" {
			v, err := time.Parse(time.RFC3339, raw)
			if err != nil {
				writeEnterpriseErr(w, 400, "BAD_REQUEST", "Expected RFC3339 timestamps")
				return
			}
			*out = v.UTC()
		}
	}
	if !from.IsZero() && !to.IsZero() && !from.Before(to) {
		writeEnterpriseErr(w, 400, "BAD_REQUEST", "Invalid time range")
		return
	}
	q := h.auditQuery(r)
	if !from.IsZero() {
		q = q.Where("created_at>=?", from)
	}
	if !to.IsZero() {
		q = q.Where("created_at<?", to)
	}
	var counts []struct {
		Decision string
		N        int64
	}
	if err := q.Select("decision,COUNT(*) AS n").Group("decision").Scan(&counts).Error; err != nil {
		governanceError(w, err)
		return
	}
	total := int64(0)
	byDecision := map[string]int64{"allow": 0, "deny": 0, "approval_required": 0, "indeterminate": 0}
	for _, c := range counts {
		total += c.N
		byDecision[c.Decision] = c.N
	}
	writeEnterpriseOK(w, map[string]any{"total": total, "by_decision": byDecision})
}
