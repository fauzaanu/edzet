package adblock

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func TestNewEngineDefaultsAndStats(t *testing.T) {
	eng := NewEngine(Options{})
	if !eng.Enabled() {
		t.Fatalf("expected engine to be enabled by default")
	}

	stats := eng.Stats()
	if !stats.Enabled {
		t.Fatalf("expected Stats().Enabled == true")
	}
	if stats.DomainRuleCount < 200 {
		t.Fatalf("expected >= 200 curated domain rules, got %d", stats.DomainRuleCount)
	}
	if stats.CosmeticRuleCount < 20 {
		t.Fatalf("expected >= 20 curated cosmetic rules, got %d", stats.CosmeticRuleCount)
	}
	if stats.RuleCount < stats.DomainRuleCount+stats.CosmeticRuleCount {
		t.Fatalf("expected RuleCount (%d) >= DomainRuleCount (%d) + CosmeticRuleCount (%d)",
			stats.RuleCount, stats.DomainRuleCount, stats.CosmeticRuleCount)
	}
	if len(stats.Allowlist) != 0 {
		t.Fatalf("expected empty default allowlist, got %v", stats.Allowlist)
	}

	disabled := NewEngine(Options{Enabled: Bool(false)})
	if disabled.Enabled() {
		t.Fatalf("expected engine with Enabled=false to start disabled")
	}
	if disabled.ShouldBlock("tab-1", "https://pagead2.googlesyndication.com/pagead/js/adsbygoogle.js", "https://news.example.com/", "script") {
		t.Fatalf("disabled engine must not block requests")
	}
	if css := disabled.CosmeticCSS("https://news.example.com/"); css != "" {
		t.Fatalf("disabled engine must return empty cosmetic CSS, got %q", css)
	}
}

func TestDefaultFilterListBlocksTrackersAndPreservesLegitSites(t *testing.T) {
	eng := NewEngine(Options{})
	page := "https://news.example.com/article"

	shouldBlock := []struct {
		url string
		rt  string
	}{
		{"https://securepubads.g.doubleclick.net/tag/js/gpt.js", "script"},
		{"https://pagead2.googlesyndication.com/pagead/js/adsbygoogle.js", "script"},
		{"https://www.googleadservices.com/pagead/conversion.js", "script"},
		{"https://ib.adnxs.com/ut/v3/prebid", "xhr"},
		{"https://cdn.taboola.com/libtrc/site/loader.js", "script"},
		{"https://widgets.outbrain.com/outbrain.js", "script"},
		{"https://static.criteo.net/js/ld/publishertag.js", "script"},
		{"https://ads.pubmatic.com/AdServer/js/pwt.js", "script"},
		{"https://fastlane.rubiconproject.com/a/api/fastlane.json", "xhr"},
		{"https://rtb.openx.net/openrtb", "xhr"},
		{"https://c.amazon-adsystem.com/aax2/apstag.js", "script"},
		{"https://www.facebook.com/tr?id=12345&ev=PageView", "image"},
		{"https://sb.scorecardresearch.com/beacon.js", "script"},
		{"https://secure.quantserve.com/quant.js", "script"},
		{"https://static.hotjar.com/c/hotjar-123.js", "script"},
		{"https://api-js.mixpanel.com/track/", "xhr"},
		{"https://api.segment.io/v1/t", "xhr"},
		{"https://www.google-analytics.com/g/collect?v=2", "ping"},
	}

	for _, tc := range shouldBlock {
		if !eng.ShouldBlock("tab-default", tc.url, page, tc.rt) {
			t.Errorf("expected default list to block %s (%s)", tc.url, tc.rt)
		}
	}

	shouldAllow := []struct {
		url  string
		page string
		rt   string
	}{
		{"https://github.com/fauzaanu/edzet", page, "xhr"},
		{"https://cdn.jsdelivr.net/npm/svelte@5/index.js", page, "script"},
		{"https://fonts.googleapis.com/css2?family=Inter", page, "stylesheet"},
		{"https://fonts.gstatic.com/s/inter/v1/font.woff2", page, "font"},
		{"https://js.stripe.com/v3/", page, "script"},
		{"https://en.wikipedia.org/static/images/logo.png", "https://en.wikipedia.org/wiki/Go", "image"},
		{"https://news.example.com/assets/app.js", page, "script"},
		// First-party visit to hotjar.com itself should not break hotjar's own scripts.
		{"https://static.hotjar.com/app.js", "https://www.hotjar.com/pricing", "script"},
		// Legitimate Facebook page resources (not /tr pixel) are allowed.
		{"https://www.facebook.com/images/logo.png", "https://www.facebook.com/", "image"},
	}

	for _, tc := range shouldAllow {
		if eng.ShouldBlock("tab-allow", tc.url, tc.page, tc.rt) {
			t.Errorf("expected default list NOT to block legitimate request %s on %s (%s)", tc.url, tc.page, tc.rt)
		}
	}
}

func TestDomainAndSubdomainMatching(t *testing.T) {
	eng := NewEngine(Options{})
	eng.loadOnlyCustomRules(`
! Comment line
[Adblock Plus 2.0]
# Hosts comment
||doubleclick.net^
0.0.0.0 hosts-tracker.example.net # inline comment
127.0.0.1 multi1.example.org multi2.example.org
127.0.0.1 localhost
0.0.0.0 localhost.localdomain
`)

	page := "https://site.example.com/"
	blocked := []string{
		"https://doubleclick.net/ad.js",
		"https://ad.doubleclick.net/ad.js",
		"https://a.b.c.DOUBLECLICK.NET:8443/tag.js",
		"https://hosts-tracker.example.net/pixel.gif",
		"https://sub.hosts-tracker.example.net/pixel.gif",
		"https://multi1.example.org/a",
		"https://multi2.example.org/b",
	}
	for _, u := range blocked {
		if !eng.ShouldBlock("t1", u, page, "script") {
			t.Errorf("expected %s to be blocked", u)
		}
	}

	allowed := []string{
		"https://notdoubleclick.net/ad.js",
		"https://doubleclick.net.example.com/ad.js",
		"https://example.net/ad.js",
		"http://localhost:3000/app.js",
		"http://127.0.0.1:8080/api",
		"http://[::1]:8080/api",
		"http://app.localhost/script.js",
		"about:blank",
		"data:text/javascript,console.log(1)",
		"file:///Users/test/index.html",
		"blob:https://site.example.com/1234",
	}
	for _, u := range allowed {
		if eng.ShouldBlock("t1", u, page, "script") {
			t.Errorf("expected %s to be allowed", u)
		}
	}
}

