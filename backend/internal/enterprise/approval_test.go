package enterprise

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestApprovalSnapshotSafety(t *testing.T) {
	raw := []byte(`{"nested":[{"api_key":"hidden"},{"passWord":"hidden"}],"safe":"ok","value":9007199254740993}`)
	clean, bad := reviewObject(raw)
	b, err := json.Marshal(clean)
	if err != nil || !bad || strings.Contains(string(b), "hidden") || !strings.Contains(string(b), "9007199254740993") {
		t.Fatal(string(b), bad, err)
	}
	for _, raw := range []string{`{"a":1,"a":2}`, `{"a":{"x":1,"x":2}}`, `{"a":1}{}`, `{"name":"Bearer private"}`, `{"nested":[{"accessToken":"hidden"}]}`} {
		if _, bad := reviewObject([]byte(raw)); !bad {
			t.Fatal("accepted sensitive or ambiguous request", raw)
		}
	}
}

func TestTicketBindingExpiryAndRace(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "policy.db")), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	pool.SetMaxOpenConns(1)
	t.Cleanup(func() { pool.Close() })
	for range 2 {
		if err := db.AutoMigrate(&EnterpriseToolPolicy{}, &ApprovalRequest{}, &PolicyAudit{}); err != nil {
			t.Fatal(err)
		}
	}
	secret := make([]byte, 32)
	rand.Read(secret)
	s, err := NewConfiguredPolicyStore(db, BuiltinPolicySlug, base64.StdEncoding.EncodeToString(secret))
	if err != nil {
		t.Fatal(err)
	}
	p := Principal{TenantID: "tenant", DeviceID: "device", SessionID: "session", UserID: "owner", AuthzVersion: 3, Roles: []string{"employee"}, Slug: BuiltinPolicySlug}
	admin := Principal{TenantID: p.TenantID, UserID: "reviewer"}
	yes := true
	pol, err := s.UpsertPolicy(t.Context(), "reviewer", PolicyUpsertInput{Slug: p.Slug, GatewayName: "lookup_company_policy", RequiresApproval: &yes})
	if err != nil {
		t.Fatal(err)
	}
	canonical, _ := CanonicalizeJSON([]byte(`{"b":"value","a":9007199254740993}`))
	inv := ToolInvocation{VirtualMCPSlug: p.Slug, GatewayToolName: pol.GatewayName, ToolRevision: pol.ApprovedToolRevision, PolicyVersion: pol.PolicyVersion, CanonicalArgs: canonical, Action: "tools/call"}
	d, err := s.EvaluateInvocation(t.Context(), p, inv)
	if err != nil || d.ReasonCode != "APPROVAL_REQUIRED" {
		t.Fatal(d, err)
	}
	create := func() *ApprovalRequest {
		row, e := s.CreateApproval(t.Context(), p, inv, d, "")
		if e != nil {
			t.Fatal(e)
		}
		return row
	}
	expire := func(row *ApprovalRequest) {
		if err := db.Model(row).Update("expires_at", time.Now().UTC().Add(-time.Minute)).Error; err != nil {
			t.Fatal(err)
		}
	}
	expired := create()
	expire(expired)
	if _, err := s.Decide(t.Context(), admin, expired.ID, "approve", "", 1); !errors.Is(err, ErrTicketConflict) {
		t.Fatal("expired request", err)
	}
	rejected := create()
	if row, err := s.Decide(t.Context(), admin, rejected.ID, "reject", "no", 1); err != nil || row.Status != "rejected" || row.Version != 2 {
		t.Fatal("reject", err)
	}
	row := create()
	if err := db.Model(row).Update("reviewer_id", p.UserID).Error; err == nil {
		t.Fatal("missing DB self-review constraint")
	}
	if err := db.Model(row).Update("status", "invalid").Error; err == nil {
		t.Fatal("missing DB status constraint")
	}
	if _, err := s.Decide(t.Context(), admin, row.ID, "approve", "", 1); err != nil {
		t.Fatal(err)
	}
	inv.ApprovalID = row.ID
	inv.CanonicalArgs, _ = CanonicalizeJSON([]byte(`{"a":9007199254740993, "b":"value"}`))
	for _, change := range []string{"user", "device", "session", "authz", "policy", "revision", "slug", "tool", "arguments"} {
		q, attempt := p, inv
		switch change {
		case "user":
			q.UserID += "x"
		case "device":
			q.DeviceID += "x"
		case "session":
			q.SessionID += "x"
		case "authz":
			q.AuthzVersion++
		case "policy":
			attempt.PolicyVersion++
		case "revision":
			attempt.ToolRevision += "x"
		case "slug":
			attempt.VirtualMCPSlug += "x"
		case "tool":
			attempt.GatewayToolName += "x"
		case "arguments":
			attempt.CanonicalArgs = []byte("{}")
		}
		if ok, err := s.CheckApproval(t.Context(), q, attempt); err != nil || ok {
			t.Fatal("invalid binding", change, err)
		}
	}
	var wg sync.WaitGroup
	var won atomic.Int32
	for range 8 {
		wg.Go(func() {
			attempt := inv
			attempt.Record = &InvocationRecord{}
			if err := s.CommitInvocation(t.Context(), p, attempt, d); err == nil {
				won.Add(1)
			} else if !errors.Is(err, ErrTicketConflict) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	var n int64
	if err := db.Model(&PolicyAudit{}).Count(&n).Error; err != nil || n != 8 || won.Load() != 1 {
		t.Fatal("race", won.Load(), n, err)
	}
	row = create()
	if _, err := s.Decide(t.Context(), admin, row.ID, "approve", "", 1); err != nil {
		t.Fatal(err)
	}
	expire(row)
	inv.ApprovalID = row.ID
	inv.Record = &InvocationRecord{}
	if err := s.CommitInvocation(t.Context(), p, inv, d); !errors.Is(err, ErrTicketConflict) {
		t.Fatal("expired approval", err)
	}
	row = create()
	row.ArgsCiphertext[0] ^= 1
	if err := db.Model(row).Update("args_ciphertext", row.ArgsCiphertext).Error; err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Review(t.Context(), p.TenantID, row.ID); !errors.Is(err, ErrReviewUnavailable) {
		t.Fatal("tampered review accepted", err)
	}
}
