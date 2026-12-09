package export

import (
	"fmt"
	"strconv"
	"strings"

	"edzet/internal/docmodel"
)

// wordNumFmt maps an Edzet list or page format to w:numFmt. Thaana letters
// and Arabic-Indic digits have no Word equivalent and return "".
func wordNumFmt(format string) string {
	switch format {
	case "", "decimal":
		return "decimal"
	case "lower-alpha":
		return "lowerLetter"
	case "upper-alpha":
		return "upperLetter"
	case "lower-roman":
		return "lowerRoman"
	case "upper-roman":
		return "upperRoman"
	case "bullet":
		return "bullet"
	}
	return ""
}

type numLevel struct {
	format string // Word numFmt
	text   string // lvlText
	start  int
	style  string // linked paragraph style (heading numbering)
	suffix string
}

type docxNumbering struct {
	abstracts   [][9]numLevel
	abstractKey map[string]int
	nums        []numInstance
	lastNum     map[int]int // abstract -> last num id (for continue=true)
	headingNum  int
	headingDone bool
}

type numInstance struct {
	abstract int
	start    int
}

func newDocxNumbering() *docxNumbering {
	return &docxNumbering{abstractKey: map[string]int{}, lastNum: map[int]int{}}
}

func (n *docxNumbering) used() bool { return len(n.nums) > 0 }

func (n *docxNumbering) abstract(levels [9]numLevel) int {
	key := fmt.Sprint(levels)
	if id, ok := n.abstractKey[key]; ok {
		return id
	}
	n.abstracts = append(n.abstracts, levels)
	id := len(n.abstracts) - 1
	n.abstractKey[key] = id
	return id
}

// instance adds a w:num for an abstract definition and returns its numId.
func (n *docxNumbering) instance(abstract, start int) int {
	n.nums = append(n.nums, numInstance{abstract: abstract, start: start})
	id := len(n.nums)
	n.lastNum[abstract] = id
	return id
}

func (n *docxNumbering) xml() string {
	var out strings.Builder
	out.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n")
	out.WriteString(`<w:numbering xmlns:w="` + wordNS + `">`)
	for id, levels := range n.abstracts {
		fmt.Fprintf(&out, `<w:abstractNum w:abstractNumId="%d"><w:multiLevelType w:val="multilevel"/>`, id)
		for i, l := range levels {
			fmt.Fprintf(&out, `<w:lvl w:ilvl="%d"><w:start w:val="%d"/><w:numFmt w:val="%s"/>`, i, max(l.start, 1), l.format)
			if l.style != "" {
				out.WriteString(`<w:pStyle w:val="` + xs(l.style) + `"/>`)
			}
			if l.suffix != "" {
				out.WriteString(`<w:suff w:val="` + l.suffix + `"/>`)
			}
			out.WriteString(`<w:lvlText w:val="` + xs(l.text) + `"/><w:lvlJc w:val="left"/>`)
			if l.style == "" {
				fmt.Fprintf(&out, `<w:pPr><w:ind w:left="%d" w:hanging="360"/></w:pPr>`, 720*(i+1))
			}
			out.WriteString(`</w:lvl>`)
		}
		out.WriteString(`</w:abstractNum>`)
	}
	for i, num := range n.nums {
		fmt.Fprintf(&out, `<w:num w:numId="%d"><w:abstractNumId w:val="%d"/>`, i+1, num.abstract)
		if num.start > 0 {
			fmt.Fprintf(&out, `<w:lvlOverride w:ilvl="0"><w:startOverride w:val="%d"/></w:lvlOverride>`, num.start)
		}
		out.WriteString(`</w:num>`)
	}
	out.WriteString(`</w:numbering>`)
	return out.String()
}

func defaultBullet(i int) string {
	return []string{"•", "◦", "▪"}[i%3]
}

// listLevels builds a nine-level definition for a list block whose own level
// is ilvl.
func listLevels(l *docmodel.List, ilvl int) [9]numLevel {
	var levels [9]numLevel
	for i := range levels {
		format := ""
		if l != nil {
			if i-ilvl >= 0 && i-ilvl < len(l.Formats) {
				format = l.Formats[i-ilvl]
			} else if i == ilvl {
				format = l.Format
			}
		}
		if format == "" {
			if l != nil && !l.Ordered {
				format = "bullet"
			} else {
				format = "decimal"
			}
		}
		lv := numLevel{format: wordNumFmt(format), start: 1}
		if lv.format == "" {
			lv.format = "decimal"
		}
		if lv.format == "bullet" {
			lv.text = defaultBullet(i)
			if l != nil && i-ilvl >= 0 && i-ilvl < len(l.Bullets) {
				lv.text = l.Bullets[i-ilvl]
			}
		} else {
			lv.text = "%" + strconv.Itoa(i+1) + "."
			if l != nil && i-ilvl >= 0 && i-ilvl < len(l.Markers) {
				lv.text = shiftMarker(l.Markers[i-ilvl], ilvl)
			}
		}
		levels[i] = lv
	}
	return levels
}

