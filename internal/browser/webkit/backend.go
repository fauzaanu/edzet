// Package webkit implements the macOS Apple WKWebView browser engine backend
// for Edzet's Adaptive Browser (GitHub issue #134).
//
// On macOS with CGo (darwin && cgo), Backend hosts native WKWebView instances
// inside Wails's NSWindow using an isolated WKWebsiteDataStore (never
// defaultDataStore), enforces loopback MCP confinement and ad blocking via
// WKContentRuleList, and exposes DOM/ARIA automation, Shadow DOM annotations,
// sanitized compatibility diagnostics, cookies, downloads, and remote framing.
// On non-macOS or non-CGo builds, NewBackend returns a stub returning
// browser.ErrEngineUnavailable.
package webkit

import (
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"edzet/internal/browser"
)

const (
	// MaxEvaluateReturnBytes matches CDP's strict 64 KiB cap on Evaluate results.
	MaxEvaluateReturnBytes = 64 * 1024

	// MaxVisibleTextBytes matches CDP's strict 20 KiB cap on Snapshot text.
	MaxVisibleTextBytes = 20_000

	// Mobile/tablet Safari UAs used ONLY when ViewportSetting selects a mobile
	// or tablet preset. For desktop and responsive viewports, customUserAgent
	// MUST remain nil so Apple WebKit's native Site-Specific Quirks stay active.
	mobileSafariUserAgent = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_3 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.3 Mobile/15E148 Safari/604.1"
	tabletSafariUserAgent = "Mozilla/5.0 (iPad; CPU OS 18_3 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.3 Mobile/15E148 Safari/604.1"
)

// BackendOptions configures optional behavior for NewBackend.
type BackendOptions struct {
	// ExtraBlockedLoopbackPorts optionally supplies additional loopback ports to
	// block in the always-on WebKit security content rule list.
	ExtraBlockedLoopbackPorts []int
}

// userAgentForViewport returns the custom User-Agent string to apply for vp,
// or "" when WKWebView.customUserAgent MUST be left nil (desktop / responsive).
func userAgentForViewport(vp browser.ViewportSetting) string {
	preset := strings.ToLower(strings.TrimSpace(vp.Preset))
	preset = strings.ReplaceAll(preset, "_", "-")
	preset = strings.ReplaceAll(preset, " ", "-")

	switch preset {
	case "", "responsive", "fill", "desktop", "desktop-hd", "desktop-fhd":
		if !vp.Mobile {
			return ""
		}
		return mobileSafariUserAgent
	case "tablet", "ipad", "ipad-air", "ipad-pro":
		return tabletSafariUserAgent
	case "mobile", "iphone-se", "iphone-14", "iphone-15", "iphone-15-pro-max", "pixel-7":
		return mobileSafariUserAgent
	default:
		if vp.Mobile {
			if vp.Width >= 700 {
				return tabletSafariUserAgent
			}
			return mobileSafariUserAgent
		}
		return ""
	}
}

// refNamespaceForTab derives a short alphanumeric namespace for WebKit DOM refs
// (formatted as aria-ref=wk<ns>-<gen>-<seq>).
func refNamespaceForTab(tabID string) string {
	trimmed := strings.TrimSpace(tabID)
	if trimmed == "" {
		return "t"
	}
	var b strings.Builder
	for _, r := range trimmed {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			if b.Len() >= 10 {
				break
			}
		}
	}
	if b.Len() == 0 {
		return "t"
	}
	return b.String()
}

// normalizeWebKitStoreUUID validates and canonicalizes a WKWebsiteDataStore
// identifier UUID string. Returns "" when raw is empty or invalid (triggering
// nonPersistentDataStore in tests or ephemeral contexts).
func normalizeWebKitStoreUUID(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	parsed, err := uuid.Parse(trimmed)
	if err != nil {
		return ""
	}
	return parsed.String()
}

