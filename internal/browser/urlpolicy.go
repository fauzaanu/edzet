package browser

import (
	"fmt"
	"net"
	"net/netip"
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
	if strings.ContainsRune(rawURL, '\\') {
		return NewError(ErrURLBlocked, "loopback URL contains backslashes")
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
	if strings.ContainsRune(trimmed, '\\') {
		return "", NewError(ErrURLBlocked, "URL contains backslashes")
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

var extensionHostRE = regexp.MustCompile(`^[a-p]{32}$`)

// ValidateExtensionPageURL strictly validates an internal Chrome extension
// popup/options page URL (`chrome-extension://<32-char [a-p]>/<safe-path>`).
// Unlike ValidateNavigationURL (which continues to block chrome-extension://
// for arbitrary user/AI navigation), this helper is used exclusively for
// verified extension tabs initiated by BrowserExtensionManager.
func ValidateExtensionPageURL(rawURL string) (string, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return "", NewError(model.ErrValidation, "extension URL cannot be empty")
	}
	if strings.ContainsAny(trimmed, "\r\n\x00") {
		return "", NewError(ErrURLBlocked, "extension URL contains control characters")
	}
	if strings.ContainsRune(trimmed, '\\') {
		return "", NewError(ErrURLBlocked, "extension URL contains backslashes")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", NewError(model.ErrValidation, "invalid extension URL")
	}
	if strings.ToLower(parsed.Scheme) != "chrome-extension" {
		return "", NewError(ErrURLBlocked, "extension URL must use chrome-extension://")
	}
	if parsed.User != nil || parsed.Port() != "" {
		return "", NewError(ErrURLBlocked, "extension URL cannot include userinfo or port")
	}
	host := strings.ToLower(parsed.Hostname())
	if !extensionHostRE.MatchString(host) {
		return "", NewError(ErrURLBlocked, "invalid Chrome extension ID in URL")
	}
	cleanPath := strings.TrimPrefix(parsed.Path, "/")
	if cleanPath == "" {
		return "", NewError(ErrURLBlocked, "extension URL must include a page path")
	}
	for _, seg := range strings.Split(cleanPath, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return "", NewError(ErrURLBlocked, "extension URL path is invalid")
		}
	}
	parsed.Scheme = "chrome-extension"
	parsed.Host = host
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
	if strings.ContainsRune(trimmed, '\\') {
		return NewError(ErrURLBlocked, "resource URL contains backslashes")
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
		if portStr := parsed.Port(); portStr != "" {
			portNum, err := strconv.Atoi(portStr)
			if err != nil || portNum < 1 || portNum > 65535 {
				return NewError(model.ErrValidation, "resource URL has an invalid port")
			}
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

// ValidateDownloadURL verifies that rawURL is safe for file/asset downloads:
// only http:// and https:// URLs are permitted (never about:blank, file://,
// javascript:, data:, blob:, etc.), and any blocked loopback origin (such as
// Edzet's internal MCP server) is unconditionally refused.
func (p *URLPolicy) ValidateDownloadURL(rawURL string) (string, error) {
	validated, err := p.ValidateNavigationURL(rawURL)
	if err != nil {
		return "", err
	}
	if validated == "about:blank" {
		return "", NewError(ErrURLBlocked, "download URL must use http:// or https://")
	}
	return validated, nil
}

// ValidateNativeDownloadURL verifies that a native browser download URL (from
// Electron's will-download) is safe to save into the current folder's
// .edzet-assets/ directory. In addition to http:// and https:// URLs, it allows:
//   - blob:http://... and blob:https://... when the embedded inner URL passes
//     ValidateDownloadURL (strictly blocking blob:null, blob:file://, and
//     blocked loopback/origin URLs).
//   - data:... URLs (must contain a comma separator) when pageURL is empty,
//     about:blank, or a non-blocked http://, https://, or allowed
//     chrome-extension:// page.
func (p *URLPolicy) ValidateNativeDownloadURL(downloadURL, pageURL string) (string, error) {
	trimmed := strings.TrimSpace(downloadURL)
	if trimmed == "" {
		return "", NewError(model.ErrValidation, "download URL cannot be empty")
	}
	if strings.ContainsAny(trimmed, "\r\n\x00") {
		return "", NewError(ErrURLBlocked, "download URL contains control characters")
	}

	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", NewError(model.ErrValidation, "invalid download URL")
	}
	scheme := strings.ToLower(parsed.Scheme)
	switch scheme {
	case "http", "https":
		return p.ValidateDownloadURL(trimmed)
	case "blob":
		if strings.ContainsRune(trimmed, '\\') {
			return "", NewError(ErrURLBlocked, "download URL contains backslashes")
		}
		inner := trimmed[len("blob:"):]
		lowerInner := strings.ToLower(inner)
		if inner == "" || lowerInner == "null" || strings.HasPrefix(lowerInner, "null/") {
			return "", NewError(ErrURLBlocked, "blob:null download URL is blocked")
		}
		validatedInner, err := p.ValidateDownloadURL(inner)
		if err != nil {
			return "", err
		}
		return "blob:" + validatedInner, nil
	case "data":
		if !strings.Contains(trimmed, ",") {
			return "", NewError(model.ErrValidation, "data download URL must contain a comma separator")
		}
		trimmedPage := strings.TrimSpace(pageURL)
		if trimmedPage != "" && !strings.EqualFold(trimmedPage, "about:blank") {
			if _, err := p.ValidateDownloadURL(trimmedPage); err != nil {
				if _, extErr := ValidateExtensionPageURL(trimmedPage); extErr != nil {
					return "", err
				}
			}
		}
		return trimmed, nil
	default:
		return "", NewError(ErrURLBlocked, fmt.Sprintf("download URL scheme %q is blocked", scheme))
	}
}

// ValidateFaviconURL validates a tab favicon URL before storing it or rendering
// it inside the trusted desktop UI. Only non-loopback http:// or https:// URLs
// and safe raster data:image/ URLs (excluding SVG) are permitted.
func (p *URLPolicy) ValidateFaviconURL(rawURL string) (string, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return "", nil
	}
	if err := p.ValidateResourceURL(trimmed); err != nil {
		return "", err
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", NewError(model.ErrValidation, "invalid favicon URL")
	}
	scheme := strings.ToLower(parsed.Scheme)
	switch scheme {
	case "http", "https":
		if len(trimmed) > 4096 {
			return "", NewError(model.ErrValidation, "favicon URL is too long")
		}
		host := parsed.Hostname()
		if host == "" {
			return "", NewError(model.ErrValidation, "favicon URL must include a host")
		}
		if isLoopbackHost(host) {
			return "", NewError(ErrURLBlocked, "favicon URL cannot target loopback hosts")
		}
		parsed.Scheme = scheme
		return parsed.String(), nil
	case "data":
		if len(trimmed) > 256*1024 {
			return "", NewError(model.ErrValidation, "favicon data URL is too large")
		}
		lower := strings.ToLower(trimmed)
		for _, prefix := range []string{
			"data:image/png;base64,",
			"data:image/jpeg;base64,",
			"data:image/jpg;base64,",
			"data:image/gif;base64,",
			"data:image/webp;base64,",
			"data:image/x-icon;base64,",
			"data:image/vnd.microsoft.icon;base64,",
		} {
			if strings.HasPrefix(lower, prefix) {
				return trimmed, nil
			}
		}
		return "", NewError(ErrURLBlocked, "favicon data URL must be a base64 raster image")
	default:
		return "", NewError(ErrURLBlocked, fmt.Sprintf("favicon URL scheme %q is not allowed", scheme))
	}
}

// ValidateSearchEngine checks whether engine is a supported search engine.
func ValidateSearchEngine(engine SearchEngine) (SearchEngine, error) {
	normalized := SearchEngine(strings.ToLower(strings.TrimSpace(string(engine))))
	if normalized == "" {
		return SearchEngineGoogle, nil
	}
	switch normalized {
	case SearchEngineGoogle, SearchEngineDuckDuckGo, SearchEngineBing, SearchEngineKagi, SearchEngineCustom:
		return normalized, nil
	default:
		return "", NewError(model.ErrValidation, fmt.Sprintf("unsupported search engine %q", engine))
	}
}

// ValidateCustomSearchURL verifies that a custom search URL template resolves
// to a permitted http:// or https:// navigation URL under URLPolicy.
func (p *URLPolicy) ValidateCustomSearchURL(rawTemplate string) (string, error) {
	trimmed := strings.TrimSpace(rawTemplate)
	if trimmed == "" {
		return "", nil
	}
	if strings.ContainsAny(trimmed, "\r\n\x00") {
		return "", NewError(ErrURLBlocked, "custom search URL contains control characters")
	}
	if strings.ContainsRune(trimmed, '\\') {
		return "", NewError(ErrURLBlocked, "custom search URL contains backslashes")
	}
	probe := buildCustomSearchURL(trimmed, "edzet")
	validated, err := p.ValidateNavigationURL(probe)
	if err != nil {
		return "", err
	}
	if validated == "about:blank" {
		return "", NewError(model.ErrValidation, "custom search URL must use http:// or https://")
	}
	return trimmed, nil
}

// ValidateCustomSearchURL validates a custom search template using the default policy.
func ValidateCustomSearchURL(rawTemplate string) (string, error) {
	return (*URLPolicy)(nil).ValidateCustomSearchURL(rawTemplate)
}

// NormalizeAddressInput converts user address-bar input into a validated
// navigation URL, using engine when the input is a search query rather than a
// URL or hostname. Dangerous schemes (file:, chrome:, devtools:, wails:,
// javascript:, data:, blob:, vbscript:, view-source:, etc.) are rejected
// instead of being forwarded to search.
func (p *URLPolicy) NormalizeAddressInput(input string, engine SearchEngine) (string, error) {
	return p.NormalizeAddressInputWithCustom(input, engine, "")
}

// NormalizeAddressInputWithCustom converts user address-bar input into a
// validated navigation URL, expanding customSearchURL (supporting both {query}
// and %s placeholders) when engine is SearchEngineCustom.
func (p *URLPolicy) NormalizeAddressInputWithCustom(input string, engine SearchEngine, customSearchURL string) (string, error) {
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
	// data:..., blob:..., vbscript:..., view-source:..., chrome://...,
	// devtools://..., wails://...) must go straight through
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
	if resolvedEngine == SearchEngineCustom {
		tpl := strings.TrimSpace(customSearchURL)
		if tpl != "" {
			if _, err := p.ValidateCustomSearchURL(tpl); err != nil {
				return "", err
			}
			return p.ValidateNavigationURL(buildCustomSearchURL(tpl, trimmed))
		}
		resolvedEngine = SearchEngineGoogle
	}
	searchURL := buildSearchURL(resolvedEngine, trimmed)
	return p.ValidateNavigationURL(searchURL)
}

// NormalizeAddressInput converts address-bar input using the default URL policy.
func NormalizeAddressInput(input string, engine SearchEngine) (string, error) {
	return (*URLPolicy)(nil).NormalizeAddressInput(input, engine)
}

func buildCustomSearchURL(template, query string) string {
	escaped := url.QueryEscape(query)
	if strings.Contains(template, "{query}") || strings.Contains(template, "%s") {
		out := strings.ReplaceAll(template, "{query}", escaped)
		out = strings.ReplaceAll(out, "%s", escaped)
		return out
	}
	return template + escaped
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
	if idx := strings.Index(input, "://"); idx > 0 && isValidSchemePrefix(input[:idx]) {
		return true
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
	// scheme:opaque (like javascript:alert(1), about:settings, file:/etc/passwd,
	// blob:https://..., view-source:https://..., data:text/html,...).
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
	// Bracketed IPv6 literal, optionally with :port (and optional %zone).
	if strings.HasPrefix(authority, "[") {
		host, _, err := net.SplitHostPort(authority)
		if err != nil {
			host = strings.TrimSuffix(strings.TrimPrefix(authority, "["), "]")
		}
		_, ok := parseHostIP(host)
		return ok
	}
	host := authority
	hasPort := false
	if h, port, err := net.SplitHostPort(authority); err == nil {
		if portNum, pErr := strconv.Atoi(port); pErr != nil || portNum < 1 || portNum > 65535 {
			return false
		}
		host = h
		hasPort = true
	}
	lower := strings.ToLower(host)
	if lower == "localhost" || strings.HasSuffix(lower, ".localhost") {
		return true
	}
	if hasPort {
		if _, ok := parseHostIP(host); ok {
			return true
		}
	} else if net.ParseIP(host) != nil {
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
		if portNum, err := strconv.Atoi(p); err == nil && portNum >= 1 && portNum <= 65535 {
			return strconv.Itoa(portNum)
		}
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
	if host == "" {
		return false
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	addr, ok := parseHostIP(host)
	if !ok {
		return false
	}
	addr = addr.Unmap()
	if addr.IsLoopback() || addr.IsUnspecified() {
		return true
	}
	// Treat 0.0.0.0/8 as unspecified/loopback because OS stacks and Chromium
	// commonly route 0.0.0.0/8 (e.g. 0, 0.0.0.0, 0.1) to local interfaces.
	if addr.Is4() && addr.As4()[0] == 0 {
		return true
	}
	return false
}

// parseHostIP parses canonical IPv4/IPv6 addresses (stripping any %zone ID
// such as ::1%lo0 or ::1%25lo0) as well as WHATWG/Chromium non-canonical IPv4
// literals (127.1, 0x7f000001, 2130706433, 0177.0.0.1, 0, etc.).
func parseHostIP(host string) (netip.Addr, bool) {
	clean := strings.TrimSpace(host)
	clean = strings.TrimPrefix(clean, "[")
	clean = strings.TrimSuffix(clean, "]")
	if idx := strings.IndexByte(clean, '%'); idx >= 0 {
		clean = clean[:idx]
	}
	clean = strings.TrimSuffix(clean, ".")
	if clean == "" {
		return netip.Addr{}, false
	}
	if addr, err := netip.ParseAddr(clean); err == nil {
		return addr, true
	}
	return parseNonCanonicalIPv4(clean)
}

// parseNonCanonicalIPv4 implements the WHATWG URL / Chromium IPv4 host parser
// so shorthand, decimal, hex, and octal IPv4 literals resolve identically to
// how Chromium routes them.
func parseNonCanonicalIPv4(host string) (netip.Addr, bool) {
	if host == "" {
		return netip.Addr{}, false
	}
	parts := strings.Split(host, ".")
	if len(parts) < 1 || len(parts) > 4 {
		return netip.Addr{}, false
	}
	nums := make([]uint64, len(parts))
	for i, part := range parts {
		if part == "" {
			return netip.Addr{}, false
		}
		v, ok := parseIPv4Number(part)
		if !ok {
			return netip.Addr{}, false
		}
		nums[i] = v
	}
	for i := 0; i < len(nums)-1; i++ {
		if nums[i] > 255 {
			return netip.Addr{}, false
		}
	}
	// Last component must fit in the remaining 5-len(nums) bytes.
	var maxLast uint64 = 1 << (8 * uint(5-len(nums)))
	if nums[len(nums)-1] >= maxLast {
		return netip.Addr{}, false
	}
	var ip uint32
	for i := 0; i < len(nums)-1; i++ {
		ip |= uint32(nums[i]) << uint(8*(3-i))
	}
	ip |= uint32(nums[len(nums)-1])
	return netip.AddrFrom4([4]byte{
		byte(ip >> 24),
		byte(ip >> 16),
		byte(ip >> 8),
		byte(ip),
	}), true
}

func parseIPv4Number(part string) (uint64, bool) {
	if part == "" {
		return 0, false
	}
	base := 10
	digits := part
	if len(part) >= 2 && part[0] == '0' && (part[1] == 'x' || part[1] == 'X') {
		base = 16
		digits = part[2:]
		if digits == "" {
			return 0, true
		}
	} else if len(part) >= 2 && part[0] == '0' {
		base = 8
		digits = part[1:]
	}
	for i := 0; i < len(digits); i++ {
		c := digits[i]
		switch base {
		case 8:
			if c < '0' || c > '7' {
				return 0, false
			}
		case 10:
			if c < '0' || c > '9' {
				return 0, false
			}
		case 16:
			if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
				return 0, false
			}
		}
	}
	v, err := strconv.ParseUint(digits, base, 64)
	if err != nil {
		return 0, false
	}
	return v, true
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

var sensitiveAuthExactHosts = map[string]struct{}{
	"accounts.google.com":       {},
	"accounts.youtube.com":      {},
	"ogs.google.com":            {},
	"myaccount.google.com":      {},
	"consent.google.com":        {},
	"consent.youtube.com":       {},
	"login.microsoftonline.com": {},
	"login.live.com":            {},
	"login.microsoft.com":       {},
	"account.live.com":          {},
	"appleid.apple.com":         {},
	"idmsa.apple.com":           {},
	"login.yahoo.com":           {},
	"id.atlassian.com":          {},
	"signin.aws.amazon.com":     {},
	"accounts.firefox.com":      {},
	"auth.openai.com":           {},
	"login.salesforce.com":      {},
}

var sensitiveAuthDomainSuffixes = []string{
	"auth0.com",
	"okta.com",
	"oktapreview.com",
	"onelogin.com",
	"duosecurity.com",
	"b2clogin.com",
}

// IsSensitiveAuthURL reports whether rawURL targets a sensitive authentication
// or SSO origin (such as Google, Microsoft, Apple, Auth0, or Okta sign-in)
// where attaching CDP or injecting overlay/diagnostic scripts must be avoided.
func IsSensitiveAuthURL(rawURL string) bool {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return false
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return false
	}
	scheme := strings.ToLower(strings.TrimSpace(parsed.Scheme))
	if scheme != "http" && scheme != "https" {
		return false
	}
	host := strings.TrimRight(strings.ToLower(strings.TrimSpace(parsed.Hostname())), ".")
	if host == "" {
		return false
	}
	if _, ok := sensitiveAuthExactHosts[host]; ok {
		return true
	}
	for _, suffix := range sensitiveAuthDomainSuffixes {
		if host == suffix || strings.HasSuffix(host, "."+suffix) {
			return true
		}
	}
	if host == "github.com" {
		p := strings.ToLower(parsed.Path)
		if p == "/login" || strings.HasPrefix(p, "/login/") || p == "/sessions" || strings.HasPrefix(p, "/sessions/") {
			return true
		}
	}
	return false
}
