package browser

import (
	"errors"
	"strings"
	"testing"

	"edzet/internal/model"
)

func TestValidateNavigationURL(t *testing.T) {
	allowed := []struct {
		in   string
		want string
	}{
		{"https://example.com/path?a=1", "https://example.com/path?a=1"},
		{"HTTP://Example.com:8080/test", "http://Example.com:8080/test"},
		{"http://localhost:3000/app", "http://localhost:3000/app"},
		{"http://127.0.0.1:5173/", "http://127.0.0.1:5173/"},
		{"about:blank", "about:blank"},
		{"ABOUT:BLANK", "about:blank"},
	}
	for _, tc := range allowed {
		got, err := ValidateNavigationURL(tc.in)
		if err != nil {
			t.Fatalf("ValidateNavigationURL(%q) unexpected error: %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("ValidateNavigationURL(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	blocked := []string{
		"",
		"   ",
		"file:///etc/passwd",
		"chrome://settings",
		"chrome-extension://abcdef/popup.html",
		"devtools://devtools/bundled/inspector.html",
		"wails://wails.localhost:34115/",
		"javascript:alert(1)",
		"JAVASCRIPT:void(0)",
		"data:text/html,<script>alert(1)</script>",
		"blob:https://example.com/1234",
		"about:settings",
		"ftp://example.com/file",
		"https://example.com/\r\nInjected: 1",
		"https://example.com:99999/",
		"https:///missing-host",
	}
	for _, raw := range blocked {
		if got, err := ValidateNavigationURL(raw); err == nil {
			t.Fatalf("ValidateNavigationURL(%q) unexpectedly succeeded with %q", raw, got)
		}
	}
}

func TestURLPolicyBlocksMCPLoopbackOrigin(t *testing.T) {
	policy := NewURLPolicy()
	if err := policy.BlockLoopbackURL("http://127.0.0.1:49152/mcp"); err != nil {
		t.Fatalf("BlockLoopbackURL failed: %v", err)
	}

	blocked := []string{
		"http://127.0.0.1:49152/mcp",
		"http://127.0.0.1:49152/",
		"https://127.0.0.1:49152/mcp",
		"http://localhost:49152/mcp",
		"http://app.localhost:49152/",
		"http://[::1]:49152/mcp",
		"http://127.0.0.2:49152/",
		"http://0.0.0.0:49152/",
	}
	for _, raw := range blocked {
		_, err := policy.ValidateNavigationURL(raw)
		if !errors.Is(err, ErrURLBlocked) {
			t.Fatalf("ValidateNavigationURL(%q) err = %v, want ErrURLBlocked", raw, err)
		}
		if rErr := policy.ValidateResourceURL(raw); !errors.Is(rErr, ErrURLBlocked) {
			t.Fatalf("ValidateResourceURL(%q) err = %v, want ErrURLBlocked", raw, rErr)
		}
	}

	// WebSocket and blob origins targeting the blocked loopback port must also fail.
	if err := policy.ValidateResourceURL("ws://127.0.0.1:49152/mcp"); !errors.Is(err, ErrURLBlocked) {
		t.Fatalf("ValidateResourceURL ws loopback err = %v, want ErrURLBlocked", err)
	}
	if err := policy.ValidateResourceURL("blob:http://127.0.0.1:49152/some-id"); !errors.Is(err, ErrURLBlocked) {
		t.Fatalf("ValidateResourceURL blob loopback err = %v, want ErrURLBlocked", err)
	}

	// Other loopback ports remain permitted for normal local web dev.
	if _, err := policy.ValidateNavigationURL("http://localhost:3000/"); err != nil {
		t.Fatalf("expected localhost:3000 to remain allowed: %v", err)
	}
	if _, err := policy.ValidateNavigationURL("http://127.0.0.1:5173/index.html"); err != nil {
		t.Fatalf("expected 127.0.0.1:5173 to remain allowed: %v", err)
	}
	if err := policy.ValidateResourceURL("data:image/png;base64,AAAA"); err != nil {
		t.Fatalf("expected data: image subresource to be allowed: %v", err)
	}
	if err := policy.ValidateResourceURL("file:///etc/passwd"); !errors.Is(err, ErrURLBlocked) {
		t.Fatalf("expected file: subresource to be blocked, got %v", err)
	}
}

func TestNormalizeAddressInput(t *testing.T) {
	policy := NewURLPolicy("http://127.0.0.1:49152/mcp")

	cases := []struct {
		input  string
		engine SearchEngine
		want   string
	}{
		{"about:blank", SearchEngineGoogle, "about:blank"},
		{"example.com", SearchEngineGoogle, "https://example.com"},
		{"docs.edzet.com/guide?v=1", SearchEngineGoogle, "https://docs.edzet.com/guide?v=1"},
		{"localhost:3000/dashboard", SearchEngineGoogle, "http://localhost:3000/dashboard"},
		{"127.0.0.1:8080", SearchEngineGoogle, "http://127.0.0.1:8080"},
		{"dhivehi markdown editor", SearchEngineGoogle, "https://www.google.com/search?q=dhivehi+markdown+editor"},
		{"dhivehi markdown", SearchEngineDuckDuckGo, "https://duckduckgo.com/?q=dhivehi+markdown"},
		{"edzet docs", SearchEngineBing, "https://www.bing.com/search?q=edzet+docs"},
		{"cef chrome runtime", SearchEngineKagi, "https://kagi.com/search?q=cef+chrome+runtime"},
	}

	for _, tc := range cases {
		got, err := policy.NormalizeAddressInput(tc.input, tc.engine)
		if err != nil {
			t.Fatalf("NormalizeAddressInput(%q, %q) unexpected error: %v", tc.input, tc.engine, err)
		}
		if got != tc.want {
			t.Fatalf("NormalizeAddressInput(%q, %q) = %q, want %q", tc.input, tc.engine, got, tc.want)
		}
	}

	// Blocked schemes and blocked loopback addresses must be rejected, not searched.
	rejected := []string{
		"file:///etc/passwd",
		"chrome://settings",
		"devtools://devtools/bundled/inspector.html",
		"wails://wails.localhost",
		"javascript:alert(1)",
		"localhost:49152/mcp",
		"127.0.0.1:49152",
	}
	for _, raw := range rejected {
		got, err := policy.NormalizeAddressInput(raw, SearchEngineGoogle)
		if !errors.Is(err, ErrURLBlocked) {
			t.Fatalf("NormalizeAddressInput(%q) = (%q, %v), want ErrURLBlocked", raw, got, err)
		}
	}

	if _, err := policy.NormalizeAddressInput("hello", SearchEngine("unknown")); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("expected validation error for unsupported search engine, got %v", err)
	}
}

func TestRedactionHelpers(t *testing.T) {
	raw := "Authorization: Bearer super_secret_tok123\nCookie: sid=abc999; pref=dark\nhttps://alice:hunter2@example.com/api?token=xyz&ok=1"
	redacted := RedactSecrets(raw, "custom-secret-val")
	for _, leak := range []string{"super_secret_tok123", "abc999", "hunter2", "alice:hunter2"} {
		if strings.Contains(redacted, leak) {
			t.Fatalf("RedactSecrets leaked %q in %q", leak, redacted)
		}
	}

	redactedURL := RedactURL("https://user:pass@example.com/cb?code=oauth123&api_key=k999&page=2#access_token=frag999")
	for _, leak := range []string{"user:pass", "pass", "oauth123", "k999", "frag999"} {
		if strings.Contains(redactedURL, leak) {
			t.Fatalf("RedactURL leaked %q in %q", leak, redactedURL)
		}
	}
	if !strings.Contains(redactedURL, "page=2") {
		t.Fatalf("RedactURL should preserve non-sensitive query params, got %q", redactedURL)
	}
}
