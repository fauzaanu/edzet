package adblock

import (
	"strings"
)

const (
	maxCosmeticSelectorLen = 512
	cosmeticChunkSize      = 500
)

type cosmeticRule struct {
	selector string
	domains  domainMatcher
}

type cosmeticSet struct {
	genericSelectors  []string
	genericNegated    []cosmeticRule
	domainRules       map[string][]cosmeticRule
	domainExceptions  map[string][]cosmeticRule
	genericExceptions []cosmeticRule // negated-only exceptions like ~safe.com#@#.ad

	defaultGenericCSS string
	ruleCount         int
}

type cosmeticBuilder struct {
	genericOrder      []string
	genericSeen       map[string]struct{}
	genericNegated    []cosmeticRule
	domainRules       map[string][]cosmeticRule
	globalExceptions  map[string]struct{}
	domainExceptions  map[string][]cosmeticRule
	genericExceptions []cosmeticRule
	ruleCount         int
}

func newCosmeticBuilder() *cosmeticBuilder {
	return &cosmeticBuilder{
		genericSeen:      make(map[string]struct{}, 64),
		domainRules:      make(map[string][]cosmeticRule, 32),
		globalExceptions: make(map[string]struct{}, 16),
		domainExceptions: make(map[string][]cosmeticRule, 16),
	}
}

// tryParseCosmetic parses cosmetic hiding and exception lines.
// Returns true if the line was recognized as cosmetic syntax (valid or skipped
// unsupported extended cosmetic syntax) so it is never misparsed as a network rule.
func (b *ruleBuilder) tryParseCosmetic(line string) bool {
	markerIdx, markerLen, isException, supported := findCosmeticMarker(line)
	if markerIdx < 0 {
		return false
	}
	if !supported {
		return true
	}

	domainPart := strings.TrimSpace(line[:markerIdx])
	selector := strings.TrimSpace(line[markerIdx+markerLen:])

	if !isSafeCosmeticSelector(selector) {
		return true
	}

	if domainPart == "" {
		if isException {
			b.cosmetic.addGlobalException(selector)
		} else {
			b.cosmetic.addGeneric(selector)
		}
		return true
	}

	dm, ok := parseCosmeticDomains(domainPart)
	if !ok {
		return true
	}
	if isException {
		b.cosmetic.addDomainException(selector, dm)
	} else {
		b.cosmetic.addDomainRule(selector, dm)
	}
	return true
}

// findCosmeticMarker detects cosmetic delimiters (##, #@#, and unsupported
// extended markers like #?#, #$#, #%#, #@?#, etc.) outside URL fragments.
func findCosmeticMarker(line string) (idx int, markerLen int, isException bool, supported bool) {
	// Fast reject if line has no '#' at all.
	firstHash := strings.IndexByte(line, '#')
	if firstHash < 0 {
		return -1, 0, false, false
	}

	// Only domain lists (or empty) may precede cosmetic markers; URL/network rules
	// starting with @@, ||, /, |, or containing :// are network rules.
	prefix := line[:firstHash]
	if prefix != "" {
		if strings.HasPrefix(prefix, "@@") ||
			strings.HasPrefix(prefix, "||") ||
			strings.Contains(prefix, "://") ||
			strings.IndexByte(prefix, '/') >= 0 ||
			strings.IndexByte(prefix, '$') >= 0 {
			return -1, 0, false, false
		}
	}

	rest := line[firstHash:]
	switch {
	case strings.HasPrefix(rest, "#@#"):
		return firstHash, 3, true, true
	case strings.HasPrefix(rest, "##"):
		// Skip uBlock scriptlets: ##+js(...)
		if strings.HasPrefix(rest[2:], "+js(") {
			return firstHash, 2, false, false
		}
		return firstHash, 2, false, true
	case strings.HasPrefix(rest, "#@?#"),
		strings.HasPrefix(rest, "#@$#"),
		strings.HasPrefix(rest, "#@%#"),
		strings.HasPrefix(rest, "#?#"),
		strings.HasPrefix(rest, "#$#"),
		strings.HasPrefix(rest, "#%#"):
		return firstHash, 3, false, false
	default:
		return -1, 0, false, false
	}
}

