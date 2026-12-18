package webkit

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"edzet/internal/browser/adblock"
)

const (
	// WebKit enforces a hard limit of 50,000 rules per WKContentRuleList.
	// Stay comfortably below that ceiling while reserving space for allowlist
	// and exception rules.
	maxWebKitContentRules = 45_000
	maxReservedExceptions = 5_000
)

type wkContentRule struct {
	Trigger wkContentTrigger `json:"trigger"`
	Action  wkContentAction  `json:"action"`
}

type wkContentTrigger struct {
	URLFilter           string   `json:"url-filter"`
	CaseSensitive       bool     `json:"url-filter-is-case-sensitive,omitempty"`
	ResourceType        []string `json:"resource-type,omitempty"`
	LoadType            []string `json:"load-type,omitempty"`
	IfDomain            []string `json:"if-domain,omitempty"`
	UnlessDomain        []string `json:"unless-domain,omitempty"`
}

type wkContentAction struct {
	Type string `json:"type"`
}

// CompileLoopbackSecurityRules builds a WebKit Content Blocker JSON rule list
// that unconditionally blocks dangerous non-web schemes (file://, wails://,
// chrome://, devtools://) and every blocked loopback port across all loopback
// host aliases (127.0.0.1, localhost, *.localhost, [::1], 0.0.0.0) in WebKit's
// Network Process.
func CompileLoopbackSecurityRules(blockedPorts []int) (string, error) {
	return CompileLoopbackSecurityRulesWithBlockAll(blockedPorts, false)
}

// CompileLoopbackSecurityRulesWithBlockAll extends CompileLoopbackSecurityRules
// to optionally block all loopback origins regardless of port when
// blockAllLoopback is true.
func CompileLoopbackSecurityRulesWithBlockAll(blockedPorts []int, blockAllLoopback bool) (string, error) {
	rules := make([]wkContentRule, 0, 8+len(blockedPorts)*10)

	// Always block sensitive internal/local schemes.
	// Note: WebKit's content blocker regex engine rejects "|" alternation,
	// so each scheme and host pattern is emitted as its own clean ASCII regex.
	blockedSchemes := []string{
		`^file://`,
		`^wails://`,
		`^chrome://`,
		`^devtools://`,
	}
	for _, pat := range blockedSchemes {
		rules = append(rules, wkContentRule{
			Trigger: wkContentTrigger{URLFilter: pat},
			Action:  wkContentAction{Type: "block"},
		})
	}

	if blockAllLoopback {
		allLoopbackPatterns := []string{
			`^[a-z]+://127\.[0-9]+\.[0-9]+\.[0-9]+[:/?#]`,
			`^[a-z]+://127\.[0-9]+\.[0-9]+\.[0-9]+$`,
			`^[a-z]+://localhost[:/?#]`,
			`^[a-z]+://localhost$`,
			`^[a-z]+://[^/?#]*\.localhost[:/?#]`,
			`^[a-z]+://[^/?#]*\.localhost$`,
			`^[a-z]+://\[::1\][:/?#]`,
			`^[a-z]+://\[::1\]$`,
			`^[a-z]+://0\.0\.0\.0[:/?#]`,
			`^[a-z]+://0\.0\.0\.0$`,
		}
		for _, pat := range allLoopbackPatterns {
			rules = append(rules, wkContentRule{
				Trigger: wkContentTrigger{URLFilter: pat},
				Action:  wkContentAction{Type: "block"},
			})
		}
	}

	// Deduplicate and sort valid ports for deterministic output.
	portSet := make(map[int]struct{}, len(blockedPorts))
	for _, p := range blockedPorts {
		if p >= 1 && p <= 65535 {
			portSet[p] = struct{}{}
		}
	}
	sortedPorts := make([]int, 0, len(portSet))
	for p := range portSet {
		sortedPorts = append(sortedPorts, p)
	}
	sort.Ints(sortedPorts)

	for _, port := range sortedPorts {
		ps := strconv.Itoa(port)
		// Match explicit :port across http/https/ws/wss with end-of-port boundary
		// (avoiding prefix collision like :808 matching :8080 and avoiding "|").
		hostPatterns := []string{
			`^[a-z]+://127\.[0-9]+\.[0-9]+\.[0-9]+:` + ps + `/`,
			`^[a-z]+://127\.[0-9]+\.[0-9]+\.[0-9]+:` + ps + `$`,
			`^[a-z]+://localhost:` + ps + `/`,
			`^[a-z]+://localhost:` + ps + `$`,
			`^[a-z]+://[^/?#]*\.localhost:` + ps + `/`,
			`^[a-z]+://[^/?#]*\.localhost:` + ps + `$`,
			`^[a-z]+://\[::1\]:` + ps + `/`,
			`^[a-z]+://\[::1\]:` + ps + `$`,
			`^[a-z]+://0\.0\.0\.0:` + ps + `/`,
			`^[a-z]+://0\.0\.0\.0:` + ps + `$`,
		}
		// Default ports 80/443 may omit the explicit :port in normalized URLs.
		if port == 80 {
			hostPatterns = append(hostPatterns,
				`^https?://127\.[0-9]+\.[0-9]+\.[0-9]+/`,
				`^https?://localhost/`,
				`^https?://[^/?#]*\.localhost/`,
				`^https?://\[::1\]/`,
				`^https?://0\.0\.0\.0/`,
			)
		} else if port == 443 {
			hostPatterns = append(hostPatterns,
				`^https://127\.[0-9]+\.[0-9]+\.[0-9]+/`,
				`^https://localhost/`,
				`^https://[^/?#]*\.localhost/`,
				`^https://\[::1\]/`,
				`^https://0\.0\.0\.0/`,
			)
		}
		for _, pat := range hostPatterns {
			rules = append(rules, wkContentRule{
				Trigger: wkContentTrigger{URLFilter: pat},
				Action:  wkContentAction{Type: "block"},
			})
		}
	}

	data, err := json.Marshal(rules)
	if err != nil {
		return "", fmt.Errorf("webkit: marshal loopback security rules: %w", err)
	}
	return string(data), nil
}

