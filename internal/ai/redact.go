package ai

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"sort"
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
var inlineSecret = regexp.MustCompile(`(?i)(["']?[\w_-]*(?:token|secret|password|authorization|credential|api[_-]?key|private[_-]?key|cookie)["']?\s*[:=]\s*)(?:"[^"]*"|'[^']*'|\[redacted\]|[^,\s}\]]+)`)
var fieldKeyCleaner = strings.NewReplacer("_", "", "-", "")

var errDisplayLimit = errors.New("display limit exceeded")

const redactDisplayLimit = 8192

func TextRedactor(secrets ...string) func(string) string {
	var kept []string
	for _, secret := range secrets {
		if secret == "" || slices.Contains(kept, secret) {
			continue
		}
		kept = append(kept, secret)
	}
	var replacer *strings.Replacer
	if len(kept) > 0 {
		sort.SliceStable(kept, func(i, j int) bool { return len(kept[i]) > len(kept[j]) })
		pairs := make([]string, 0, len(kept)*2)
		for _, secret := range kept {
			pairs = append(pairs, secret, "[redacted]")
		}
		replacer = strings.NewReplacer(pairs...)
	}
	return func(s string) string {
		if s == "" {
			return s
		}
		if replacer != nil {
			s = replacer.Replace(s)
		}
		return inlineSecret.ReplaceAllString(bearer.ReplaceAllString(s, "Bearer [redacted]"), "${1}[redacted]")
	}
}

func RedactArguments(raw json.RawMessage, redact func(string) string) string {
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return "{}"
	}
	est := 0
	var walk func(any) (any, error)
	walk = func(v any) (any, error) {
		switch x := v.(type) {
		case map[string]any:
			clean := make(map[string]any, len(x))
			est += 4
			for key, item := range x {
				name := fieldKeyCleaner.Replace(key)
				if secretField.MatchString(name) {
					rKey := redact(key)
					clean[rKey] = "[redacted]"
					est += len(rKey) + 18
					if est > redactDisplayLimit {
						return nil, errDisplayLimit
					}
					continue
				}
				rKey := redact(key)
				est += len(rKey) + 6
				if est > redactDisplayLimit {
					return nil, errDisplayLimit
				}
				val, err := walk(item)
				if err != nil {
					return nil, err
				}
				clean[rKey] = val
			}
			return clean, nil
		case []any:
			est += 4
			for i, item := range x {
				val, err := walk(item)
				if err != nil {
					return nil, err
				}
				x[i] = val
			}
			return x, nil
		case string:
			// A non-secret string already larger than the 8 KiB display cap
			// cannot fit in formatted JSON (even if secrets inside shorten it
			// slightly, skip scanning 200 KiB document bodies).
			if len(x) > redactDisplayLimit {
				return nil, errDisplayLimit
			}
			out := redact(x)
			est += len(out) + 4
			if est > redactDisplayLimit {
				return nil, errDisplayLimit
			}
			return out, nil
		default:
			est += 8
			if est > redactDisplayLimit {
				return nil, errDisplayLimit
			}
			return v, nil
		}
	}
	walked, err := walk(value)
	if errors.Is(err, errDisplayLimit) {
		return `{"notice":"Arguments exceeded the display limit"}`
	}
	formatted, err := json.MarshalIndent(walked, "", "  ")
	if err != nil {
		return "{}"
	}
	if len(formatted) > redactDisplayLimit {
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