func parseCosmeticDomains(domainPart string) (domainMatcher, bool) {
	var dm domainMatcher
	parts := strings.Split(domainPart, ",")
	for _, raw := range parts {
		d := strings.TrimSpace(raw)
		if d == "" {
			continue
		}
		neg := false
		if d[0] == '~' {
			neg = true
			d = d[1:]
		}
		d = strings.ToLower(strings.TrimRight(d, "."))
		if !isValidFilterDomain(d) {
			return dm, false
		}
		if neg {
			dm.exclude = append(dm.exclude, d)
		} else {
			dm.include = append(dm.include, d)
		}
	}
	if dm.empty() {
		return dm, false
	}
	return dm, true
}

func (cb *cosmeticBuilder) addGeneric(selector string) {
	if _, exists := cb.genericSeen[selector]; exists {
		return
	}
	cb.genericSeen[selector] = struct{}{}
	cb.genericOrder = append(cb.genericOrder, selector)
	cb.ruleCount++
}

func (cb *cosmeticBuilder) addGlobalException(selector string) {
	if _, exists := cb.globalExceptions[selector]; exists {
		return
	}
	cb.globalExceptions[selector] = struct{}{}
	cb.ruleCount++
}

func (cb *cosmeticBuilder) addDomainRule(selector string, dm domainMatcher) {
	rule := cosmeticRule{selector: selector, domains: dm}
	if len(dm.include) == 0 {
		cb.genericNegated = append(cb.genericNegated, rule)
	} else {
		for _, dom := range dm.include {
			cb.domainRules[dom] = append(cb.domainRules[dom], rule)
		}
	}
	cb.ruleCount++
}

func (cb *cosmeticBuilder) addDomainException(selector string, dm domainMatcher) {
	rule := cosmeticRule{selector: selector, domains: dm}
	if len(dm.include) == 0 {
		cb.genericExceptions = append(cb.genericExceptions, rule)
	} else {
		for _, dom := range dm.include {
			cb.domainExceptions[dom] = append(cb.domainExceptions[dom], rule)
		}
	}
	cb.ruleCount++
}

func (cb *cosmeticBuilder) build() *cosmeticSet {
	generics := make([]string, 0, len(cb.genericOrder))
	for _, sel := range cb.genericOrder {
		if _, excepted := cb.globalExceptions[sel]; excepted {
			continue
		}
		generics = append(generics, sel)
	}

	cs := &cosmeticSet{
		genericSelectors:  generics,
		genericNegated:    cb.genericNegated,
		domainRules:       cb.domainRules,
		domainExceptions:  cb.domainExceptions,
		genericExceptions: cb.genericExceptions,
		ruleCount:         cb.ruleCount,
	}
	if len(generics) > 0 && len(cs.genericNegated) == 0 && len(cs.genericExceptions) == 0 {
		cs.defaultGenericCSS = formatCosmeticCSS(generics)
	}
	return cs
}

