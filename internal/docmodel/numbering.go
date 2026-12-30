package docmodel

import (
	"strconv"
	"strings"
	"unicode"
)

// FormatNumber formats n in a numbering format. digits "arabic-indic"
// switches decimal numbers to Arabic-Indic digits.
func FormatNumber(n int, format, digits string) string {
	load()
	switch format {
	case "lower-alpha", "upper-alpha", "thaana":
		letters := builtin.Alphabets[format]
		if n < 1 || len(letters) == 0 {
			return strconv.Itoa(n)
		}
		idx := (n - 1) % len(letters)
		reps := (n-1)/len(letters) + 1
		return strings.Repeat(letters[idx], reps)
	case "lower-roman", "upper-roman":
		if n < 1 || n > 3999 {
			return strconv.Itoa(n)
		}
		r := roman(n)
		if format == "lower-roman" {
			r = strings.ToLower(r)
		}
		return r
	case "arabic-indic":
		return arabicIndic(strconv.Itoa(n))
	case "bullet":
		return ""
	}
	s := strconv.Itoa(n)
	if digits == "arabic-indic" {
		return arabicIndic(s)
	}
	return s
}

func arabicIndic(s string) string {
	load()
	digits := builtin.Alphabets["arabic-indic"]
	var out strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			out.WriteString(digits[r-'0'])
		} else {
			out.WriteRune(r)
		}
	}
	return out.String()
}

func roman(n int) string {
	values := []int{1000, 900, 500, 400, 100, 90, 50, 40, 10, 9, 5, 4, 1}
	symbols := []string{"M", "CM", "D", "CD", "C", "XC", "L", "XL", "X", "IX", "V", "IV", "I"}
	var out strings.Builder
	for i, v := range values {
		for n >= v {
			out.WriteString(symbols[i])
			n -= v
		}
	}
	return out.String()
}

// expandPattern replaces %1..%9 with formatted counters.
func expandPattern(pattern string, counters []int, format func(level int) string, digits string) string {
	var out strings.Builder
	for i := 0; i < len(pattern); i++ {
		if pattern[i] == '%' && i+1 < len(pattern) && pattern[i+1] >= '1' && pattern[i+1] <= '9' {
			k := int(pattern[i+1] - '1')
			n := 0
			if k < len(counters) {
				n = counters[k]
			}
			out.WriteString(FormatNumber(n, format(k+1), digits))
			i++
			continue
		}
		out.WriteByte(pattern[i])
	}
	return out.String()
}

type listDef struct {
	formats  []string
	markers  []string
	bullets  []string
	explicit bool
}

type listCtx struct {
	def      *listDef
	level    int
	counters []int
}

type numberer struct {
	p            *parser
	doc          *Document
	layout       *Layout
	digits       string
	headings     [9]int
	figures      int
	tables       int
	equations    int
	lastCounters []int
	anchors      map[string]Anchor
	footnotes    int
	endnotes     int
}

