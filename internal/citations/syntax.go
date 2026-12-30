package citations

import (
	"strings"
)

// CiteItem represents a single citation inside a Pandoc-style bracket group.
type CiteItem struct {
	Key            string `json:"key"`
	Prefix         string `json:"prefix,omitempty"`
	Suffix         string `json:"suffix,omitempty"`
	Locator        string `json:"locator,omitempty"`
	Label          string `json:"label,omitempty"`
	SuppressAuthor bool   `json:"suppressAuthor,omitempty"`
	Narrative      bool   `json:"narrative,omitempty"`
}

// CiteGroup represents a bracketed citation cluster such as [@a, p. 42; @b].
type CiteGroup struct {
	Raw   string     `json:"raw"`
	Start int        `json:"start"`
	End   int        `json:"end"`
	Items []CiteItem `json:"items"`
}

type locatorAlias struct {
	prefix string
	label  string
}

// Ordered longest-first so "pp." matches before "p.", "chapter" before "ch.", etc.
var locatorAliases = []locatorAlias{
	{"paragraphs", "para."},
	{"paragraph", "para."},
	{"sections", "sec."},
	{"section", "sec."},
	{"chapters", "ch."},
	{"chapter", "ch."},
	{"figures", "fig."},
	{"figure", "fig."},
	{"volumes", "vol."},
	{"volume", "vol."},
	{"numbers", "no."},
	{"number", "no."},
	{"pages", "pp."},
	{"page", "p."},
	{"lines", "ll."},
	{"line", "l."},
	{"para.", "para."},
	{"chap.", "ch."},
	{"sec.", "sec."},
	{"fig.", "fig."},
	{"vol.", "vol."},
	{"pp.", "pp."},
	{"ch.", "ch."},
	{"no.", "no."},
	{"ll.", "ll."},
	{"p.", "p."},
	{"l.", "l."},
}

// ParseCitations extracts Pandoc-style bracketed citation groups from text.
//
// Supported forms:
//   - [@smith2024]
//   - [@smith2024, p. 42]
//   - [-@smith2024]
//   - [+@smith2024]
//   - [see @smith2024, pp. 12–15, for details; @ali2023, ch. 3]
//
// Rejects markdown links [text](url), reference links [text][ref], footnotes [^1],
// emails [foo@bar.com], and inline backtick code spans.
func ParseCitations(text string) []CiteGroup {
	var groups []CiteGroup
	n := len(text)
	i := 0
	for i < n {
		// Skip balanced single-line inline code spans (`...`).
		if text[i] == '`' {
			endTick := findInlineCodeEnd(text, i)
			if endTick > i {
				i = endTick
				continue
			}
		}
		if text[i] != '[' {
			i++
			continue
		}
		// Skip escaped bracket \[
		if i > 0 && text[i-1] == '\\' {
			i++
			continue
		}
		// Find matching closing ']' on the same paragraph (no unescaped nested '[' or double newline).
		closeIdx := findBracketClose(text, i)
		if closeIdx < 0 {
			i++
			continue
		}
		// Reject markdown inline/reference links: [text](url) or [text][ref].
		if closeIdx+1 < n && (text[closeIdx+1] == '(' || text[closeIdx+1] == '[') {
			i = closeIdx + 1
			continue
		}

		inner := text[i+1 : closeIdx]
		if items, ok := parseBracketInner(inner); ok && len(items) > 0 {
			groups = append(groups, CiteGroup{
				Raw:   text[i : closeIdx+1],
				Start: i,
				End:   closeIdx + 1,
				Items: items,
			})
			i = closeIdx + 1
			continue
		}
		i++
	}
	return groups
}

func findInlineCodeEnd(text string, start int) int {
	n := len(text)
	tickCount := 0
	j := start
	for j < n && text[j] == '`' {
		tickCount++
		j++
	}
	for j < n {
		if text[j] == '\n' {
			// Don't swallow across lines for stray ticks; allow fenced blocks only if 3+ ticks.
			if tickCount < 3 {
				return -1
			}
		}
		if text[j] == '`' {
			run := 0
			for j < n && text[j] == '`' {
				run++
				j++
			}
			if run == tickCount {
				return j
			}
			continue
		}
		j++
	}
	return -1
}