// CompileAdBlockRules translates an adblock.ContentBlockerSnapshot into a valid
// WebKit Content Blocker JSON rule list bounded safely below WebKit's 50,000-rule
// limit. When snap.Enabled is false, returns an empty JSON array "[]".
func CompileAdBlockRules(snap adblock.ContentBlockerSnapshot) (string, error) {
	if !snap.Enabled {
		return "[]", nil
	}

	allowlistDomains := normalizeContentBlockerDomains(snap.Allowlist)
	docAllowDomains := normalizeContentBlockerDomains(snap.DocAllowDomains)

	// Build exception rules first so we know how much budget to reserve.
	var exceptionRules []wkContentRule
	for _, dom := range snap.PlainAllowDomains {
		if len(exceptionRules) >= maxReservedExceptions-2 {
			break
		}
		for _, pat := range domainAnchorPatterns(dom) {
			exceptionRules = append(exceptionRules, wkContentRule{
				Trigger: wkContentTrigger{URLFilter: pat},
				Action:  wkContentAction{Type: "ignore-previous-rules"},
			})
		}
	}
	for _, r := range snap.AllowRules {
		if len(exceptionRules) >= maxReservedExceptions-2 {
			break
		}
		if compiled, ok := compileAdBlockRule(r, nil, true); ok {
			exceptionRules = append(exceptionRules, compiled...)
		}
	}
	if len(allowlistDomains) > 0 {
		exceptionRules = append(exceptionRules, wkContentRule{
			Trigger: wkContentTrigger{
				URLFilter: `.*`,
				IfDomain:  allowlistDomains,
			},
			Action: wkContentAction{Type: "ignore-previous-rules"},
		})
	}
	if len(docAllowDomains) > 0 {
		exceptionRules = append(exceptionRules, wkContentRule{
			Trigger: wkContentTrigger{
				URLFilter: `.*`,
				IfDomain:  docAllowDomains,
			},
			Action: wkContentAction{Type: "ignore-previous-rules"},
		})
	}

	blockBudget := maxWebKitContentRules - len(exceptionRules)
	if blockBudget < 0 {
		blockBudget = 0
	}

	rules := make([]wkContentRule, 0, min(maxWebKitContentRules, len(snap.PlainBlockDomains)*2+len(snap.BlockRules)+len(exceptionRules)))

	// Prioritize plain domain-anchored block rules first.
	for _, dom := range snap.PlainBlockDomains {
		pats := domainAnchorPatterns(dom)
		if len(pats) == 0 || len(rules)+len(pats) > blockBudget {
			continue
		}
		for _, pat := range pats {
			trig := wkContentTrigger{
				URLFilter: pat,
			}
			if len(allowlistDomains) > 0 {
				trig.UnlessDomain = allowlistDomains
			}
			rules = append(rules, wkContentRule{
				Trigger: trig,
				Action:  wkContentAction{Type: "block"},
			})
		}
	}

	// Next compile structured network block rules with options/patterns.
	for _, r := range snap.BlockRules {
		if len(rules) >= blockBudget {
			break
		}
		compiled, ok := compileAdBlockRule(r, allowlistDomains, false)
		if !ok || len(rules)+len(compiled) > blockBudget {
			continue
		}
		rules = append(rules, compiled...)
	}

	// Append exception and allowlist rules at the end so ignore-previous-rules
	// overrides all preceding block rules cleanly.
	rules = append(rules, exceptionRules...)

	if len(rules) > maxWebKitContentRules {
		rules = rules[:maxWebKitContentRules]
	}

	data, err := json.Marshal(rules)
	if err != nil {
		return "", fmt.Errorf("webkit: marshal adblock content rules: %w", err)
	}
	return string(data), nil
}

