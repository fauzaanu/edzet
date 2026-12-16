package adblock

import (
	"bufio"
	"io"
	"strings"
)

type partyFilter uint8

const (
	partyAny partyFilter = iota
	partyThird
	partyFirst
)

type resourceTypeMask uint16

const (
	resOther resourceTypeMask = 1 << iota
	resScript
	resImage
	resStylesheet
	resXHR
	resSubdocument
	resPing
	resMedia
	resFont
	resObject
	resWebSocket
	resDocument

	resAllSubresources = resOther | resScript | resImage | resStylesheet |
		resXHR | resSubdocument | resPing | resMedia | resFont | resObject | resWebSocket
)

type domainMatcher struct {
	include []string
	exclude []string
}

func (d domainMatcher) empty() bool {
	return len(d.include) == 0 && len(d.exclude) == 0
}

func (d domainMatcher) matches(pageHost string) bool {
	if len(d.include) == 0 && len(d.exclude) == 0 {
		return true
	}
	if pageHost == "" {
		return len(d.include) == 0
	}

	bestInc := 0
	for _, inc := range d.include {
		if hostMatchesDomain(pageHost, inc) && len(inc) > bestInc {
			bestInc = len(inc)
		}
	}
	bestExc := 0
	for _, exc := range d.exclude {
		if hostMatchesDomain(pageHost, exc) && len(exc) > bestExc {
			bestExc = len(exc)
		}
	}

	if len(d.include) > 0 {
		return bestInc > 0 && bestInc > bestExc
	}
	return bestExc == 0
}

func hostMatchesDomain(host, domain string) bool {
	if host == domain {
		return true
	}
	if len(host) > len(domain) && host[len(host)-len(domain)-1] == '.' && host[len(host)-len(domain):] == domain {
		return true
	}
	return false
}

type networkRule struct {
	// segments holds the wildcard-split pattern pieces.
	// For pure host-anchored domain rules (||example.com^$opts), segments is nil.
	segments          []string
	anchorStart       bool
	anchorEnd         bool
	domainAnchor      bool // true for non-indexed ||prefix* rules matched against host+rest
	matchRawAfterHost bool // true when anchored after host and starts with ':'
	matchCase         bool

	party        partyFilter
	includeTypes resourceTypeMask
	excludeTypes resourceTypeMask
	domains      domainMatcher
}

func (r *networkRule) matchesOptions(rt resourceTypeMask, pageHost string, reqCtx *matchContext) bool {
	if r.includeTypes != 0 && (r.includeTypes&rt) == 0 {
		return false
	}
	if r.excludeTypes != 0 && (r.excludeTypes&rt) != 0 {
		return false
	}
	if r.party != partyAny {
		is3p := reqCtx.isThirdParty()
		if r.party == partyThird && !is3p {
			return false
		}
		if r.party == partyFirst && is3p {
			return false
		}
	}
	if !r.domains.empty() && !r.domains.matches(pageHost) {
		return false
	}
	return true
}

func (r *networkRule) matchesDomainAnchored(afterHostRaw, pathAndQuery string, rt resourceTypeMask, pageHost string, reqCtx *matchContext) bool {
	if !r.matchesOptions(rt, pageHost, reqCtx) {
		return false
	}
	if len(r.segments) == 0 {
		return true
	}
	target := pathAndQuery
	if r.matchRawAfterHost {
		target = afterHostRaw
	}
	return matchSegments(target, r.segments, r.anchorStart, r.anchorEnd, r.matchCase)
}

func (r *networkRule) matchesURL(fullURL, hostAndRest string, rt resourceTypeMask, pageHost string, reqCtx *matchContext) bool {
	if !r.matchesOptions(rt, pageHost, reqCtx) {
		return false
	}
	if r.domainAnchor {
		return matchDomainAnchorPrefix(hostAndRest, r.segments, r.anchorEnd, r.matchCase)
	}
	return matchSegments(fullURL, r.segments, r.anchorStart, r.anchorEnd, r.matchCase)
}