func findBracketClose(text string, openIdx int) int {
	n := len(text)
	for j := openIdx + 1; j < n; j++ {
		c := text[j]
		if c == '\\' && j+1 < n {
			j++
			continue
		}
		if c == '[' {
			return -1
		}
		if c == '\n' && j+1 < n && text[j+1] == '\n' {
			return -1
		}
		if c == ']' {
			return j
		}
	}
	return -1
}

func parseBracketInner(inner string) ([]CiteItem, bool) {
	trimmed := strings.TrimSpace(inner)
	if trimmed == "" || strings.HasPrefix(trimmed, "^") {
		return nil, false
	}
	// Quick pre-check: must contain '@'.
	if !strings.ContainsRune(trimmed, '@') {
		return nil, false
	}

	parts := strings.Split(inner, ";")
	items := make([]CiteItem, 0, len(parts))
	for _, part := range parts {
		item, ok := parseCiteSegment(part)
		if !ok {
			return nil, false
		}
		items = append(items, item)
	}
	return items, true
}

func parseCiteSegment(seg string) (CiteItem, bool) {
	s := strings.TrimSpace(seg)
	if s == "" {
		return CiteItem{}, false
	}

	// Find the first valid citation marker (@key, -@key, +@key).
	markerPos := -1
	suppress := false
	narrative := false
	atPos := -1

	for i := 0; i < len(s); i++ {
		if s[i] != '@' {
			continue
		}
		// Check character immediately before '@'.
		if i == 0 {
			markerPos = 0
			atPos = 0
			break
		}
		prev := s[i-1]
		if prev == '-' || prev == '+' {
			// Valid modifier ONLY if at start of segment or preceded by whitespace.
			if i-1 == 0 || isASCIIWhitespace(s[i-2]) {
				markerPos = i - 1
				atPos = i
				suppress = prev == '-'
				narrative = prev == '+'
				break
			}
			// Otherwise part of an email local part like user-name@example.com.
			continue
		}
		if isASCIIWhitespace(prev) {
			markerPos = i
			atPos = i
			break
		}
		// Preceded by email/word character (e.g. foo@bar.com) -> not a cite marker.
	}

	if atPos < 0 {
		return CiteItem{}, false
	}

	prefix := strings.TrimSpace(s[:markerPos])

	// Parse citekey starting at atPos+1.
	keyStart := atPos + 1
	if keyStart >= len(s) || !isCiteKeyStart(s[keyStart]) {
		return CiteItem{}, false
	}
	keyEnd := keyStart + 1
	for keyEnd < len(s) && isCiteKeyChar(s[keyEnd]) {
		keyEnd++
	}
	// Trim trailing punctuation from key (., :, -).
	for keyEnd > keyStart && (s[keyEnd-1] == '.' || s[keyEnd-1] == ':' || s[keyEnd-1] == '-') {
		keyEnd--
	}
	key := s[keyStart:keyEnd]
	if key == "" {
		return CiteItem{}, false
	}
	// Reject if next char is '@' (malformed double @).
	if keyEnd < len(s) && s[keyEnd] == '@' {
		return CiteItem{}, false
	}

	rest := strings.TrimSpace(s[keyEnd:])
	label, locator, suffix := parseLocatorAndSuffix(rest)

	return CiteItem{
		Key:            key,
		Prefix:         prefix,
		Suffix:         suffix,
		Locator:        locator,
		Label:          label,
		SuppressAuthor: suppress,
		Narrative:      narrative,
	}, true
}

