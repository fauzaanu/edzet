package browser

import (
	"errors"
	"strings"
	"testing"

	"edzet/internal/model"
)

func TestValidateNavigationURL(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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

func TestURLPolicyBlocksAllFourLoopbackBypasses(t *testing.T) {
	t.Parallel()
	policy := NewURLPolicy("http://127.0.0.1:49152/mcp")

	bypasses := []string{
		// 1. Leading-zero ports.
		"http://127.0.0.1:049152/mcp",
		"http://localhost:0049152/mcp",
		"http://[::1]:049152/mcp",
		// 2. Backslash authority confusion.
		`http://127.0.0.1:49152\@example.com/`,
		`https://example.com\foo`,
		// 3. IPv6 zone IDs and IPv4-mapped IPv6.
		"http://[::1%25lo0]:49152/mcp",
		"http://[::ffff:127.0.0.1]:49152/mcp",
		"http://[::ffff:7f00:1]:49152/mcp",
		// 4. Non-canonical IPv4 literals accepted by Chromium / WHATWG URL.
		"http://127.1:49152/mcp",
		"http://0x7f000001:49152/mcp",
		"http://2130706433:49152/mcp",
		"http://0177.0.0.1:49152/mcp",
		"http://0x7f.0.0.1:49152/mcp",
		"http://0:49152/mcp",
		"http://0.0.0.0:49152/mcp",
		"http://0.1:49152/mcp",
	}

	for _, raw := range bypasses {
		if _, err := policy.ValidateNavigationURL(raw); !errors.Is(err, ErrURLBlocked) {
			t.Fatalf("ValidateNavigationURL(%q) = %v, want ErrURLBlocked", raw, err)
		}
		if err := policy.ValidateResourceURL(raw); !errors.Is(err, ErrURLBlocked) {
			t.Fatalf("ValidateResourceURL(%q) = %v, want ErrURLBlocked", raw, err)
		}
	}

	// Unescaped %lo0 is also rejected (invalid URL in net/url) and isLoopbackHost recognizes both forms.
	if _, err := policy.ValidateNavigationURL("http://[::1%lo0]:49152/mcp"); err == nil {
		t.Fatal("expected unescaped IPv6 zone literal to be rejected")
	}
	if err := policy.ValidateResourceURL("http://[::1%lo0]:49152/mcp"); err == nil {
		t.Fatal("expected unescaped IPv6 zone resource URL to be rejected")
	}
	if !isLoopbackHost("::1%lo0") || !isLoopbackHost("::1%25lo0") {
		t.Fatal("expected isLoopbackHost to recognize ::1%lo0 and ::1%25lo0")
	}

	// Subresource ws/blob variants with bypass payloads must also be blocked.
	for _, raw := range []string{
		"ws://127.0.0.1:049152/mcp",
		"ws://127.1:49152/mcp",
		"ws://[::1%25lo0]:49152/mcp",
		`blob:http://127.0.0.1:49152\@example.com/uuid`,
		"blob:http://0x7f000001:49152/uuid",
	} {
		if err := policy.ValidateResourceURL(raw); !errors.Is(err, ErrURLBlocked) {
			t.Fatalf("ValidateResourceURL(%q) = %v, want ErrURLBlocked", raw, err)
		}
	}

	// Unescaped %lo0 is also rejected (invalid URL in net/url) and isLoopbackHost recognizes both forms.
	if _, err := policy.ValidateNavigationURL("http://[::1%lo0]:49152/mcp"); err == nil {
		t.Fatal("expected unescaped IPv6 zone literal to be rejected")
	}
	if err := policy.ValidateResourceURL("http://[::1%lo0]:49152/mcp"); err == nil {
		t.Fatal("expected unescaped IPv6 zone resource URL to be rejected")
	}
	if !isLoopbackHost("::1%lo0") || !isLoopbackHost("::1%25lo0") {
		t.Fatal("expected isLoopbackHost to recognize ::1%lo0 and ::1%25lo0")
	}
}

func TestCustomSearchURLAndBlockedSchemesNeverFallThroughToSearch(t *testing.T) {
	t.Parallel()
	policy := NewURLPolicy("http://127.0.0.1:49152/mcp")

	// Both {query} and %s placeholders expand cleanly.
	gotBraces, err := policy.NormalizeAddressInputWithCustom("dhivehi docs", SearchEngineCustom, "https://search.example.com/q?text={query}")
	if err != nil || gotBraces != "https://search.example.com/q?text=dhivehi+docs" {
		t.Fatalf("custom {query} expansion = (%q, %v)", gotBraces, err)
	}
	gotPercent, err := policy.NormalizeAddressInputWithCustom("dhivehi docs", SearchEngineCustom, "https://search.example.com/q?text=%s")
	if err != nil || gotPercent != "https://search.example.com/q?text=dhivehi+docs" {
		t.Fatalf("custom %%s expansion = (%q, %v)", gotPercent, err)
	}

	// Blocked custom search templates are rejected.
	for _, badTpl := range []string{
		"javascript:alert({query})",
		"file:///etc/{query}",
		"http://127.0.0.1:49152/search?q={query}",
		`https://example.com\?q={query}`,
	} {
		if _, err := policy.ValidateCustomSearchURL(badTpl); err == nil {
			t.Fatalf("expected ValidateCustomSearchURL(%q) to fail", badTpl)
		}
	}

	// Blocked explicit schemes (including nested :// like blob:https:// and view-source:https://)
	// must NEVER fall through to custom search.
	for _, blocked := range []string{
		"data:text/html,<script>alert(1)</script>",
		"data:text/html,https://example.com",
		"blob:https://example.com/uuid-1234",
		"vbscript:msgbox(1)",
		"view-source:https://example.com",
		"file:///etc/passwd",
		"javascript:alert(1)",
		"127.1:49152/mcp",
		"0x7f000001:49152/mcp",
	} {
		got, err := policy.NormalizeAddressInputWithCustom(blocked, SearchEngineCustom, "https://search.example.com/?q={query}")
		if !errors.Is(err, ErrURLBlocked) {
			t.Fatalf("NormalizeAddressInputWithCustom(%q) = (%q, %v), want ErrURLBlocked", blocked, got, err)
		}
	}
}

func TestValidateFaviconURL(t *testing.T) {
	t.Parallel()
	policy := NewURLPolicy("http://127.0.0.1:49152/mcp")

	for _, allowed := range []string{
		"",
		"https://example.com/favicon.ico",
		"http://cdn.example.org/icon.png",
		"data:image/png;base64,iVBORw0KGgo=",
		"data:image/x-icon;base64,AAAA",
	} {
		if _, err := policy.ValidateFaviconURL(allowed); err != nil {
			t.Fatalf("ValidateFaviconURL(%q) unexpected error: %v", allowed, err)
		}
	}

	for _, blocked := range []string{
		"http://127.0.0.1:49152/mcp",
		"http://localhost:3000/favicon.ico",
		"http://localhost./favicon.ico",
		"http://[::1]:8080/icon.png",
		"http://0.0.0.0/icon.png",
		"file:///etc/passwd",
		"javascript:alert(1)",
		"data:image/svg+xml;base64,PHN2Zz4=",
		"data:text/html,<script>alert(1)</script>",
		"blob:https://example.com/1234",
		"ws://example.com/icon",
	} {
		if got, err := policy.ValidateFaviconURL(blocked); err == nil {
			t.Fatalf("ValidateFaviconURL(%q) unexpectedly succeeded with %q", blocked, got)
		}
	}
}

func TestValidateNativeDownloadURL(t *testing.T) {
	t.Parallel()
	policy := NewURLPolicy("http://127.0.0.1:49152/mcp")

	allowed := []struct {
		url     string
		pageURL string
	}{
		{"https://faisanet.mib.com.mv/statements/export.csv", "https://faisanet.mib.com.mv/statements"},
		{"http://localhost:3000/export.csv", "http://localhost:3000/"},
		{"blob:https://faisanet.mib.com.mv/a1b2c3d4-e5f6-7890-abcd-ef1234567890", "https://faisanet.mib.com.mv/statements"},
		{"blob:http://localhost:3000/1234", "http://localhost:3000/"},
		{"data:text/csv;charset=utf-8,Date,Amount%0A2026-01-01,100", "https://faisanet.mib.com.mv/statements"},
		{"data:text/csv;base64,RGF0ZSxBbW91bnQ=", ""},
		{"data:application/pdf;base64,JVBERi0=", "about:blank"},
	}
	for _, tc := range allowed {
		if _, err := policy.ValidateNativeDownloadURL(tc.url, tc.pageURL); err != nil {
			t.Fatalf("ValidateNativeDownloadURL(%q, %q) unexpected error: %v", tc.url, tc.pageURL, err)
		}
	}

	blocked := []struct {
		url     string
		pageURL string
	}{
		{"", ""},
		{"about:blank", ""},
		{"file:///etc/passwd", "https://example.com"},
		{"javascript:alert(1)", "https://example.com"},
		{"chrome://settings", "https://example.com"},
		{"http://127.0.0.1:49152/mcp", "https://example.com"},
		{"http://localhost:49152/secret", "https://example.com"},
		{"blob:http://127.0.0.1:49152/uuid", "https://example.com"},
		{"blob:http://localhost:49152/uuid", "https://example.com"},
		{"blob:http://[::1]:49152/uuid", "https://example.com"},
		{"blob:null", "https://example.com"},
		{"blob:null/a1b2c3", "https://example.com"},
		{"blob:file:///etc/passwd", "https://example.com"},
		{"blob:javascript:alert(1)", "https://example.com"},
		{"data:text/csv", "https://example.com"},
		{"data:text/csv,a,b", "http://127.0.0.1:49152/mcp"},
		{"data:text/csv,a,b", "file:///etc/passwd"},
	}
	for _, tc := range blocked {
		if got, err := policy.ValidateNativeDownloadURL(tc.url, tc.pageURL); err == nil {
			t.Fatalf("ValidateNativeDownloadURL(%q, %q) unexpectedly succeeded with %q", tc.url, tc.pageURL, got)
		}
	}
}
