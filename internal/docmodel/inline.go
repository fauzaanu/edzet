package docmodel

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"edzet/internal/citations"
)

var (
	footnoteRefPat = regexp.MustCompile(`^\[\^([^\]\t\n\f\r ]{1,64})\]`)
	autolinkPat    = regexp.MustCompile(`^<([A-Za-z][A-Za-z0-9+.-]{1,31}:[^ \t\n<>]*)>`)
	emailLinkPat   = regexp.MustCompile("^<([A-Za-z0-9.!#$%&'*+/=?^_`{|}~-]+@[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?(?:\\.[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?)*)>")
	bareURLPat     = regexp.MustCompile(`^https?://[^ \t\n<]+`)
	fieldTokenPat  = regexp.MustCompile(`^\{(page|pages|sectionpages|title|date|date:iso|date:long|date:dv|check|checked|datefield|br|tab)\}`)
	blankTokenPat  = regexp.MustCompile(`^\{blank:([^}\t\n ]{1,16})\}`)
	selectTokenPat = regexp.MustCompile(`^\{select:"((?:[^"\\\n]|\\.){1,500})"\}`)
	pagerefPat     = regexp.MustCompile(`^\{pageref:([\p{L}\p{N}_-]{1,64})\}`)
)

func isASCIIPunct(c byte) bool {
	return c >= '!' && c <= '/' || c >= ':' && c <= '@' || c >= '[' && c <= '`' || c >= '{' && c <= '~'
}

func isSpaceByte(c byte) bool { return c == ' ' || c == '\t' || c == '\n' }

