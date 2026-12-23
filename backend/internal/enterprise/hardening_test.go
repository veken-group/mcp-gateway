package enterprise

import (
	"crypto/rand"
	"encoding/base64"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDemoScopeIsOptInAndReserved(t *testing.T) {
	t.Setenv("VEKEN_MCP_BUILTIN_POLICY_ENABLED", "")
	t.Setenv("VEKEN_MCP_BUILTIN_POLICY_SLUG", "")
	c := DefaultConfig()
	if err := c.ApplyEnv(); err != nil || c.IsBuiltinPolicyEnabled() || c.PolicySlug() != BuiltinPolicySlug || !c.ReservedSlug(BuiltinPolicySlug) {
		t.Fatal("unexpected demo defaults", err)
	}
	t.Setenv("VEKEN_MCP_BUILTIN_POLICY_ENABLED", "true")
	t.Setenv("VEKEN_MCP_BUILTIN_POLICY_SLUG", "sample-handbook")
	if err := c.ApplyEnv(); err != nil || !c.IsBuiltinPolicyEnabled() || c.PolicySlug() != "sample-handbook" || !c.ReservedSlug(BuiltinPolicySlug) || !c.ReservedSlug("sample-handbook") {
		t.Fatal("unexpected demo override", err)
	}
	t.Setenv("VEKEN_MCP_BUILTIN_POLICY_SLUG", "invalid/path")
	if c.ApplyEnv() == nil {
		t.Fatal("accepted invalid slug")
	}
}

func TestMasterKeyValidation(t *testing.T) {
	for _, n := range []int{0, 15, 31, 32, 48} {
		b := make([]byte, n)
		rand.Read(b)
		if (ValidateMasterKey(base64.StdEncoding.EncodeToString(b)) == nil) != (n >= 32) {
			t.Fatal(n)
		}
	}
	if ValidateMasterKey(strings.Repeat("!", 48)) == nil {
		t.Fatal("non base64")
	}
}

func TestBoundSessionIsolation(t *testing.T) {
	p := Principal{TenantID: "a", UserID: "b", DeviceID: "c", SessionID: "d", Slug: "e"}
	w := httptest.NewRecorder()
	serveBoundSession(w, httptest.NewRequest("POST", "/", nil), p, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(sessionHeader, "sdk-id")
		w.WriteHeader(200)
	}))
	value := w.Header().Get(sessionHeader)
	if value == "" || value == "sdk-id" {
		t.Fatal("unbound session")
	}
	for _, method := range []string{"POST", "GET", "DELETE"} {
		for _, field := range []string{"same", "tenant", "user", "device", "session", "slug", "tampered"} {
			q := p
			v := value
			switch field {
			case "tenant":
				q.TenantID += "x"
			case "user":
				q.UserID += "x"
			case "device":
				q.DeviceID += "x"
			case "session":
				q.SessionID += "x"
			case "slug":
				q.Slug += "x"
			case "tampered":
				v += "x"
			}
			r := httptest.NewRequest(method, "/", nil)
			r.Header.Set(sessionHeader, v)
			w := httptest.NewRecorder()
			serveBoundSession(w, r, q, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get(sessionHeader) != "sdk-id" {
					t.Fatal("SDK handle missing")
				}
				w.WriteHeader(204)
			}))
			if field == "same" && w.Code != 204 || field != "same" && w.Code != 403 {
				t.Fatalf("%s %s %d", method, field, w.Code)
			}
		}
	}
}

func TestStrictProtocolAndExtensions(t *testing.T) {
	for _, tc := range []struct {
		method, params, name string
		want                 int
	}{
		{"tasks/get", "{}", "", 403}, {"tasks/list", "{}", "", 403}, {"tasks/cancel", "{}", "", 403}, {"resources/list", "{}", "", 403}, {"skills/get", "{}", "", 403}, {"prompts/list", "{}", "", 403},
		{"tools/list", "{}", "", 403}, {"tools/call", `{"name":"x"}`, "", 400}, {"tools/call", `{"name":"x"}`, "x", 403},
		{"prompts/get", `{"name":"x"}`, "y", 400}, {"prompts/get", `{"name":"x"}`, "x", 403},
		{"resources/read", `{"uri":"mcp://test","name":"x"}`, "x", 400}, {"resources/read", `{"uri":"mcp://test"}`, "mcp://test", 403},
		{"ping", "{}", "", 204},
	} {
		for _, version := range []string{"", model.ProtocolVersion} {
			body := `{"jsonrpc":"2.0","id":9007199254740993,"method":"` + tc.method + `","params":` + tc.params + `}`
			body = strings.Replace(body, `"params":{`, `"params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}},`, 1)
			body = strings.Replace(body, ",}", "}", 1)
			r := httptest.NewRequest("POST", "/", strings.NewReader(body))
			p := Principal{TenantID: "a", UserID: "b", DeviceID: "c", SessionID: "d", Slug: "e"}
			r = r.WithContext(WithPrincipal(r.Context(), p))
			if version != "" {
				r.Header.Set("Mcp-Method", tc.method)
				r.Header.Set("MCP-Protocol-Version", version)
			}
			if tc.name != "" {
				r.Header.Set("Mcp-Name", tc.name)
			}
			w := httptest.NewRecorder()
			VerifyMCPRequest(nil)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				if !strings.Contains(string(b), "9007199254740993") {
					t.Fatal("precision lost")
				}
				w.WriteHeader(204)
			})).ServeHTTP(w, r)
			want := tc.want
			if version == "" {
				want = 400
			}
			if w.Code != want {
				t.Fatal(tc, version, w.Code)
			}
		}
	}
}