// extractBlockedLoopbackPorts inspects policy through its public IsBlockedOrigin
// API to discover which loopback TCP ports (or all loopback origins) are blocked
// so WebKit's always-on WKContentRuleList enforces identical loopback confinement.
func extractBlockedLoopbackPorts(policy *browser.URLPolicy, extraPorts []int) (ports []int, blockAll bool) {
	seen := make(map[int]struct{})
	for _, p := range extraPorts {
		if p >= 1 && p <= 65535 {
			seen[p] = struct{}{}
		}
	}
	if policy != nil {
		// Port 99999 cannot be registered via standard port parsing; IsBlockedOrigin
		// returns true for it only when policy.blockAllLoopback is set.
		if policy.IsBlockedOrigin(&url.URL{Scheme: "http", Host: "127.0.0.1:99999"}) {
			blockAll = true
		} else {
			probe := &url.URL{Scheme: "http"}
			for p := 1; p <= 65535; p++ {
				probe.Host = "127.0.0.1:" + strconv.Itoa(p)
				if policy.IsBlockedOrigin(probe) {
					seen[p] = struct{}{}
				}
			}
		}
	}
	if len(seen) > 0 {
		ports = make([]int, 0, len(seen))
		for p := range seen {
			ports = append(ports, p)
		}
		sort.Ints(ports)
	}
	return ports, blockAll
}

// rawCookie carries cookie fields read from WKHTTPCookieStore before RFC 6265
// filtering against a target URL.
type rawCookie struct {
	Name      string  `json:"name"`
	Value     string  `json:"value"`
	Domain    string  `json:"domain"`
	Path      string  `json:"path"`
	Secure    bool    `json:"secure"`
	HTTPOnly  bool    `json:"httpOnly"`
	ExpiresAt float64 `json:"expiresAt"` // Unix seconds; 0 means session cookie
}

// filterCookiesForURL filters raw cookies against targetURL using RFC 6265
// domain matching, path matching, Secure flag enforcement, and expiry checks.
func filterCookiesForURL(raw []rawCookie, targetURL string, now time.Time) []browser.Cookie {
	parsed, err := url.Parse(strings.TrimSpace(targetURL))
	if err != nil || parsed.Host == "" {
		return nil
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil
	}
	reqHost := strings.TrimSuffix(strings.ToLower(parsed.Hostname()), ".")
	if reqHost == "" {
		return nil
	}
	reqPath := parsed.Path
	if reqPath == "" {
		reqPath = "/"
	}
	isHTTPS := scheme == "https"
	nowSec := float64(now.Unix())

	var out []browser.Cookie
	for _, c := range raw {
		if strings.TrimSpace(c.Name) == "" {
			continue
		}
		if c.ExpiresAt > 0 && c.ExpiresAt <= nowSec {
			continue
		}
		if c.Secure && !isHTTPS {
			continue
		}
		if !cookieDomainMatches(reqHost, c.Domain) {
			continue
		}
		if !cookiePathMatches(reqPath, c.Path) {
			continue
		}
		out = append(out, browser.Cookie{
			Name:     c.Name,
			Value:    c.Value,
			Domain:   c.Domain,
			Path:     c.Path,
			Secure:   c.Secure,
			HTTPOnly: c.HTTPOnly,
		})
	}
	return out
}

func cookieDomainMatches(reqHost, cookieDomain string) bool {
	dom := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(cookieDomain)), ".")
	if dom == "" {
		return false
	}
	if strings.HasPrefix(dom, ".") {
		trimmed := strings.TrimPrefix(dom, ".")
		if trimmed == "" {
			return false
		}
		return reqHost == trimmed || strings.HasSuffix(reqHost, "."+trimmed)
	}
	return reqHost == dom
}

func cookiePathMatches(reqPath, cookiePath string) bool {
	cp := strings.TrimSpace(cookiePath)
	if cp == "" || cp == "/" {
		return true
	}
	if reqPath == cp {
		return true
	}
	if strings.HasPrefix(reqPath, cp) {
		if strings.HasSuffix(cp, "/") {
			return true
		}
		if len(reqPath) > len(cp) && reqPath[len(cp)] == '/' {
			return true
		}
	}
	return false
}