func parseLocatorAndSuffix(rest string) (label, locator, suffix string) {
	if rest == "" {
		return "", "", ""
	}
	hadComma := false
	if strings.HasPrefix(rest, ",") {
		hadComma = true
		rest = strings.TrimSpace(rest[1:])
	}
	if rest == "" {
		return "", "", ""
	}

	// Check for known locator label at start of rest.
	lowerRest := strings.ToLower(rest)
	for _, alias := range locatorAliases {
		if !strings.HasPrefix(lowerRest, alias.prefix) {
			continue
		}
		after := rest[len(alias.prefix):]
		// Must be followed by whitespace, or for dotted labels like "p.42" a digit.
		if after == "" {
			continue
		}
		if isASCIIWhitespace(after[0]) {
			after = strings.TrimSpace(after)
		} else if strings.HasSuffix(alias.prefix, ".") && isASCIIDigitByte(after[0]) {
			// allow "p.42"
		} else {
			continue
		}
		loc, suf := splitLocatorValue(after)
		if loc != "" {
			return alias.label, loc, suf
		}
	}

	// Bare numeric locator after comma, e.g. [@smith2024, 42] or [@smith2024, 12-15, emphasis].
	if hadComma {
		loc, suf := splitBareNumericLocator(rest)
		if loc != "" {
			return "", loc, suf
		}
	}

	return "", "", rest
}

func splitLocatorValue(s string) (locator, suffix string) {
	if s == "" {
		return "", ""
	}
	// If there's a comma, check if the part before the comma is a clean locator value.
	if commaIdx := strings.IndexByte(s, ','); commaIdx >= 0 {
		cand := strings.TrimSpace(s[:commaIdx])
		if isLocatorValue(cand) {
			return cand, strings.TrimSpace(s[commaIdx+1:])
		}
	}
	// Otherwise check if entire string is a locator value.
	if isLocatorValue(s) {
		return s, ""
	}
	// Otherwise take the first whitespace-delimited token if it's a locator value.
	if spIdx := strings.IndexAny(s, " \t"); spIdx > 0 {
		cand := strings.TrimSpace(s[:spIdx])
		if isLocatorValue(cand) {
			return cand, strings.TrimSpace(s[spIdx+1:])
		}
	}
	return "", s
}

func splitBareNumericLocator(s string) (locator, suffix string) {
	if commaIdx := strings.IndexByte(s, ','); commaIdx >= 0 {
		cand := strings.TrimSpace(s[:commaIdx])
		if isBareNumericLocator(cand) {
			return cand, strings.TrimSpace(s[commaIdx+1:])
		}
	}
	if isBareNumericLocator(s) {
		return s, ""
	}
	return "", s
}

func isBareNumericLocator(s string) bool {
	if s == "" {
		return false
	}
	hasDigit := false
	for _, r := range s {
		if r >= '0' && r <= '9' {
			hasDigit = true
		} else if r == '-' || r == '–' || r == '.' {
			continue
		} else {
			return false
		}
	}
	return hasDigit
}

func isLocatorValue(s string) bool {
	if s == "" {
		return false
	}
	// Accept digits, roman numerals, ranges (12-15, 12–15), section dots (3.2), lettered pages (S1-S4, 42a, iv-x).
	hasAlphaNum := false
	hasDigitOrRoman := false
	for _, r := range s {
		if r >= '0' && r <= '9' {
			hasAlphaNum = true
			hasDigitOrRoman = true
		} else if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			hasAlphaNum = true
			if strings.ContainsRune("ivxlcdmIVXLCDM", r) {
				hasDigitOrRoman = true
			}
		} else if r == '-' || r == '–' || r == '.' || r == ':' {
			continue
		} else {
			return false
		}
	}
	return hasAlphaNum && hasDigitOrRoman
}

func isCiteKeyStart(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_'
}

func isCiteKeyChar(b byte) bool {
	return isCiteKeyStart(b) || b == '.' || b == ':' || b == '-'
}

func isASCIIWhitespace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r'
}

func isASCIIDigitByte(b byte) bool {
	return b >= '0' && b <= '9'
}