// matchDomainAnchorPrefix checks a ||prefix... pattern against every domain label
// boundary inside hostAndRest (e.g., "sub.example.com/a" checks "sub.example.com/a",
// "example.com/a", "com/a").
func matchDomainAnchorPrefix(hostAndRest string, segments []string, anchorEnd, matchCase bool) bool {
	if hostAndRest == "" || len(segments) == 0 {
		return false
	}
	// Limit label boundary scan to the host portion (before '/', '?', '#', ':').
	hostEnd := len(hostAndRest)
	for i := 0; i < len(hostAndRest); i++ {
		switch hostAndRest[i] {
		case '/', '?', '#', ':':
			hostEnd = i
			i = len(hostAndRest)
		}
	}
	for pos := 0; pos < hostEnd; {
		if matchSegments(hostAndRest[pos:], segments, true, anchorEnd, matchCase) {
			return true
		}
		dot := strings.IndexByte(hostAndRest[pos:hostEnd], '.')
		if dot < 0 {
			break
		}
		pos += dot + 1
	}
	return false
}

// matcherSet indexes generic (non-domain-anchored) network rules by a required
// whole alphanumeric token so non-matching URLs skip almost all pattern checks.
type matcherSet struct {
	rules      []networkRule
	tokenIndex map[string][]uint32
	fallback   []uint32
}

func (m *matcherSet) add(r networkRule) {
	idx := uint32(len(m.rules))
	m.rules = append(m.rules, r)
	if !r.domainAnchor {
		if tok := extractIndexToken(r.segments, r.anchorStart, r.anchorEnd); tok != "" {
			if m.tokenIndex == nil {
				m.tokenIndex = make(map[string][]uint32)
			}
			m.tokenIndex[tok] = append(m.tokenIndex[tok], idx)
			return
		}
	}
	m.fallback = append(m.fallback, idx)
}

func (m *matcherSet) matches(fullURL, hostAndRest string, rt resourceTypeMask, pageHost string, reqCtx *matchContext) bool {
	if len(m.rules) == 0 {
		return false
	}
	if len(m.tokenIndex) > 0 {
		var lowerBuf [128]byte
		n := len(fullURL)
		for i := 0; i < n; {
			if !isAlphaNum(fullURL[i]) {
				i++
				continue
			}
			start := i
			hasUpper := false
			for i < n && isAlphaNum(fullURL[i]) {
				if fullURL[i] >= 'A' && fullURL[i] <= 'Z' {
					hasUpper = true
				}
				i++
			}
			tokLen := i - start
			if tokLen < 3 {
				continue
			}
			var bucket []uint32
			if !hasUpper {
				bucket = m.tokenIndex[fullURL[start:i]]
			} else if tokLen <= len(lowerBuf) {
				for j := 0; j < tokLen; j++ {
					b := fullURL[start+j]
					if b >= 'A' && b <= 'Z' {
						b += 'a' - 'A'
					}
					lowerBuf[j] = b
				}
				bucket = m.tokenIndex[string(lowerBuf[:tokLen])]
			} else {
				bucket = m.tokenIndex[strings.ToLower(fullURL[start:i])]
			}
			for _, idx := range bucket {
				if m.rules[idx].matchesURL(fullURL, hostAndRest, rt, pageHost, reqCtx) {
					return true
				}
			}
		}
	}
	for _, idx := range m.fallback {
		if m.rules[idx].matchesURL(fullURL, hostAndRest, rt, pageHost, reqCtx) {
			return true
		}
	}
	return false
}

// compiledRuleSet is an immutable snapshot swapped atomically into Engine.rules.
type compiledRuleSet struct {
	plainBlockDomains map[string]struct{}
	plainAllowDomains map[string]struct{}
	optBlockDomains   map[string][]networkRule
	optAllowDomains   map[string][]networkRule
	docAllowDomains   map[string][]networkRule
	docAllowPatterns  matcherSet

	patternBlock matcherSet
	patternAllow matcherSet

	cosmetic *cosmeticSet

	totalRules    int
	domainRules   int
	cosmeticRules int
}

type ruleBuilder struct {
	plainBlockDomains map[string]struct{}
	plainAllowDomains map[string]struct{}
	optBlockDomains   map[string][]networkRule
	optAllowDomains   map[string][]networkRule
	docAllowDomains   map[string][]networkRule
	docAllowPatterns  matcherSet

	patternBlock matcherSet
	patternAllow matcherSet

	cosmetic *cosmeticBuilder

	optDomainRuleCount int
	patternRuleCount   int
}