func isASCIIAlnum(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

// alnumBefore reports whether the character before i is a letter or digit.
func alnumBefore(s string, i int) bool {
	if i <= 0 {
		return false
	}
	r, _ := utf8.DecodeLastRuneInString(s[:i])
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

// alnumAt reports whether the character at i is a letter or digit.
func alnumAt(s string, i int) bool {
	if i >= len(s) {
		return false
	}
	r, _ := utf8.DecodeRuneInString(s[i:])
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

type inlineParser struct {
	p    *parser
	line int
}

func (p *parser) inlines(s string, line int) []*Inline {
	ip := &inlineParser{p: p, line: line}
	return ip.parse(s, 0)
}

func textNode(s string) *Inline { return &Inline{Kind: InlineText, Text: s} }

func mergeText(in []*Inline) []*Inline {
	var out []*Inline
	for _, node := range in {
		if node.Kind == InlineText && len(out) > 0 && out[len(out)-1].Kind == InlineText {
			out[len(out)-1] = textNode(out[len(out)-1].Text + node.Text)
			continue
		}
		if node.Kind == InlineText && node.Text == "" {
			continue
		}
		out = append(out, node)
	}
	return out
}

// inlineScanCache tracks per-parse failure watermarks so unmatched delimiters
// scan each suffix of s at most once (O(L) total instead of O(L^2)).
type inlineScanCache struct {
	lenS             int
	noCodeSmall      [8]int
	noCodeLarge      map[int]int
	noEmph           [6]int
	noPair           [2]int
	noDisplayMath    int
	noInlineMathFrom int
	noInlineMathStop int
	noBracket        map[int]bool
	noCloseParen     int
}

func newInlineScanCache(s string) inlineScanCache {
	unset := len(s) + 1
	return inlineScanCache{
		lenS:             len(s),
		noEmph:           [6]int{unset, unset, unset, unset, unset, unset},
		noPair:           [2]int{unset, unset},
		noDisplayMath:    unset,
		noInlineMathFrom: unset,
		noCloseParen:     unset,
	}
}

func (sc *inlineScanCache) codeLimit(n int) int {
	if n < len(sc.noCodeSmall) {
		if v := sc.noCodeSmall[n]; v > 0 {
			return v
		}
		return sc.lenS + 1
	}
	if sc.noCodeLarge != nil {
		if v, ok := sc.noCodeLarge[n]; ok {
			return v
		}
	}
	return sc.lenS + 1
}

func (sc *inlineScanCache) setCodeLimit(n, from int) {
	if from <= 0 {
		from = 1
	}
	if n < len(sc.noCodeSmall) {
		if sc.noCodeSmall[n] == 0 || from < sc.noCodeSmall[n] {
			sc.noCodeSmall[n] = from
		}
		return
	}
	if sc.noCodeLarge == nil {
		sc.noCodeLarge = make(map[int]int, 4)
	}
	if cur, ok := sc.noCodeLarge[n]; !ok || from < cur {
		sc.noCodeLarge[n] = from
	}
}

// codeSpanEnd returns the end of the code span starting at s[i] == '`', or -1.
func codeSpanEnd(s string, i int) (contentStart, contentEnd, end int) {
	return codeSpanEndCached(s, i, nil)
}

func codeSpanEndCached(s string, i int, sc *inlineScanCache) (contentStart, contentEnd, end int) {
	n := 0
	for i+n < len(s) && s[i+n] == '`' {
		n++
	}
	from := i + n
	limit := len(s)
	if sc != nil {
		cl := sc.codeLimit(n)
		if from >= cl {
			return -1, -1, from
		}
		if cl < limit {
			limit = cl
		}
	}
	j := from
	for j < limit {
		if s[j] != '`' {
			j++
			continue
		}
		m := 0
		for j+m < len(s) && s[j+m] == '`' {
			m++
		}
		if m == n {
			return from, j, j + m
		}
		j += m
	}
	if sc != nil {
		sc.setCodeLimit(n, from)
	}
	return -1, -1, from
}

func (ip *inlineParser) parse(s string, depth int) []*Inline {
	var out []*Inline
	var text strings.Builder
	flush := func() {
		if text.Len() > 0 {
			out = append(out, textNode(text.String()))
			text.Reset()
		}
	}
	emit := func(in *Inline) {
		flush()
		out = append(out, in)
	}
	d2 := ip.p.dialect >= 2
	nested := depth < schema.Limits.InlineDepth
	sc := newInlineScanCache(s)
	i := 0
	for i < len(s) {
		c := s[i]
		switch {
		case c == '\\':
			if i+1 < len(s) && s[i+1] == '\n' {
				emit(&Inline{Kind: InlineBreak})
				i += 2
				continue
			}
			if i+1 < len(s) && isASCIIPunct(s[i+1]) {
				text.WriteByte(s[i+1])
				i += 2
				continue
			}
			text.WriteByte(c)
			i++
		case c == '\n':
			emit(&Inline{Kind: InlineBreak})
			i++
		case c == '\t' && d2:
			emit(&Inline{Kind: InlineTab})
			i++
		case c == '`':
			start, stop, end := codeSpanEndCached(s, i, &sc)
			if start < 0 {
				text.WriteString(s[i:end])
				i = end
				continue
			}
			content := strings.ReplaceAll(s[start:stop], "\n", " ")
			if len(content) >= 2 && content[0] == ' ' && content[len(content)-1] == ' ' && strings.Trim(content, " ") != "" {
				content = content[1 : len(content)-1]
			}
			emit(&Inline{Kind: InlineCode, Text: content})
			i = end
		case c == '$' && d2:
			if node, end := ip.math(s, i, &sc); node != nil {
				emit(node)
				i = end
				continue
			}
			text.WriteByte(c)
			i++
		case c == '!' && i+1 < len(s) && s[i+1] == '[' && nested:
			if node, end := ip.bracket(s, i, true, depth, &sc); node != nil {
				emit(node)
				i = end
				continue
			}
			text.WriteByte(c)
			i++
		case c == '[' && nested:
			if node, end := ip.bracket(s, i, false, depth, &sc); node != nil {
				emit(node)
				i = end
				continue
			}
			text.WriteByte(c)
			i++
		case c == '<':
			if m := autolinkPat.FindStringSubmatch(s[i:]); m != nil {
				emit(&Inline{Kind: InlineLink, Href: m[1], Children: []*Inline{textNode(m[1])}})
				i += len(m[0])
				continue
			}
			if m := emailLinkPat.FindStringSubmatch(s[i:]); m != nil {
				emit(&Inline{Kind: InlineLink, Href: "mailto:" + m[1], Children: []*Inline{textNode(m[1])}})
				i += len(m[0])
				continue
			}
			text.WriteByte(c)
			i++
		case c == '{' && d2:
			if node, end := ip.token(s, i); node != nil {
				emit(node)
				i = end
				continue
			}
			text.WriteByte(c)
			i++
		case (c == '*' || c == '_') && nested:
			if node, end := ip.emphasis(s, i, depth, &sc); node != nil {
				emit(node)
				i = end
				continue
			}
			r := runLength(s, i, c)
			text.WriteString(s[i : i+r])
			i += r
		case (c == '~' || c == '=') && nested:
			if node, end := ip.pair(s, i, c, depth, &sc); node != nil {
				emit(node)
				i = end
				continue
			}
			r := runLength(s, i, c)
			text.WriteString(s[i : i+r])
			i += r
		case c == 'h' && !(i > 0 && isASCIIAlnum(s[i-1])):
			if m := bareURLPat.FindString(s[i:]); m != "" {
				url := trimURL(m)
				if len(url) > strings.Index(url, "://")+3 {
					emit(&Inline{Kind: InlineLink, Href: url, Children: []*Inline{textNode(url)}})
					i += len(url)
					continue
				}
			}
			text.WriteByte(c)
			i++
		default:
			text.WriteByte(c)
			i++
		}
	}
	flush()
	return mergeText(out)
}

func runLength(s string, i int, c byte) int {
	n := 0
	for i+n < len(s) && s[i+n] == c {
		n++
	}
	return n
}

func trimURL(url string) string {
	for len(url) > 0 {
		last := url[len(url)-1]
		if strings.IndexByte(".,:;!?\"'*_~", last) >= 0 {
			url = url[:len(url)-1]
			continue
		}
		if last == ')' && strings.Count(url, "(") < strings.Count(url, ")") {
			url = url[:len(url)-1]
			continue
		}
		break
	}
	return url
}

func (ip *inlineParser) math(s string, i int, sc *inlineScanCache) (*Inline, int) {
	if i+1 < len(s) && s[i+1] == '$' {
		if sc != nil && i+2 >= sc.noDisplayMath {
			return nil, 0
		}
		end := strings.Index(s[i+2:], "$$")
		if end < 0 {
			if sc != nil && i+2 < sc.noDisplayMath {
				sc.noDisplayMath = i + 2
			}
			return nil, 0
		}
		if end == 0 {
			return nil, 0
		}
		content := strings.TrimSpace(s[i+2 : i+2+end])
		if content == "" {
			return nil, 0
		}
		return &Inline{Kind: InlineMath, Text: content, Field: "display"}, i + 2 + end + 2
	}
	if i+1 >= len(s) || isSpaceByte(s[i+1]) {
		return nil, 0
	}
	if sc != nil && i+1 >= sc.noInlineMathFrom && i+1 <= sc.noInlineMathStop {
		return nil, 0
	}
	safeFrom := i + 1
	stop := len(s)
	for j := i + 1; j < len(s); j++ {
		switch s[j] {
		case '\\':
			if j+1 < len(s) && (s[j+1] == '$' || s[j+1] == '\n' || s[j+1] == '\\') {
				safeFrom = j + 2
			}
			j++
		case '\n':
			stop = j
			if sc != nil {
				sc.noInlineMathFrom = safeFrom
				sc.noInlineMathStop = stop
			}
			return nil, 0
		case '$':
			if !isSpaceByte(s[j-1]) && !(j+1 < len(s) && s[j+1] >= '0' && s[j+1] <= '9') {
				return &Inline{Kind: InlineMath, Text: s[i+1 : j]}, j + 1
			}
		}
	}
	if sc != nil {
		sc.noInlineMathFrom = safeFrom
		sc.noInlineMathStop = stop
	}
	return nil, 0
}

// bracketEnd finds the "]" matching s[i] == '['.
func bracketEnd(s string, i int, sc *inlineScanCache) int {
	if sc != nil && sc.noBracket[i] {
		return -1
	}
	depth := 0
	var stack []int
	lastSkippedEnd := i
	for j := i; j < len(s); j++ {
		switch s[j] {
		case '\\':
			if j+1 < len(s) && (s[j+1] == '[' || s[j+1] == ']' || s[j+1] == '`' || s[j+1] == '\\') {
				lastSkippedEnd = j + 2
			}
			j++
		case '`':
			if start, _, end := codeSpanEndCached(s, j, sc); start >= 0 {
				lastSkippedEnd = end
				j = end - 1
			} else {
				j = end - 1
			}
		case '[':
			depth++
			if sc != nil {
				stack = append(stack, j)
			}
		case ']':
			depth--
			if sc != nil && len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
			if depth == 0 {
				return j
			}
		}
	}
	if sc != nil && len(stack) > 0 {
		if sc.noBracket == nil {
			sc.noBracket = make(map[int]bool, len(stack))
		}
		for _, pos := range stack {
			if pos >= lastSkippedEnd {
				sc.noBracket[pos] = true
			}
		}
	}
	return -1
}

func unescapeText(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var out strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) && isASCIIPunct(s[i+1]) {
			i++
		}
		out.WriteByte(s[i])
	}
	return out.String()
}

// destination parses "(dest "title")" starting at s[i] == '('.
func destination(s string, i int) (href, title string, end int, ok bool) {
	j := i + 1
	skip := func() {
		for j < len(s) && isSpaceByte(s[j]) {
			j++
		}
	}
	skip()
	if j < len(s) && s[j] == '<' {
		k := strings.IndexAny(s[j+1:], ">\n")
		if k < 0 || s[j+1+k] != '>' {
			return "", "", 0, false
		}
		href = s[j+1 : j+1+k]
		j = j + 1 + k + 1
	} else {
		k := j
		parens := 0
		for k < len(s) {
			ch := s[k]
			if isSpaceByte(ch) {
				break
			}
			if ch == '\\' && k+1 < len(s) {
				k += 2
				continue
			}
			if ch == '(' {
				parens++
			} else if ch == ')' {
				if parens == 0 {
					break
				}
				parens--
			}
			k++
		}
		href = s[j:k]
		j = k
	}
	skip()
	if j < len(s) && (s[j] == '"' || s[j] == '\'' || s[j] == '(') {
		closeCh := s[j]
		if closeCh == '(' {
			closeCh = ')'
		}
		k := strings.IndexByte(s[j+1:], closeCh)
		if k < 0 {
			return "", "", 0, false
		}
		title = s[j+1 : j+1+k]
		j = j + 1 + k + 1
		skip()
	}
	if j >= len(s) || s[j] != ')' {
		return "", "", 0, false
	}
	return unescapeText(href), unescapeText(title), j + 1, true
}

func (ip *inlineParser) bracket(s string, i int, image bool, depth int, sc *inlineScanCache) (*Inline, int) {
	open := i
	if image {
		open = i + 1
	}
	d2 := ip.p.dialect >= 2
	if !image && d2 && open+1 < len(s) && s[open+1] == '^' {
		if m := footnoteRefPat.FindStringSubmatch(s[open:]); m != nil {
			return &Inline{Kind: InlineFootnoteRef, Arg: m[1]}, open + len(m[0])
		}
	}
	closeAt := bracketEnd(s, open, sc)
	if closeAt < 0 {
		return nil, 0
	}
	label := s[open+1 : closeAt]
	after := closeAt + 1
	var href, title string
	end := -1
	switch {
	case after < len(s) && s[after] == '(':
		if sc == nil || after+1 < sc.noCloseParen {
			h, t, e, ok := destination(s, after)
			if ok {
				href, title, end = h, t, e
			} else if sc != nil && strings.IndexByte(s[after+1:], ')') < 0 {
				sc.noCloseParen = after + 1
			}
		}
	case after < len(s) && s[after] == '[':
		k := strings.IndexByte(s[after+1:], ']')
		if k >= 0 {
			key := s[after+1 : after+1+k]
			if key == "" {
				key = label
			}
			if def, ok := ip.p.refs[normalizeLabel(key)]; ok {
				href, title, end = def.href, def.title, after+1+k+1
			}
		}
		if end < 0 {
			return nil, 0
		}
	case !image && d2 && after < len(s) && s[after] == '{':
		if e := attrListEnd(s, after); e > 0 {
			if items, ok := ParseAttrList(s[after:e]); ok {
				v := &validation{line: ip.line}
				id, style, props := v.validateItems(items, "span")
				ip.p.warnings = append(ip.p.warnings, v.warnings...)
				if id != "" {
					props["id"] = id
				}
				return &Inline{Kind: InlineSpan, Style: style, Attrs: nonEmpty(props), Children: ip.parse(label, depth+1)}, e
			}
		}
	}
	if end < 0 {
		if !image && strings.ContainsRune(label, '@') {
			raw := s[open : closeAt+1]
			if groups := citations.ParseCitations(raw); len(groups) == 1 && groups[0].Start == 0 && groups[0].End == len(raw) {
				keys := make([]string, 0, len(groups[0].Items))
				for _, item := range groups[0].Items {
					keys = append(keys, item.Key)
				}
				return &Inline{Kind: InlineCitation, Text: groups[0].Raw, Arg: strings.Join(keys, ",")}, after
			}
		}
		if def, ok := ip.p.refs[normalizeLabel(label)]; ok && label != "" {
			href, title, end = def.href, def.title, after
		} else {
			return nil, 0
		}
	}
	if image {
		node := &Inline{Kind: InlineImage, Href: href, Text: PlainText(ip.parse(label, depth+1)), Arg: title}
		if d2 && end < len(s) && s[end] == '{' {
			if e := attrListEnd(s, end); e > 0 {
				if items, ok := ParseAttrList(s[end:e]); ok {
					v := &validation{line: ip.line}
					id, style, props := v.validateItems(items, "inlineImage")
					ip.p.warnings = append(ip.p.warnings, v.warnings...)
					if id != "" {
						props["id"] = id
					}
					node.Style, node.Attrs = style, nonEmpty(props)
					end = e
				}
			}
		}
		return node, end
	}
	return &Inline{Kind: InlineLink, Href: href, Arg: title, Children: ip.parse(label, depth+1)}, end
}

func (ip *inlineParser) token(s string, i int) (*Inline, int) {
	rest := s[i:]
	if strings.HasPrefix(rest, "{{") {
		if node, end, warnings := parseMergeToken(s, i, ip.line); node != nil {
			ip.p.warnings = append(ip.p.warnings, warnings...)
			return node, end
		}
		return nil, 0
	}
	if m := fieldTokenPat.FindStringSubmatch(rest); m != nil {
		end := i + len(m[0])
		switch m[1] {
		case "br":
			return &Inline{Kind: InlineBreak}, end
		case "tab":
			return &Inline{Kind: InlineTab}, end
		case "check":
			return &Inline{Kind: InlineCheck}, end
		case "checked":
			return &Inline{Kind: InlineCheck, Attrs: Props{"checked": true}}, end
		}
		name, arg, _ := strings.Cut(m[1], ":")
		return &Inline{Kind: InlineField, Field: name, Arg: arg}, end
	}
	if m := blankTokenPat.FindStringSubmatch(rest); m != nil {
		value, problem := canonicalValue(findSpec("image", "width"), m[1])
		if problem != nil && !problem.clamped {
			return nil, 0
		}
		return &Inline{Kind: InlineBlank, Attrs: Props{"width": value}}, i + len(m[0])
	}
	if m := selectTokenPat.FindStringSubmatch(rest); m != nil {
		return &Inline{Kind: InlineSelect, Arg: unescapeText(m[1])}, i + len(m[0])
	}
	if m := pagerefPat.FindStringSubmatch(rest); m != nil {
		return &Inline{Kind: InlineField, Field: "pageref", Arg: m[1]}, i + len(m[0])
	}
	return nil, 0
}

// findCloser finds a closing delimiter run of k characters c, starting the
// search at from. A run of three may close one or two (its last k
// characters). Code spans and escapes are skipped.
func findCloser(s string, from int, c byte, k int, sc *inlineScanCache) int {
	slot := k - 1
	if c == '_' {
		slot += 3
	}
	limit := len(s)
	if sc != nil {
		if from >= sc.noEmph[slot] {
			return -1
		}
		if sc.noEmph[slot] < limit {
			limit = sc.noEmph[slot]
		}
	}
	safeFrom := from
	j := from
	for j < limit {
		ch := s[j]
		if ch == '\\' {
			if j+1 < len(s) && (s[j+1] == c || s[j+1] == '`' || s[j+1] == '\\') {
				safeFrom = j + 2
			}
			j += 2
			continue
		}
		if ch == '`' {
			start, _, end := codeSpanEndCached(s, j, sc)
			if start >= 0 {
				safeFrom = end
			}
			j = end
			continue
		}
		if ch != c {
			j++
			continue
		}
		r := runLength(s, j, c)
		if r == k || (r == 3 && k < 3) {
			cand := j + r - k
			okBefore := cand > from && !isSpaceByte(s[cand-1])
			okAfter := c != '_' || !alnumAt(s, j+r)
			if okBefore && okAfter {
				return cand
			}
		}
		j += r
	}
	if sc != nil && safeFrom < sc.noEmph[slot] {
		sc.noEmph[slot] = safeFrom
	}
	return -1
}

func (ip *inlineParser) emphasis(s string, i int, depth int, sc *inlineScanCache) (*Inline, int) {
	c := s[i]
	r := runLength(s, i, c)
	if c == '_' && alnumBefore(s, i) {
		return nil, 0
	}
	for _, k := range []int{3, 2, 1} {
		if r < k || i+k >= len(s) || isSpaceByte(s[i+k]) {
			continue
		}
		if r != k && r != 3 {
			continue
		}
		closeAt := findCloser(s, i+k, c, k, sc)
		if closeAt < 0 {
			continue
		}
		children := ip.parse(s[i+k:closeAt], depth+1)
		var node *Inline
		switch k {
		case 3:
			node = &Inline{Kind: InlineStrong, Children: []*Inline{{Kind: InlineEmph, Children: children}}}
		case 2:
			node = &Inline{Kind: InlineStrong, Children: children}
		default:
			node = &Inline{Kind: InlineEmph, Children: children}
		}
		return node, closeAt + k
	}
	return nil, 0
}

// pair parses ~~strike~~ and ==highlight==.
func (ip *inlineParser) pair(s string, i int, c byte, depth int, sc *inlineScanCache) (*Inline, int) {
	if runLength(s, i, c) != 2 || i+2 >= len(s) || isSpaceByte(s[i+2]) {
		return nil, 0
	}
	slot := 0
	if c == '=' {
		slot = 1
	}
	from := i + 2
	limit := len(s)
	if sc != nil {
		if from >= sc.noPair[slot] {
			return nil, 0
		}
		if sc.noPair[slot] < limit {
			limit = sc.noPair[slot]
		}
	}
	safeFrom := from
	j := from
	for j < limit {
		ch := s[j]
		if ch == '\\' {
			if j+1 < len(s) && (s[j+1] == c || s[j+1] == '`' || s[j+1] == '\\') {
				safeFrom = j + 2
			}
			j += 2
			continue
		}
		if ch == '`' {
			start, _, end := codeSpanEndCached(s, j, sc)
			if start >= 0 {
				safeFrom = end
			}
			j = end
			continue
		}
		if ch == c {
			r := runLength(s, j, c)
			if r == 2 && j > from && !isSpaceByte(s[j-1]) {
				kind := InlineStrike
				if c == '=' {
					kind = InlineHighlight
				}
				return &Inline{Kind: kind, Children: ip.parse(s[from:j], depth+1)}, j + 2
			}
			j += r
			continue
		}
		j++
	}
	if sc != nil && safeFrom < sc.noPair[slot] {
		sc.noPair[slot] = safeFrom
	}
	return nil, 0
}

// PlainText returns the visible text of inline nodes.
func PlainText(in []*Inline) string {
	var out strings.Builder
	var walk func([]*Inline)
	walk = func(nodes []*Inline) {
		for _, n := range nodes {
			switch n.Kind {
			case InlineText, InlineCode, InlineMath, InlineImage, InlineCitation:
				out.WriteString(n.Text)
			case InlineTab:
				out.WriteByte('\t')
			case InlineBreak:
				out.WriteByte('\n')
			case InlineField:
				if n.Field == "merge" && n.Arg != "" {
					out.WriteString("{{" + n.Arg + "}}")
				}
			case InlineFootnoteRef, InlineBlank, InlineCheck, InlineSelect:
			default:
				walk(n.Children)
			}
		}
	}
	walk(in)
	return out.String()
}