func (n *numberer) run(notes []*Footnote) {
	if d, ok := n.layout.Defaults["digits"].(string); ok {
		n.digits = d
	}
	n.anchors = map[string]Anchor{}
	n.walk(n.doc.Blocks, nil)
	for _, note := range notes {
		n.walk(note.Blocks, nil)
	}
	// footnote labels in reference order
	var refs func(in []*Inline)
	refs = func(in []*Inline) {
		for idx, node := range in {
			if node.Kind == InlineFootnoteRef {
				note, ok := n.p.notes[node.Arg]
				if !ok {
					n.p.warn(WarnMissingNote, 0, "footnote [^%s] is not defined", node.Arg)
					in[idx] = textNode("[^" + node.Arg + "]")
					continue
				}
				if note.Label == "" {
					if note.Endnote {
						n.endnotes++
						note.Label = FormatNumber(n.endnotes, n.layout.Notes.EndnoteFormat, n.digits)
					} else {
						n.footnotes++
						note.Label = FormatNumber(n.footnotes, n.layout.Notes.FootnoteFormat, n.digits)
					}
				}
				node.Text = note.Label
				continue
			}
			refs(node.Children)
		}
	}
	eachInlines(n.doc.Blocks, refs)
	for _, note := range notes {
		eachInlines(note.Blocks, refs)
	}
	// cross references
	var cross func(in []*Inline)
	cross = func(in []*Inline) {
		for _, node := range in {
			switch {
			case node.Kind == InlineLink && strings.HasPrefix(node.Href, "#"):
				id := node.Href[1:]
				anchor, ok := n.anchors[id]
				if !ok {
					n.p.warn(WarnMissingAnchor, 0, "link target #%s does not exist", id)
				}
				if len(node.Children) == 0 {
					label := anchor.Label
					if label == "" {
						label = id
					}
					node.Children = []*Inline{textNode(label)}
				}
			case node.Kind == InlineField && node.Field == "pageref":
				if _, ok := n.anchors[node.Arg]; !ok {
					n.p.warn(WarnMissingAnchor, 0, "page reference target %s does not exist", node.Arg)
				}
			}
			cross(node.Children)
		}
	}
	eachInlines(n.doc.Blocks, cross)
	for _, note := range notes {
		eachInlines(note.Blocks, cross)
	}
	if len(n.anchors) > 0 {
		n.doc.Anchors = n.anchors
	}
}

// eachInlines calls fn for every inline list in blocks, in document order.
func eachInlines(blocks []*Block, fn func([]*Inline)) {
	for _, b := range blocks {
		if b.Image != nil && len(b.Image.Caption) > 0 {
			fn(b.Image.Caption)
		}
		if b.Table != nil && len(b.Table.Caption) > 0 {
			fn(b.Table.Caption)
		}
		if len(b.Inlines) > 0 {
			fn(b.Inlines)
		}
		eachInlines(b.Children, fn)
	}
}

func (n *numberer) anchor(id string, a Anchor, line int) {
	if id == "" {
		return
	}
	if _, exists := n.anchors[id]; exists {
		n.p.warn(WarnDuplicateID, line, "id #%s is used more than once", id)
		return
	}
	n.anchors[id] = a
}

func (n *numberer) captionLabel(kind string, count int) string {
	pattern := n.layout.Numbering.Captions[kind]
	if pattern == "" {
		pattern = builtin.Captions[kind]
	}
	return strings.ReplaceAll(pattern, "{n}", FormatNumber(count, "decimal", n.digits))
}