func newRuleBuilder() *ruleBuilder {
	return &ruleBuilder{
		plainBlockDomains: make(map[string]struct{}, 512),
		plainAllowDomains: make(map[string]struct{}, 32),
		optBlockDomains:   make(map[string][]networkRule, 128),
		optAllowDomains:   make(map[string][]networkRule, 32),
		docAllowDomains:   make(map[string][]networkRule, 16),
		cosmetic:          newCosmeticBuilder(),
	}
}

func (b *ruleBuilder) parseReader(r io.Reader) error {
	scanner := bufio.NewScanner(r)
	// Support long lines in third-party filter lists up to 256 KiB.
	scanner.Buffer(make([]byte, 0, 16*1024), 256*1024)
	for scanner.Scan() {
		b.parseLine(scanner.Text())
	}
	return scanner.Err()
}

func (b *ruleBuilder) parseString(raw string) {
	for len(raw) > 0 {
		var line string
		if idx := strings.IndexByte(raw, '\n'); idx >= 0 {
			line = raw[:idx]
			raw = raw[idx+1:]
		} else {
			line = raw
			raw = ""
		}
		b.parseLine(line)
	}
}

func (b *ruleBuilder) parseLine(line string) {
	line = strings.TrimSpace(line)
	if line == "" {
		return
	}
	// ABP/EasyList comments and header metadata.
	if line[0] == '!' || line[0] == '[' {
		return
	}
	// Hosts comments (# comment, #) vs cosmetic rules (##, #@#, etc.).
	if line[0] == '#' {
		if len(line) == 1 {
			return
		}
		if line[1] != '#' && line[1] != '@' && line[1] != '?' && line[1] != '$' && line[1] != '%' {
			return
		}
	}

	// Cosmetic hiding and cosmetic exception rules.
	if handled := b.tryParseCosmetic(line); handled {
		return
	}

	// Hosts file entries: "0.0.0.0 ads.example.com" / "127.0.0.1 tracker.example.com".
	if handled := b.tryParseHostsLine(line); handled {
		return
	}

	// Standard network blocking / exception rules.
	b.parseNetworkRule(line)
}

func (b *ruleBuilder) tryParseHostsLine(line string) bool {
	if !strings.HasPrefix(line, "0.0.0.0") &&
		!strings.HasPrefix(line, "127.0.0.1") &&
		!strings.HasPrefix(line, "::") {
		return false
	}
	if idx := strings.IndexByte(line, '#'); idx >= 0 {
		line = strings.TrimSpace(line[:idx])
	}
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return false
	}
	switch fields[0] {
	case "0.0.0.0", "127.0.0.1", "::", "::0":
	default:
		return false
	}
	for _, rawHost := range fields[1:] {
		host := strings.ToLower(strings.TrimRight(rawHost, "."))
		if !isValidFilterDomain(host) || isIgnoredHostsEntry(host) {
			continue
		}
		b.plainBlockDomains[host] = struct{}{}
	}
	return true
}

func isIgnoredHostsEntry(host string) bool {
	switch host {
	case "", "localhost", "localhost.localdomain", "local", "broadcasthost",
		"ip6-localhost", "ip6-loopback", "ip6-localnet", "ip6-mcastprefix",
		"ip6-allnodes", "ip6-allrouters", "ip6-allhosts", "0.0.0.0", "127.0.0.1":
		return true
	}
	return strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local")
}

