package docmodel

import (
	"fmt"
	"hash/fnv"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Options controls Parse.
type Options struct {
	// Dialect overrides layout.Dialect when non-zero.
	Dialect int
	// Direction is the document direction: auto, rtl or ltr.
	Direction string
}

type srcLine struct {
	text  string
	start int
	no    int
}

type linkRef struct{ href, title string }

type parser struct {
	src       string
	dialect   int
	layout    *Layout
	direction string
	warnings  []Warning
	refs      map[string]linkRef
	notes     map[string]*Footnote
	noteCount int
	limits    struct{ depth int }
}

var (
	fenceOpenPattern  = regexp.MustCompile("^( {0,3})(`{3,}|~{3,})[ \t]*(.*)$")
	containerOpenPat  = regexp.MustCompile(`^ {0,3}(:{3,})[ \t]*([A-Za-z][A-Za-z0-9-]*)[ \t]*(\{.*\})?[ \t]*$`)
	containerClosePat = regexp.MustCompile(`^ {0,3}:{3,}[ \t]*$`)
	atxPattern        = regexp.MustCompile(`^ {0,3}(#{1,6})(?:[ \t]+(.*?))?[ \t]*$`)
	atxClosePattern   = regexp.MustCompile(`(?:^|[ \t]+)#+$`)
	hrPattern         = regexp.MustCompile(`^ {0,3}(?:(?:\*[ \t]*){3,}|(?:-[ \t]*){3,}|(?:_[ \t]*){3,})$`)
	setextPattern     = regexp.MustCompile(`^ {0,3}(=+|-+)[ \t]*$`)
	quotePattern      = regexp.MustCompile(`^ {0,3}>`)
	listPattern       = regexp.MustCompile(`^( {0,3})([-+*]|\d{1,9}[.)])([ \t]+|$)`)
	footnoteDefPat    = regexp.MustCompile(`^ {0,3}\[\^([^\]\t\n\f\r ]{1,64})\]:(?:[ \t]+|$)`)
	refDefPattern     = regexp.MustCompile(`^ {0,3}\[([^\]^\\][^\]\\]{0,998})\]:[ \t]*(<[^>\n]*>|[^ \t]+)(?:[ \t]+("[^"]*"|'[^']*'|\([^)]*\)))?[ \t]*$`)
	delimCellPattern  = regexp.MustCompile(`^:?-+:?$`)
	taskPattern       = regexp.MustCompile(`^\[([ xX])\](?:[ \t]+|$)`)
)

// Parse parses a document body. It never fails: problems become warnings.
func Parse(body string, layout Layout, opts Options) *Document {
	load()
	if layout.Profile == nil {
		layout.Profile = ProfileFor(opts.Direction, body)
		layout.automaticProfile = true
	}
	dialect := layout.Dialect
	if opts.Dialect != 0 {
		dialect = opts.Dialect
	}
	if dialect != 2 {
		dialect = 1
	}
	p := &parser{src: body, dialect: dialect, layout: &layout, direction: strings.ToLower(opts.Direction),
		refs: map[string]linkRef{}, notes: map[string]*Footnote{}}
	p.limits.depth = schema.Limits.Depth
	lines := splitLines(body)
	blocks := p.parseLines(lines, 0)
	doc := &Document{Layout: layout, Blocks: blocks, Dialect: dialect, Source: body}
	if p.direction == "rtl" || p.direction == "ltr" {
		doc.Direction = p.direction
	}
	p.finishAll(doc)
	return doc
}

func splitLines(body string) []srcLine {
	var lines []srcLine
	start, no := 0, 1
	for {
		end := strings.IndexByte(body[start:], '\n')
		var text string
		if end < 0 {
			text = body[start:]
		} else {
			text = body[start : start+end]
		}
		text = strings.TrimSuffix(text, "\r")
		lines = append(lines, srcLine{text: text, start: start, no: no})
		if end < 0 {
			break
		}
		start += end + 1
		no++
	}
	if len(lines) > 0 && lines[len(lines)-1].text == "" && lines[len(lines)-1].start == len(body) {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func (p *parser) warn(code string, line int, format string, args ...any) {
	p.warnings = append(p.warnings, Warning{Code: code, Line: line, Message: fmt.Sprintf(format, args...)})
}

func isBlank(s string) bool { return strings.TrimLeft(s, " \t") == "" }

// indentCols counts leading columns: a space is one, a tab advances to the
// next multiple of four.
func indentCols(s string) int {
	cols := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case ' ':
			cols++
		case '\t':
			cols += 4 - cols%4
		default:
			return cols
		}
	}
	return cols
}

// stripCols removes up to n columns of leading whitespace from a line.
func stripCols(l srcLine, n int) srcLine {
	cols, i := 0, 0
	for i < len(l.text) && cols < n {
		switch l.text[i] {
		case ' ':
			cols++
		case '\t':
			cols += 4 - cols%4
		default:
			n = cols
			continue
		}
		i++
	}
	return srcLine{text: l.text[i:], start: l.start + i, no: l.no}
}

// afterMarker returns the content of a list item's first line: the marker
// and up to width columns of following whitespace are removed.
func afterMarker(l srcLine, mark listMark) srcLine {
	rest := srcLine{text: l.text[mark.end:], start: l.start + mark.end, no: l.no}
	cols, i := mark.end, 0
	for i < len(rest.text) && cols < mark.width {
		switch rest.text[i] {
		case ' ':
			cols++
		case '\t':
			next := cols + 4 - cols%4
			if next > mark.width {
				return srcLine{text: rest.text[i:], start: rest.start + i, no: l.no}
			}
			cols = next
		default:
			return srcLine{text: rest.text[i:], start: rest.start + i, no: l.no}
		}
		i++
	}
	return srcLine{text: rest.text[i:], start: rest.start + i, no: l.no}
}

func lineEnd(l srcLine) int { return l.start + len(l.text) }

type fence struct {
	indent int
	marker string
	info   string
}

func fenceOpen(text string) *fence {
	m := fenceOpenPattern.FindStringSubmatch(text)
	if m == nil {
		return nil
	}
	if m[2][0] == '`' && strings.Contains(m[3], "`") {
		return nil
	}
	return &fence{indent: len(m[1]), marker: m[2], info: strings.TrimSpace(m[3])}
}

func isFenceClose(text string, f *fence) bool {
	t := strings.TrimRight(text, " \t")
	lead := len(t) - len(strings.TrimLeft(t, " "))
	if lead > 3 {
		return false
	}
	t = t[lead:]
	if len(t) < len(f.marker) {
		return false
	}
	for i := 0; i < len(t); i++ {
		if t[i] != f.marker[0] {
			return false
		}
	}
	return true
}

func isMathFence(text string) bool { return strings.TrimSpace(text) == "$$" }

// attrLine reports whether a line is a whole attribute list.
func attrLine(text string) ([]AttrItem, bool) {
	t := strings.TrimSpace(text)
	if indentCols(text) > 3 || !strings.HasPrefix(t, "{") {
		return nil, false
	}
	return ParseAttrList(t)
}

type listMark struct {
	ordered bool
	char    byte
	num     int
	width   int
	end     int
	empty   bool
}

func listMarker(text string) (listMark, bool) {
	m := listPattern.FindStringSubmatch(text)
	if m == nil {
		return listMark{}, false
	}
	mark := listMark{}
	marker := m[2]
	if marker[0] >= '0' && marker[0] <= '9' {
		mark.ordered = true
		mark.char = marker[len(marker)-1]
		mark.num, _ = strconv.Atoi(marker[:len(marker)-1])
	} else {
		mark.char = marker[0]
	}
	markerEnd := len(m[1]) + len(marker)
	mark.end = markerEnd
	rest := text[markerEnd:]
	mark.empty = isBlank(rest)
	spaces := 0
	col := markerEnd
	for i := 0; i < len(rest) && (rest[i] == ' ' || rest[i] == '\t'); i++ {
		if rest[i] == ' ' {
			spaces++
			col++
		} else {
			step := 4 - col%4
			spaces += step
			col += step
		}
	}
	if mark.empty || spaces > 4 {
		mark.width = markerEnd + 1
	} else {
		mark.width = markerEnd + spaces
	}
	return mark, true
}

func sameList(a, b listMark) bool { return a.ordered == b.ordered && a.char == b.char }

func isTableDelimiter(text string) ([]string, bool) {
	cells := splitTableRow(text, false)
	if len(cells) == 0 {
		return nil, false
	}
	aligns := make([]string, len(cells))
	for i, cell := range cells {
		if !delimCellPattern.MatchString(cell) {
			return nil, false
		}
		left, right := strings.HasPrefix(cell, ":"), strings.HasSuffix(cell, ":")
		switch {
		case left && right:
			aligns[i] = "center"
		case right:
			aligns[i] = "right"
		case left:
			aligns[i] = "left"
		}
	}
	return aligns, true
}

// splitTableRow splits a pipe table row on unescaped pipes. In dialect 2,
// pipes inside {{...}} merge tokens stay inside the cell.
func splitTableRow(text string, d2 bool) []string {
	t := strings.TrimSpace(text)
	if strings.HasPrefix(t, "|") {
		t = t[1:]
	}
	if strings.HasSuffix(t, "|") && !strings.HasSuffix(t, `\|`) {
		t = t[:len(t)-1]
	}
	var cells []string
	var cur strings.Builder
	for i := 0; i < len(t); i++ {
		if t[i] == '\\' && i+1 < len(t) {
			cur.WriteByte(t[i])
			cur.WriteByte(t[i+1])
			i++
			continue
		}
		if d2 && t[i] == '{' && i+1 < len(t) && t[i+1] == '{' {
			if end := mergeTokenEnd(t, i); end > 0 {
				cur.WriteString(t[i:end])
				i = end - 1
				continue
			}
		}
		if t[i] == '|' {
			cells = append(cells, strings.TrimSpace(cur.String()))
			cur.Reset()
			continue
		}
		cur.WriteByte(t[i])
	}
	cells = append(cells, strings.TrimSpace(cur.String()))
	return cells
}

func (p *parser) tableStart(ls []srcLine, i int) bool {
	if i+1 >= len(ls) || !strings.Contains(ls[i].text, "|") || indentCols(ls[i].text) > 3 {
		return false
	}
	aligns, ok := isTableDelimiter(ls[i+1].text)
	return ok && strings.Contains(ls[i+1].text, "-") && len(splitTableRow(ls[i].text, p.dialect >= 2)) == len(aligns)
}

// startsBlock reports whether line i begins a block other than a paragraph
// continuation. It is used for paragraph interruption and laziness.
func (p *parser) startsBlock(ls []srcLine, i int) bool {
	text := ls[i].text
	if isBlank(text) || fenceOpen(text) != nil || atxPattern.MatchString(text) || hrPattern.MatchString(text) || quotePattern.MatchString(text) {
		return true
	}
	if p.dialect >= 2 {
		if isMathFence(text) || containerClosePat.MatchString(text) || containerOpenPat.MatchString(text) || footnoteDefPat.MatchString(text) {
			return true
		}
		if _, ok := attrLine(text); ok && i+1 < len(ls) && !isBlank(ls[i+1].text) {
			return true
		}
	}
	if m, ok := listMarker(text); ok && !m.empty && (!m.ordered || m.num == 1) {
		return true
	}
	return false
}

type frame struct {
	block *Block
	flat  bool
	name  string
}

type pending struct {
	items []AttrItem
	line  srcLine
}

func (p *parser) attach(b *Block, pend *pending) {
	if pend == nil {
		return
	}
	b.RawAttrs = append(append([]AttrItem(nil), pend.items...), b.RawAttrs...)
	if b.AttrKind == "" {
		b.AttrKind = "line"
		b.AttrStart, b.AttrEnd = pend.line.start, lineEnd(pend.line)
	}
	b.Start = pend.line.start
	b.Lines[0] = pend.line.no
}

func (p *parser) parseLines(ls []srcLine, depth int) []*Block {
	root := &Block{}
	stack := []*frame{{block: root}}
	var pend *pending
	target := func() *Block {
		for k := len(stack) - 1; k >= 0; k-- {
			if !stack[k].flat {
				return stack[k].block
			}
		}
		return root
	}
	add := func(b *Block) {
		p.attach(b, pend)
		pend = nil
		t := target()
		t.Children = append(t.Children, b)
	}
	dropPending := func() {
		if pend != nil {
			p.warn(WarnOrphanAttributes, pend.line.no, "attribute line is not followed by a block")
			pend = nil
		}
	}
	i := 0
	for i < len(ls) {
		l := ls[i]
		if isBlank(l.text) {
			dropPending()
			i++
			continue
		}
		if f := fenceOpen(l.text); f != nil {
			b, next := p.fenced(ls, i, f)
			add(b)
			i = next
			continue
		}
		if p.dialect >= 2 {
			if isMathFence(l.text) {
				b, next := p.mathBlock(ls, i)
				add(b)
				i = next
				continue
			}
			if containerClosePat.MatchString(l.text) {
				dropPending()
				if len(stack) > 1 {
					top := stack[len(stack)-1]
					stack = stack[:len(stack)-1]
					if !top.flat {
						top.block.End = lineEnd(l)
						top.block.Lines[1] = l.no
						top.block.ContentEnd = l.start
						if top.block.ContentEnd > top.block.ContentStart {
							top.block.ContentEnd--
						}
					}
				} else {
					p.warn(WarnStrayClose, l.no, "closing ::: without an open container")
				}
				i++
				continue
			}
			if m := containerOpenPat.FindStringSubmatch(l.text); m != nil {
				name := strings.ToLower(m[2])
				b := &Block{Name: name, Start: l.start, End: lineEnd(l), Lines: [2]int{l.no, l.no},
					ContentStart: lineEnd(l), ContentEnd: lineEnd(l)}
				if m[3] != "" {
					items, ok := ParseAttrList(m[3])
					if ok {
						b.RawAttrs = items
						b.AttrKind = "fence"
						idx := strings.LastIndex(l.text, m[3])
						b.AttrStart, b.AttrEnd = l.start+idx, l.start+idx+len(m[3])
					} else {
						p.warn(WarnBadValue, l.no, "invalid attribute list on :::%s", name)
					}
				}
				if b.AttrKind == "" {
					b.AttrKind = "fence"
					b.AttrStart, b.AttrEnd = lineEnd(l), lineEnd(l)
				}
				spec, known := schema.Containers[name]
				if known {
					b.Kind = spec.Kind
				} else {
					b.Kind = KindUnknown
					p.warn(WarnUnknownContainer, l.no, "unknown container :::%s", name)
				}
				if known && spec.Leaf {
					add(b)
					i++
					continue
				}
				if i+1 < len(ls) {
					b.ContentStart = ls[i+1].start
				}
				flat := false
				if len(stack) > p.limits.depth {
					p.warn(WarnDepthLimit, l.no, "containers nest deeper than %d; :::%s is flattened", p.limits.depth, name)
					flat = true
				} else if name == "section" {
					for _, f := range stack[1:] {
						if !f.flat && f.name == "section" {
							p.warn(WarnMisplaced, l.no, "sections cannot be nested; :::section is flattened")
							flat = true
						}
					}
				}
				if flat {
					dropPending()
				} else {
					add(b)
				}
				stack = append(stack, &frame{block: b, flat: flat, name: name})
				i++
				continue
			}
			if items, ok := attrLine(l.text); ok && i+1 < len(ls) && !isBlank(ls[i+1].text) {
				if pend != nil {
					pend.items = append(pend.items, items...)
					pend.line = srcLine{text: pend.line.text, start: pend.line.start, no: pend.line.no}
				} else {
					pend = &pending{items: items, line: l}
				}
				i++
				continue
			} else if ok {
				p.warn(WarnOrphanAttributes, l.no, "attribute line is not followed by a block; it shows as text")
			}
			if footnoteDefPat.MatchString(l.text) {
				dropPending()
				i = p.footnote(ls, i, depth)
				continue
			}
		} else if indentCols(l.text) >= 4 {
			b, next := p.indentedCode(ls, i)
			add(b)
			i = next
			continue
		}
		if m := atxPattern.FindStringSubmatch(l.text); m != nil {
			add(p.heading(l, len(m[1]), m[2]))
			i++
			continue
		}
		if hrPattern.MatchString(l.text) {
			add(&Block{Kind: KindRule, Start: l.start, End: lineEnd(l), ContentStart: l.start, ContentEnd: lineEnd(l), Lines: [2]int{l.no, l.no}})
			i++
			continue
		}
		if quotePattern.MatchString(l.text) {
			b, next := p.quote(ls, i, depth)
			add(b)
			i = next
			continue
		}
		if _, ok := listMarker(l.text); ok {
			b, next := p.list(ls, i, depth)
			add(b)
			i = next
			continue
		}
		if p.tableStart(ls, i) {
			b, next := p.pipeTable(ls, i)
			add(b)
			i = next
			continue
		}
		if m := refDefPattern.FindStringSubmatch(l.text); m != nil && pend == nil {
			label := normalizeLabel(m[1])
			if _, exists := p.refs[label]; !exists {
				href := m[2]
				if strings.HasPrefix(href, "<") {
					href = href[1 : len(href)-1]
				}
				title := ""
				if len(m[3]) >= 2 {
					title = m[3][1 : len(m[3])-1]
				}
				p.refs[label] = linkRef{href: href, title: title}
			}
			i++
			continue
		}
		b, next := p.paragraph(ls, i)
		add(b)
		i = next
	}
	dropPending()
	for len(stack) > 1 {
		top := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if top.flat {
			continue
		}
		p.warn(WarnUnclosedContainer, top.block.Lines[0], ":::%s is not closed", top.name)
		if len(ls) > 0 {
			last := ls[len(ls)-1]
			top.block.End = lineEnd(last)
			top.block.Lines[1] = last.no
			top.block.ContentEnd = lineEnd(last)
		}
	}
	return root.Children
}

func normalizeLabel(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

func (p *parser) fenced(ls []srcLine, i int, f *fence) (*Block, int) {
	open := ls[i]
	b := &Block{Kind: KindCode, Start: open.start, Lines: [2]int{open.no, open.no}}
	if f.info != "" {
		b.Name = strings.Fields(f.info)[0]
	}
	var content []string
	j := i + 1
	closed := false
	for ; j < len(ls); j++ {
		if isFenceClose(ls[j].text, f) {
			closed = true
			break
		}
		content = append(content, stripCols(ls[j], f.indent).text)
	}
	b.Literal = strings.Join(content, "\n")
	if i+1 < len(ls) {
		b.ContentStart = ls[i+1].start
	} else {
		b.ContentStart = lineEnd(open)
	}
	if closed {
		b.End = lineEnd(ls[j])
		b.Lines[1] = ls[j].no
		b.ContentEnd = ls[j].start
		if b.ContentEnd > b.ContentStart {
			b.ContentEnd--
		}
		return b, j + 1
	}
	last := ls[len(ls)-1]
	b.End, b.Lines[1], b.ContentEnd = lineEnd(last), last.no, lineEnd(last)
	return b, len(ls)
}

func (p *parser) mathBlock(ls []srcLine, i int) (*Block, int) {
	open := ls[i]
	b := &Block{Kind: KindMath, Start: open.start, Lines: [2]int{open.no, open.no}}
	var content []string
	j := i + 1
	for ; j < len(ls); j++ {
		if isMathFence(ls[j].text) {
			break
		}
		content = append(content, ls[j].text)
	}
	b.Literal = strings.TrimSpace(strings.Join(content, "\n"))
	b.ContentStart = lineEnd(open)
	if i+1 < len(ls) {
		b.ContentStart = ls[i+1].start
	}
	if j < len(ls) {
		b.End, b.Lines[1] = lineEnd(ls[j]), ls[j].no
		b.ContentEnd = ls[j].start
		if b.ContentEnd > b.ContentStart {
			b.ContentEnd--
		}
		return b, j + 1
	}
	last := ls[len(ls)-1]
	b.End, b.Lines[1], b.ContentEnd = lineEnd(last), last.no, lineEnd(last)
	return b, len(ls)
}

func (p *parser) indentedCode(ls []srcLine, i int) (*Block, int) {
	var content []string
	j := i
	last := i
	for j < len(ls) {
		if isBlank(ls[j].text) {
			k := j
			for k < len(ls) && isBlank(ls[k].text) {
				k++
			}
			if k < len(ls) && indentCols(ls[k].text) >= 4 {
				for ; j < k; j++ {
					content = append(content, stripCols(ls[j], 4).text)
				}
				continue
			}
			break
		}
		if indentCols(ls[j].text) < 4 {
			break
		}
		content = append(content, stripCols(ls[j], 4).text)
		last = j
		j++
	}
	b := &Block{Kind: KindCode, Start: ls[i].start, End: lineEnd(ls[last]), ContentStart: ls[i].start, ContentEnd: lineEnd(ls[last]),
		Lines: [2]int{ls[i].no, ls[last].no}, Literal: strings.Join(content, "\n"), Name: ""}
	b.AttrKind = "indented"
	return b, last + 1
}

func (p *parser) heading(l srcLine, level int, content string) *Block {
	b := &Block{Kind: KindHeading, Level: level, Start: l.start, End: lineEnd(l), Lines: [2]int{l.no, l.no}, textLine: l.no}
	content = atxClosePattern.ReplaceAllString(content, "")
	if strings.Trim(content, "#") == "" && strings.HasPrefix(content, "#") {
		content = ""
	}
	content = strings.TrimSpace(content)
	offset := strings.Index(l.text, content)
	if content == "" {
		offset = len(l.text)
	}
	if p.dialect >= 2 && strings.HasSuffix(content, "}") {
		for k := strings.LastIndex(content, "{"); k >= 0; k = strings.LastIndex(content[:k], "{") {
			if k > 0 && content[k-1] != ' ' && content[k-1] != '\t' {
				continue
			}
			if items, ok := ParseAttrList(content[k:]); ok {
				b.RawAttrs = items
				b.AttrKind = "heading"
				b.AttrStart, b.AttrEnd = l.start+offset+k, l.start+offset+len(content)
				content = strings.TrimRight(content[:k], " \t")
			}
			break
		}
	}
	b.text = content
	b.ContentStart = l.start + offset
	b.ContentEnd = b.ContentStart + len(content)
	if offset < len(l.text) {
		b.segments = [][2]int{{l.start + offset, l.start + offset + len(content)}}
	}
	return b
}

func (p *parser) quote(ls []srcLine, i int, depth int) (*Block, int) {
	var inner []srcLine
	j := i
	lastText := false
	for j < len(ls) {
		l := ls[j]
		if quotePattern.MatchString(l.text) {
			k := strings.IndexByte(l.text, '>') + 1
			if k < len(l.text) && (l.text[k] == ' ' || l.text[k] == '\t') {
				k++
			}
			stripped := srcLine{text: l.text[k:], start: l.start + k, no: l.no}
			inner = append(inner, stripped)
			lastText = !isBlank(stripped.text)
			j++
			continue
		}
		if lastText && !isBlank(l.text) && !p.startsBlock(ls, j) {
			inner = append(inner, l)
			j++
			continue
		}
		break
	}
	b := &Block{Kind: KindQuote, Start: ls[i].start, End: lineEnd(ls[j-1]), Lines: [2]int{ls[i].no, ls[j-1].no}}
	b.ContentStart, b.ContentEnd = inner[0].start, lineEnd(inner[len(inner)-1])
	if depth >= p.limits.depth {
		p.warn(WarnDepthLimit, ls[i].no, "quotes nest deeper than %d", p.limits.depth)
		b.Children = []*Block{p.flatParagraph(inner)}
	} else {
		b.Children = p.parseLines(inner, depth+1)
	}
	return b, j
}

// flatParagraph keeps over-deep content as one literal paragraph.
func (p *parser) flatParagraph(ls []srcLine) *Block {
	texts := make([]string, len(ls))
	for k, l := range ls {
		texts[k] = l.text
	}
	last := ls[len(ls)-1]
	return &Block{Kind: KindParagraph, Start: ls[0].start, End: lineEnd(last), ContentStart: ls[0].start, ContentEnd: lineEnd(last),
		Lines: [2]int{ls[0].no, last.no}, text: escapeInline(strings.Join(texts, "\n")), textLine: ls[0].no}
}

// escapeInline backslash-escapes ASCII punctuation so text stays literal.
func escapeInline(s string) string {
	var out strings.Builder
	for i := 0; i < len(s); i++ {
		if isASCIIPunct(s[i]) {
			out.WriteByte('\\')
		}
		out.WriteByte(s[i])
	}
	return out.String()
}

func (p *parser) list(ls []srcLine, i int, depth int) (*Block, int) {
	first, _ := listMarker(ls[i].text)
	b := &Block{Kind: KindList, Start: ls[i].start, Lines: [2]int{ls[i].no, ls[i].no}, ContentStart: ls[i].start,
		List: &List{Ordered: first.ordered}}
	if first.ordered {
		b.List.Start = first.num
	}
	end := i
	for {
		mark, _ := listMarker(ls[i].text)
		itemLines := []srcLine{afterMarker(ls[i], mark)}
		if mark.empty {
			itemLines[0] = srcLine{text: "", start: lineEnd(ls[i]), no: ls[i].no}
		}
		lastBlank := mark.empty
		lastLine := i
		j := i + 1
		for j < len(ls) {
			t := ls[j].text
			if isBlank(t) {
				k := j
				for k < len(ls) && isBlank(ls[k].text) {
					k++
				}
				if k < len(ls) && indentCols(ls[k].text) >= mark.width && !(mark.empty && j == i+1) {
					for ; j < k; j++ {
						itemLines = append(itemLines, srcLine{text: "", start: ls[j].start, no: ls[j].no})
					}
					lastBlank = true
					continue
				}
				break
			}
			if indentCols(t) >= mark.width {
				itemLines = append(itemLines, stripCols(ls[j], mark.width))
				lastBlank, lastLine = false, j
				j++
				continue
			}
			if _, ok := listMarker(t); ok {
				break
			}
			if !lastBlank && !p.startsBlock(ls, j) && !(mark.empty && j == i+1) {
				itemLines = append(itemLines, ls[j])
				lastLine = j
				j++
				continue
			}
			break
		}
		item := &Block{Kind: KindListItem, Start: ls[i].start, End: lineEnd(ls[lastLine]), Lines: [2]int{ls[i].no, ls[lastLine].no}}
		item.ContentStart = itemLines[0].start
		item.ContentEnd = item.End
		for len(itemLines) > 0 && isBlank(itemLines[len(itemLines)-1].text) {
			itemLines = itemLines[:len(itemLines)-1]
		}
		if len(itemLines) > 0 {
			if m := taskPattern.FindStringSubmatch(itemLines[0].text); m != nil && !(len(itemLines) == 1 && isBlank(itemLines[0].text[len(m[0]):])) {
				if m[1] == " " {
					item.Task = "open"
				} else {
					item.Task = "done"
				}
				itemLines[0] = srcLine{text: itemLines[0].text[len(m[0]):], start: itemLines[0].start + len(m[0]), no: itemLines[0].no}
			}
		}
		if depth >= p.limits.depth && len(itemLines) > 0 {
			p.warn(WarnDepthLimit, ls[i].no, "lists nest deeper than %d", p.limits.depth)
			item.Children = []*Block{p.flatParagraph(itemLines)}
		} else if len(itemLines) > 0 {
			item.Children = p.parseLines(itemLines, depth+1)
		}
		b.Children = append(b.Children, item)
		end = lastLine
		k := j
		for k < len(ls) && isBlank(ls[k].text) {
			k++
		}
		if k < len(ls) && indentCols(ls[k].text) < first.width {
			if next, ok := listMarker(ls[k].text); ok && sameList(first, next) && !hrPattern.MatchString(ls[k].text) {
				if k > j {
					b.List.Loose = true
				}
				i = k
				continue
			}
		}
		break
	}
	b.End = lineEnd(ls[end])
	b.Lines[1] = ls[end].no
	b.ContentEnd = b.End
	return b, end + 1
}

func (p *parser) paragraph(ls []srcLine, i int) (*Block, int) {
	lines := []srcLine{ls[i]}
	j := i + 1
	level := 0
	for j < len(ls) {
		t := ls[j].text
		if isBlank(t) {
			break
		}
		if m := setextPattern.FindStringSubmatch(t); m != nil {
			level = 1
			if m[1][0] == '-' {
				level = 2
			}
			break
		}
		if p.startsBlock(ls, j) {
			break
		}
		lines = append(lines, ls[j])
		j++
	}
	last := lines[len(lines)-1]
	b := &Block{Kind: KindParagraph, Start: ls[i].start, End: lineEnd(last), Lines: [2]int{ls[i].no, last.no},
		ContentStart: ls[i].start, ContentEnd: lineEnd(last), textLine: ls[i].no}
	b.text, b.segments = p.joinText(lines)
	if level > 0 {
		b.Kind = KindHeading
		b.Level = level
		b.End = lineEnd(ls[j])
		b.Lines[1] = ls[j].no
		j++
	}
	return b, j
}

// joinText joins paragraph lines: dialect 2 keeps leading whitespace (it is
// content) and trailing tabs; dialect 1 trims both ends like CommonMark.
func (p *parser) joinText(lines []srcLine) (string, [][2]int) {
	parts := make([]string, len(lines))
	segments := make([][2]int, len(lines))
	for k, l := range lines {
		if p.dialect >= 2 {
			parts[k] = strings.TrimRight(l.text, " ")
		} else {
			parts[k] = strings.Trim(l.text, " \t")
		}
		segments[k] = [2]int{l.start, lineEnd(l)}
	}
	return strings.Join(parts, "\n"), segments
}

func (p *parser) pipeTable(ls []srcLine, i int) (*Block, int) {
	aligns, _ := isTableDelimiter(ls[i+1].text)
	cols := len(aligns)
	b := &Block{Kind: KindTable, Start: ls[i].start, Lines: [2]int{ls[i].no, ls[i].no}, ContentStart: ls[i].start,
		Table: &Table{Columns: cols, HeaderRows: 1, Form: "gfm"}}
	rowLines := []srcLine{ls[i]}
	j := i + 2
	for j < len(ls) && !isBlank(ls[j].text) && !p.startsBlock(ls, j) {
		rowLines = append(rowLines, ls[j])
		j++
	}
	maxRows := schema.Limits.TableRows
	if len(rowLines) > maxRows {
		p.warn(WarnTableLimit, ls[i].no, "table has more than %d rows; the rest are ignored", maxRows)
		rowLines = rowLines[:maxRows]
	}
	if cols > schema.Limits.TableColumns {
		p.warn(WarnTableLimit, ls[i].no, "table has more than %d columns; the rest are ignored", schema.Limits.TableColumns)
		cols = schema.Limits.TableColumns
		b.Table.Columns = cols
	}
	for r, l := range rowLines {
		row := &Block{Kind: KindRow, Start: l.start, End: lineEnd(l), ContentStart: l.start, ContentEnd: lineEnd(l), Lines: [2]int{l.no, l.no}}
		cells := splitTableRow(l.text, p.dialect >= 2)
		for c := 0; c < cols; c++ {
			cell := &Block{Kind: KindCell, Start: l.start, End: lineEnd(l), ContentStart: l.start, ContentEnd: lineEnd(l), Lines: [2]int{l.no, l.no}, Cell: &Cell{}, textLine: l.no}
			if c < len(cells) {
				cell.text = cells[c]
			}
			if aligns[c] != "" {
				cell.Attrs = Props{"align": aligns[c]}
			}
			if r == 0 {
				cell.Cell.Header = true
			}
			row.Children = append(row.Children, cell)
		}
		if r == 0 {
			row.Attrs = Props{"header": true}
		}
		b.Children = append(b.Children, row)
	}
	last := rowLines[len(rowLines)-1]
	if len(rowLines) == 1 {
		last = ls[i+1]
	}
	b.End, b.Lines[1], b.ContentEnd = lineEnd(last), last.no, lineEnd(last)
	if j > i+2 && len(rowLines) > 1 {
		lastRow := ls[j-1]
		b.End, b.Lines[1], b.ContentEnd = lineEnd(lastRow), lastRow.no, lineEnd(lastRow)
	}
	return b, j
}

func (p *parser) footnote(ls []srcLine, i int, depth int) int {
	l := ls[i]
	m := footnoteDefPat.FindStringSubmatch(l.text)
	id := m[1]
	first := srcLine{text: l.text[len(m[0]):], start: l.start + len(m[0]), no: l.no}
	note := &Footnote{ID: id, Line: l.no}
	if strings.HasPrefix(first.text, "{") {
		if end := attrListEnd(first.text, 0); end > 0 && (end == len(first.text) || first.text[end] == ' ' || first.text[end] == '\t') {
			if items, ok := ParseAttrList(first.text[:end]); ok {
				v := &validation{line: l.no}
				_, _, props := v.validateItems(items, "footnote")
				p.warnings = append(p.warnings, v.warnings...)
				note.Endnote = props["note"] == "end"
				rest := strings.TrimLeft(first.text[end:], " \t")
				first = srcLine{text: rest, start: first.start + len(first.text) - len(rest), no: first.no}
			}
		}
	}
	lines := []srcLine{first}
	j := i + 1
	for j < len(ls) {
		t := ls[j].text
		if isBlank(t) {
			k := j
			for k < len(ls) && isBlank(ls[k].text) {
				k++
			}
			if k < len(ls) && indentCols(ls[k].text) >= 2 {
				for ; j < k; j++ {
					lines = append(lines, srcLine{text: "", start: ls[j].start, no: ls[j].no})
				}
				continue
			}
			break
		}
		if indentCols(t) >= 2 {
			n := indentCols(t)
			if n > 4 {
				n = 4
			}
			lines = append(lines, stripCols(ls[j], n))
			j++
			continue
		}
		break
	}
	if _, exists := p.notes[id]; exists {
		p.warn(WarnDuplicateNote, l.no, "footnote [^%s] is defined more than once", id)
		return j
	}
	if depth < p.limits.depth {
		note.Blocks = p.parseLines(lines, depth+1)
	}
	p.noteCount++
	note.order = p.noteCount
	p.notes[id] = note
	return j
}

// ---- finishing pass ----

type finishCtx struct {
	parent *Block
}

func (p *parser) finishAll(doc *Document) {
	p.finishBlocks(doc.Blocks, nil)
	notes := make([]*Footnote, 0, len(p.notes))
	for _, note := range p.notes {
		notes = append(notes, note)
	}
	sortNotes(notes)
	for _, note := range notes {
		p.finishBlocks(note.Blocks, nil)
	}
	ordinal := 0
	var assign func(blocks []*Block)
	assign = func(blocks []*Block) {
		for _, b := range blocks {
			ordinal++
			b.Ref = blockRef(ordinal, p.src[b.Start:b.End])
			if b.Lines[1] < b.Lines[0] {
				b.Lines[1] = b.Lines[0]
			}
			assign(b.Children)
		}
	}
	assign(doc.Blocks)
	for _, note := range notes {
		assign(note.Blocks)
	}
	n := &numberer{p: p, doc: doc, layout: p.layout}
	n.run(notes)
	p.layoutSlots(doc)
	resolveDirs(doc.Blocks, "", "", p.direction)
	for _, note := range notes {
		resolveDirs(note.Blocks, "", "", p.direction)
	}
	if len(p.notes) > 0 {
		doc.Footnotes = p.notes
	}
	doc.Warnings = p.warnings
}

func sortNotes(notes []*Footnote) {
	for i := 1; i < len(notes); i++ {
		for j := i; j > 0 && notes[j].order < notes[j-1].order; j-- {
			notes[j], notes[j-1] = notes[j-1], notes[j]
		}
	}
}

func blockRef(ordinal int, raw string) string {
	h := fnv.New32a()
	h.Write([]byte(raw))
	return fmt.Sprintf("b%d:%08x", ordinal, h.Sum32())
}

func contextFor(b *Block, parent *Block) string {
	switch b.Kind {
	case KindParagraph:
		return "paragraph"
	case KindHeading:
		return "heading"
	case KindQuote:
		return "quote"
	case KindCode:
		return "code"
	case KindMath:
		return "math"
	case KindList:
		return "list"
	case KindImage:
		return "image"
	case KindRule:
		return "rule"
	case KindCell:
		if parent != nil && parent.Kind == KindGrid {
			return "container:gridcell"
		}
		if b.Name == "" {
			return "tablecell"
		}
		return "container:cell"
	case KindTable:
		return "container:table"
	case KindUnknown:
		return "container:unknown"
	}
	if b.Name != "" {
		return "container:" + b.Name
	}
	return "paragraph"
}

func (p *parser) finishBlocks(blocks []*Block, parent *Block) {
	for _, b := range blocks {
		p.finishBlock(b, parent)
	}
}

func (p *parser) finishBlock(b *Block, parent *Block) {
	line := b.Lines[0]
	if b.textLine == 0 {
		b.textLine = line
	}
	switch b.Kind {
	case KindParagraph, KindHeading:
		b.Inlines = p.inlines(b.text, b.textLine)
		if b.Kind == KindParagraph && len(b.Inlines) == 1 && b.Inlines[0].Kind == InlineImage {
			img := b.Inlines[0]
			b.Kind = KindImage
			b.Image = &Image{Src: img.Href, Alt: img.Text, Title: img.Arg}
			b.Inlines = nil
			v := &validation{line: line}
			id, style, props := v.validateItems(b.RawAttrs, "image")
			p.warnings = append(p.warnings, v.warnings...)
			for k, val := range img.Attrs {
				props[k] = val
			}
			if img.Style != "" {
				style = img.Style
			}
			if inlineID, ok := props["id"].(string); ok {
				id = inlineID
				delete(props, "id")
			}
			b.ID, b.Style, b.Attrs = id, style, nonEmpty(props)
			return
		}
	case KindCell:
		if b.Cell != nil && b.Name == "" {
			b.Inlines = p.inlines(b.text, b.textLine)
		}
	}
	if b.Kind == KindTable && b.Name == "table" {
		p.finishTableContainer(b)
	}
	context := contextFor(b, parent)
	if len(b.RawAttrs) > 0 {
		v := &validation{line: line}
		id, style, props := v.validateItems(b.RawAttrs, context)
		p.warnings = append(p.warnings, v.warnings...)
		b.ID, b.Style = id, style
		if len(props) > 0 {
			if b.Attrs == nil {
				b.Attrs = Props{}
			}
			for k, val := range props {
				b.Attrs[k] = val
			}
		}
	}
	if b.Kind == KindList {
		p.listAttrs(b)
	}
	if b.Kind == KindTable && b.Table != nil && b.Table.Form != "gfm" {
		// handled in finishTableContainer
	}
	for _, child := range b.Children {
		p.finishBlock(child, b)
	}
	if b.Kind == KindTable && b.Table != nil && b.Table.Form == "blocks" {
		p.tableColumns(b)
	}
}

func nonEmpty(props Props) Props {
	if len(props) == 0 {
		return nil
	}
	return props
}

func (p *parser) listAttrs(b *Block) {
	if b.Attrs == nil {
		return
	}
	if s, ok := b.Attrs["list"].(string); ok {
		b.List.Formats = strings.Split(s, ",")
	}
	if s, ok := b.Attrs["marker"].(string); ok {
		b.List.Markers = strings.Split(s, ",")
	}
	if s, ok := b.Attrs["bullets"].(string); ok {
		b.List.Bullets = strings.Split(s, ",")
	}
	if n, ok := b.Attrs["start"].(int); ok {
		b.List.Start = n
	}
	if c, ok := b.Attrs["continue"].(bool); ok {
		b.List.Continue = c
	}
}

// finishTableContainer turns a :::table container into a table block: form
// A (one pipe table with merge markers and cell attributes) or form B
// (:::row and :::cell children).
func (p *parser) finishTableContainer(b *Block) {
	var pipe *Block
	rows := 0
	for _, child := range b.Children {
		switch {
		case child.Kind == KindTable && child.Table != nil && child.Table.Form == "gfm" && pipe == nil:
			pipe = child
		case child.Kind == KindRow:
			rows++
		default:
			p.warn(WarnMisplaced, child.Lines[0], ":::table holds one pipe table or :::row blocks")
		}
	}
	b.Table = &Table{HeaderRows: 1}
	if pipe != nil {
		b.Table.Form = "pipe"
		b.Table.Columns = pipe.Table.Columns
		b.Children = pipe.Children
		p.mergeCells(b)
	} else {
		b.Table.Form = "blocks"
		b.Table.HeaderRows = 0
		var kept []*Block
		for _, child := range b.Children {
			if child.Kind == KindRow {
				kept = append(kept, child)
			}
		}
		b.Children = kept
	}
}

func (p *parser) mergeCells(b *Block) {
	type pos struct{ r, c int }
	origin := map[*Block]pos{}
	owner := make([][]*Block, len(b.Children))
	for r, row := range b.Children {
		owner[r] = make([]*Block, len(row.Children))
		for c, cell := range row.Children {
			text := strings.TrimSpace(cell.text)
			if strings.HasPrefix(text, "{") {
				if end := attrListEnd(text, 0); end > 0 && (end == len(text) || text[end] == ' ' || text[end] == '\t') {
					if items, ok := ParseAttrList(text[:end]); ok {
						cell.RawAttrs = items
						text = strings.TrimLeft(text[end:], " \t")
						cell.text = text
					}
				}
			}
			bad := func(msg string) {
				p.warn(WarnBadMerge, cell.Lines[0], "%s", msg)
				owner[r][c] = cell
				origin[cell] = pos{r, c}
			}
			switch text {
			case "<":
				if c == 0 || owner[r][c-1] == nil {
					bad("cell merge < has no cell before it")
					continue
				}
				o := owner[r][c-1]
				op := origin[o]
				if op.r == r {
					o.Cell.ColSpan = maxInt(o.Cell.ColSpan, 1) + 1
					owner[r][c] = o
					cell.Cell.Covered = true
					cell.text = ""
				} else if op.c+maxInt(o.Cell.ColSpan, 1)-1 >= c {
					owner[r][c] = o
					cell.Cell.Covered = true
					cell.text = ""
				} else {
					bad("cell merge < does not form a rectangle")
				}
			case "^":
				if r == 0 || c >= len(owner[r-1]) || owner[r-1][c] == nil {
					bad("cell merge ^ has no cell above it")
					continue
				}
				o := owner[r-1][c]
				op := origin[o]
				if op.c == c {
					o.Cell.RowSpan = r - op.r + 1
					owner[r][c] = o
					cell.Cell.Covered = true
					cell.text = ""
				} else if c > 0 && owner[r][c-1] == o {
					owner[r][c] = o
					cell.Cell.Covered = true
					cell.text = ""
				} else {
					bad("cell merge ^ does not form a rectangle")
				}
			default:
				owner[r][c] = cell
				origin[cell] = pos{r, c}
			}
		}
	}
	for cell, at := range origin {
		cs, rs := maxInt(cell.Cell.ColSpan, 1), maxInt(cell.Cell.RowSpan, 1)
		if cs == 1 && rs == 1 {
			continue
		}
		ok := true
		for r := at.r; r < at.r+rs && ok; r++ {
			for c := at.c; c < at.c+cs; c++ {
				if r >= len(owner) || c >= len(owner[r]) || owner[r][c] != cell {
					ok = false
					break
				}
			}
		}
		if !ok {
			p.warn(WarnBadMerge, cell.Lines[0], "merged cell is not rectangular")
		}
	}
	for r, row := range b.Children {
		for _, cell := range row.Children {
			if cell.Cell.Covered {
				cell.Attrs = nil
			}
		}
		_ = r
	}
}

func (p *parser) tableColumns(b *Block) {
	occupied := map[[2]int]bool{}
	cols := 0
	for r, row := range b.Children {
		c := 0
		var cells []*Block
		for _, cell := range row.Children {
			if cell.Kind != KindCell {
				p.warn(WarnMisplaced, cell.Lines[0], ":::row holds :::cell blocks")
				continue
			}
			cells = append(cells, cell)
			for occupied[[2]int{r, c}] {
				c++
			}
			if cell.Cell == nil {
				cell.Cell = &Cell{}
			}
			cs, rs := 1, 1
			if n, ok := cell.Attrs["colspan"].(int); ok {
				cs = n
				cell.Cell.ColSpan = n
				delete(cell.Attrs, "colspan")
			}
			if n, ok := cell.Attrs["rowspan"].(int); ok {
				rs = n
				cell.Cell.RowSpan = n
				delete(cell.Attrs, "rowspan")
			}
			if cell.Cell.ColSpan == 1 {
				cell.Cell.ColSpan = 0
			}
			if cell.Cell.RowSpan == 1 {
				cell.Cell.RowSpan = 0
			}
			if len(cell.Attrs) == 0 {
				cell.Attrs = nil
			}
			for dr := 0; dr < rs; dr++ {
				for dc := 0; dc < cs; dc++ {
					occupied[[2]int{r + dr, c + dc}] = true
				}
			}
			c += cs
		}
		row.Children = cells
		if h, ok := row.Attrs["header"].(bool); ok && h {
			b.Table.HeaderRows++
			for _, cell := range cells {
				cell.Cell.Header = true
			}
		}
		if c > cols {
			cols = c
		}
	}
	b.Table.Columns = cols
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func (p *parser) layoutSlots(doc *Document) {
	for _, bands := range []map[string]*Band{doc.Layout.Headers, doc.Layout.Footers} {
		for _, name := range sortedBandNames(bands) {
			band := bands[name]
			for _, slot := range []*Slot{band.Start, band.Center, band.End} {
				if slot == nil {
					continue
				}
				if slot.Text != "" {
					slot.Inlines = p.inlines(slot.Text, 0)
				}
				if slot.Blocks != "" {
					sub := &parser{src: slot.Blocks, dialect: 2, layout: p.layout, direction: p.direction, refs: p.refs, notes: map[string]*Footnote{}}
					sub.limits = p.limits
					slot.Children = sub.parseLines(splitLines(slot.Blocks), 1)
					sub.finishBlocks(slot.Children, nil)
					resolveDirs(slot.Children, "", "", p.direction)
					p.warnings = append(p.warnings, sub.warnings...)
				}
			}
		}
	}
}

func sortedBandNames(bands map[string]*Band) []string {
	names := make([]string, 0, len(bands))
	for name := range bands {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
