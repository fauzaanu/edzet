package webkit

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"edzet/internal/browser"
	"edzet/internal/browser/adblock"
)

func TestCompileLoopbackSecurityRules(t *testing.T) {
	raw, err := CompileLoopbackSecurityRules([]int{54321, 54321, 18080, 0, 70000})
	if err != nil {
		t.Fatalf("CompileLoopbackSecurityRules failed: %v", err)
	}

	var rules []wkContentRule
	if err := json.Unmarshal([]byte(raw), &rules); err != nil {
		t.Fatalf("invalid JSON output: %v", err)
	}
	if len(rules) == 0 {
		t.Fatal("expected non-empty security rule list")
	}

	var filters []string
	for _, r := range rules {
		if r.Action.Type != "block" {
			t.Fatalf("expected action=block, got %q", r.Action.Type)
		}
		if r.Trigger.URLFilter == "" {
			t.Fatal("empty url-filter")
		}
		if !isASCIIPrintable(r.Trigger.URLFilter) {
			t.Fatalf("non-ASCII url-filter: %q", r.Trigger.URLFilter)
		}
		if strings.Contains(r.Trigger.URLFilter, "|") {
			t.Fatalf("url-filter must not use '|' alternation for WebKit compatibility: %q", r.Trigger.URLFilter)
		}
		filters = append(filters, r.Trigger.URLFilter)
	}
	joined := strings.Join(filters, "\n")

	for _, mustHave := range []string{
		`^file://`,
		`^wails://`,
		`^chrome://`,
		`^devtools://`,
		`:18080[/?#]`,
		`:54321[/?#]`,
		`localhost:54321[/?#]`,
		`localhost\.:54321[/?#]`,
		`\.localhost:54321[/?#]`,
		`\.localhost\.:54321[/?#]`,
		`\[::1\]:54321[/?#]`,
		`\[::\]:54321[/?#]`,
		`\[::ffff:127\.[0-9]+\.[0-9]+\.[0-9]+\]:54321[/?#]`,
		`\[::ffff:7f[0-9a-f][0-9a-f]:[0-9a-f:]+\]:54321[/?#]`,
		`0\.[0-9]+\.[0-9]+\.[0-9]+:54321[/?#]`,
	} {
		if !strings.Contains(joined, mustHave) {
			t.Errorf("expected loopback security rules to contain %q", mustHave)
		}
	}
}

func TestCompileAdBlockRulesDisabled(t *testing.T) {
	raw, err := CompileAdBlockRules(adblock.ContentBlockerSnapshot{
		Enabled:           false,
		PlainBlockDomains: []string{"doubleclick.net"},
	})
	if err != nil {
		t.Fatalf("CompileAdBlockRules failed: %v", err)
	}
	if raw != "[]" {
		t.Fatalf("expected [] when disabled, got %q", raw)
	}
}

func TestCompileAdBlockRulesAllowlistAndExceptions(t *testing.T) {
	eng := adblock.NewEngine(adblock.Options{
		Enabled:   adblock.Bool(true),
		Allowlist: []string{"https://Example.com/path", "news.example.org"},
	})
	snap := eng.SnapshotForContentBlocker()
	raw, err := CompileAdBlockRules(snap)
	if err != nil {
		t.Fatalf("CompileAdBlockRules failed: %v", err)
	}

	var rules []wkContentRule
	if err := json.Unmarshal([]byte(raw), &rules); err != nil {
		t.Fatalf("invalid adblock JSON: %v", err)
	}
	if len(rules) == 0 {
		t.Fatal("expected non-empty compiled adblock rules")
	}
	if len(rules) > maxWebKitContentRules {
		t.Fatalf("rule count %d exceeds WebKit safety cap %d", len(rules), maxWebKitContentRules)
	}

	sawUnlessAllowlist := false
	sawTrailingIgnore := false
	for _, r := range rules {
		if r.Trigger.URLFilter == "" {
			t.Fatal("empty url-filter in compiled adblock rule")
		}
		if !isASCIIPrintable(r.Trigger.URLFilter) {
			t.Fatalf("non-ASCII url-filter: %q", r.Trigger.URLFilter)
		}
		if len(r.Trigger.IfDomain) > 0 && len(r.Trigger.UnlessDomain) > 0 {
			t.Fatalf("WebKit forbids both if-domain and unless-domain in one rule: %+v", r)
		}
		if r.Action.Type == "block" && len(r.Trigger.UnlessDomain) > 0 {
			for _, d := range r.Trigger.UnlessDomain {
				if d == "*example.com" {
					sawUnlessAllowlist = true
				}
			}
		}
		if r.Action.Type == "ignore-previous-rules" && r.Trigger.URLFilter == ".*" {
			for _, d := range r.Trigger.IfDomain {
				if d == "*example.com" {
					sawTrailingIgnore = true
				}
			}
		}
	}
	if !sawUnlessAllowlist {
		t.Error("expected block rules to include allowlist host in unless-domain")
	}
	if !sawTrailingIgnore {
		t.Error("expected trailing ignore-previous-rules for allowlist hosts")
	}
}