func (n *numberer) walk(blocks []*Block, ctx *listCtx) {
	for _, b := range blocks {
		switch b.Kind {
		case KindHeading:
			h := n.layout.Numbering.Headings
			if h.Enabled && b.Level >= 1 && b.Level <= 9 {
				n.headings[b.Level-1]++
				for k := b.Level; k < 9; k++ {
					n.headings[k] = 0
				}
				if b.Level-1 < len(h.Levels) && h.Levels[b.Level-1] != "" {
					format := h.Format
					if format == "" {
						format = "decimal"
					}
					b.Number = expandPattern(h.Levels[b.Level-1], n.headings[:], func(int) string { return format }, n.digits)
				}
			}
			label := strings.TrimSpace(strings.TrimSpace(b.Number) + " " + PlainText(b.Inlines))
			n.anchor(b.ID, Anchor{Kind: "heading", Label: label, Ref: b.Ref}, b.Lines[0])
		case KindImage:
			label := ""
			if caption, ok := b.Attrs["caption"].(string); ok {
				if strings.Contains(caption, "{n}") {
					n.figures++
					label = n.captionLabel("figure", n.figures)
					b.Number = label
					caption = strings.ReplaceAll(caption, "{n}", label)
				}
				b.Image.Caption = n.p.inlines(caption, b.Lines[0])
			}
			n.anchor(b.ID, Anchor{Kind: "figure", Label: label, Ref: b.Ref}, b.Lines[0])
		case KindTable:
			label := ""
			if caption, ok := b.Attrs["caption"].(string); ok && b.Table != nil {
				if strings.Contains(caption, "{n}") {
					n.tables++
					label = n.captionLabel("table", n.tables)
					b.Number = label
					caption = strings.ReplaceAll(caption, "{n}", label)
				}
				b.Table.Caption = n.p.inlines(caption, b.Lines[0])
			}
			if s, ok := b.Attrs["widths"].(string); ok && b.Table != nil {
				b.Table.Widths = strings.Split(s, ",")
			}
			if hr, ok := b.Attrs["headerRows"].(int); ok && b.Table != nil && b.Table.Form == "pipe" {
				b.Table.HeaderRows = hr
				for r, row := range b.Children {
					header := r < hr
					if header {
						row.Attrs = Props{"header": true}
					} else {
						row.Attrs = nil
					}
					for _, cell := range row.Children {
						cell.Cell.Header = header
					}
				}
			}
			n.anchor(b.ID, Anchor{Kind: "table", Label: label, Ref: b.Ref}, b.Lines[0])
		case KindMath:
			label := ""
			numAttr, _ := b.Attrs["number"].(bool)
			explicitFalse := false
			if v, ok := b.Attrs["number"]; ok {
				if vb, ok := v.(bool); ok && !vb {
					explicitFalse = true
				}
			}
			if (b.ID != "" && !explicitFalse) || numAttr {
				n.equations++
				b.Number = n.captionLabel("equation", n.equations)
				label = "Equation " + FormatNumber(n.equations, "decimal", n.digits)
			}
			n.anchor(b.ID, Anchor{Kind: "equation", Label: label, Ref: b.Ref}, b.Lines[0])
		case KindList:
			n.list(b, ctx)
			continue
		default:
			n.anchor(b.ID, Anchor{Kind: "block", Ref: b.Ref}, b.Lines[0])
		}
		for _, in := range [][]*Inline{b.Inlines} {
			n.spanAnchors(in, b)
		}
		n.walk(b.Children, ctx)
	}
}

func (n *numberer) spanAnchors(in []*Inline, b *Block) {
	for _, node := range in {
		if id, ok := node.Attrs["id"].(string); ok && (node.Kind == InlineSpan || node.Kind == InlineImage) {
			kind := "span"
			if node.Kind == InlineImage {
				kind = "figure"
			}
			n.anchor(id, Anchor{Kind: kind, Label: PlainText(node.Children), Ref: b.Ref}, b.Lines[0])
		}
		n.spanAnchors(node.Children, b)
	}
}

func (n *numberer) list(b *Block, ctx *listCtx) {
	load()
	level := 1
	var counters []int
	def := &listDef{}
	if ctx != nil {
		level = ctx.level + 1
		counters = ctx.counters
		def = ctx.def
	} else {
		counters = make([]int, 9)
	}
	if len(b.List.Formats) > 0 || len(b.List.Markers) > 0 || len(b.List.Bullets) > 0 {
		def = &listDef{formats: b.List.Formats, markers: b.List.Markers, bullets: b.List.Bullets, explicit: len(b.List.Formats) > 0}
		if ctx != nil && ctx.def != nil && len(b.List.Formats) == 0 {
			def.formats, def.explicit = ctx.def.formats, ctx.def.explicit
		}
	}
	if level > 9 {
		level = 9
	}
	b.Level = level
	formatFor := func(l int) string {
		if def.explicit && len(def.formats) > 0 {
			k := l - 1
			if k >= len(def.formats) {
				k = len(def.formats) - 1
			}
			return def.formats[k]
		}
		if l == level {
			if b.List.Ordered {
				return "decimal"
			}
			return "bullet"
		}
		return "decimal"
	}
	start := 1
	if _, explicitStart := b.Attrs["start"].(int); b.List.Ordered || explicitStart {
		start = b.List.Start
	}
	if ctx == nil && b.List.Continue && n.lastCounters != nil {
		copy(counters, n.lastCounters)
	} else {
		counters[level-1] = start - 1
	}
	for k := level; k < 9; k++ {
		counters[k] = 0
	}
	format := formatFor(level)
	b.List.Format = format
	for _, item := range b.Children {
		counters[level-1]++
		for k := level; k < 9; k++ {
			counters[k] = 0
		}
		item.Level = level
		if format == "bullet" {
			bullets := def.bullets
			if len(bullets) == 0 {
				bullets = builtin.Bullets
			}
			item.Number = bullets[(level-1)%len(bullets)]
		} else {
			pattern := "%" + strconv.Itoa(level) + "."
			if k := level - 1; k < len(def.markers) {
				pattern = def.markers[k]
			} else if len(def.markers) > 0 && def.explicit {
				pattern = def.markers[len(def.markers)-1]
			}
			item.Number = expandPattern(pattern, counters, formatFor, n.digits)
		}
		n.anchor(item.ID, Anchor{Kind: "block", Label: item.Number, Ref: item.Ref}, item.Lines[0])
		n.walk(item.Children, &listCtx{def: def, level: level, counters: counters})
	}
	if ctx == nil && format != "bullet" {
		n.lastCounters = append([]int(nil), counters...)
	}
	n.anchor(b.ID, Anchor{Kind: "block", Ref: b.Ref}, b.Lines[0])
}