func (cs *cosmeticSet) cssForHost(pageHost string) string {
	if cs == nil {
		return ""
	}

	// Zero-allocation fast path when host has no domain-specific rules or exceptions
	// and there are no negated-only cosmetic rules.
	if cs.defaultGenericCSS != "" && !cs.hasHostSpecificEntry(pageHost) {
		return cs.defaultGenericCSS
	}

	var exceptions map[string]struct{}
	addException := func(sel string) {
		if exceptions == nil {
			exceptions = make(map[string]struct{}, 8)
		}
		exceptions[sel] = struct{}{}
	}

	for _, rule := range cs.genericExceptions {
		if rule.domains.matches(pageHost) {
			addException(rule.selector)
		}
	}

	if len(cs.domainExceptions) > 0 && pageHost != "" {
		walkHostSuffixes(pageHost, func(suffix string) bool {
			for _, rule := range cs.domainExceptions[suffix] {
				if rule.domains.matches(pageHost) {
					addException(rule.selector)
				}
			}
			return true
		})
	}

	selectors := make([]string, 0, len(cs.genericSelectors)+8)
	var seen map[string]struct{}
	addSelector := func(sel string) {
		if exceptions != nil {
			if _, exc := exceptions[sel]; exc {
				return
			}
		}
		if seen == nil {
			seen = make(map[string]struct{}, len(cs.genericSelectors)+8)
		}
		if _, dup := seen[sel]; dup {
			return
		}
		seen[sel] = struct{}{}
		selectors = append(selectors, sel)
	}

	for _, sel := range cs.genericSelectors {
		addSelector(sel)
	}
	for _, rule := range cs.genericNegated {
		if rule.domains.matches(pageHost) {
			addSelector(rule.selector)
		}
	}
	if len(cs.domainRules) > 0 && pageHost != "" {
		walkHostSuffixes(pageHost, func(suffix string) bool {
			for _, rule := range cs.domainRules[suffix] {
				if rule.domains.matches(pageHost) {
					addSelector(rule.selector)
				}
			}
			return true
		})
	}

	if len(selectors) == 0 {
		return ""
	}
	return formatCosmeticCSS(selectors)
}

func (cs *cosmeticSet) hasHostSpecificEntry(pageHost string) bool {
	if pageHost == "" || (len(cs.domainRules) == 0 && len(cs.domainExceptions) == 0) {
		return false
	}
	found := false
	walkHostSuffixes(pageHost, func(suffix string) bool {
		if len(cs.domainRules[suffix]) > 0 || len(cs.domainExceptions[suffix]) > 0 {
			found = true
			return false
		}
		return true
	})
	return found
}

func formatCosmeticCSS(selectors []string) string {
	if len(selectors) == 0 {
		return ""
	}
	var sb strings.Builder
	// Pre-size roughly to avoid repeated growth.
	approx := len(selectors)*24 + 32
	sb.Grow(approx)
	for start := 0; start < len(selectors); start += cosmeticChunkSize {
		end := start + cosmeticChunkSize
		if end > len(selectors) {
			end = len(selectors)
		}
		if start > 0 {
			sb.WriteByte('\n')
		}
		for i := start; i < end; i++ {
			if i > start {
				sb.WriteString(", ")
			}
			sb.WriteString(selectors[i])
		}
		sb.WriteString(" { display: none !important; }")
	}
	return sb.String()
}

// isSafeCosmeticSelector ensures a selector cannot break out of a CSS rule block,
// inject arbitrary styles/URLs, or contain unsupported procedural extensions.
func isSafeCosmeticSelector(sel string) bool {
	if sel == "" || len(sel) > maxCosmeticSelectorLen {
		return false
	}
	// Reject CSS block breakout, control characters, and backslash escapes.
	for i := 0; i < len(sel); i++ {
		b := sel[i]
		if b < 0x20 || b == 0x7f {
			return false
		}
		switch b {
		case '{', '}', ';', '<', '\\':
			return false
		}
	}

	lower := strings.ToLower(sel)
	// Reject dangerous CSS constructs and non-standard procedural pseudo-classes.
	badSubstrings := []string{
		"@import",
		"expression(",
		"javascript:",
		"url(",
		":has-text(",
		":-abp-",
		":xpath(",
		":upward(",
		":matches-css",
		":style(",
		":remove(",
		":watch-attr(",
	}
	for _, bad := range badSubstrings {
		if strings.Contains(lower, bad) {
			return false
		}
	}

	// Ensure quotes, brackets, and parentheses are balanced.
	var quote byte
	parenDepth := 0
	bracketDepth := 0
	for i := 0; i < len(sel); i++ {
		b := sel[i]
		if quote != 0 {
			if b == quote {
				quote = 0
			}
			continue
		}
		switch b {
		case '\'', '"':
			quote = b
		case '(':
			parenDepth++
		case ')':
			parenDepth--
			if parenDepth < 0 {
				return false
			}
		case '[':
			bracketDepth++
		case ']':
			bracketDepth--
			if bracketDepth < 0 {
				return false
			}
		}
	}
	return quote == 0 && parenDepth == 0 && bracketDepth == 0
}