func TestExceptionRulesTakePrecedence(t *testing.T) {
	eng := NewEngine(Options{})
	eng.loadOnlyCustomRules(`
||ads.example.com^
@@||allowed.ads.example.com^
@@||ads.example.com^$domain=trusted.example.org
@@||ads.example.com/safe-sdk.js
@@||whitelisted-site.example.com^$document
`)

	// Blocked normally
	if !eng.ShouldBlock("t1", "https://ads.example.com/ad.js", "https://news.example.org/", "script") {
		t.Fatalf("expected ads.example.com/ad.js to be blocked on news.example.org")
	}
	// Subdomain exception
	if eng.ShouldBlock("t1", "https://allowed.ads.example.com/ad.js", "https://news.example.org/", "script") {
		t.Fatalf("expected @@||allowed.ads.example.com^ exception to allow subdomain")
	}
	// Domain-scoped exception
	if eng.ShouldBlock("t1", "https://ads.example.com/ad.js", "https://sub.trusted.example.org/page", "script") {
		t.Fatalf("expected $domain=trusted.example.org exception to allow on trusted.example.org")
	}
	// Path-scoped exception
	if eng.ShouldBlock("t1", "https://ads.example.com/safe-sdk.js", "https://news.example.org/", "script") {
		t.Fatalf("expected path exception to allow safe-sdk.js")
	}
	// $document exception disables blocking and cosmetics on that page
	if eng.ShouldBlock("t1", "https://ads.example.com/ad.js", "https://whitelisted-site.example.com/home", "script") {
		t.Fatalf("expected $document exception to disable blocking on whitelisted-site.example.com")
	}
}

func TestThirdPartyAndFirstPartyOptions(t *testing.T) {
	eng := NewEngine(Options{})
	eng.loadOnlyCustomRules(`
||tracker.example.com^$third-party
||firstonly.example.org^$~third-party
||uktracker.bbc.co.uk^$third-party
`)

	// Third-party: different registrable domain => blocked
	if !eng.ShouldBlock("t1", "https://tracker.example.com/t.js", "https://other-site.net/page", "script") {
		t.Fatalf("expected third-party request to be blocked")
	}
	// First-party: same eTLD+1 (example.com) => NOT blocked by $third-party
	if eng.ShouldBlock("t1", "https://tracker.example.com/t.js", "https://www.example.com/page", "script") {
		t.Fatalf("expected same-eTLD+1 request NOT to be blocked by $third-party")
	}
	// Public suffix awareness: bbc.co.uk
	if eng.ShouldBlock("t1", "https://uktracker.bbc.co.uk/t.js", "https://news.bbc.co.uk/", "script") {
		t.Fatalf("expected same public-suffix eTLD+1 (bbc.co.uk) to be first-party")
	}
	if !eng.ShouldBlock("t1", "https://uktracker.bbc.co.uk/t.js", "https://other.co.uk/", "script") {
		t.Fatalf("expected different eTLD+1 under .co.uk to be third-party")
	}

	// $~third-party (first-party only)
	if !eng.ShouldBlock("t1", "https://firstonly.example.org/p.js", "https://www.example.org/", "script") {
		t.Fatalf("expected first-party request to be blocked by $~third-party")
	}
	if eng.ShouldBlock("t1", "https://firstonly.example.org/p.js", "https://external.net/", "script") {
		t.Fatalf("expected third-party request NOT to be blocked by $~third-party")
	}
}

func TestDomainScopingOption(t *testing.T) {
	eng := NewEngine(Options{})
	eng.loadOnlyCustomRules(`
||metrics.cdn.net^$domain=alpha.com|beta.com|~safe.alpha.com
||global-ad.net^$domain=~exempt.org
`)

	if !eng.ShouldBlock("t1", "https://metrics.cdn.net/m.js", "https://www.alpha.com/", "script") {
		t.Fatalf("expected match on alpha.com")
	}
	if !eng.ShouldBlock("t1", "https://metrics.cdn.net/m.js", "https://beta.com/page", "script") {
		t.Fatalf("expected match on beta.com")
	}
	if eng.ShouldBlock("t1", "https://metrics.cdn.net/m.js", "https://safe.alpha.com/page", "script") {
		t.Fatalf("expected negated subdomain ~safe.alpha.com to be excluded")
	}
	if eng.ShouldBlock("t1", "https://metrics.cdn.net/m.js", "https://gamma.com/page", "script") {
		t.Fatalf("expected unlisted domain gamma.com not to match")
	}

	if !eng.ShouldBlock("t1", "https://global-ad.net/a.js", "https://anywhere.com/", "script") {
		t.Fatalf("expected negated-only domain list to match other domains")
	}
	if eng.ShouldBlock("t1", "https://global-ad.net/a.js", "https://sub.exempt.org/", "script") {
		t.Fatalf("expected negated-only domain list to exclude exempt.org")
	}
}