// ---- direction ----

// IsStrongRTL reports whether r is a strong right-to-left letter (Thaana,
// Arabic, Hebrew, Syriac, N'Ko).
func IsStrongRTL(r rune) bool {
	return (r >= 0x0780 && r <= 0x07bf) ||
		(r >= 0x0620 && r <= 0x064a) ||
		(r >= 0x066e && r <= 0x06d3) ||
		r == 0x06d5 ||
		(r >= 0x06ee && r <= 0x06ef) ||
		(r >= 0x06fa && r <= 0x06fc) ||
		r == 0x06ff ||
		(r >= 0x0750 && r <= 0x077f) ||
		(r >= 0x08a0 && r <= 0x08ff) ||
		(r >= 0xfb50 && r <= 0xfdff) ||
		(r >= 0xfe70 && r <= 0xfeff) ||
		(r >= 0x05d0 && r <= 0x05ea) ||
		(r >= 0x05ef && r <= 0x05f2) ||
		(r >= 0xfb1d && r <= 0xfb4f) ||
		(r >= 0x0710 && r <= 0x072f) ||
		(r >= 0x074d && r <= 0x074f) ||
		(r >= 0x07ca && r <= 0x07ea)
}

// IsThaana reports whether r is in the Thaana block.
func IsThaana(r rune) bool { return r >= 0x0780 && r <= 0x07bf }

// DetectDirection returns the direction of the first strong letter, or "".
func DetectDirection(text string) string {
	for _, r := range text {
		if IsStrongRTL(r) {
			return "rtl"
		}
		if unicode.IsLetter(r) {
			return "ltr"
		}
	}
	return ""
}

func blockDirection(b *Block) string {
	if d := DetectDirection(PlainText(b.Inlines)); d != "" {
		return d
	}
	if b.Image != nil {
		if d := DetectDirection(b.Image.Alt + PlainText(b.Image.Caption)); d != "" {
			return d
		}
	}
	if b.Table != nil {
		if d := DetectDirection(PlainText(b.Table.Caption)); d != "" {
			return d
		}
	}
	for _, child := range b.Children {
		if d := blockDirection(child); d != "" {
			return d
		}
	}
	return ""
}

func resolveDirs(blocks []*Block, inherited, parent, document string) {
	for _, b := range blocks {
		own, _ := b.Attrs["dir"].(string)
		switch {
		case b.Kind == KindCode || b.Kind == KindMath:
			b.Dir = "ltr"
		case own != "":
			b.Dir = own
			b.explicit = true
		case inherited != "":
			b.Dir = inherited
		case document == "rtl" || document == "ltr":
			b.Dir = document
		default:
			b.Dir = blockDirection(b)
			if b.Dir == "" {
				b.Dir = parent
			}
			if b.Dir == "" {
				b.Dir = "ltr"
			}
		}
		next := inherited
		if own != "" {
			next = own
		}
		resolveDirs(b.Children, next, b.Dir, document)
	}
}