func (b *ruleBuilder) parseNetworkRule(line string) {
	isException := false
	if strings.HasPrefix(line, "@@") {
		isException = true
		line = line[2:]
		if line == "" {
			return
		}
	}

	// Split options after last '$', skipping regex rules (/.../).
	pat := line
	optStr := ""
	if idx := strings.LastIndexByte(line, '$'); idx >= 0 {
		// Reject raw regex patterns like /.../$options.
		candidatePat := line[:idx]
		if len(candidatePat) >= 2 && candidatePat[0] == '/' && candidatePat[len(candidatePat)-1] == '/' {
			return
		}
		pat = candidatePat
		optStr = line[idx+1:]
	} else if len(pat) >= 2 && pat[0] == '/' && pat[len(pat)-1] == '/' {
		// Unsupported regex network rule; skip cleanly to avoid ReDoS.
		return
	}

	pat = strings.TrimSpace(pat)
	if pat == "" {
		return
	}

	opts, ok := parseRuleOptions(optStr, isException)
	if !ok {
		return
	}

	// Never allow a block rule to block main_frame/document navigation.
	isDocException := false
	if isException && (opts.includeTypes&resDocument) != 0 {
		isDocException = true
		opts.includeTypes &^= resDocument
	} else if !isException {
		if opts.includeTypes == resDocument {
			return
		}
		opts.includeTypes &^= resDocument
	}

	// Domain-anchored rules: ||domain...
	if strings.HasPrefix(pat, "||") {
		rest := pat[2:]
		i := 0
		for i < len(rest) && isDomainChar(rest[i]) {
			i++
		}
		hostPart := strings.ToLower(strings.TrimRight(rest[:i], "."))
		tail := rest[i:]

		if isValidFilterDomain(hostPart) && (tail == "^" || tail == "^|" || tail == "^*") {
			if isDocException {
				docRule := networkRule{
					party:   opts.party,
					domains: opts.domains,
				}
				b.docAllowDomains[hostPart] = append(b.docAllowDomains[hostPart], docRule)
				b.optDomainRuleCount++
				// If it was solely $document (no other subresource types), don't add to subresource allowlist too.
				if opts.includeTypes == 0 && opts.excludeTypes == 0 && opts.party == partyAny && opts.domains.empty() {
					return
				}
			}
			if opts.isEmpty() {
				if isException {
					b.plainAllowDomains[hostPart] = struct{}{}
				} else {
					b.plainBlockDomains[hostPart] = struct{}{}
				}
				return
			}
			rule := networkRule{
				party:        opts.party,
				includeTypes: opts.includeTypes,
				excludeTypes: opts.excludeTypes,
				domains:      opts.domains,
			}
			if isException {
				b.optAllowDomains[hostPart] = append(b.optAllowDomains[hostPart], rule)
			} else {
				b.optBlockDomains[hostPart] = append(b.optBlockDomains[hostPart], rule)
			}
			b.optDomainRuleCount++
			return
		}

		// Domain-anchored path rule: ||domain/path..., ||domain^path..., ||domain:port/path...
		if isValidFilterDomain(hostPart) && len(tail) > 0 && (tail[0] == '/' || tail[0] == '^' || tail[0] == ':') {
			anchorEnd := false
			if strings.HasSuffix(tail, "|") {
				anchorEnd = true
				tail = tail[:len(tail)-1]
			}
			segs := compileSegments(tail, opts.matchCase)
			rule := networkRule{
				segments:          segs,
				anchorStart:       true,
				anchorEnd:         anchorEnd,
				matchRawAfterHost: tail[0] == ':',
				matchCase:         opts.matchCase,
				party:             opts.party,
				includeTypes:      opts.includeTypes,
				excludeTypes:      opts.excludeTypes,
				domains:           opts.domains,
			}
			if isDocException {
				docRule := rule
				docRule.includeTypes = 0
				docRule.excludeTypes = 0
				b.docAllowDomains[hostPart] = append(b.docAllowDomains[hostPart], docRule)
				b.optDomainRuleCount++
				if opts.includeTypes == 0 && opts.excludeTypes == 0 {
					return
				}
			}
			if isException {
				b.optAllowDomains[hostPart] = append(b.optAllowDomains[hostPart], rule)
			} else {
				b.optBlockDomains[hostPart] = append(b.optBlockDomains[hostPart], rule)
			}
			b.optDomainRuleCount++
			return
		}

		// Fallback for ||prefix without trailing separator (e.g. ||doubleclick.net or ||ad.example*):
		if rest != "" {
			anchorEnd := false
			if strings.HasSuffix(rest, "|") {
				anchorEnd = true
				rest = rest[:len(rest)-1]
			}
			segs := compileSegments(rest, opts.matchCase)
			if len(segs) == 0 {
				return
			}
			rule := networkRule{
				segments:     segs,
				anchorStart:  true,
				anchorEnd:    anchorEnd,
				domainAnchor: true,
				matchCase:    opts.matchCase,
				party:        opts.party,
				includeTypes: opts.includeTypes,
				excludeTypes: opts.excludeTypes,
				domains:      opts.domains,
			}
			if isDocException {
				docRule := rule
				docRule.includeTypes = 0
				docRule.excludeTypes = 0
				b.docAllowPatterns.add(docRule)
				b.patternRuleCount++
				if opts.includeTypes == 0 && opts.excludeTypes == 0 {
					return
				}
			}
			if isException {
				b.patternAllow.add(rule)
			} else {
				b.patternBlock.add(rule)
			}
			b.patternRuleCount++
		}
		return
	}

	// Generic pattern / substring network rule.
	anchorStart := false
	anchorEnd := false
	if strings.HasPrefix(pat, "|") {
		anchorStart = true
		pat = pat[1:]
	}
	if strings.HasSuffix(pat, "|") {
		anchorEnd = true
		pat = pat[:len(pat)-1]
	}
	if strings.HasPrefix(pat, "*") {
		anchorStart = false
	}
	if strings.HasSuffix(pat, "*") {
		anchorEnd = false
	}
	segs := compileSegments(pat, opts.matchCase)
	if len(segs) == 0 {
		return
	}
	rule := networkRule{
		segments:     segs,
		anchorStart:  anchorStart,
		anchorEnd:    anchorEnd,
		matchCase:    opts.matchCase,
		party:        opts.party,
		includeTypes: opts.includeTypes,
		excludeTypes: opts.excludeTypes,
		domains:      opts.domains,
	}
	if isDocException {
		docRule := rule
		docRule.includeTypes = 0
		docRule.excludeTypes = 0
		b.docAllowPatterns.add(docRule)
		b.patternRuleCount++
		if opts.includeTypes == 0 && opts.excludeTypes == 0 {
			return
		}
	}
	if isException {
		b.patternAllow.add(rule)
	} else {
		b.patternBlock.add(rule)
	}
	b.patternRuleCount++
}

