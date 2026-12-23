package handler_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/veken/veken-mcp-gateway/internal/enterprise"
	"github.com/veken/veken-mcp-gateway/internal/model"
)

const demo = enterprise.BuiltinPolicySlug
const modernMeta = `"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}`

func (f *enterpriseFixture) delegate(t *testing.T, scope, user string, version int64, roles ...string) string {
	t.Helper()
	now := time.Now()
	claims := jwt.MapClaims{"iss": "veken-ai-server", "aud": []string{enterprise.EmployeeAudience}, "sub": user, "iat": now.Unix(), "exp": now.Add(time.Minute).Unix(), "workload_id": "capability-proxy", "tenant_id": "veken", "employee_no": "DEMO", "display_name": "Demo", "device_id": "device", "session_id": "session", "authz_version": version, "roles": roles, "department_ids": []string{"finance"}}
	if scope == "data" {
		claims["aud"] = []string{enterprise.DefaultDataAudience}
		claims["slug"] = demo
	} else {
		claims["scope"] = scope
	}
	tok, err := jwt.NewWithClaims(jwt.SigningMethodEdDSA, claims).SignedString(f.jwtPriv)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func (f *enterpriseFixture) api(t *testing.T, method, path, token, body string, want int) string {
	t.Helper()
	url, proof := f.dataSrv.URL+"/api/employee", f.dataProof
	if strings.HasPrefix(path, "/admin/") {
		url, proof = f.adminSrv.URL+"/api/admin/enterprise", f.adminProof
		path = strings.TrimPrefix(path, "/admin")
	}
	req, err := http.NewRequest(method, url+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Veken-Workload-Proof", proof)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != want || resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("%s %s got %d want %d: %s", method, path, resp.StatusCode, want, b)
	}
	return string(b)
}
func readRPC(t *testing.T, resp *http.Response, want int) string {
	t.Helper()
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != want {
		t.Fatalf("status %d want %d: %s", resp.StatusCode, want, raw)
	}
	return string(raw)
}

func TestModernAndLegacyFreshIdentity(t *testing.T) {
	f := newEnterpriseFixture(t)
	token := f.delegate(t, "data", "employee", 4, "employee")
	h := map[string]string{"MCP-Protocol-Version": model.ProtocolVersion, "Mcp-Method": "server/discover"}
	post := func(tok, body string, want int) string {
		return readRPC(t, f.postDataMCP(t, demo, tok, f.dataProof, h, body), want)
	}
	discover := `{"jsonrpc":"2.0","id":1,"method":"server/discover","params":{` + modernMeta + `}}`
	if b := post(token, discover, 200); !strings.Contains(b, `"supportedVersions"`) || !strings.Contains(b, `"cacheScope":"private"`) {
		t.Fatal(b)
	}
	post(token, `{"jsonrpc":"2.0","id":1,"method":"server/discover","params":{}}`, 400)
	delete(h, "Mcp-Method")
	post(token, discover, 400)
	h["Mcp-Method"] = "tools/list"
	h["Mcp-Param-Extra"] = "x"
	post(token, `{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{`+modernMeta+`}}`, 400)
	h = map[string]string{}
	res := f.postDataMCP(t, demo, token, f.dataProof, h, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"legacy","version":"1"}}}`)
	sid := res.Header.Get("Mcp-Session-Id")
	if b := readRPC(t, res, 200); sid == "" || !strings.Contains(b, "2025-11-25") {
		t.Fatal(b)
	}
	h["Mcp-Session-Id"] = sid
	post(token, `{"jsonrpc":"2.0","method":"notifications/initialized"}`, 202)
	req, _ := http.NewRequest("GET", f.dataSrv.URL+"/mcp/"+demo, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Veken-Workload-Proof", f.dataProof)
	req.Header.Set("Mcp-Session-Id", sid)
	req.Header.Set("Accept", "text/event-stream")
	resp, err := (&http.Client{Timeout: 3 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatal(resp.StatusCode)
	}
	list := `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`
	if b := post(token, list, 200); !strings.Contains(b, "lookup_company_policy") {
		t.Fatal(b)
	}
	// The signed user and version stay the same, but the current roles change.
	if b := post(f.delegate(t, "data", "employee", 4, "guest"), list, 200); strings.Contains(b, "lookup_company_policy") {
		t.Fatal("stale identity", b)
	}
	post(f.delegate(t, "data", "employee", 5, "employee"), list, 403)
	h["MCP-Protocol-Version"] = model.ProtocolVersion
	post(token, list, 403)
	h["MCP-Protocol-Version"] = "2025-11-25"
	call := `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"lookup_company_policy","arguments":{"topic":"travel"}}}`
	if b := post(token, call, 200); !strings.Contains(b, "DEMO-POL-001") {
		t.Fatal(b)
	}
	for _, key := range []string{"requestState", "inputResponses", "task"} {
		post(token, strings.Replace(call, `"arguments":`, `"`+key+`":{},"arguments":`, 1), 403)
		post(token, strings.Replace(call, `"params":`, `"`+key+`":{},"params":`, 1), 403)
		post(token, strings.Replace(call, `"arguments":`, `"_meta":{"`+key+`":{}},"arguments":`, 1), 403)
	}
}

func TestApprovalAuditSimulation(t *testing.T) {
	f := newEnterpriseFixture(t)
	admin := f.signAdminToken(t, []string{"admin"})
	emp := func(scope string) string { return f.delegate(t, scope, "employee", 2, "employee") }
	create := emp("approvals:create")
	mine := emp("approvals:read:self")
	endpoints := emp("endpoints:read")
	f.api(t, "GET", "/endpoints", mine, "", 403)
	f.api(t, "GET", "/endpoints", emp("endpoints:read approvals:create"), "", 403)
	f.api(t, "POST", "/admin/simulate", admin, `{"roles":[]}`, 400)
	f.api(t, "GET", "/endpoints", emp("data"), "", 401)
	f.api(t, "GET", "/endpoints", admin, "", 401)
	if b := f.api(t, "GET", "/endpoints?limit=1", endpoints, "", 200); !strings.Contains(b, "lookup_company_policy") || strings.Contains(b, "admin_reset_quota") || !strings.Contains(b, `"cacheScope":"private"`) {
		t.Fatal(b)
	}
	input := `{"slug":"veken-policy","gateway_name":"lookup_company_policy","arguments":{"topic":"unique-review-value"},"reason":"demo"}`
	f.api(t, "POST", "/approvals", create, input, 400)
	upsert := `{"tool_id":"veken-policy:lookup_company_policy","approved":true,"requires_approval":true,"allowed_departments":["*"]}`
	if b := f.api(t, "PUT", "/admin/policies", admin, upsert, 200); !strings.Contains(b, "approved_tool_revision") {
		t.Fatal(b)
	}
	f.api(t, "POST", "/approvals", create, strings.Replace(input, "unique-review-value", "Bearer private", 1), 400)
	createTicket := func(token string) enterprise.ApprovalRequest {
		b := f.api(t, "POST", "/approvals", token, input, 201)
		var env struct {
			Data struct{ Approval enterprise.ApprovalRequest }
		}
		if err := json.Unmarshal([]byte(b), &env); err != nil {
			t.Fatal(err)
		}
		row := env.Data.Approval
		if row.ID == "" || row.Status != "pending" || row.Version != 1 || len(row.ToolRevision) != 64 || row.ExpiresAt.Sub(row.CreatedAt) != 30*time.Minute || strings.Contains(b, "unique-review-value") {
			t.Fatal(b)
		}
		return row
	}
	ticket := createTicket(create)
	db := f.svc.Repo.DB
	var stored enterprise.ApprovalRequest
	if err := db.First(&stored, "id=?", ticket.ID).Error; err != nil || len(stored.ArgsCiphertext) < 28 || strings.Contains(string(stored.ArgsCiphertext), "unique-review-value") || len(stored.ArgsDigest) != 64 || stored.KeyID == "" {
		t.Fatal(err)
	}
	if b := f.api(t, "GET", "/approvals/mine", mine, "", 200); !strings.Contains(b, ticket.ID) || strings.Contains(b, "args_digest") {
		t.Fatal(b)
	}
	if b := f.api(t, "GET", "/approvals/mine", f.delegate(t, "approvals:read:self", "other", 2, "employee"), "", 200); strings.Contains(b, ticket.ID) {
		t.Fatal("cross user")
	}
	review := "/admin/approvals/" + ticket.ID
	if b := f.api(t, "GET", review, admin, "", 200); !strings.Contains(b, "unique-review-value") || strings.Contains(b, "ciphertext") {
		t.Fatal(b)
	}
	self := createTicket(f.delegate(t, "approvals:create", "admin-uuid-1001", 2, "employee"))
	approve := `{"decision":"approve","note":"ok","expected_version":1}`
	f.api(t, "POST", "/admin/approvals/"+self.ID+"/decision", admin, approve, 403)
	f.api(t, "POST", review+"/decision", admin, strings.Replace(approve, ":1", ":2", 1), 409)
	f.api(t, "POST", review+"/decision", admin, approve, 200)
	f.api(t, "POST", review+"/decision", admin, approve, 409)
	if b := f.api(t, "GET", "/admin/approvals?status=approved&limit=1", admin, "", 200); !strings.Contains(b, ticket.ID) || strings.Contains(b, self.ID) {
		t.Fatal(b)
	}
	if b := f.api(t, "POST", "/admin/simulate", admin, `{"roles":["employee"],"department_ids":["finance"],"slug":"veken-policy"}`, 200); !strings.Contains(b, `"decision":"approval_required"`) || !strings.Contains(b, `"decision":"deny"`) {
		t.Fatal(b)
	}
	hdr := map[string]string{"MCP-Protocol-Version": model.ProtocolVersion, "Mcp-Method": "tools/call", "Mcp-Name": "lookup_company_policy"}
	call := func(topic string, want int) string {
		body := fmt.Sprintf(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{%s,"name":"lookup_company_policy","arguments":{"topic":%q}}}`, modernMeta, topic)
		return readRPC(t, f.postDataMCP(t, demo, emp("data"), f.dataProof, hdr, body), want)
	}
	call("unique-review-value", 403)
	hdr["X-Veken-Approval-Id"] = ticket.ID
	if b := call("changed", 403); !strings.Contains(b, `"error"`) {
		t.Fatal("tampering", b)
	}
	if err := db.Exec("CREATE TRIGGER stop_audit BEFORE INSERT ON enterprise_policy_audits BEGIN SELECT RAISE(ABORT, 'unavailable'); END").Error; err != nil {
		t.Fatal(err)
	}
	if b := call("unique-review-value", 200); !strings.Contains(b, `"error"`) {
		t.Fatal("audit failed open", b)
	}
	if err := db.Exec("DROP TRIGGER stop_audit").Error; err != nil {
		t.Fatal(err)
	}
	if b := call("unique-review-value", 200); !strings.Contains(b, "DEMO-POL-001") {
		t.Fatal("dispatch", b)
	}
	if b := call("unique-review-value", 403); !strings.Contains(b, `"error"`) {
		t.Fatal("replayed", b)
	}
	if err := db.First(&stored, "id=?", ticket.ID).Error; err != nil || stored.Status != "consumed" || stored.Version != 3 || stored.ConsumedAt == nil || stored.ExpiresAt.Sub(*stored.ReviewedAt) > 11*time.Minute {
		t.Fatalf("ticket state %v %s %d", err, stored.Status, stored.Version)
	}
	if b := f.api(t, "GET", "/admin/audits?decision=allow&slug=veken-policy&user_id=employee&limit=1", admin, "", 200); !strings.Contains(b, "ALLOWED_WITH_APPROVAL") || strings.Contains(b, "unique-review-value") || strings.Contains(b, "args_digest") {
		t.Fatal(b)
	}
	if b := f.api(t, "GET", "/admin/audits/summary?from=2020-01-01T00:00:00Z&to=2099-01-01T00:00:00Z", admin, "", 200); !strings.Contains(b, `"total":5`) || !strings.Contains(b, `"deny":2`) {
		t.Fatal(b)
	}
}

func TestEmployeeCELAndSimulation(t *testing.T) {
	f := newEnterpriseFixture(t)
	admin := f.signAdminToken(t, []string{"admin"})
	token := f.delegate(t, "endpoints:read", "employee", 1, "employee")
	row := model.AccessPolicy{Name: "employee", Enabled: true, Effect: "allow", Expression: `principal.subject == "employee" && "employee" in principal.claims.roles && "finance" in principal.claims.department_ids`}
	db := f.svc.Repo.DB
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	if b := f.api(t, "GET", "/endpoints", token, "", 200); !strings.Contains(b, demo) {
		t.Fatal("CEL identity", b)
	}
	if err := db.Model(&row).Update("expression", `principal.claims.missing == "no"`).Error; err != nil {
		t.Fatal(err)
	}
	if b := f.api(t, "GET", "/endpoints", token, "", 200); strings.Contains(b, demo) {
		t.Fatal("CEL failed open", b)
	}
	if b := f.api(t, "POST", "/admin/simulate", admin, `{"roles":["employee"],"department_ids":["finance"]}`, 200); !strings.Contains(b, `"decision":"indeterminate"`) {
		t.Fatal(b)
	}
}