func TestResourceTypesAndMainFrameNeverBlocked(t *testing.T) {
	eng := NewEngine(Options{})
	eng.loadOnlyCustomRules(`
||always-blocked.example.com^
||doc-rule.example.com^$document
||script-only.example.com^$script
||img-only.example.com^$image
||css-only.example.com^$stylesheet
||xhr-only.example.com^$xmlhttprequest
||subdoc-only.example.com^$subdocument
||ping-only.example.com^$ping
||beacon-only.example.com^$beacon
||media-only.example.com^$media
||font-only.example.com^$font
||no-images.example.com^$~image
`)

	page := "https://reader.example.org/"

	// Main-frame navigation must NEVER be blocked regardless of rules.
	for _, rt := range []string{"main_frame", "MAIN_FRAME", "RT_MAIN_FRAME", "document", "DOCUMENT", "navigation_preload_main_frame"} {
		if eng.ShouldBlock("t1", "https://always-blocked.example.com/", page, rt) {
			t.Errorf("main-frame resourceType %q must never be blocked", rt)
		}
		if eng.ShouldBlock("t1", "https://doc-rule.example.com/", page, rt) {
			t.Errorf("$document block rule must never block main-frame %q", rt)
		}
	}

	cases := []struct {
		url     string
		matchRT string
		missRT  string
	}{
		{"https://script-only.example.com/a.js", "script", "image"},
		{"https://script-only.example.com/a.js", "RT_SCRIPT", "stylesheet"},
		{"https://img-only.example.com/a.png", "image", "script"},
		{"https://css-only.example.com/a.css", "stylesheet", "script"},
		{"https://xhr-only.example.com/api", "xhr", "image"},
		{"https://xhr-only.example.com/api", "xmlhttprequest", "font"},
		{"https://subdoc-only.example.com/frame", "sub_frame", "script"},
		{"https://subdoc-only.example.com/frame", "subdocument", "image"},
		{"https://ping-only.example.com/p", "ping", "xhr"},
		{"https://beacon-only.example.com/b", "beacon", "script"},
		{"https://media-only.example.com/v.mp4", "media", "image"},
		{"https://font-only.example.com/f.woff2", "font", "stylesheet"},
		{"https://no-images.example.com/s.js", "script", "image"},
	}

	for _, tc := range cases {
		if !eng.ShouldBlock("t1", tc.url, page, tc.matchRT) {
			t.Errorf("expected %s with type %q to be blocked", tc.url, tc.matchRT)
		}
		if eng.ShouldBlock("t1", tc.url, page, tc.missRT) {
			t.Errorf("expected %s with type %q NOT to be blocked", tc.url, tc.missRT)
		}
	}
}

func TestPatternWildcardSeparatorAndAnchors(t *testing.T) {
	eng := NewEngine(Options{})
	eng.loadOnlyCustomRules(`
/ads/banner*.js$script
&ad_type=
||example.com/tr^
|https://exact-start.example.net/track
/pixel.gif|
/CaseOnly/Ad.js$match-case
`)

	page := "https://site.example.org/"

	if !eng.ShouldBlock("t1", "https://cdn.site.org/ads/banner_v2_300x250.js", page, "script") {
		t.Errorf("expected wildcard pattern /ads/banner*.js to match")
	}
	if eng.ShouldBlock("t1", "https://cdn.site.org/ads/banner_v2.png", page, "image") {
		t.Errorf("expected non-matching extension/type not to match")
	}
	if !eng.ShouldBlock("t1", "https://api.site.org/v1?foo=1&ad_type=display", page, "xhr") {
		t.Errorf("expected substring &ad_type= to match")
	}
	// Separator anchor '^' matches '?', '/', or EOF, but NOT 'a' (letters/digits/_-./%)
	if !eng.ShouldBlock("t1", "https://www.example.com/tr", page, "image") {
		t.Errorf("expected ||example.com/tr^ to match EOF")
	}
	if !eng.ShouldBlock("t1", "https://www.example.com/tr?id=99", page, "image") {
		t.Errorf("expected ||example.com/tr^ to match '?' separator")
	}
	if eng.ShouldBlock("t1", "https://www.example.com/translate", page, "image") {
		t.Errorf("expected ||example.com/tr^ NOT to match /translate")
	}
	// Start anchor '|'
	if !eng.ShouldBlock("t1", "https://exact-start.example.net/track/1", page, "xhr") {
		t.Errorf("expected start-anchored URL to match")
	}
	if eng.ShouldBlock("t1", "http://exact-start.example.net/track/1", page, "xhr") {
		t.Errorf("expected http:// NOT to match |https:// start anchor")
	}
	// End anchor '|'
	if !eng.ShouldBlock("t1", "https://cdn.org/a/pixel.gif", page, "image") {
		t.Errorf("expected end-anchored /pixel.gif| to match")
	}
	if eng.ShouldBlock("t1", "https://cdn.org/a/pixel.gif?v=1", page, "image") {
		t.Errorf("expected /pixel.gif| NOT to match when query follows")
	}
	// match-case
	if !eng.ShouldBlock("t1", "https://cdn.org/CaseOnly/Ad.js", page, "script") {
		t.Errorf("expected exact case to match $match-case")
	}
	if eng.ShouldBlock("t1", "https://cdn.org/caseonly/ad.js", page, "script") {
		t.Errorf("expected wrong case NOT to match $match-case")
	}
}