type parsedOptions struct {
	party        partyFilter
	includeTypes resourceTypeMask
	excludeTypes resourceTypeMask
	domains      domainMatcher
	matchCase    bool
}

func (o parsedOptions) isEmpty() bool {
	return o.party == partyAny &&
		o.includeTypes == 0 &&
		o.excludeTypes == 0 &&
		o.domains.empty() &&
		!o.matchCase
}

func parseRuleOptions(optStr string, isException bool) (parsedOptions, bool) {
	var opts parsedOptions
	if optStr == "" {
		return opts, true
	}
	hasDoc := false
	hasElemHide := false
	parts := strings.Split(optStr, ",")
	for _, rawOpt := range parts {
		opt := strings.TrimSpace(rawOpt)
		if opt == "" {
			continue
		}
		lower := strings.ToLower(opt)

		if strings.HasPrefix(lower, "domain=") {
			domList := lower[len("domain="):]
			if domList == "" {
				return opts, false
			}
			for _, d := range strings.Split(domList, "|") {
				d = strings.TrimSpace(d)
				if d == "" {
					continue
				}
				neg := false
				if d[0] == '~' {
					neg = true
					d = d[1:]
				}
				d = strings.TrimRight(d, ".")
				if !isValidFilterDomain(d) {
					continue
				}
				if neg {
					opts.domains.exclude = append(opts.domains.exclude, d)
				} else {
					opts.domains.include = append(opts.domains.include, d)
				}
			}
			if opts.domains.empty() {
				return opts, false
			}
			continue
		}

		negated := false
		name := lower
		if name[0] == '~' {
			negated = true
			name = name[1:]
		}

		switch name {
		case "third-party", "3p":
			if negated {
				opts.party = partyFirst
			} else {
				opts.party = partyThird
			}
		case "first-party", "1p":
			if negated {
				opts.party = partyThird
			} else {
				opts.party = partyFirst
			}
		case "script":
			addResourceMask(&opts, resScript, negated)
		case "image":
			addResourceMask(&opts, resImage, negated)
		case "stylesheet", "css":
			addResourceMask(&opts, resStylesheet, negated)
		case "xmlhttprequest", "xhr":
			addResourceMask(&opts, resXHR, negated)
		case "subdocument", "frame", "sub_frame":
			addResourceMask(&opts, resSubdocument, negated)
		case "ping", "beacon":
			addResourceMask(&opts, resPing, negated)
		case "media":
			addResourceMask(&opts, resMedia, negated)
		case "font":
			addResourceMask(&opts, resFont, negated)
		case "object", "object-subrequest":
			addResourceMask(&opts, resObject, negated)
		case "websocket":
			addResourceMask(&opts, resWebSocket, negated)
		case "other":
			addResourceMask(&opts, resOther, negated)
		case "document", "doc":
			if !negated {
				hasDoc = true
				opts.includeTypes |= resDocument
			}
		case "all":
			if !negated {
				opts.includeTypes |= resAllSubresources
			}
		case "match-case":
			if !negated {
				opts.matchCase = true
			}
		case "important":
			// Accepted no-op modifier.
		case "elemhide", "generichide", "specifichide":
			hasElemHide = true
		default:
			// Unknown or unsupported modifier (e.g., csp=, redirect=, removeparam=,
			// badfilter, popup, header=): skip the rule safely to avoid false positives.
			return opts, false
		}
	}

	// Only allow elemhide/generichide/specifichide when paired with @@...$document.
	if hasElemHide && !(isException && hasDoc) {
		return opts, false
	}
	return opts, true
}

