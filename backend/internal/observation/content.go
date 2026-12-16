package observation

import (
	"encoding/json"
	"regexp"
	"strings"
	"unicode/utf8"
)

var (
	bearerSecretPattern = regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/-]{8,}=*`)
	skSecretPattern     = regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{16,}\b`)
	akiaSecretPattern   = regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`)
	pemSecretPattern    = regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*?-----END [A-Z ]*PRIVATE KEY-----`)
)

func redactSecrets(value string) string {
	value = pemSecretPattern.ReplaceAllString(value, "[REDACTED]")
	value = bearerSecretPattern.ReplaceAllString(value, "Bearer [REDACTED]")
	value = skSecretPattern.ReplaceAllString(value, "[REDACTED]")
	value = akiaSecretPattern.ReplaceAllString(value, "[REDACTED]")
	return value
}

func bounded(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	value = value[:limit]
	for !utf8.ValidString(value) {
		value = value[:len(value)-1]
	}
	return value
}
func capture(value any, limit int) (string, bool) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", false
	}
	var parsed any
	if json.Unmarshal(raw, &parsed) != nil {
		return "", false
	}
	var clean func(any) any
	clean = func(v any) any {
		switch x := v.(type) {
		case map[string]any:
			for k, v := range x {
				key := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(k, "-", ""), "_", ""))
				sensitive := strings.Contains(key, "password") || strings.Contains(key, "secret") || strings.Contains(key, "token") || strings.Contains(key, "authorization") || strings.Contains(key, "apikey") || key == "cookie" || key == "setcookie"
				if sensitive || k == "_meta" {
					x[k] = "[REDACTED]"
				} else if k == "blob" || ((x["type"] == "image" || x["type"] == "audio") && k == "data") {
					x[k] = "[BINARY OMITTED]"
				} else {
					x[k] = clean(v)
				}
			}
			return x
		case []any:
			for i, v := range x {
				x[i] = clean(v)
			}
			return x
		case string:
			return redactSecrets(x)
		default:
			return v
		}
	}
	raw, err = json.Marshal(clean(parsed))
	if err != nil {
		return "", false
	}
	return bounded(string(raw), limit), len(raw) > limit
}
