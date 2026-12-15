package browser

import (
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"edzet/internal/model"
)

// blockedSchemes are explicitly refused for browser and AI navigation.
var blockedSchemes = map[string]struct{}{
	"file":             {},
	"chrome":           {},
	"chrome-extension": {},
	"devtools":         {},
	"wails":            {},
	"javascript":       {},
	"data":             {},
	"blob":             {},
	"vbscript":         {},
	"view-source":      {},
	"filesystem":       {},
	"ftp":              {},
	"ws":               {},
	"wss":              {},
}

// URLPolicy enforces navigation and subresource URL confinement, including
// unconditionally blocking Edzet's own MCP loopback origin.
type URLPolicy struct {
	mu               sync.RWMutex
	blockedLoopPorts map[string]struct{}
	blockedHosts     map[string]struct{}
	blockAllLoopback bool
}

// NewURLPolicy creates a URLPolicy and registers any initial loopback URLs to
// block (such as Edzet's local MCP HTTP endpoint).
func NewURLPolicy(blockedLoopbackURLs ...string) *URLPolicy {
	p := &URLPolicy{
		blockedLoopPorts: make(map[string]struct{}),
		blockedHosts:     make(map[string]struct{}),
	}
	for _, raw := range blockedLoopbackURLs {
		_ = p.BlockLoopbackURL(raw)
	}
	return p
}

// BlockLoopbackURL unconditionally blocks Edzet's MCP loopback origin (or any
// specified loopback origin) across all loopback aliases (127.0.0.0/8,
// localhost, *.localhost, ::1, 0.0.0.0, ::) on that port.
func (p *URLPolicy) BlockLoopbackURL(rawURL string) error {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return NewError(model.ErrValidation, "loopback URL cannot be empty")
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Host == "" {
		return NewError(model.ErrValidation, "invalid loopback URL")
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "" {
		return NewError(model.ErrValidation, "invalid loopback URL host")
	}
	port := normalizedPort(parsed)

	p.mu.Lock()
	defer p.mu.Unlock()
	if isLoopbackHost(host) {
		if port == "" {
			p.blockAllLoopback = true
		} else {
			p.blockedLoopPorts[port] = struct{}{}
		}
		return nil
	}
	// If a caller passes a non-loopback host, still block its exact host:port.
	if port != "" {
		p.blockedHosts[net.JoinHostPort(host, port)] = struct{}{}
	} else {
		p.blockedHosts[host] = struct{}{}
	}
	return nil
}

// IsBlockedOrigin reports whether parsed targets a blocked loopback or host
// origin registered with BlockLoopbackURL.
func (p *URLPolicy) IsBlockedOrigin(parsed *url.URL) bool {
	if p == nil || parsed == nil {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	port := normalizedPort(parsed)

	p.mu.RLock()
	defer p.mu.RUnlock()

	if isLoopbackHost(host) {
		if p.blockAllLoopback {
			return true
		}
		if _, ok := p.blockedLoopPorts[port]; ok {
			return true
		}
	}
	if _, ok := p.blockedHosts[host]; ok {
		return true
	}
	if port != "" {
		if _, ok := p.blockedHosts[net.JoinHostPort(host, port)]; ok {
			return true
		}
	}
	return false
}

// ValidateNavigationURL verifies that rawURL is safe for browser or AI
// navigation: only http://, https://, and about:blank are allowed, and any
// blocked loopback origin is unconditionally refused.
func (p *URLPolicy) ValidateNavigationURL(rawURL string) (string, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return "", NewError(model.ErrValidation, "URL cannot be empty")
	}
	if strings.ContainsAny(trimmed, "\r\n\x00") {
		return "", NewError(ErrURLBlocked, "URL contains control characters")
	}
	if strings.EqualFold(trimmed, "about:blank") {
		return "about:blank", nil
	}

	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", NewError(model.ErrValidation, "invalid URL")
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme == "" {
		return "", NewError(ErrURLBlocked, "URL must include http:// or https://")
	}
	if _, blocked := blockedSchemes[scheme]; blocked {
		return "", NewError(ErrURLBlocked, fmt.Sprintf("URL scheme %q is blocked", scheme))
	}
	if scheme == "about" {
		return "", NewError(ErrURLBlocked, "only about:blank is allowed for about: URLs")
	}
	if scheme != "http" && scheme != "https" {
		return "", NewError(ErrURLBlocked, fmt.Sprintf("URL scheme %q is not allowed", scheme))
	}
	host := parsed.Hostname()
	if host == "" {
		return "", NewError(model.ErrValidation, "URL must include a host")
	}
	if portStr := parsed.Port(); portStr != "" {
		portNum, err := strconv.Atoi(portStr)
		if err != nil || portNum < 1 || portNum > 65535 {
			return "", NewError(model.ErrValidation, "URL has an invalid port")
		}
	}
	if p != nil && p.IsBlockedOrigin(parsed) {
		return "", NewError(ErrURLBlocked, "navigation to Edzet's internal loopback origin is blocked")
	}
	parsed.Scheme = scheme
	return parsed.String(), nil
}

// ValidateResourceURL verifies a subresource request (scripts, images, fetch,
// XHR, frames). It unconditionally blocks Edzet's loopback origin and internal
// browser/file/app schemes, while allowing http/https/about:blank/data/blob/ws/wss
// on permitted origins.
func (p *URLPolicy) ValidateResourceURL(rawURL string) error {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return NewError(model.ErrValidation, "resource URL cannot be empty")
	}
	if strings.ContainsAny(trimmed, "\r\n\x00") {
		return NewError(ErrURLBlocked, "resource URL contains control characters")
	}
	if strings.EqualFold(trimmed, "about:blank") {
		return nil
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return NewError(model.ErrValidation, "invalid resource URL")
	}
	scheme := strings.ToLower(parsed.Scheme)
	switch scheme {
	case "http", "https", "ws", "wss":
		if parsed.Hostname() == "" {
			return NewError(model.ErrValidation, "resource URL must include a host")
		}
		if p != nil && p.IsBlockedOrigin(parsed) {
			return NewError(ErrURLBlocked, "access to Edzet's internal loopback origin is blocked")
		}
		return nil
	case "data", "blob":
		// For blob:https://origin/uuid, also inspect the embedded origin.
		if scheme == "blob" {
			inner := parsed.Opaque
			if inner == "" {
				inner = strings.TrimPrefix(trimmed, "blob:")
			}
			if innerParsed, err := url.Parse(inner); err == nil && p != nil && p.IsBlockedOrigin(innerParsed) {
				return NewError(ErrURLBlocked, "access to Edzet's internal loopback origin is blocked")
			}
		}
		return nil
	default:
		return NewError(ErrURLBlocked, fmt.Sprintf("resource URL scheme %q is blocked", scheme))
	}
}