// shiftMarker renumbers %N placeholders of a nested list's own markers,
// which count from its first level, to Word's absolute levels.
func shiftMarker(marker string, by int) string {
	if by == 0 {
		return marker
	}
	var out strings.Builder
	for i := 0; i < len(marker); i++ {
		if marker[i] == '%' && i+1 < len(marker) && marker[i+1] >= '1' && marker[i+1] <= '9' {
			out.WriteString("%" + strconv.Itoa(int(marker[i+1]-'0')+by))
			i++
			continue
		}
		out.WriteByte(marker[i])
	}
	return out.String()
}

type listState struct {
	numID    int
	levels   [9]numLevel
	fallback bool
}

func fallbackFormat(format string) bool {
	return format == "thaana" || format == "arabic-indic"
}

// list writes a list block. Formats Word lacks (Thaana letters,
// Arabic-Indic digits) are written as literal labels with a hanging indent,
// and reported as docx_fallback.
func (w *docxWriter) list(b *docmodel.Block, ctx blockCtx, ilvl int, parent *listState) {
	l := b.List
	state := &listState{}
	format := ""
	if l != nil {
		format = l.Format
	}
	switch {
	case fallbackFormat(format):
		state.fallback = true
		w.warn(docmodel.WarnDocxFallback, "Word has no "+format+" list numbering; the labels are written as text")
	case parent != nil && !parent.fallback && parent.levels[min(ilvl, 8)].format == wordNumFmt(orDefault(format, l)):
		state.numID, state.levels = parent.numID, parent.levels
	default:
		state.levels = listLevels(l, ilvl)
		abstract := w.num.abstract(state.levels)
		if l != nil && l.Continue {
			if id, ok := w.num.lastNum[abstract]; ok {
				state.numID = id
				break
			}
		}
		start := 1
		if l != nil && l.Start > 0 {
			start = l.Start
		}
		if ilvl > 0 {
			start = 0
		}
		state.numID = w.num.instance(abstract, start)
	}
	for _, item := range b.Children {
		if item.Kind != docmodel.KindListItem {
			w.block(item, ctx.inner())
			continue
		}
		w.listItem(item, ctx, ilvl, state)
	}
}

func orDefault(format string, l *docmodel.List) string {
	if format != "" {
		return format
	}
	if l != nil && !l.Ordered {
		return "bullet"
	}
	return "decimal"
}

func (w *docxWriter) listItem(item *docmodel.Block, ctx blockCtx, ilvl int, state *listState) {
	indent := 720 * (min(ilvl, 8) + 1)
	first := true
	numbered := func(b *docmodel.Block, inlines []*docmodel.Inline) {
		o := paraOpts{style: orStyle(b.Style, "ListParagraph")}
		prefix := ""
		switch item.Task {
		case "done":
			prefix = "☑ "
		case "open":
			prefix = "☐ "
		}
		if state.fallback {
			o.prefix = item.Number + "\t" + prefix
			o.indent, o.hanging = indent, 360
			o.extraTabs = []docmodel.TabStop{{Pos: indent, Align: "start", Leader: "none"}}
		} else {
			o.numID, o.ilvl, o.numbered = state.numID, min(ilvl, 8), true
			o.prefix = prefix
		}
		w.paragraph(b, ctx.inner(), o, inlines)
	}
	if len(item.Children) == 0 {
		numbered(item, item.Inlines)
		return
	}
	for _, child := range item.Children {
		switch {
		case child.Kind == docmodel.KindList:
			if first {
				numbered(item, nil)
				first = false
			}
			w.list(child, ctx, ilvl+1, state)
		case first && child.Kind == docmodel.KindParagraph:
			numbered(child, child.Inlines)
			first = false
		default:
			if first {
				numbered(item, nil)
				first = false
			}
			inner := ctx.inner()
			if child.Kind == docmodel.KindParagraph {
				w.paragraph(child, inner, paraOpts{style: orStyle(child.Style, "ListParagraph"), indent: indent}, child.Inlines)
			} else {
				inner.indent += indent
				w.block(child, inner)
			}
		}
	}
}

func orStyle(style, fallback string) string {
	if style != "" {
		return style
	}
	return fallback
}

// headingNumbering returns the numId of the multilevel heading numbering,
// linked to Heading1..Heading6 through w:pStyle.
func (w *docxWriter) headingNumbering(level int) (int, bool) {
	h := w.layout().Numbering.Headings
	if !h.Enabled || level < 1 || level > len(h.Levels) || level > 9 {
		return 0, false
	}
	if wordNumFmt(h.Format) == "" || h.Format == "bullet" {
		w.warn(docmodel.WarnDocxFallback, "Word has no "+h.Format+" heading numbering; the numbers are written as text")
		return 0, false
	}
	if !w.num.headingDone {
		w.num.headingDone = true
		var levels [9]numLevel
		for i := range levels {
			lv := numLevel{format: wordNumFmt(h.Format), start: 1, suffix: "space", text: "%" + strconv.Itoa(i+1) + "."}
			if i < len(h.Levels) {
				lv.text = h.Levels[i]
			}
			if i < 6 {
				lv.style = "Heading" + strconv.Itoa(i+1)
			}
			levels[i] = lv
		}
		w.num.headingNum = w.num.instance(w.num.abstract(levels), 0)
	}
	return w.num.headingNum, true
}