func TestPauseResumeAllowlistAndNormalizeHost(t *testing.T) {
	normCases := map[string]string{
		"https://Example.COM:8443/path?a=1": "example.com",
		"HTTP://Sub.Example.Com./":          "sub.example.com",
		"  example.org:8080/foo ":           "example.org",
		"//cdn.example.net/a.js":            "cdn.example.net",
		"http://[::1]:8080/test":            "::1",
		"::1":                               "::1",
		"about:blank":                       "",
		"data:text/html,<h1>x</h1>":         "",
		"file:///Users/test/a.html":         "",
		"javascript:void(0)":                "",
		"":                                  "",
	}
	for in, want := range normCases {
		if got := NormalizeHost(in); got != want {
			t.Errorf("NormalizeHost(%q) = %q, want %q", in, got, want)
		}
	}

	eng := NewEngine(Options{Allowlist: []string{"https://Initial.Example.COM:443/a"}})
	if !eng.IsSitePaused("initial.example.com") {
		t.Fatalf("expected initial allowlist site to be paused")
	}

	pausedHost := eng.PauseSite("https://News.Example.ORG:8443/article")
	if pausedHost != "news.example.org" {
		t.Fatalf("PauseSite returned %q, want %q", pausedHost, "news.example.org")
	}
	if !eng.IsSitePaused("https://news.example.org/other") {
		t.Fatalf("expected news.example.org to be paused")
	}
	if !eng.IsSitePaused("https://sub.news.example.org/") {
		t.Fatalf("expected subdomain of paused host to be paused")
	}
	if eng.ShouldBlock("t1", "https://doubleclick.net/ad.js", "https://news.example.org/article", "script") {
		t.Fatalf("expected requests on paused site not to be blocked")
	}
	if css := eng.CosmeticCSS("https://news.example.org/article"); css != "" {
		t.Fatalf("expected empty cosmetic CSS on paused site, got %q", css)
	}

	resumedHost := eng.ResumeSite("NEWS.EXAMPLE.ORG")
	if resumedHost != "news.example.org" {
		t.Fatalf("ResumeSite returned %q, want %q", resumedHost, "news.example.org")
	}
	if eng.IsSitePaused("news.example.org") {
		t.Fatalf("expected news.example.org to be resumed")
	}
	if !eng.ShouldBlock("t1", "https://doubleclick.net/ad.js", "https://news.example.org/article", "script") {
		t.Fatalf("expected blocking to resume after ResumeSite")
	}

	// SetAllowlist replaces entire allowlist and returns sorted copy.
	eng.SetAllowlist([]string{"z.example.com", "a.example.com", "A.EXAMPLE.COM:8080", "about:blank"})
	got := eng.Allowlist()
	if len(got) != 2 || got[0] != "a.example.com" || got[1] != "z.example.com" {
		t.Fatalf("unexpected Allowlist(): %v", got)
	}
	// Mutating returned slice must not affect engine state.
	got[0] = "mutated.example.com"
	if eng.Allowlist()[0] != "a.example.com" {
		t.Fatalf("Allowlist() did not return defensive copy")
	}
}

func TestPerTabCountsResetAndRemove(t *testing.T) {
	eng := NewEngine(Options{})
	page := "https://example.com/"

	if eng.BlockedCount("tab-a") != 0 {
		t.Fatalf("expected initial count 0")
	}

	// Two blocked, one allowed on tab-a; one blocked on tab-b.
	eng.ShouldBlock("tab-a", "https://doubleclick.net/a.js", page, "script")
	eng.ShouldBlock("tab-a", "https://googlesyndication.com/b.js", page, "script")
	eng.ShouldBlock("tab-a", "https://example.com/app.js", page, "script")
	eng.ShouldBlock("tab-b", "https://adnxs.com/c.js", page, "xhr")

	if got := eng.BlockedCount("tab-a"); got != 2 {
		t.Fatalf("tab-a BlockedCount = %d, want 2", got)
	}
	if got := eng.BlockedCount("tab-b"); got != 1 {
		t.Fatalf("tab-b BlockedCount = %d, want 1", got)
	}

	eng.ResetTab("tab-a")
	if got := eng.BlockedCount("tab-a"); got != 0 {
		t.Fatalf("tab-a BlockedCount after ResetTab = %d, want 0", got)
	}
	if got := eng.BlockedCount("tab-b"); got != 1 {
		t.Fatalf("tab-b BlockedCount should be unaffected, got %d", got)
	}

	eng.RemoveTab("tab-b")
	if got := eng.BlockedCount("tab-b"); got != 0 {
		t.Fatalf("tab-b BlockedCount after RemoveTab = %d, want 0", got)
	}
}

func TestCosmeticCSSAndExceptionsAndSanitization(t *testing.T) {
	eng := NewEngine(Options{})
	eng.loadOnlyCustomRules(`
##.ad-slot
###ad-banner
##.global-excepted
#@#.global-excepted
example.com##.sponsored-box
example.com##div > .child-ad
~safe.com##.promo
example.com#@#.ad-slot
! Unsafe / malicious selectors that must be rejected:
##.bad { background: red; }
##.bad</style><script>alert(1)</script>
##.bad[href="javascript:alert(1)"]
##.bad:has-text(Sponsored)
##.unbalanced[data-ad
`)

	cssExample := eng.CosmeticCSS("https://sub.example.com/article")
	if !strings.HasSuffix(cssExample, " { display: none !important; }") {
		t.Fatalf("unexpected CSS format: %q", cssExample)
	}
	if strings.Contains(cssExample, ".ad-slot") {
		t.Errorf("expected example.com#@#.ad-slot to suppress .ad-slot on sub.example.com, got %q", cssExample)
	}
	if strings.Contains(cssExample, ".global-excepted") {
		t.Errorf("expected #@#.global-excepted to suppress selector globally, got %q", cssExample)
	}
	if !strings.Contains(cssExample, "#ad-banner") {
		t.Errorf("expected generic #ad-banner in CSS, got %q", cssExample)
	}
	if !strings.Contains(cssExample, ".sponsored-box") {
		t.Errorf("expected domain-scoped .sponsored-box in CSS, got %q", cssExample)
	}
	if !strings.Contains(cssExample, "div > .child-ad") {
		t.Errorf("expected valid CSS child combinator selector in CSS, got %q", cssExample)
	}
	if !strings.Contains(cssExample, ".promo") {
		t.Errorf("expected ~safe.com##.promo to apply on example.com, got %q", cssExample)
	}
	if strings.Contains(cssExample, ".bad") || strings.Contains(cssExample, ".unbalanced") {
		t.Errorf("unsafe selectors must be filtered out, got %q", cssExample)
	}

	// On safe.com: .promo is excluded, .sponsored-box is not included, .ad-slot IS included.
	cssSafe := eng.CosmeticCSS("https://www.safe.com/")
	if strings.Contains(cssSafe, ".promo") {
		t.Errorf("expected ~safe.com##.promo NOT to apply on www.safe.com, got %q", cssSafe)
	}
	if strings.Contains(cssSafe, ".sponsored-box") {
		t.Errorf("expected example.com-scoped selector NOT to apply on safe.com, got %q", cssSafe)
	}
	if !strings.Contains(cssSafe, ".ad-slot") {
		t.Errorf("expected generic .ad-slot to apply on safe.com, got %q", cssSafe)
	}

	// Loopback and non-web URLs must return empty CSS.
	for _, u := range []string{"http://localhost:3000/", "http://127.0.0.1/", "about:blank", "file:///a.html", ""} {
		if css := eng.CosmeticCSS(u); css != "" {
			t.Errorf("expected empty CSS for %q, got %q", u, css)
		}
	}
}