// ValidateNavigationURL validates a URL using the default policy (no extra
// loopback ports blocked).
func ValidateNavigationURL(rawURL string) (string, error) {
	return (*URLPolicy)(nil).ValidateNavigationURL(rawURL)
}

// ValidateSearchEngine checks whether engine is a supported search engine.
func ValidateSearchEngine(engine SearchEngine) (SearchEngine, error) {
	normalized := SearchEngine(strings.ToLower(strings.TrimSpace(string(engine))))
	if normalized == "" {
		return SearchEngineGoogle, nil
	}
	switch normalized {
	case SearchEngineGoogle, SearchEngineDuckDuckGo, SearchEngineBing, SearchEngineKagi:
		return normalized, nil
	default:
		return "", NewError(model.ErrValidation, fmt.Sprintf("unsupported search engine %q", engine))
	}
}

// NormalizeAddressInput converts user address-bar input into a validated
// navigation URL, using engine when the input is a search query rather than a
// URL or hostname. Dangerous schemes (file:, chrome:, devtools:, wails:,
// javascript:, etc.) are rejected instead of being forwarded to search.
func (p *URLPolicy) NormalizeAddressInput(input string, engine SearchEngine) (string, error) {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return "", NewError(model.ErrValidation, "address input cannot be empty")
	}
	if strings.ContainsAny(trimmed, "\r\n\x00") {
		return "", NewError(ErrURLBlocked, "address input contains control characters")
	}
	if strings.EqualFold(trimmed, "about:blank") {
		return "about:blank", nil
	}

	resolvedEngine, err := ValidateSearchEngine(engine)
	if err != nil {
		return "", err
	}

	// Explicit scheme inputs (e.g. https://..., file:///..., javascript:...,
	// chrome://..., devtools://..., wails://...) must go straight through
	// ValidateNavigationURL so blocked schemes are never silently searched.
	if hasExplicitScheme(trimmed) {
		return p.ValidateNavigationURL(trimmed)
	}

	// Single-token inputs that look like a host/URL (e.g. example.com,
	// localhost:3000, 127.0.0.1:8080/api, [::1]:8080) get a default scheme.
	if looksLikeBareURL(trimmed) {
		defaultScheme := "https://"
		if isBareLoopbackInput(trimmed) {
			defaultScheme = "http://"
		}
		return p.ValidateNavigationURL(defaultScheme + trimmed)
	}

	// Otherwise treat as a search query.
	searchURL := buildSearchURL(resolvedEngine, trimmed)
	return p.ValidateNavigationURL(searchURL)
}