func addResourceMask(opts *parsedOptions, mask resourceTypeMask, negated bool) {
	if negated {
		opts.excludeTypes |= mask
	} else {
		opts.includeTypes |= mask
	}
}

func (b *ruleBuilder) build() *compiledRuleSet {
	cos := b.cosmetic.build()
	domainCount := len(b.plainBlockDomains) + len(b.plainAllowDomains) + b.optDomainRuleCount
	cosmeticCount := cos.ruleCount
	totalCount := domainCount + b.patternRuleCount + cosmeticCount

	return &compiledRuleSet{
		plainBlockDomains: b.plainBlockDomains,
		plainAllowDomains: b.plainAllowDomains,
		optBlockDomains:   b.optBlockDomains,
		optAllowDomains:   b.optAllowDomains,
		docAllowDomains:   b.docAllowDomains,
		docAllowPatterns:  b.docAllowPatterns,
		patternBlock:      b.patternBlock,
		patternAllow:      b.patternAllow,
		cosmetic:          cos,
		totalRules:        totalCount,
		domainRules:       domainCount,
		cosmeticRules:     cosmeticCount,
	}
}

// compileSegments splits a pattern on '*' into non-empty literal/separator segments.
// Leading/trailing wildcards collapse cleanly; segments are lowercased unless matchCase is true.
func compileSegments(pattern string, matchCase bool) []string {
	if !matchCase {
		pattern = strings.ToLower(pattern)
	}
	if !strings.ContainsRune(pattern, '*') {
		if pattern == "" {
			return nil
		}
		return []string{pattern}
	}
	rawParts := strings.Split(pattern, "*")
	segs := make([]string, 0, len(rawParts))
	for _, p := range rawParts {
		if p != "" {
			segs = append(segs, p)
		}
	}
	return segs
}

// extractIndexToken finds the longest [a-z0-9] literal token (len >= 3) inside
// segments that is strictly bounded on both sides by non-alphanumeric separators
// or start/end anchors so it is guaranteed to appear verbatim in any matching URL.
func extractIndexToken(segments []string, anchorStart, anchorEnd bool) string {
	best := ""
	bestCommon := true
	for si, seg := range segments {
		n := len(seg)
		for i := 0; i < n; {
			if !isAlphaNum(seg[i]) {
				i++
				continue
			}
			start := i
			for i < n && isAlphaNum(seg[i]) {
				i++
			}
			end := i
			if end-start < 3 {
				continue
			}
			leftBounded := start > 0 || (si == 0 && anchorStart)
			rightBounded := end < n || (si == len(segments)-1 && anchorEnd)
			if !leftBounded || !rightBounded {
				continue
			}
			tok := strings.ToLower(seg[start:end])
			common := isCommonURLToken(tok)
			if best == "" || (bestCommon && !common) || (bestCommon == common && len(tok) > len(best)) {
				best = tok
				bestCommon = common
			}
		}
	}
	return best
}

func isCommonURLToken(tok string) bool {
	switch tok {
	case "http", "https", "www", "com", "net", "org", "html", "htm", "php", "cdn", "api", "static", "assets":
		return true
	}
	return false
}