func TestLoadFromDirMergesAndEnforcesSafety(t *testing.T) {
	dir := t.TempDir()
	outsideDir := t.TempDir()

	// Valid custom filter list.
	customFile := filepath.Join(dir, "10-custom.txt")
	if err := os.WriteFile(customFile, []byte("||custom-ad.example.test^\ncustom.test##.custom-banner\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Non-.txt file must be ignored.
	if err := os.WriteFile(filepath.Join(dir, "ignored.conf"), []byte("||should-not-load.test^\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Subdirectory named *.txt must be ignored.
	if err := os.Mkdir(filepath.Join(dir, "subdir.txt"), 0o700); err != nil {
		t.Fatal(err)
	}

	// Symlink escaping outside dir must be rejected safely.
	secretFile := filepath.Join(outsideDir, "outside.txt")
	if err := os.WriteFile(secretFile, []byte("||symlink-escape.test^\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secretFile, filepath.Join(dir, "20-escape.txt")); err != nil {
		t.Fatal(err)
	}

	// Oversized file (> custom test cap) must be skipped cleanly.
	oversized := filepath.Join(dir, "30-huge.txt")
	if err := os.WriteFile(oversized, []byte("||oversized-rule.test^\n"+strings.Repeat("!pad\n", 500)), 0o600); err != nil {
		t.Fatal(err)
	}

	eng := NewEngine(Options{})
	if err := eng.loadFromDirWithLimits(dir, 16, 1024, 4096); err != nil {
		t.Fatalf("loadFromDirWithLimits returned error: %v", err)
	}

	page := "https://custom.test/"
	// Built-in defaults still present.
	if !eng.ShouldBlock("t1", "https://doubleclick.net/ad.js", page, "script") {
		t.Errorf("expected built-in default rule to remain active after LoadFromDir")
	}
	// Custom rule merged.
	if !eng.ShouldBlock("t1", "https://custom-ad.example.test/x.js", page, "script") {
		t.Errorf("expected custom *.txt rule to be merged")
	}
	if !strings.Contains(eng.CosmeticCSS(page), ".custom-banner") {
		t.Errorf("expected custom cosmetic rule to be merged")
	}
	// Ignored / rejected files must not be loaded.
	if eng.ShouldBlock("t1", "https://should-not-load.test/x.js", page, "script") {
		t.Errorf("non-.txt file should not be loaded")
	}
	if eng.ShouldBlock("t1", "https://symlink-escape.test/x.js", page, "script") {
		t.Errorf("symlink escaping filter dir must not be loaded")
	}
	if eng.ShouldBlock("t1", "https://oversized-rule.test/x.js", page, "script") {
		t.Errorf("oversized filter file must be skipped")
	}

	// Missing directory returns error on LoadFromDir, but NewEngine falls back cleanly to defaults.
	missingDir := filepath.Join(dir, "does-not-exist")
	if err := eng.LoadFromDir(missingDir); err == nil {
		t.Errorf("expected LoadFromDir on missing directory to return error")
	}
	eng2 := NewEngine(Options{FiltersDir: missingDir})
	if !eng2.ShouldBlock("t1", "https://doubleclick.net/ad.js", page, "script") {
		t.Errorf("NewEngine with missing FiltersDir should still load built-in defaults")
	}
}

func TestConcurrentAccessRaceFree(t *testing.T) {
	eng := NewEngine(Options{})
	const workers = 8
	const iters = 300

	var wg sync.WaitGroup
	wg.Add(workers + 2)

	// Hot-path readers: ShouldBlock, CosmeticCSS, BlockedCount, Stats.
	for w := 0; w < workers; w++ {
		tabID := "tab-" + string(rune('a'+w))
		go func(id string) {
			defer wg.Done()
			for i := 0; i < iters; i++ {
				_ = eng.ShouldBlock(id, "https://ad.doubleclick.net/tag.js", "https://news.example.com/", "script")
				_ = eng.ShouldBlock(id, "https://cdn.example.com/app.js", "https://news.example.com/", "script")
				_ = eng.CosmeticCSS("https://news.example.com/")
				_ = eng.BlockedCount(id)
				if i%50 == 0 {
					eng.ResetTab(id)
				}
			}
			eng.RemoveTab(id)
		}(tabID)
	}

	// Concurrent state mutator: toggle enabled, pause/resume, stats.
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			eng.PauseSite("https://news.example.com")
			_ = eng.IsSitePaused("news.example.com")
			eng.ResumeSite("news.example.com")
			eng.SetEnabled(i%2 == 0)
			_ = eng.Stats()
		}
		eng.SetEnabled(true)
	}()

	// Concurrent rule table swapper.
	go func() {
		defer wg.Done()
		for i := 0; i < 20; i++ {
			eng.LoadRules("||dynamic-tracker.example.test^\nexample.com##.dyn-ad\n")
		}
	}()

	wg.Wait()
}

func TestSnapshotExportVersionAndMutations(t *testing.T) {
	eng := NewEngine(Options{Allowlist: []string{"https://Paused.Example.COM:443/page"}})
	if got := eng.Version(); got != 1 {
		t.Fatalf("initial Version() = %d, want 1", got)
	}

	var changes atomic.Int64
	eng.SetOnChange(func() {
		changes.Add(1)
	})

	snap := eng.Snapshot()
	if snap.Version != 1 || !snap.Enabled {
		t.Fatalf("unexpected initial snapshot header: version=%d enabled=%v", snap.Version, snap.Enabled)
	}
	if !slices.Equal(snap.Allowlist, []string{"paused.example.com"}) {
		t.Fatalf("unexpected snapshot allowlist: %v", snap.Allowlist)
	}
	if !slices.Contains(snap.PlainBlockDomains, "doubleclick.net") {
		t.Fatalf("expected doubleclick.net in PlainBlockDomains")
	}
	if !slices.IsSorted(snap.PlainBlockDomains) {
		t.Fatalf("PlainBlockDomains must be sorted")
	}
	if len(snap.OptBlockDomains["hotjar.com"]) == 0 {
		t.Fatalf("expected third-party opt rule for hotjar.com in OptBlockDomains")
	}
	if len(snap.PatternBlock) == 0 {
		t.Fatalf("expected pattern block rules in PatternBlock")
	}

	// JSON round-trip preserves full snapshot cleanly.
	encoded, err := json.Marshal(snap)
	if err != nil {
		t.Fatalf("json.Marshal(snap): %v", err)
	}
	var decoded CompiledSnapshot
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("json.Unmarshal(snap): %v", err)
	}
	if decoded.Version != snap.Version || decoded.Enabled != snap.Enabled ||
		len(decoded.PlainBlockDomains) != len(snap.PlainBlockDomains) ||
		len(decoded.OptBlockDomains) != len(snap.OptBlockDomains) ||
		len(decoded.PatternBlock) != len(snap.PatternBlock) {
		t.Fatalf("JSON round-trip mismatch: got %+v", decoded)
	}

	// No-op mutations must not bump version or fire onChange.
	eng.SetEnabled(true)
	eng.PauseSite("paused.example.com")
	eng.ResumeSite("not-paused.example.com")
	eng.SetAllowlist([]string{"PAUSED.EXAMPLE.COM"})
	if eng.Version() != 1 || changes.Load() != 0 {
		t.Fatalf("no-op mutations should not bump version (%d) or fire onChange (%d)", eng.Version(), changes.Load())
	}

	// Real mutations monotonically bump version and invoke onChange.
	eng.SetEnabled(false)
	if eng.Version() != 2 || eng.Snapshot().Enabled {
		t.Fatalf("SetEnabled(false) did not update version/enabled: v=%d enabled=%v", eng.Version(), eng.Snapshot().Enabled)
	}
	eng.PauseSite("news.example.org")
	if eng.Version() != 3 || !slices.Equal(eng.Snapshot().Allowlist, []string{"news.example.org", "paused.example.com"}) {
		t.Fatalf("PauseSite snapshot mismatch: v=%d allowlist=%v", eng.Version(), eng.Snapshot().Allowlist)
	}
	eng.ResumeSite("paused.example.com")
	if eng.Version() != 4 || !slices.Equal(eng.Snapshot().Allowlist, []string{"news.example.org"}) {
		t.Fatalf("ResumeSite snapshot mismatch: v=%d allowlist=%v", eng.Version(), eng.Snapshot().Allowlist)
	}
	eng.SetAllowlist([]string{"alpha.example.net"})
	if eng.Version() != 5 || !slices.Equal(eng.Snapshot().Allowlist, []string{"alpha.example.net"}) {
		t.Fatalf("SetAllowlist snapshot mismatch: v=%d allowlist=%v", eng.Version(), eng.Snapshot().Allowlist)
	}
	eng.LoadRules("||extra-ad.example.test^\n")
	if eng.Version() != 6 || !slices.Contains(eng.Snapshot().PlainBlockDomains, "extra-ad.example.test") {
		t.Fatalf("LoadRules snapshot mismatch: v=%d", eng.Version())
	}
	if changes.Load() != 5 {
		t.Fatalf("expected 5 onChange notifications, got %d", changes.Load())
	}

	// Clearing onChange stops notifications.
	eng.SetOnChange(nil)
	eng.SetEnabled(true)
	if eng.Version() != 7 || changes.Load() != 5 {
		t.Fatalf("expected cleared onChange not to fire: v=%d changes=%d", eng.Version(), changes.Load())
	}
}

func TestSnapshotExportsAllRuleVariants(t *testing.T) {
	eng := NewEngine(Options{})
	eng.loadOnlyCustomRules(`
||plain-block.example.com^
@@||plain-allow.example.com^
||opt-block.example.com/path/*.js$script,third-party,domain=news.com|~safe.news.com
||port-rule.example.com:8443/ad^
@@||opt-allow.example.com/safe.js$script
@@||doc-allow.example.com^$document
@@|https://doc-pat.example.org/allow*$document
||prefix-anchor*ad.js$image
/CaseOnly/Banner*.gif|$match-case,~third-party,~font
@@/allowed-pattern.js$xhr
`)

	snap := eng.Snapshot()
	if !slices.Equal(snap.PlainBlockDomains, []string{"plain-block.example.com"}) {
		t.Fatalf("PlainBlockDomains = %v", snap.PlainBlockDomains)
	}
	if !slices.Equal(snap.PlainAllowDomains, []string{"plain-allow.example.com"}) {
		t.Fatalf("PlainAllowDomains = %v", snap.PlainAllowDomains)
	}
	optBlock := snap.OptBlockDomains["opt-block.example.com"]
	if len(optBlock) != 1 || optBlock[0].Party != uint8(partyThird) || optBlock[0].IncludeTypes != uint16(resScript) ||
		!slices.Equal(optBlock[0].IncludeDomains, []string{"news.com"}) ||
		!slices.Equal(optBlock[0].ExcludeDomains, []string{"safe.news.com"}) {
		t.Fatalf("unexpected opt-block rule: %+v", optBlock)
	}
	portRule := snap.OptBlockDomains["port-rule.example.com"]
	if len(portRule) != 1 || !portRule[0].MatchRawAfterHost || !portRule[0].AnchorStart {
		t.Fatalf("unexpected port rule: %+v", portRule)
	}
	if len(snap.OptAllowDomains["opt-allow.example.com"]) != 1 {
		t.Fatalf("expected opt-allow rule: %+v", snap.OptAllowDomains)
	}
	if len(snap.DocAllowDomains["doc-allow.example.com"]) != 1 {
		t.Fatalf("expected doc-allow domain rule: %+v", snap.DocAllowDomains)
	}
	if len(snap.DocAllowPatterns) != 1 || !snap.DocAllowPatterns[0].AnchorStart {
		t.Fatalf("expected doc-allow pattern rule: %+v", snap.DocAllowPatterns)
	}
	if len(snap.PatternBlock) != 2 {
		t.Fatalf("expected 2 pattern block rules, got %+v", snap.PatternBlock)
	}
	if !snap.PatternBlock[0].DomainAnchor || snap.PatternBlock[0].IncludeTypes != uint16(resImage) {
		t.Fatalf("expected domainAnchor pattern block rule, got %+v", snap.PatternBlock[0])
	}
	if !snap.PatternBlock[1].MatchCase || !snap.PatternBlock[1].AnchorEnd ||
		snap.PatternBlock[1].Party != uint8(partyFirst) || snap.PatternBlock[1].ExcludeTypes != uint16(resFont) {
		t.Fatalf("unexpected case/end/party pattern block rule: %+v", snap.PatternBlock[1])
	}
	if len(snap.PatternAllow) != 1 || snap.PatternAllow[0].IncludeTypes != uint16(resXHR) {
		t.Fatalf("unexpected pattern allow rule: %+v", snap.PatternAllow)
	}
}

func TestRecordBlockedTelemetry(t *testing.T) {
	eng := NewEngine(Options{})
	eng.RecordBlocked("", 5)
	eng.RecordBlocked("tab-1", 0)
	eng.RecordBlocked("tab-1", -3)
	if got := eng.BlockedCount("tab-1"); got != 0 {
		t.Fatalf("expected 0 for ignored RecordBlocked calls, got %d", got)
	}

	eng.RecordBlocked("tab-1", 4)
	eng.RecordBlocked("tab-1", 7)
	eng.RecordBlocked("tab-2", 3)
	if got := eng.BlockedCount("tab-1"); got != 11 {
		t.Fatalf("tab-1 BlockedCount = %d, want 11", got)
	}
	if got := eng.BlockedCount("tab-2"); got != 3 {
		t.Fatalf("tab-2 BlockedCount = %d, want 3", got)
	}

	eng.ResetTab("tab-1")
	if got := eng.BlockedCount("tab-1"); got != 0 {
		t.Fatalf("tab-1 after ResetTab = %d, want 0", got)
	}
	eng.RemoveTab("tab-2")
	if got := eng.BlockedCount("tab-2"); got != 0 {
		t.Fatalf("tab-2 after RemoveTab = %d, want 0", got)
	}
}

func TestCrossLanguageElectronParity(t *testing.T) {
	nodePath, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	adblockModule := filepath.Join("..", "..", "..", "electron", "dist", "adblock.js")
	absModule, err := filepath.Abs(adblockModule)
	if err != nil {
		t.Skip("cannot resolve electron/dist/adblock.js")
	}
	if _, err := os.Stat(absModule); err != nil {
		t.Skipf("electron/dist/adblock.js not built yet: %v", err)
	}

	type parityCase struct {
		Req       string `json:"req"`
		Page      string `json:"page"`
		RT        string `json:"rt"`
		GoBlocked bool   `json:"goBlocked"`
	}
	type paritySuite struct {
		Name     string           `json:"name"`
		Snapshot CompiledSnapshot `json:"snapshot"`
		Cases    []parityCase     `json:"cases"`
	}

	defEng := NewEngine(Options{Allowlist: []string{"paused-news.example.com"}})
	defCases := []parityCase{
		{Req: "https://securepubads.g.doubleclick.net/tag/js/gpt.js", Page: "https://news.example.com/article", RT: "script"},
		{Req: "https://pagead2.googlesyndication.com/pagead/js/adsbygoogle.js", Page: "https://news.example.com/article", RT: "script"},
		{Req: "https://www.googleadservices.com/pagead/conversion.js", Page: "https://news.example.com/article", RT: "script"},
		{Req: "https://ib.adnxs.com/ut/v3/prebid", Page: "https://news.example.com/article", RT: "xhr"},
		{Req: "https://cdn.taboola.com/libtrc/site/loader.js", Page: "https://news.example.com/article", RT: "script"},
		{Req: "https://widgets.outbrain.com/outbrain.js", Page: "https://news.example.com/article", RT: "script"},
		{Req: "https://static.criteo.net/js/ld/publishertag.js", Page: "https://news.example.com/article", RT: "script"},
		{Req: "https://www.facebook.com/tr?id=12345&ev=PageView", Page: "https://news.example.com/article", RT: "image"},
		{Req: "https://www.facebook.com/images/logo.png", Page: "https://www.facebook.com/", RT: "image"},
		{Req: "https://static.hotjar.com/c/hotjar-123.js", Page: "https://news.example.com/article", RT: "script"},
		{Req: "https://static.hotjar.com/app.js", Page: "https://www.hotjar.com/pricing", RT: "script"},
		{Req: "https://www.google-analytics.com/g/collect?v=2", Page: "https://news.example.com/article", RT: "ping"},
		{Req: "https://www.google.com/pagead/js/foo.js", Page: "https://news.example.com/article", RT: "script"},
		{Req: "https://www.youtube.com/api/stats/ads?foo=1", Page: "https://www.youtube.com/watch?v=1", RT: "xhr"},
		{Req: "https://cdn.example.com/gpt/pubads_impl_2026.js", Page: "https://news.example.com/article", RT: "script"},
		{Req: "https://cdn.other.net/prebid.js", Page: "https://news.example.com/article", RT: "script"},
		{Req: "https://news.example.com/prebid.js", Page: "https://news.example.com/article", RT: "script"},
		{Req: "https://github.com/fauzaanu/edzet", Page: "https://news.example.com/article", RT: "xhr"},
		{Req: "https://cdn.jsdelivr.net/npm/svelte@5/index.js", Page: "https://news.example.com/article", RT: "script"},
		{Req: "https://fonts.googleapis.com/css2?family=Inter", Page: "https://news.example.com/article", RT: "stylesheet"},
		{Req: "https://securepubads.g.doubleclick.net/tag/js/gpt.js", Page: "https://sub.paused-news.example.com/story", RT: "script"},
		{Req: "https://securepubads.g.doubleclick.net/tag/js/gpt.js", Page: "https://news.example.com/article", RT: "main_frame"},
		{Req: "http://127.0.0.1:8080/doubleclick.net/ad.js", Page: "https://news.example.com/article", RT: "script"},
		{Req: "about:blank", Page: "https://news.example.com/article", RT: "script"},
	}
	for i := range defCases {
		defCases[i].GoBlocked = defEng.ShouldBlock("t", defCases[i].Req, defCases[i].Page, defCases[i].RT)
	}

	customEng := NewEngine(Options{})
	customEng.loadOnlyCustomRules(`
||ads.example.com^
@@||allowed.ads.example.com^
@@||ads.example.com^$domain=trusted.example.org
@@||ads.example.com/safe-sdk.js
@@||whitelisted-site.example.com^$document
||tracker.bbc.co.uk^$third-party
||tracker.news.com.mv^$third-party
||firstonly.example.org^$~third-party
||metrics.cdn.net^$domain=alpha.com|beta.com|~safe.alpha.com
||port-ad.example.com:8443/ad^
||prefix-ad*banner.js$script
|https://exact-start.example.net/track
/pixel.gif|
/CaseOnly/Ad.js$match-case
||no-img.example.com^$~image
`)
	customCases := []parityCase{
		{Req: "https://ads.example.com/ad.js", Page: "https://news.example.org/", RT: "script"},
		{Req: "https://allowed.ads.example.com/ad.js", Page: "https://news.example.org/", RT: "script"},
		{Req: "https://ads.example.com/ad.js", Page: "https://sub.trusted.example.org/p", RT: "script"},
		{Req: "https://ads.example.com/safe-sdk.js", Page: "https://news.example.org/", RT: "script"},
		{Req: "https://ads.example.com/ad.js", Page: "https://whitelisted-site.example.com/home", RT: "script"},
		{Req: "https://tracker.bbc.co.uk/t.js", Page: "https://news.bbc.co.uk/", RT: "script"},
		{Req: "https://tracker.bbc.co.uk/t.js", Page: "https://other.co.uk/", RT: "script"},
		{Req: "https://tracker.news.com.mv/t.js", Page: "https://www.news.com.mv/", RT: "script"},
		{Req: "https://tracker.news.com.mv/t.js", Page: "https://other.com.mv/", RT: "script"},
		{Req: "https://firstonly.example.org/p.js", Page: "https://www.example.org/", RT: "script"},
		{Req: "https://firstonly.example.org/p.js", Page: "https://external.net/", RT: "script"},
		{Req: "https://metrics.cdn.net/m.js", Page: "https://www.alpha.com/", RT: "script"},
		{Req: "https://metrics.cdn.net/m.js", Page: "https://safe.alpha.com/", RT: "script"},
		{Req: "https://metrics.cdn.net/m.js", Page: "https://gamma.com/", RT: "script"},
		{Req: "https://port-ad.example.com:8443/ad?x=1", Page: "https://news.example.org/", RT: "script"},
		{Req: "https://port-ad.example.com:9443/ad?x=1", Page: "https://news.example.org/", RT: "script"},
		{Req: "https://sub.prefix-ads.example.net/banner.js", Page: "https://news.example.org/", RT: "script"},
		{Req: "https://exact-start.example.net/track/1", Page: "https://news.example.org/", RT: "xhr"},
		{Req: "http://exact-start.example.net/track/1", Page: "https://news.example.org/", RT: "xhr"},
		{Req: "https://cdn.org/a/pixel.gif", Page: "https://news.example.org/", RT: "image"},
		{Req: "https://cdn.org/a/pixel.gif?v=1", Page: "https://news.example.org/", RT: "image"},
		{Req: "https://cdn.org/CaseOnly/Ad.js", Page: "https://news.example.org/", RT: "script"},
		{Req: "https://cdn.org/caseonly/ad.js", Page: "https://news.example.org/", RT: "script"},
		{Req: "https://no-img.example.com/a.js", Page: "https://news.example.org/", RT: "script"},
		{Req: "https://no-img.example.com/a.png", Page: "https://news.example.org/", RT: "image"},
	}
	for i := range customCases {
		customCases[i].GoBlocked = customEng.ShouldBlock("t", customCases[i].Req, customCases[i].Page, customCases[i].RT)
	}

	payload, err := json.Marshal([]paritySuite{
		{Name: "default", Snapshot: defEng.Snapshot(), Cases: defCases},
		{Name: "custom", Snapshot: customEng.Snapshot(), Cases: customCases},
	})
	if err != nil {
		t.Fatalf("marshal parity payload: %v", err)
	}

	jsScript := `
const fs = require("fs");
const { AdBlockMatcher } = require(process.argv[1]);
const suites = JSON.parse(fs.readFileSync(0, "utf8"));
const mismatches = [];
let total = 0;
for (const s of suites) {
  const m = new AdBlockMatcher();
  m.applySnapshot(s.snapshot);
  for (const c of s.cases) {
    total++;
    const jsBlocked = m.shouldBlock(c.req, c.page, c.rt);
    if (jsBlocked !== c.goBlocked) {
      mismatches.push({ suite: s.name, ...c, jsBlocked });
    }
  }
}
if (mismatches.length > 0) {
  console.error(JSON.stringify(mismatches, null, 2));
  process.exit(1);
}
console.log("parity_ok:" + total);
`
	cmd := exec.Command(nodePath, "-e", jsScript, absModule)
	cmd.Stdin = bytes.NewReader(payload)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Go<->Electron parity mismatch: %v\n%s", err, string(out))
	}
	if !strings.Contains(string(out), "parity_ok:") {
		t.Fatalf("unexpected parity output: %s", string(out))
	}
}