func compileAdBlockRule(r adblock.ContentBlockerRule, allowlistDomains []string, isException bool) ([]wkContentRule, bool) {
	patterns := buildRuleURLPatterns(r)
	if len(patterns) == 0 {
		return nil, false
	}

	ifDomains := normalizeContentBlockerDomains(r.IfDomains)
	unlessDomains := normalizeContentBlockerDomains(r.UnlessDomains)

	// WebKit forbids setting both if-domain and unless-domain in one trigger.
	if len(ifDomains) > 0 && len(unlessDomains) > 0 {
		// Prefer if-domain; exception/allowlist trailing rules handle overrides.
		unlessDomains = nil
	} else if !isException && len(ifDomains) == 0 && len(allowlistDomains) > 0 {
		unlessDomains = mergeSortedUnique(unlessDomains, allowlistDomains)
	}

	resTypes := filterWebKitResourceTypes(r.ResourceTypes)
	var loadType []string
	switch r.Party {
	case adblock.ContentBlockerPartyFirst:
		loadType = []string{"first-party"}
	case adblock.ContentBlockerPartyThird:
		loadType = []string{"third-party"}
	}

	actionType := "block"
	if isException {
		actionType = "ignore-previous-rules"
	}

	out := make([]wkContentRule, 0, len(patterns))
	for _, pat := range patterns {
		if !isASCIIPrintable(pat) || pat == "" {
			continue
		}
		trig := wkContentTrigger{
			URLFilter:     pat,
			CaseSensitive: r.MatchCase,
			ResourceType:  resTypes,
			LoadType:      loadType,
			IfDomain:      ifDomains,
			UnlessDomain:  unlessDomains,
		}
		out = append(out, wkContentRule{
			Trigger: trig,
			Action:  wkContentAction{Type: actionType},
		})
	}
	if len(out) == 0 {
		return nil, false
	}
	return out, true
}

// domainAnchorPatterns returns WebKit-compatible regex patterns matching
// `||domain^` (exact domain and any subdomain) without using "|" alternation.
func domainAnchorPatterns(domain string) []string {
	clean := normalizeASCIIHost(domain)
	if clean == "" {
		return nil
	}
	escaped := escapeWebKitRegex(clean)
	// Match https?://domain[:/?#] or https?://*.domain[:/?#]
	return []string{
		`^https?://` + escaped + `[:/?#]`,
		`^https?://[^/?#]*\.` + escaped + `[:/?#]`,
	}
}

