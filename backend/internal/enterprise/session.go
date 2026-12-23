package enterprise

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
)

func (p Principal) CompleteDataIdentity() bool {
	for _, v := range []string{p.TenantID, p.UserID, p.DeviceID, p.SessionID, p.Slug} {
		if strings.TrimSpace(v) == "" || strings.TrimSpace(v) != v {
			return false
		}
	}
	return true
}

// SDK sessions live only in this process. Authenticate their opaque handles before
// dispatch (including GET/DELETE), so a different slug cannot select a different handler.
var sessionKey = []byte(rand.Text())

func (p Principal) boundSession(id, version string) string {
	b, _ := json.Marshal([]any{p.TenantID, p.UserID, p.DeviceID, p.SessionID, p.Slug, p.AuthzVersion, version, id})
	mac := hmac.New(sha256.New, sessionKey)
	mac.Write(b)
	return version + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil)) + "." + id
}

const sessionHeader = "Mcp-Session-Id"

type sessionWriter struct {
	http.ResponseWriter
	principal Principal
	request   *http.Request
	committed bool
}

func (w *sessionWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *sessionWriter) WriteHeader(code int) {
	if !w.committed && code >= 200 {
		if id := w.Header().Get(sessionHeader); id != "" {
			w.Header().Set(sessionHeader, w.principal.boundSession(id, w.request.Header.Get("MCP-Protocol-Version")))
		}
		w.committed = true
	}
	w.ResponseWriter.WriteHeader(code)
}
func (w *sessionWriter) Write(b []byte) (int, error) {
	if !w.committed {
		w.WriteHeader(200)
	}
	return w.ResponseWriter.Write(b)
}
func (w *sessionWriter) FlushError() error {
	if !w.committed {
		w.WriteHeader(200)
	}
	return http.NewResponseController(w.ResponseWriter).Flush()
}
func (w *sessionWriter) Flush() { _ = w.FlushError() }

func serveBoundSession(w http.ResponseWriter, r *http.Request, p Principal, next http.Handler) {
	if len(r.Header.Values(sessionHeader)) > 1 {
		WriteJSON(w, 400, map[string]string{"error": "HeaderMismatch"})
		return
	}
	if !p.CompleteDataIdentity() {
		WriteJSON(w, 403, map[string]string{"error": "IncompletePrincipal"})
		return
	}
	if v := r.Header.Values(sessionHeader); len(v) == 1 {
		version, rest, _ := strings.Cut(v[0], ".")
		_, id, ok := strings.Cut(rest, ".")
		if supplied := r.Header.Get("MCP-Protocol-Version"); supplied != "" && supplied != version {
			ok = false
		}
		if !ok || id == "" || !hmac.Equal([]byte(p.boundSession(id, version)), []byte(v[0])) {
			WriteJSON(w, 403, map[string]string{"error": "SessionMismatch"})
			return
		}
		r.Header.Set(sessionHeader, id)
		r.Header.Set("MCP-Protocol-Version", version)
	}
	next.ServeHTTP(&sessionWriter{ResponseWriter: w, principal: p, request: r}, r.WithContext(WithPrincipal(r.Context(), p)))
}