// NormalizeAddressInput converts address-bar input using the default URL policy.
func NormalizeAddressInput(input string, engine SearchEngine) (string, error) {
	return (*URLPolicy)(nil).NormalizeAddressInput(input, engine)
}

func buildSearchURL(engine SearchEngine, query string) string {
	escaped := url.QueryEscape(query)
	switch engine {
	case SearchEngineDuckDuckGo:
		return "https://duckduckgo.com/?q=" + escaped
	case SearchEngineBing:
		return "https://www.bing.com/search?q=" + escaped
	case SearchEngineKagi:
		return "https://kagi.com/search?q=" + escaped
	default:
		return "https://www.google.com/search?q=" + escaped
	}
}

func hasExplicitScheme(input string) bool {
	if strings.Contains(input, "://") {
		idx := strings.Index(input, "://")
		return idx > 0 && isValidSchemePrefix(input[:idx])
	}
	colon := strings.IndexByte(input, ':')
	if colon <= 0 {
		return false
	}
	prefix := strings.ToLower(input[:colon])
	if !isValidSchemePrefix(prefix) {
		return false
	}
	// Distinguish host:port (like localhost:3000 or example.com:8080) from
	// scheme:opaque (like javascript:alert(1), about:settings, file:/etc/passwd).
	rest := input[colon+1:]
	if prefix == "localhost" || strings.Contains(prefix, ".") {
		return false
	}
	if _, blocked := blockedSchemes[prefix]; blocked {
		return true
	}
	if prefix == "about" || prefix == "mailto" || prefix == "tel" || prefix == "http" || prefix == "https" {
		return true
	}
	// If what follows ':' starts with digits (port), treat as host:port only if
	// it actually parses as port(/path); otherwise treat as scheme if no spaces.
	if rest != "" && rest[0] >= '0' && rest[0] <= '9' {
		return false
	}
	return false
}

func isValidSchemePrefix(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isAlpha := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
		isDigit := c >= '0' && c <= '9'
		isExtra := c == '+' || c == '-' || c == '.'
		if i == 0 && !isAlpha {
			return false
		}
		if !isAlpha && !isDigit && !isExtra {
			return false
		}
	}
	return true
}

func looksLikeBareURL(input string) bool {
	if strings.ContainsAny(input, " \t\n\r") {
		return false
	}
	// Extract authority portion before '/', '?', '#'.
	authority := input
	if idx := strings.IndexAny(authority, "/?#"); idx >= 0 {
		authority = authority[:idx]
	}
	if authority == "" {
		return false
	}
	// Bracketed IPv6 literal, optionally with :port.
	if strings.HasPrefix(authority, "[") {
		host, _, err := net.SplitHostPort(authority)
		if err != nil {
			host = strings.TrimSuffix(strings.TrimPrefix(authority, "["), "]")
		}
		return net.ParseIP(host) != nil
	}
	host := authority
	if h, port, err := net.SplitHostPort(authority); err == nil {
		if portNum, pErr := strconv.Atoi(port); pErr != nil || portNum < 1 || portNum > 65535 {
			return false
		}
		host = h
	}
	lower := strings.ToLower(host)
	if lower == "localhost" || strings.HasSuffix(lower, ".localhost") {
		return true
	}
	if net.ParseIP(host) != nil {
		return true
	}
	if !strings.Contains(host, ".") || strings.HasPrefix(host, ".") || strings.HasSuffix(host, ".") || strings.Contains(host, "..") {
		return false
	}
	parts := strings.Split(host, ".")
	tld := parts[len(parts)-1]
	if len(tld) < 2 {
		return false
	}
	for i := 0; i < len(tld); i++ {
		c := tld[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')) {
			return false
		}
	}
	return true
}

