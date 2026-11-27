package ai

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"strings"
	"unicode/utf8"
)

func NewToken() string {
	var token [32]byte
	_, _ = rand.Read(token[:])
	return hex.EncodeToString(token[:])
}

var bearer = regexp.MustCompile(`(?i)\bbearer[ \t]+[a-z0-9._~+/-]+=*`)
var secretField = regexp.MustCompile(`(?i)(token|secret|password|passphrase|authorization|credential|apikey|privatekey|cookie|database64)`)
var inlineSecret = regexp.MustCompile(`(?i)(["']?[\w_-]*(?:token|secret|password|authorization|credential|api[_-]?key|private[_-]?key|cookie)["']?\s*[:=]\s*)(?:"[^"]*"|'[^']*'|[^,\s}\]]+)`)

func TextRedactor(secrets ...string) func(string) string {
	return func(s string) string {
		for _, secret := range secrets {
			if secret != "" {
				s = strings.ReplaceAll(s, secret, "[redacted]")
			}
		}
		return inlineSecret.ReplaceAllString(bearer.ReplaceAllString(s, "Bearer [redacted]"), "${1}[redacted]")
	}
}

func RedactArguments(raw json.RawMessage, redact func(string) string) string {
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return "{}"
	}
	var walk func(any) any
	walk = func(v any) any {
		switch x := v.(type) {
		case map[string]any:
			clean := make(map[string]any, len(x))
			for key, item := range x {
				name := strings.NewReplacer("_", "", "-", "").Replace(key)
				if secretField.MatchString(name) {
					clean[redact(key)] = "[redacted]"
				} else {
					clean[redact(key)] = walk(item)
				}
			}
			return clean
		case []any:
			for i, item := range x {
				x[i] = walk(item)
			}
		case string:
			return redact(x)
		}
		return v
	}
	formatted, err := json.MarshalIndent(walk(value), "", "  ")
	if err != nil {
		return "{}"
	}
	if len(formatted) > 8192 {
		return `{"notice":"Arguments exceeded the display limit"}`
	}
	return string(formatted)
}

func bounded(s string, max int) string {
	if len(s) <= max {
		return s
	}
	for !utf8.RuneStart(s[max]) {
		max--
	}
	return s[:max]
}