func buildRuleURLPatterns(r adblock.ContentBlockerRule) []string {
	if r.Domain != "" {
		clean := normalizeASCIIHost(r.Domain)
		if clean == "" {
			return nil
		}
		escaped := escapeWebKitRegex(clean)
		suffix := buildSegmentsRegex(r.Segments, r.AnchorEnd)
		if suffix == "" {
			return []string{
				`^https?://` + escaped + `[:/?#]`,
				`^https?://[^/?#]*\.` + escaped + `[:/?#]`,
			}
		}
		return []string{
			`^https?://` + escaped + suffix,
			`^https?://[^/?#]*\.` + escaped + suffix,
		}
	}

	if len(r.Segments) == 0 {
		return nil
	}
	body := buildSegmentsRegex(r.Segments, r.AnchorEnd)
	if body == "" {
		return nil
	}
	if r.DomainAnchor {
		return []string{
			`^https?://` + body,
			`^https?://[^/?#]*\.` + body,
		}
	}
	if r.AnchorStart {
		return []string{`^` + body}
	}
	return []string{body}
}

func buildSegmentsRegex(segments []string, anchorEnd bool) string {
	if len(segments) == 0 {
		return ""
	}
	var b strings.Builder
	for i, seg := range segments {
		if i > 0 {
			b.WriteString(`.*`)
		}
		for j := 0; j < len(seg); j++ {
			ch := seg[j]
			if ch == '^' {
				// Adblock separator character: anything other than letter, digit, _, -, ., %
				b.WriteString(`[^a-zA-Z0-9_.%-]`)
				continue
			}
			if ch < 0x20 || ch > 0x7e {
				return ""
			}
			writeEscapedRegexChar(&b, ch)
		}
	}
	if anchorEnd {
		b.WriteByte('$')
	}
	res := b.String()
	// Avoid trivial empty or catch-all regexes from malformed patterns.
	if res == "" || res == ".*" || res == "^" || res == "$" {
		return ""
	}
	return res
}

func escapeWebKitRegex(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 8)
	for i := 0; i < len(s); i++ {
		writeEscapedRegexChar(&b, s[i])
	}
	return b.String()
}

func writeEscapedRegexChar(b *strings.Builder, ch byte) {
	switch ch {
	case '.', '+', '*', '?', '^', '$', '(', ')', '[', ']', '{', '}', '|', '\\':
		b.WriteByte('\\')
		b.WriteByte(ch)
	default:
		b.WriteByte(ch)
	}
}

func normalizeASCIIHost(raw string) string {
	h := strings.TrimSpace(strings.ToLower(raw))
	h = strings.TrimPrefix(h, "*.")
	h = strings.TrimPrefix(h, ".")
	h = strings.TrimSuffix(h, ".")
	if h == "" || len(h) > 253 {
		return ""
	}
	for i := 0; i < len(h); i++ {
		c := h[i]
		valid := (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '.' || c == '-'
		if !valid {
			return ""
		}
	}
	return h
}

func normalizeContentBlockerDomains(raw []string) []string {
	if len(raw) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, entry := range raw {
		h := normalizeASCIIHost(entry)
		if h == "" {
			continue
		}
		// Leading "*" in WebKit if-domain/unless-domain matches the domain and all subdomains.
		wkDom := "*" + h
		if _, dup := seen[wkDom]; dup {
			continue
		}
		seen[wkDom] = struct{}{}
		out = append(out, wkDom)
	}
	if len(out) == 0 {
		return nil
	}
	sort.Strings(out)
	return out
}

func mergeSortedUnique(a, b []string) []string {
	if len(a) == 0 {
		return slices.Clone(b)
	}
	if len(b) == 0 {
		return slices.Clone(a)
	}
	seen := make(map[string]struct{}, len(a)+len(b))
	out := make([]string, 0, len(a)+len(b))
	for _, s := range a {
		if _, ok := seen[s]; !ok {
			seen[s] = struct{}{}
			out = append(out, s)
		}
	}
	for _, s := range b {
		if _, ok := seen[s]; !ok {
			seen[s] = struct{}{}
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

func filterWebKitResourceTypes(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	for _, rt := range in {
		switch rt {
		case "document", "image", "style-sheet", "script", "font", "raw", "svg-document", "media", "popup", "ping":
			if !slices.Contains(out, rt) {
				out = append(out, rt)
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func isASCIIPrintable(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] > 0x7e {
			return false
		}
	}
	return true
}