func TestUserAgentForViewport(t *testing.T) {
	// Desktop and responsive presets MUST return "" so customUserAgent stays nil.
	for _, vp := range []browser.ViewportSetting{
		{},
		{Preset: "responsive"},
		{Preset: "desktop"},
		{Preset: "desktop-fhd", Width: 1920, Height: 1080},
	} {
		if got := userAgentForViewport(vp); got != "" {
			t.Errorf("expected empty UA (nil customUserAgent) for %+v, got %q", vp, got)
		}
	}

	if got := userAgentForViewport(browser.ViewportSetting{Preset: "mobile"}); !strings.Contains(got, "iPhone") {
		t.Errorf("expected iPhone Safari UA for mobile preset, got %q", got)
	}
	if got := userAgentForViewport(browser.ViewportSetting{Preset: "tablet"}); !strings.Contains(got, "iPad") {
		t.Errorf("expected iPad Safari UA for tablet preset, got %q", got)
	}
}

func TestExtractBlockedLoopbackPorts(t *testing.T) {
	policy := browser.NewURLPolicy("http://127.0.0.1:41234", "http://localhost:52345/mcp")
	ports, blockAll := extractBlockedLoopbackPorts(policy, []int{61111})
	if blockAll {
		t.Fatal("expected blockAll=false for port-specific loopback blocks")
	}
	want := []int{41234, 52345, 61111}
	if len(ports) != len(want) {
		t.Fatalf("got ports %v, want %v", ports, want)
	}
	for i := range want {
		if ports[i] != want[i] {
			t.Fatalf("got ports %v, want %v", ports, want)
		}
	}
}

func TestFilterCookiesForURL(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	raw := []rawCookie{
		{Name: "sid", Value: "abc", Domain: "example.com", Path: "/", Secure: true, HTTPOnly: true},
		{Name: "sub", Value: "123", Domain: ".example.com", Path: "/app", Secure: false},
		{Name: "expired", Value: "old", Domain: "example.com", Path: "/", ExpiresAt: float64(now.Unix() - 10)},
		{Name: "other", Value: "nope", Domain: "other.com", Path: "/"},
	}

	httpsCookies := filterCookiesForURL(raw, "https://example.com/app/dashboard", now)
	if len(httpsCookies) != 2 {
		t.Fatalf("expected 2 cookies for https://example.com/app/dashboard, got %+v", httpsCookies)
	}

	httpCookies := filterCookiesForURL(raw, "http://sub.example.com/app", now)
	if len(httpCookies) != 1 || httpCookies[0].Name != "sub" {
		t.Fatalf("expected only non-secure subdomain cookie for http://sub.example.com/app, got %+v", httpCookies)
	}

	wrongPath := filterCookiesForURL(raw, "http://sub.example.com/application", now)
	if len(wrongPath) != 0 {
		t.Fatalf("expected RFC 6265 path boundary rejection for /application vs /app, got %+v", wrongPath)
	}
}