func isBareLoopbackInput(input string) bool {
	authority := input
	if idx := strings.IndexAny(authority, "/?#"); idx >= 0 {
		authority = authority[:idx]
	}
	host := authority
	if h, _, err := net.SplitHostPort(authority); err == nil {
		host = h
	} else {
		host = strings.TrimSuffix(strings.TrimPrefix(authority, "["), "]")
	}
	return isLoopbackHost(strings.ToLower(host))
}

func normalizedPort(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "ws":
		return "80"
	case "https", "wss":
		return "443"
	default:
		return ""
	}
}

func isLoopbackHost(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsUnspecified()
}

// Secret and cookie redaction helpers for logs and errors.
var (
	authHeaderRe = regexp.MustCompile(`(?i)\b(bearer|basic|token)[ \t]+[A-Za-z0-9._~+/=-]+`)
	cookieLineRe = regexp.MustCompile(`(?im)((?:^|[\s;])(?:set-)?cookie\s*[:=]\s*)([^\r\n]+)`)
	inlineKVRe   = regexp.MustCompile(`(?i)(["']?[\w.-]*(?:token|secret|password|passwd|authorization|credential|api[_-]?key|private[_-]?key|cookie|session[_-]?id)["']?\s*[:=]\s*)(?:"[^"]*"|'[^']*'|[^,\s&;}\]]+)`)
	urlUserRe    = regexp.MustCompile(`(https?://)([^/\s@]+)@`)
)

var sensitiveQueryKeys = map[string]struct{}{
	"token":         {},
	"access_token":  {},
	"refresh_token": {},
	"id_token":      {},
	"api_key":       {},
	"apikey":        {},
	"key":           {},
	"secret":        {},
	"password":      {},
	"passwd":        {},
	"auth":          {},
	"authorization": {},
	"cookie":        {},
	"session":       {},
	"session_id":    {},
	"sid":           {},
	"code":          {},
	"jwt":           {},
	"sig":           {},
	"signature":     {},
}

// RedactSecrets scrubs bearer tokens, cookies, credentials, URL userinfo, and
// any caller-supplied secrets from log or error strings.
func RedactSecrets(text string, extraSecrets ...string) string {
	if text == "" {
		return ""
	}
	out := text
	for _, secret := range extraSecrets {
		if secret != "" {
			out = strings.ReplaceAll(out, secret, "[redacted]")
		}
	}
	out = urlUserRe.ReplaceAllString(out, "${1}[redacted]@")
	out = cookieLineRe.ReplaceAllString(out, "${1}[redacted]")
	out = authHeaderRe.ReplaceAllString(out, "${1} [redacted]")
	out = inlineKVRe.ReplaceAllString(out, "${1}[redacted]")
	return out
}

// RedactURL removes embedded userinfo and masks sensitive query parameters and
// fragments before logging or surfacing a URL in errors.
func RedactURL(rawURL string) string {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return ""
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return RedactSecrets(trimmed)
	}
	if parsed.User != nil {
		parsed.User = url.User("[redacted]")
	}
	if parsed.RawQuery != "" {
		values, err := url.ParseQuery(parsed.RawQuery)
		if err == nil {
			mutated := false
			for key := range values {
				lower := strings.ToLower(strings.TrimSpace(key))
				if _, sensitive := sensitiveQueryKeys[lower]; sensitive ||
					strings.Contains(lower, "token") ||
					strings.Contains(lower, "secret") ||
					strings.Contains(lower, "password") ||
					strings.Contains(lower, "cookie") ||
					strings.Contains(lower, "apikey") ||
					strings.Contains(lower, "api_key") {
					values.Set(key, "[redacted]")
					mutated = true
				}
			}
			if mutated {
				parsed.RawQuery = values.Encode()
			}
		} else {
			parsed.RawQuery = RedactSecrets(parsed.RawQuery)
		}
	}
	if parsed.Fragment != "" {
		parsed.Fragment = RedactSecrets(parsed.Fragment)
	}
	return parsed.String()
}

// RedactError returns a redacted, bounded error message safe for logs and UI.
func RedactError(err error, extraSecrets ...string) string {
	if err == nil {
		return ""
	}
	return boundedText(RedactSecrets(err.Error(), extraSecrets...), 400)
}

func boundedText(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	for limit > 0 && !utf8.RuneStart(text[limit]) {
		limit--
	}
	return text[:limit] + "…"
}