// matchSegments performs zero-allocation wildcard + separator ('^') matching.
func matchSegments(text string, segments []string, anchorStart, anchorEnd, matchCase bool) bool {
	if len(segments) == 0 {
		return true
	}
	if len(segments) == 1 {
		seg := segments[0]
		switch {
		case anchorStart && anchorEnd:
			ok, endPos := matchSegmentAt(text, 0, seg, matchCase)
			return ok && endPos == len(text)
		case anchorStart:
			ok, _ := matchSegmentAt(text, 0, seg, matchCase)
			return ok
		case anchorEnd:
			return matchSegmentAtEnd(text, 0, seg, matchCase)
		default:
			_, ok := findSegment(text, 0, seg, matchCase)
			return ok
		}
	}

	pos := 0
	if anchorStart {
		ok, endPos := matchSegmentAt(text, 0, segments[0], matchCase)
		if !ok {
			return false
		}
		pos = endPos
	} else {
		endPos, ok := findSegment(text, 0, segments[0], matchCase)
		if !ok {
			return false
		}
		pos = endPos
	}

	lastIdx := len(segments) - 1
	for i := 1; i < lastIdx; i++ {
		endPos, ok := findSegment(text, pos, segments[i], matchCase)
		if !ok {
			return false
		}
		pos = endPos
	}

	lastSeg := segments[lastIdx]
	if anchorEnd {
		return matchSegmentAtEnd(text, pos, lastSeg, matchCase)
	}
	_, ok := findSegment(text, pos, lastSeg, matchCase)
	return ok
}

func matchSegmentAt(text string, pos int, seg string, matchCase bool) (bool, int) {
	tLen := len(text)
	for i := 0; i < len(seg); i++ {
		p := seg[i]
		if p == '^' {
			if pos == tLen {
				// '^' matches end-of-string only if no further characters follow in seg.
				if i == len(seg)-1 {
					return true, pos
				}
				return false, 0
			}
			if !isSeparatorByte(text[pos]) {
				return false, 0
			}
			pos++
			continue
		}
		if pos >= tLen {
			return false, 0
		}
		c := text[pos]
		if !matchCase && c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != p {
			return false, 0
		}
		pos++
	}
	return true, pos
}

func matchSegmentAtEnd(text string, minStart int, seg string, matchCase bool) bool {
	// Normal exact-length alignment at end of text.
	start := len(text) - len(seg)
	if start >= minStart {
		if ok, endPos := matchSegmentAt(text, start, seg, matchCase); ok && endPos == len(text) {
			return true
		}
	}
	// If segment ends with '^', the trailing '^' can match EOF (zero width).
	if len(seg) > 0 && seg[len(seg)-1] == '^' {
		startEOF := len(text) - (len(seg) - 1)
		if startEOF >= minStart {
			if ok, endPos := matchSegmentAt(text, startEOF, seg, matchCase); ok && endPos == len(text) {
				return true
			}
		}
	}
	return false
}

func findSegment(text string, from int, seg string, matchCase bool) (int, bool) {
	if len(seg) == 0 {
		return from, true
	}
	minLen := len(seg)
	if seg[len(seg)-1] == '^' {
		minLen--
	}
	limit := len(text) - minLen
	if limit < from {
		return 0, false
	}

	first := seg[0]
	if first == '^' {
		for pos := from; pos <= limit; pos++ {
			if ok, endPos := matchSegmentAt(text, pos, seg, matchCase); ok {
				return endPos, true
			}
		}
		return 0, false
	}

	if matchCase {
		for pos := from; pos <= limit; {
			off := strings.IndexByte(text[pos:limit+1], first)
			if off < 0 {
				return 0, false
			}
			pos += off
			if ok, endPos := matchSegmentAt(text, pos, seg, true); ok {
				return endPos, true
			}
			pos++
		}
		return 0, false
	}

	upperFirst := first
	if first >= 'a' && first <= 'z' {
		upperFirst = first - ('a' - 'A')
	}
	for pos := from; pos <= limit; pos++ {
		c := text[pos]
		if c != first && c != upperFirst {
			continue
		}
		if ok, endPos := matchSegmentAt(text, pos, seg, false); ok {
			return endPos, true
		}
	}
	return 0, false
}

func isSeparatorByte(b byte) bool {
	if (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') {
		return false
	}
	return b != '_' && b != '-' && b != '.' && b != '%'
}

func isAlphaNum(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

func isDomainChar(b byte) bool {
	return isAlphaNum(b) || b == '-' || b == '.'
}

func isValidFilterDomain(domain string) bool {
	if len(domain) < 3 || len(domain) > 253 {
		return false
	}
	if domain[0] == '.' || domain[len(domain)-1] == '.' || domain[0] == '-' || domain[len(domain)-1] == '-' {
		return false
	}
	hasDot := false
	prevDot := false
	for i := 0; i < len(domain); i++ {
		b := domain[i]
		if b == '.' {
			if prevDot {
				return false
			}
			hasDot = true
			prevDot = true
			continue
		}
		prevDot = false
		if !isAlphaNum(b) && b != '-' {
			return false
		}
	}
	return hasDot
}
