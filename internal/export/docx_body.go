package export

import (
	"bytes"
	"fmt"
	"html"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"edzet/internal/citations"
	"edzet/internal/docmodel"
)

type docxWriter struct {
	d   Document
	m   *richModel
	res *docmodel.Resolved
	doc *docmodel.Document
	rtl bool

	body  bytes.Buffer
	out   *bytes.Buffer // the story being written
	rels  *relSet       // document.xml relationships
	cur   *relSet       // relationships of the story being written
	media *docxMedia
	num   *docxNumbering
	fonts map[string]bool

	warnings []docmodel.Warning
	warned   map[string]bool

	ids          int // ids of bookmarks, revisions and form controls
	docPr        int
	bookmarks    map[string]string // anchor id -> bookmark name
	headingMarks map[*docmodel.Block]string
	usedMarks    map[string]bool
	pages        map[string]int // bookmark name -> estimated page
	totalPages   int
	pendingMarks []string
	index        map[string]int // index term -> estimated page

	footnotes, endnotes []string
	noteIDs             map[string]int
	footRels, endRels   *relSet
	comments            []string
	commentIDs          map[string]int

	bandParts []bandPart
	bandRIDs  map[string]string

	inGrid      bool
	sect        sectState
	pending     *sectState
	sectContent bool
	finalSectPr string
	seq         map[string]int

	mergeValues         map[string]string
	warnUnresolvedMerge bool
	sectionWatermarks   map[string]string

	cites *docmodel.DocumentCitations

	baseCache map[string]docmodel.Props
}

func newDocxWriter(d Document, m *richModel) *docxWriter {
	w := &docxWriter{
		d: d, m: m, res: m.res, doc: m.doc,
		rels: &relSet{}, media: newDocxMedia(d), num: newDocxNumbering(),
		fonts: map[string]bool{}, warned: map[string]bool{},
		bookmarks: map[string]string{}, headingMarks: map[*docmodel.Block]string{}, usedMarks: map[string]bool{},
		pages: map[string]int{}, index: map[string]int{}, noteIDs: map[string]int{}, commentIDs: map[string]int{},
		bandRIDs: map[string]string{}, seq: map[string]int{},
		footRels: &relSet{}, endRels: &relSet{},
		mergeValues: d.MergeValues, warnUnresolvedMerge: d.WarnUnresolvedMerge,
		cites:     docmodel.ResolveDocumentCitations(m.doc, d.Citations),
		baseCache: map[string]docmodel.Props{},
	}
	w.out = &w.body
	w.cur = w.rels
	w.rtl = m.doc.Direction == "rtl" || m.doc.Direction != "ltr" && d.Direction == "rtl"
	w.fonts["Calibri"] = true
	w.fonts["Cambria Math"] = true
	return w
}

func (w *docxWriter) layout() *docmodel.Layout { return &w.doc.Layout }

func (w *docxWriter) warn(code, message string) {
	if w.warned[code+message] {
		return
	}
	w.warned[code+message] = true
	w.warnings = append(w.warnings, docmodel.Warning{Code: code, Message: message})
}

func (w *docxWriter) nextID() int {
	w.ids++
	return w.ids
}

func (w *docxWriter) render() {
	w.sect = w.baseSection()
	w.prepareAnchors()
	w.estimatePages()
	ctx := blockCtx{width: w.sect.textWidth(), top: true}
	if w.m.legacy {
		w.legacyHeading(ctx)
	}
	w.blocks(w.doc.Blocks, ctx)
	if w.cites != nil && !w.cites.HasBib && w.layout().Citations != nil && w.layout().Citations.AutoBibliography && len(w.cites.Result.Bibliography) > 0 {
		w.bibliography(nil, ctx)
	}
	final := w.sect
	if w.pending != nil && !w.sectContent {
		final = *w.pending
	} else {
		w.flushSection()
	}
	if endsWithTable(w.body.Bytes()) {
		w.body.WriteString(`<w:p/>`)
	}
	w.finalSectPr = w.sectPr(final)
}

// legacyHeading writes a classic document's title and metadata (a letter's
// From, To, Date and Subject) the way the classic template shows them.
func (w *docxWriter) legacyHeading(ctx blockCtx) {
	if strings.TrimSpace(w.d.Title) != "" {
		b := &docmodel.Block{Kind: docmodel.KindParagraph, Style: "Title", Dir: w.legacyDir(w.d.Title)}
		w.paragraph(b, ctx, paraOpts{}, []*docmodel.Inline{{Kind: docmodel.InlineText, Text: w.d.Title}})
	}
	for _, field := range w.d.Metadata {
		dir := w.legacyDir(field.Label + field.Text)
		b := &docmodel.Block{Kind: docmodel.KindParagraph, Dir: dir}
		w.paragraph(b, ctx, paraOpts{}, []*docmodel.Inline{
			{Kind: docmodel.InlineStrong, Children: []*docmodel.Inline{{Kind: docmodel.InlineText, Text: field.Label}}},
			{Kind: docmodel.InlineBreak},
			{Kind: docmodel.InlineText, Text: field.Text},
		})
	}
}

func (w *docxWriter) legacyDir(text string) string {
	if w.d.ExplicitDirection != "" {
		return w.d.ExplicitDirection
	}
	return docmodel.DetectDirection(text)
}

// ---- anchors and page estimates ----

var bookmarkSafe = regexp.MustCompile(`[^A-Za-z0-9_]`)

func (w *docxWriter) markName(seed string) string {
	name := "ez_" + bookmarkSafe.ReplaceAllString(seed, "_")
	if len(name) > 36 {
		name = name[:36]
	}
	base, n := name, 1
	for w.usedMarks[name] {
		n++
		name = base + "_" + strconv.Itoa(n)
		if len(name) > 40 {
			name = "ez_m" + strconv.Itoa(len(w.usedMarks)+1)
		}
	}
	w.usedMarks[name] = true
	return name
}

func (w *docxWriter) prepareAnchors() {
	ids := make([]string, 0, len(w.doc.Anchors))
	for id := range w.doc.Anchors {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		w.bookmarks[id] = w.markName(id)
	}
	n := 0
	eachDocBlock(w.doc.Blocks, func(b *docmodel.Block) {
		if b.Kind == docmodel.KindHeading && b.ID == "" {
			n++
			w.headingMarks[b] = w.markName("h" + strconv.Itoa(n))
		}
	})
}

func eachDocBlock(blocks []*docmodel.Block, fn func(*docmodel.Block)) {
	for _, b := range blocks {
		fn(b)
		eachDocBlock(b.Children, fn)
	}
}

// blockMark returns the bookmark name of a block, or "".
func (w *docxWriter) blockMark(b *docmodel.Block) string {
	if b.ID != "" {
		return w.bookmarks[b.ID]
	}
	return w.headingMarks[b]
}

// estimatePages guesses the page each bookmark lands on, for the cached
// results of PAGEREF, TOC and INDEX fields. Word recomputes them on a
// field update or when printing; the guess only keeps the file readable
// before that: explicit breaks start pages, and text fills a page at
// roughly the characters a page of the body font holds.
func (w *docxWriter) estimatePages() {
	sect := w.baseSection()
	size := 240.0
	if l, ok := docmodel.CanonicalLength(w.res.Normal["size"]); ok && l.Unit == "tw" && l.V > 0 {
		size = float64(l.V)
	}
	lh := 1.2
	if f, ok := w.res.Normal["lineHeight"].(float64); ok && f > 0 {
		lh = f
	}
	perPage := int(float64(sect.textWidth()) / (size * 0.5) * float64(sect.textHeight()) / (size * lh))
	if perPage < 400 {
		perPage = 400
	}
	page, chars := 1, 0
	var walk func(blocks []*docmodel.Block)
	walk = func(blocks []*docmodel.Block) {
		for _, b := range blocks {
			switch b.Kind {
			case docmodel.KindPageBreak:
				page++
				chars = 0
			case docmodel.KindSection:
				if brk, _ := b.Attrs["break"].(string); brk != "continuous" && (chars > 0 || page > 1) {
					page++
					chars = 0
				}
			}
			if pb, _ := b.Attrs["pageBreakBefore"].(bool); pb && chars > 0 {
				page++
				chars = 0
			}
			text := len([]rune(docmodel.PlainText(b.Inlines)))
			if b.Kind == docmodel.KindImage {
				text = perPage / 3
			}
			if b.Kind == docmodel.KindRow {
				text += 60
			}
			chars += text + 40
			for chars > perPage {
				page++
				chars -= perPage
			}
			if mark := w.blockMark(b); mark != "" {
				w.pages[mark] = page
			}
			walk(b.Children)
		}
	}
	walk(w.doc.Blocks)
	w.totalPages = page
}

func (w *docxWriter) pageOf(mark string) string {
	if p, ok := w.pages[mark]; ok {
		return strconv.Itoa(p)
	}
	return "1"
}

// ---- blocks ----

type blockCtx struct {
	width      int        // available text width in twips
	top        bool       // body level, where sections may start
	nested     bool       // inside a table cell, note or band
	parentSect *sectState // enclosing section when nested inside a wrapper section
	style      string
	keep       bool
	indent     int // extra start indent in twips
	quote      int
}

func (c blockCtx) inner() blockCtx {
	c.top = false
	return c
}

func (w *docxWriter) blocks(blocks []*docmodel.Block, ctx blockCtx) {
	for _, b := range blocks {
		w.block(b, ctx)
	}
}

func (w *docxWriter) touch(ctx blockCtx) {
	if ctx.top {
		w.flushSection()
		w.sectContent = true
	}
}

func (w *docxWriter) block(b *docmodel.Block, ctx blockCtx) {
	if b.Kind != docmodel.KindSection && b.Kind != docmodel.KindColumns {
		w.touch(ctx)
	}
	switch b.Kind {
	case docmodel.KindParagraph:
		w.paragraph(b, ctx, paraOpts{}, b.Inlines)
	case docmodel.KindHeading:
		w.heading(b, ctx)
	case docmodel.KindQuote:
		inner := ctx.inner()
		inner.quote++
		if ctx.quote > 0 {
			inner.indent += 360
		}
		inner.style = "Quote"
		w.blocks(b.Children, inner)
	case docmodel.KindCode:
		w.code(b, ctx)
	case docmodel.KindMath:
		w.mathBlock(b, ctx)
	case docmodel.KindRule:
		w.rule(b, ctx)
	case docmodel.KindList:
		w.list(b, ctx, 0, nil)
	case docmodel.KindListItem:
		w.blocks(b.Children, ctx.inner())
	case docmodel.KindTable:
		w.table(b, ctx)
	case docmodel.KindImage:
		w.imageBlock(b, ctx)
	case docmodel.KindSection:
		if ctx.top {
			w.section(b, ctx)
		} else {
			w.blocks(b.Children, ctx.inner())
		}
	case docmodel.KindColumns:
		if ctx.top {
			w.columns(b, ctx)
		} else {
			w.touch(ctx)
			w.blocks(b.Children, ctx.inner())
		}
	case docmodel.KindCallout, docmodel.KindBox:
		w.boxTable(b, ctx)
	case docmodel.KindGrid:
		w.grid(b, ctx)
	case docmodel.KindKeep:
		inner := ctx.inner()
		inner.keep = true
		w.blocks(b.Children, inner)
	case docmodel.KindPageBreak:
		w.out.WriteString(`<w:p><w:r><w:br w:type="page"/></w:r></w:p>`)
	case docmodel.KindColumnBreak:
		w.out.WriteString(`<w:p><w:r><w:br w:type="column"/></w:r></w:p>`)
	case docmodel.KindTOC:
		w.toc(b, ctx)
	case docmodel.KindListOf:
		w.listOf(b, ctx)
	case docmodel.KindIndex:
		w.indexBlock(b, ctx)
	case docmodel.KindBibliography:
		w.bibliography(b, ctx)
	case docmodel.KindRow, docmodel.KindCell:
		w.blocks(b.Children, ctx.inner())
	default:
		if len(b.Children) > 0 {
			w.blocks(b.Children, ctx.inner())
		} else if len(b.Inlines) > 0 {
			w.paragraph(b, ctx, paraOpts{}, b.Inlines)
		} else if b.Literal != "" {
			w.paragraph(b, ctx, paraOpts{}, []*docmodel.Inline{{Kind: docmodel.InlineText, Text: b.Literal}})
		}
	}
}

func defaultStyleName(b *docmodel.Block) string {
	switch b.Kind {
	case docmodel.KindHeading:
		if b.Level >= 1 && b.Level <= 6 {
			return "Heading" + strconv.Itoa(b.Level)
		}
	case docmodel.KindCode:
		return "Code"
	case docmodel.KindQuote:
		return "Quote"
	case docmodel.KindListItem:
		return "ListParagraph"
	}
	return ""
}

func (w *docxWriter) heading(b *docmodel.Block, ctx blockCtx) {
	o := paraOpts{}
	if b.Number != "" {
		if numID, ok := w.headingNumbering(b.Level); ok {
			o.numID, o.ilvl, o.numbered = numID, b.Level-1, true
		} else {
			o.prefix = b.Number + "\t"
		}
	}
	w.paragraph(b, ctx, o, b.Inlines)
}

type paraOpts struct {
	style           string
	numID, ilvl     int
	numbered        bool
	prefix          string // literal label text written ahead of the content
	indent, hanging int
	keepNext        bool
	align           string
	sectPr          string
	framePr         string
	ltr             bool
	extraTabs       []docmodel.TabStop
	before          string // runs written ahead of the content
	after           string // runs written after the content
	noMarks         bool
}

func (w *docxWriter) styleID(name string) string {
	if name == "" {
		return ""
	}
	if _, ok := w.res.Styles[name]; ok {
		return name
	}
	return ""
}

// baseProps returns the cached read-only props a paragraph inherits from its
// style: Normal merged with the style's chain. Callers must not mutate the
// returned map.
func (w *docxWriter) baseProps(style string) docmodel.Props {
	if cached, ok := w.baseCache[style]; ok {
		return cached
	}
	s := w.res.Styles[style]
	if s == nil || len(s.Chain) == 0 {
		w.baseCache[style] = w.res.Normal
		return w.res.Normal
	}
	out := make(docmodel.Props, len(w.res.Normal)+len(s.Chain))
	for k, v := range w.res.Normal {
		out[k] = v
	}
	for k, v := range s.Chain {
		out[k] = v
	}
	w.baseCache[style] = out
	return out
}

func propsEqual(a, b any) bool {
	switch av := a.(type) {
	case string:
		bv, ok := b.(string)
		return ok && av == bv
	case bool:
		bv, ok := b.(bool)
		return ok && av == bv
	case int:
		switch bv := b.(type) {
		case int:
			return av == bv
		case float64:
			return float64(av) == bv
		}
		return false
	case float64:
		switch bv := b.(type) {
		case float64:
			return av == bv
		case int:
			return av == float64(bv)
		}
		return false
	default:
		return fmt.Sprint(a) == fmt.Sprint(b)
	}
}

func diffProps(full, base docmodel.Props) docmodel.Props {
	var out docmodel.Props
	for k, v := range full {
		if bv, ok := base[k]; !ok || !propsEqual(bv, v) {
			if out == nil {
				out = make(docmodel.Props, 4)
			}
			out[k] = v
		}
	}
	return out
}

func (w *docxWriter) paragraph(b *docmodel.Block, ctx blockCtx, o paraOpts, inlines []*docmodel.Inline) {
	name := o.style
	if name == "" {
		name = b.Style
	}
	if name == "" {
		name = defaultStyleName(b)
	}
	if name == "" {
		name = ctx.style
	}
	full := w.res.Block(b)
	if b.Ref == "" {
		nb := w.baseProps(name)
		if len(b.Attrs) == 0 {
			full = nb
		} else {
			full = make(docmodel.Props, len(nb)+len(b.Attrs))
			for k, v := range nb {
				full[k] = v
			}
			for k, v := range b.Attrs {
				full[k] = v
			}
		}
	}
	// Direct formatting is what the block sets beyond the style the model
	// resolved it with; the paragraph style written may differ (a list
	// paragraph, a table cell, a quote) and supplies its own properties.
	resolvedStyle := b.Style
	if resolvedStyle == "" {
		resolvedStyle = defaultStyleName(b)
	}
	if b.Ref == "" {
		resolvedStyle = name
	}
	direct := diffProps(full, w.baseProps(resolvedStyle))
	base := w.baseProps(name)
	if len(direct) > 0 {
		merged := make(docmodel.Props, len(base)+len(direct))
		for k, v := range base {
			merged[k] = v
		}
		for k, v := range direct {
			merged[k] = v
		}
		base = merged
	}
	rtl := b.Dir == "rtl" && !o.ltr
	if ctx.keep {
		o.keepNext = true
		if direct == nil {
			direct = docmodel.Props{"keepTogether": true}
		} else {
			direct["keepTogether"] = true
		}
	}
	if ctx.indent > 0 {
		o.indent += ctx.indent
	}
	if n, ok := full["dropCap"].(int); ok && n > 0 && !o.numbered && o.prefix == "" {
		if first, rest := splitDropCap(inlines); first != "" {
			w.dropCap(b, full, base, rtl, n, first, name)
			inlines = rest
		}
	}
	w.out.WriteString(`<w:p>`)
	w.out.WriteString(w.pPr(direct, rtl, o, w.styleID(name)))
	var marks []string
	if !o.noMarks {
		marks = append(marks, w.pendingMarks...)
		w.pendingMarks = nil
		if mark := w.blockMark(b); mark != "" && b.Kind != docmodel.KindTable && b.Kind != docmodel.KindImage {
			marks = append(marks, mark)
		}
	}
	ids := w.openMarks(marks)
	c := inlineCtx{b: b, base: base, rtl: rtl, sameBase: name == resolvedStyle || b.Ref == ""}
	if o.ltr {
		c.code = true
	}
	w.out.WriteString(o.before)
	if o.prefix != "" {
		w.textRuns(o.prefix, docmodel.Props{}, full, c)
	}
	w.inlines(inlines, c)
	w.out.WriteString(o.after)
	w.closeMarks(ids)
	w.out.WriteString(`</w:p>`)
}

func (w *docxWriter) openMarks(marks []string) []int {
	var ids []int
	for _, mark := range marks {
		id := w.nextID()
		ids = append(ids, id)
		fmt.Fprintf(w.out, `<w:bookmarkStart w:id="%d" w:name="%s"/>`, id, xs(mark))
	}
	return ids
}

func (w *docxWriter) closeMarks(ids []int) {
	for _, id := range ids {
		fmt.Fprintf(w.out, `<w:bookmarkEnd w:id="%d"/>`, id)
	}
}

func splitDropCap(inlines []*docmodel.Inline) (string, []*docmodel.Inline) {
	if len(inlines) == 0 || inlines[0].Kind != docmodel.InlineText {
		return "", inlines
	}
	runes := []rune(inlines[0].Text)
	if len(runes) == 0 || unicode.IsSpace(runes[0]) {
		return "", inlines
	}
	n := 1
	// Keep combining marks (Thaana fili) with their letter.
	for n < len(runes) && unicode.Is(unicode.Mn, runes[n]) {
		n++
	}
	rest := append([]*docmodel.Inline{{Kind: docmodel.InlineText, Text: string(runes[n:])}}, inlines[1:]...)
	return string(runes[:n]), rest
}

// dropCap writes the enlarged first letter as its own framed paragraph, the
// way Word stores a drop cap.
func (w *docxWriter) dropCap(b *docmodel.Block, full, base docmodel.Props, rtl bool, lines int, letter, style string) {
	size := 240
	if l, ok := docmodel.CanonicalLength(full["size"]); ok && l.Unit == "tw" {
		size = l.V
	}
	lh := 1.2
	if f, ok := full["lineHeight"].(float64); ok && f > 0 {
		lh = f
	}
	big := int(float64(size*lines) * lh)
	frame := fmt.Sprintf(`<w:framePr w:dropCap="drop" w:lines="%d" w:wrap="around" w:vAnchor="text" w:hAnchor="text"/>`, lines)
	w.out.WriteString(`<w:p>`)
	e := newElems(pPrOrder)
	if id := w.styleID(style); id != "" {
		e.set("w:pStyle", `<w:pStyle w:val="`+xs(id)+`"/>`)
	}
	e.set("w:framePr", frame)
	if rtl {
		e.set("w:bidi", `<w:bidi/>`)
	}
	e.set("w:spacing", fmt.Sprintf(`<w:spacing w:before="0" w:after="0" w:line="%d" w:lineRule="exact"/>`, big))
	w.out.WriteString(e.wrap("w:pPr", false))
	direct := diffProps(full, base)
	if direct == nil {
		direct = docmodel.Props{}
	}
	direct["size"] = strconv.Itoa(big/1) + "tw"
	c := inlineCtx{b: b, base: base, rtl: rtl}
	w.textRuns(letter, direct, full, c)
	w.out.WriteString(`</w:p>`)
}

func onOff(name string, v bool) string {
	if v {
		return "<" + name + "/>"
	}
	return "<" + name + ` w:val="0"/>`
}

func twips(v any) (int, bool) {
	if l, ok := docmodel.CanonicalLength(v); ok && l.Unit == "tw" {
		return l.V, true
	}
	return 0, false
}

// twipsOf resolves a length against a reference width (for %) and a font
// size in twips (for em).
func twipsOf(v any, ref, em int) (int, bool) {
	l, ok := docmodel.CanonicalLength(v)
	if !ok {
		return 0, false
	}
	switch l.Unit {
	case "tw":
		return l.V, true
	case "%":
		return ref * l.V / 100000, true
	case "em":
		return em * l.V / 1000, true
	}
	return 0, false
}

func hexColor(v any) string {
	s, _ := v.(string)
	if !strings.HasPrefix(s, "#") {
		return ""
	}
	s = strings.ToUpper(strings.TrimPrefix(s, "#"))
	if len(s) == 3 {
		s = string([]byte{s[0], s[0], s[1], s[1], s[2], s[2]})
	}
	if len(s) != 6 {
		return ""
	}
	return s
}

// wordJC maps an Edzet alignment to w:jc.
//
// Word reads w:jc in a w:bidi (right-to-left) paragraph relative to the
// paragraph direction: "left" is the leading edge, which is the visual
// RIGHT of an RTL paragraph, and "right" is the trailing edge, the visual
// LEFT. (Strict OOXML spells these start and end.) So logical start and end
// always map to left and right, while the physical aliases left and right
// swap in RTL paragraphs to keep their visual meaning. The classic exporter
// wrote "right" for every RTL paragraph, which Word showed left-aligned.
func wordJC(align string, rtl bool) string {
	switch align {
	case "start":
		return "left"
	case "end":
		return "right"
	case "center":
		return "center"
	case "justify":
		return "both"
	case "left":
		if rtl {
			return "right"
		}
		return "left"
	case "right":
		if rtl {
			return "left"
		}
		return "right"
	}
	return ""
}

func borderXML(tag string, v any, space int) string {
	b, ok := docmodel.ParseBorder(v)
	if !ok {
		return ""
	}
	if b.None {
		return `<` + tag + ` w:val="nil"/>`
	}
	val := map[string]string{"solid": "single", "dashed": "dashed", "dotted": "dotted", "double": "double"}[b.Style]
	if val == "" {
		val = "single"
	}
	sz := b.Width * 2 / 5 // eighths of a point
	if sz < 2 {
		sz = 2
	}
	if sz > 96 {
		sz = 96
	}
	color := hexColor(b.Color)
	if color == "" {
		color = "auto"
	}
	return fmt.Sprintf(`<%s w:val="%s" w:sz="%d" w:space="%d" w:color="%s"/>`, tag, val, sz, min(space, 31), color)
}

func shdXML(fill string) string {
	return `<w:shd w:val="clear" w:color="auto" w:fill="` + fill + `"/>`
}

// tabAlign writes Word's transitional values. As with w:jc, Word reads
// "left" and "right" tab stops in a w:bidi paragraph from the leading edge,
// so logical start and end map to left and right in both directions.
var tabAlign = map[string]string{"start": "left", "center": "center", "end": "right", "decimal": "decimal"}
var tabLeader = map[string]string{"dot": "dot", "dash": "hyphen", "underline": "underscore", "heavy": "heavy", "none": "none"}

func tabsXML(stops []docmodel.TabStop) string {
	if len(stops) == 0 {
		return ""
	}
	var out strings.Builder
	out.WriteString(`<w:tabs>`)
	for _, t := range stops {
		align := tabAlign[t.Align]
		if align == "" {
			align = "left"
		}
		leader := tabLeader[t.Leader]
		if leader == "" {
			leader = "none"
		}
		fmt.Fprintf(&out, `<w:tab w:val="%s" w:leader="%s" w:pos="%d"/>`, align, leader, t.Pos)
	}
	out.WriteString(`</w:tabs>`)
	return out.String()
}

// pPr writes paragraph properties. p holds the properties to write directly.
func (w *docxWriter) pPr(p docmodel.Props, rtl bool, o paraOpts, styleID string) string {
	e := newElems(pPrOrder)
	if styleID != "" {
		e.set("w:pStyle", `<w:pStyle w:val="`+xs(styleID)+`"/>`)
	}
	if v, ok := p["keepNext"].(bool); ok {
		e.set("w:keepNext", onOff("w:keepNext", v))
	}
	if o.keepNext {
		e.set("w:keepNext", `<w:keepNext/>`)
	}
	if v, ok := p["keepTogether"].(bool); ok {
		e.set("w:keepLines", onOff("w:keepLines", v))
	}
	if v, ok := p["pageBreakBefore"].(bool); ok {
		e.set("w:pageBreakBefore", onOff("w:pageBreakBefore", v))
	}
	if o.framePr != "" {
		e.set("w:framePr", o.framePr)
	}
	if n, ok := p["widows"].(int); ok {
		e.set("w:widowControl", onOff("w:widowControl", n > 1))
	}
	if o.numbered {
		e.set("w:numPr", fmt.Sprintf(`<w:numPr><w:ilvl w:val="%d"/><w:numId w:val="%d"/></w:numPr>`, o.ilvl, o.numID))
	}
	space := 1
	if pad, ok := twips(p["padding"]); ok {
		space = pad / 20
	}
	sides := [4]string{}
	for i, side := range []struct{ key, tag string }{{"borderTop", "w:top"}, {"borderStart", "w:left"}, {"borderBottom", "w:bottom"}, {"borderEnd", "w:right"}} {
		if v, ok := p["border"]; ok {
			sides[i] = borderXML(side.tag, v, space)
		}
		if v, ok := p[side.key]; ok {
			sides[i] = borderXML(side.tag, v, space)
		}
	}
	if joined := strings.Join(sides[:], ""); joined != "" {
		e.set("w:pBdr", `<w:pBdr>`+joined+`</w:pBdr>`)
	}
	if fill := hexColor(p["bg"]); fill != "" {
		e.set("w:shd", shdXML(fill))
	}
	var stops []docmodel.TabStop
	if t, ok := docmodel.ParseTabs(p["tabs"]); ok {
		stops = append(stops, t...)
	}
	stops = append(stops, o.extraTabs...)
	if t := tabsXML(stops); t != "" {
		e.set("w:tabs", t)
	}
	if rtl {
		e.set("w:bidi", `<w:bidi/>`)
	} else if d, ok := p["dir"].(string); ok && d == "ltr" || o.ltr {
		e.set("w:bidi", `<w:bidi w:val="0"/>`)
	}
	var spacing []string
	if v, ok := twips(p["spaceBefore"]); ok {
		spacing = append(spacing, fmt.Sprintf(`w:before="%d"`, v))
	}
	if v, ok := twips(p["spaceAfter"]); ok {
		spacing = append(spacing, fmt.Sprintf(`w:after="%d"`, v))
	}
	lh, hasLH := p["lineHeight"].(float64)
	if dv, ok := p["dvLineHeight"].(float64); ok && rtl {
		lh, hasLH = dv, true
	}
	if hasLH && lh > 0 {
		spacing = append(spacing, fmt.Sprintf(`w:line="%d" w:lineRule="auto"`, int(240*lh+0.5)))
	}
	if len(spacing) > 0 {
		e.set("w:spacing", `<w:spacing `+strings.Join(spacing, " ")+`/>`)
	}
	var ind []string
	start, hasStart := twips(p["indent"])
	if o.indent > 0 {
		start += o.indent
		hasStart = true
	}
	if hasStart {
		ind = append(ind, fmt.Sprintf(`w:left="%d"`, start))
	}
	if v, ok := twips(p["indentEnd"]); ok {
		ind = append(ind, fmt.Sprintf(`w:right="%d"`, v))
	}
	if v, ok := twips(p["firstLine"]); ok {
		ind = append(ind, fmt.Sprintf(`w:firstLine="%d"`, v))
	} else if v, ok := twips(p["hanging"]); ok {
		ind = append(ind, fmt.Sprintf(`w:hanging="%d"`, v))
	} else if o.hanging > 0 {
		ind = append(ind, fmt.Sprintf(`w:hanging="%d"`, o.hanging))
	}
	if len(ind) > 0 {
		e.set("w:ind", `<w:ind `+strings.Join(ind, " ")+`/>`)
	}
	align, _ := p["align"].(string)
	if o.align != "" {
		align = o.align
	}
	if jc := wordJC(align, rtl); jc != "" {
		e.set("w:jc", `<w:jc w:val="`+jc+`"/>`)
	}
	if n, ok := p["outlineLevel"].(int); ok && n >= 1 && n <= 9 {
		e.set("w:outlineLvl", fmt.Sprintf(`<w:outlineLvl w:val="%d"/>`, n-1))
	}
	if o.sectPr != "" {
		e.set("w:sectPr", o.sectPr)
	}
	return e.wrap("w:pPr", false)
}

// ---- runs ----

var wordHighlights = map[string]string{
	"FFFF00": "yellow", "00FF00": "green", "00FFFF": "cyan", "FF00FF": "magenta", "0000FF": "blue", "FF0000": "red",
	"000080": "darkBlue", "008080": "darkCyan", "008000": "darkGreen", "800080": "darkMagenta", "800000": "darkRed",
	"808000": "darkYellow", "808080": "darkGray", "C0C0C0": "lightGray", "000000": "black", "FFFFFF": "white",
}

var underlines = map[string]string{"single": "single", "double": "double", "dotted": "dotted", "dashed": "dash", "wave": "wave", "thick": "thick"}

type runOpts struct {
	rtl      bool
	forceLTR bool
	styleID  string
	code     bool
	fitText  string
}

func (w *docxWriter) font(name string) string {
	if safe, ok := docmodel.SafeFontFamily(name); ok {
		w.fonts[safe] = true
		return safe
	}
	return ""
}

// rPr writes run properties: p holds the properties to write directly and
// full the run's complete properties (for the complex-script size).
func (w *docxWriter) rPr(p, full docmodel.Props, o runOpts) string {
	e := newElems(rPrOrder)
	if o.styleID != "" {
		e.set("w:rStyle", `<w:rStyle w:val="`+xs(o.styleID)+`"/>`)
	}
	en, _ := p["enFont"].(string)
	dv, _ := p["dvFont"].(string)
	if f, ok := p["font"].(string); ok {
		if en == "" {
			en = f
		}
		if dv == "" {
			dv = f
		}
	}
	if o.code {
		en = "Courier New"
	}
	var fonts []string
	if en = w.font(en); en != "" {
		fonts = append(fonts, `w:ascii="`+xs(en)+`" w:hAnsi="`+xs(en)+`" w:eastAsia="`+xs(en)+`"`)
	}
	if dv = w.font(dv); dv != "" {
		fonts = append(fonts, `w:cs="`+xs(dv)+`"`)
	}
	if len(fonts) > 0 {
		e.set("w:rFonts", `<w:rFonts `+strings.Join(fonts, " ")+`/>`)
	}
	bold, hasBold := p["bold"].(bool)
	if wt, ok := p["weight"].(int); ok {
		bold, hasBold = wt >= 600, true
	}
	if hasBold {
		e.set("w:b", onOff("w:b", bold))
		e.set("w:bCs", onOff("w:bCs", bold))
	}
	if v, ok := p["italic"].(bool); ok {
		e.set("w:i", onOff("w:i", v))
		e.set("w:iCs", onOff("w:iCs", v))
	}
	if v, ok := p["caps"].(bool); ok {
		e.set("w:caps", onOff("w:caps", v))
	}
	if v, ok := p["smallCaps"].(bool); ok {
		e.set("w:smallCaps", onOff("w:smallCaps", v))
	}
	switch p["strike"] {
	case "single", true:
		e.set("w:strike", `<w:strike/>`)
	case "double":
		e.set("w:dstrike", `<w:dstrike/>`)
	}
	if v, ok := p["hidden"].(bool); ok {
		e.set("w:vanish", onOff("w:vanish", v))
	}
	if c := hexColor(p["color"]); c != "" {
		e.set("w:color", `<w:color w:val="`+c+`"/>`)
	}
	sizeTw := 240
	if v, ok := twips(full["size"]); ok {
		sizeTw = v
	}
	// Letter spacing suits Latin text only: it breaks Thaana's joined marks.
	if !o.rtl {
		if v, ok := twipsOf(p["tracking"], 0, sizeTw); ok {
			e.set("w:spacing", fmt.Sprintf(`<w:spacing w:val="%d"/>`, v))
		}
	}
	if v, ok := twips(p["size"]); ok {
		e.set("w:sz", fmt.Sprintf(`<w:sz w:val="%d"/>`, v/10))
	}
	if v, ok := twips(p["dvSize"]); ok {
		e.set("w:szCs", fmt.Sprintf(`<w:szCs w:val="%d"/>`, v/10))
	} else if v, ok := twips(p["size"]); ok {
		if dvFull, ok := twips(full["dvSize"]); ok {
			v = dvFull
		}
		e.set("w:szCs", fmt.Sprintf(`<w:szCs w:val="%d"/>`, v/10))
	}
	if c := hexColor(p["highlight"]); c != "" {
		if name, ok := wordHighlights[c]; ok {
			e.set("w:highlight", `<w:highlight w:val="`+name+`"/>`)
		} else {
			e.set("w:shd", shdXML(c))
		}
	}
	if u, ok := p["u"]; ok {
		val := "single"
		if s, ok := u.(string); ok {
			val = underlines[s]
		}
		if b, ok := u.(bool); ok && !b {
			val = "none"
		}
		if val == "" {
			val = "single"
		}
		attr := ""
		if c := hexColor(p["uColor"]); c != "" {
			attr = ` w:color="` + c + `"`
		}
		e.set("w:u", `<w:u w:val="`+val+`"`+attr+`/>`)
	}
	if c := hexColor(p["bg"]); c != "" {
		e.set("w:shd", shdXML(c))
	}
	if o.code && !e.has("w:shd") {
		e.set("w:shd", shdXML("F2F2F2"))
	}
	if o.fitText != "" {
		e.set("w:fitText", o.fitText)
	}
	if v, ok := p["sup"].(bool); ok && v {
		e.set("w:vertAlign", `<w:vertAlign w:val="superscript"/>`)
	} else if v, ok := p["sub"].(bool); ok && v {
		e.set("w:vertAlign", `<w:vertAlign w:val="subscript"/>`)
	}
	if o.rtl {
		e.set("w:rtl", `<w:rtl/>`)
	} else if o.forceLTR {
		e.set("w:rtl", `<w:rtl w:val="0"/>`)
	}
	lang := "en-US"
	if l, ok := p["lang"].(string); ok && l != "" {
		lang = l
	}
	e.set("w:lang", `<w:lang w:val="`+xs(lang)+`" w:bidi="dv-MV"/>`)
	return e.wrap("w:rPr", false)
}

type inlineCtx struct {
	b         *docmodel.Block
	base      docmodel.Props
	rtl       bool
	sameBase  bool
	forceDir  string
	path      []*docmodel.Inline
	del       bool
	charStyle string
	code      bool
	extra     docmodel.Props
}

func (c inlineCtx) with(n *docmodel.Inline) inlineCtx {
	c.path = append(append([]*docmodel.Inline(nil), c.path...), n)
	return c
}

func (w *docxWriter) runProps(c inlineCtx) (docmodel.Props, docmodel.Props) {
	if len(c.path) == 0 && len(c.extra) == 0 && (c.sameBase || c.b.Ref == "") {
		return nil, c.base
	}
	var full docmodel.Props
	if c.b.Ref == "" {
		full = make(docmodel.Props, len(c.base)+len(c.path)+len(c.extra))
		for k, v := range c.base {
			full[k] = v
		}
		for _, n := range c.path {
			switch n.Kind {
			case docmodel.InlineStrong:
				full["bold"] = true
			case docmodel.InlineEmph:
				full["italic"] = true
			case docmodel.InlineStrike:
				full["strike"] = "single"
			case docmodel.InlineSpan:
				for k, v := range n.Attrs {
					full[k] = v
				}
			}
		}
	} else {
		full = w.res.Run(c.b, c.path)
		for k, v := range c.base {
			if _, ok := full[k]; !ok {
				full[k] = v
			}
		}
	}
	for _, n := range c.path {
		if n.Kind == docmodel.InlineHighlight {
			full["highlight"] = "#ffff00"
		}
	}
	for k, v := range c.extra {
		full[k] = v
	}
	return diffProps(full, c.base), full
}

// scriptSegments splits text into runs of right-to-left script and the
// rest. Neutral characters join the run before them.
func scriptSegments(text string, defaultRTL bool) []struct {
	text string
	rtl  bool
} {
	var out []struct {
		text string
		rtl  bool
	}
	start, rtl, strong := 0, defaultRTL, false
	for i, r := range text {
		next := docmodel.IsStrongRTL(r)
		if !next && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			continue
		}
		if strong && next != rtl {
			out = append(out, struct {
				text string
				rtl  bool
			}{text[start:i], rtl})
			start = i
		}
		rtl, strong = next, true
	}
	if start < len(text) {
		out = append(out, struct {
			text string
			rtl  bool
		}{text[start:], rtl})
	}
	return out
}

func (w *docxWriter) textRuns(text string, direct, full docmodel.Props, c inlineCtx) {
	if text == "" {
		return
	}
	if !c.code && (c.forceDir == "ltr" || c.forceDir == "rtl") {
		w.out.WriteString(`<w:r>`)
		w.out.WriteString(w.rPr(direct, full, runOpts{rtl: c.forceDir == "rtl", forceLTR: c.forceDir == "ltr", styleID: c.charStyle, code: c.code}))
		w.runText(text, c.del)
		w.out.WriteString(`</w:r>`)
		return
	}
	for _, seg := range scriptSegments(text, c.rtl && !c.code) {
		rtl := seg.rtl && !c.code
		w.out.WriteString(`<w:r>`)
		w.out.WriteString(w.rPr(direct, full, runOpts{rtl: rtl, styleID: c.charStyle, code: c.code}))
		w.runText(seg.text, c.del)
		w.out.WriteString(`</w:r>`)
	}
}

func (w *docxWriter) runText(text string, del bool) {
	tag := "w:t"
	if del {
		tag = "w:delText"
	}
	for li, line := range strings.Split(text, "\n") {
		if li > 0 {
			w.out.WriteString(`<w:br/>`)
		}
		for i, part := range strings.Split(line, "\t") {
			if i > 0 {
				w.out.WriteString(`<w:tab/>`)
			}
			if part != "" {
				w.out.WriteString(`<` + tag + ` xml:space="preserve">` + xs(part) + `</` + tag + `>`)
			}
		}
	}
}

// simpleRun writes one run with the given rPr and inner content.
func (w *docxWriter) simpleRun(c inlineCtx, inner string) {
	direct, full := w.runProps(c)
	w.out.WriteString(`<w:r>` + w.rPr(direct, full, runOpts{rtl: c.rtl && !c.code, styleID: c.charStyle, code: c.code}) + inner + `</w:r>`)
}

func (w *docxWriter) inlines(list []*docmodel.Inline, c inlineCtx) {
	for _, n := range list {
		w.inline(n, c)
	}
}

var revisionDate = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}`)

func revision(value string) (string, string) {
	author, date, _ := strings.Cut(value, "|")
	author = strings.TrimSpace(author)
	if author == "" {
		author = "Edzet"
	}
	date = strings.TrimSpace(date)
	if m := revisionDate.FindString(date); m != "" {
		return author, m + "T00:00:00Z"
	}
	return author, ""
}

func (w *docxWriter) inline(n *docmodel.Inline, c inlineCtx) {
	switch n.Kind {
	case docmodel.InlineText:
		direct, full := w.runProps(c)
		w.textRuns(n.Text, direct, full, c)
	case docmodel.InlineEmph, docmodel.InlineStrong, docmodel.InlineStrike, docmodel.InlineHighlight:
		w.inlines(n.Children, c.with(n))
	case docmodel.InlineCode:
		cc := c
		cc.code = true
		direct, full := w.runProps(cc)
		w.textRuns(n.Text, direct, full, cc)
	case docmodel.InlineSpan:
		w.span(n, c)
	case docmodel.InlineLink:
		w.link(n, c)
	case docmodel.InlineImage:
		if docmodel.SafeImagePath(n.Href) {
			if drawing, ok := w.drawing(n.Href, n.Text, n.Attrs, w.sect.textWidth(), ""); ok {
				w.out.WriteString(`<w:r>` + drawing + `</w:r>`)
				return
			}
		}
		w.textRuns(w.imageText(n.Href, n.Text), docmodel.Props{}, c.base, c)
	case docmodel.InlineMath:
		w.out.WriteString(w.omml(n.Text, false, c))
	case docmodel.InlineTab:
		w.simpleRun(c, `<w:tab/>`)
	case docmodel.InlineBreak:
		w.out.WriteString(`<w:r><w:br/></w:r>`)
	case docmodel.InlineField:
		w.fieldInline(n, c)
	case docmodel.InlineBlank:
		width, ok := twipsOf(n.Attrs["width"], w.sect.textWidth(), 240)
		if !ok || width <= 0 {
			width = 2268
		}
		cc := c
		cc.extra = docmodel.Props{"u": "single"}
		direct, full := w.runProps(cc)
		fit := fmt.Sprintf(`<w:fitText w:val="%d" w:id="%d"/>`, width, w.nextID())
		w.out.WriteString(`<w:r>` + w.rPr(direct, full, runOpts{styleID: c.charStyle, fitText: fit}) +
			`<w:t xml:space="preserve">` + "    " + `</w:t></w:r>`)
	case docmodel.InlineCheck:
		checked, _ := n.Attrs["checked"].(bool)
		w.out.WriteString(w.checkbox(checked))
	case docmodel.InlineSelect:
		w.out.WriteString(w.dropdown(strings.Split(n.Arg, "|")))
	case docmodel.InlineFootnoteRef:
		w.noteRef(n, c)
	case docmodel.InlineCitation:
		w.citation(n, c)
	}
}

func (w *docxWriter) citation(n *docmodel.Inline, c inlineCtx) {
	if w.cites != nil {
		if idx, ok := w.cites.Indices[n]; ok && idx < len(w.cites.Result.Citations) {
			rc := w.cites.Result.Citations[idx]
			if rc.IsNote {
				noteID := fmt.Sprintf("cite-%d", rc.NoteNumber)
				note := &docmodel.Footnote{
					ID:    noteID,
					Label: strconv.Itoa(rc.NoteNumber),
					Blocks: []*docmodel.Block{
						{
							Kind:    docmodel.KindParagraph,
							Dir:     rc.Dir,
							Inlines: parseCiteHTMLInlines(rc.HTML),
						},
					},
				}
				w.writeFootnote(noteID, note, c)
				return
			}
			cc := c
			if rc.Dir == "ltr" && c.rtl {
				cc.forceDir = "ltr"
				cc.rtl = false
			} else if rc.Dir == "rtl" && !c.rtl {
				cc.forceDir = "rtl"
				cc.rtl = true
			}
			w.inlines(parseCiteHTMLInlines(rc.HTML), cc)
			return
		}
	}
	cc := c
	if c.rtl {
		cc.forceDir = "ltr"
		cc.rtl = false
	}
	direct, full := w.runProps(cc)
	w.textRuns(n.Text, direct, full, cc)
}

func parseCiteHTMLInlines(s string) []*docmodel.Inline {
	var out []*docmodel.Inline
	for len(s) > 0 {
		lt := strings.IndexByte(s, '<')
		if lt < 0 {
			if t := html.UnescapeString(s); t != "" {
				out = append(out, &docmodel.Inline{Kind: docmodel.InlineText, Text: t})
			}
			break
		}
		if lt > 0 {
			if t := html.UnescapeString(s[:lt]); t != "" {
				out = append(out, &docmodel.Inline{Kind: docmodel.InlineText, Text: t})
			}
			s = s[lt:]
		}
		gt := strings.IndexByte(s, '>')
		if gt < 0 {
			out = append(out, &docmodel.Inline{Kind: docmodel.InlineText, Text: html.UnescapeString(s)})
			break
		}
		tag := s[1:gt]
		s = s[gt+1:]
		lower := strings.ToLower(strings.TrimSpace(tag))
		switch {
		case strings.HasPrefix(lower, "bdi") || lower == "/bdi":
			continue
		case lower == "em" || lower == "i":
			closeTag := "</" + lower + ">"
			if idx := strings.Index(strings.ToLower(s), closeTag); idx >= 0 {
				inner := s[:idx]
				s = s[idx+len(closeTag):]
				out = append(out, &docmodel.Inline{Kind: docmodel.InlineEmph, Children: parseCiteHTMLInlines(inner)})
			}
		case strings.HasPrefix(lower, "a "):
			href := ""
			if hi := strings.Index(tag, `href="`); hi >= 0 {
				rest := tag[hi+6:]
				if end := strings.IndexByte(rest, '"'); end >= 0 {
					href = html.UnescapeString(rest[:end])
				}
			}
			if idx := strings.Index(strings.ToLower(s), "</a>"); idx >= 0 {
				inner := s[:idx]
				s = s[idx+4:]
				out = append(out, &docmodel.Inline{Kind: docmodel.InlineLink, Href: href, Children: parseCiteHTMLInlines(inner)})
			}
		}
	}
	return out
}

func (w *docxWriter) bibliography(b *docmodel.Block, ctx blockCtx) {
	if w.cites == nil || w.d.Citations == nil {
		return
	}
	res := w.cites.Result
	if override := docmodel.BibliographyCitationStyle(b); override != "" && override != res.Style {
		opts := w.cites.Options
		opts.Style = override
		res = citations.FormatDocument(*w.d.Citations, w.cites.Groups, opts)
	}
	if len(res.Bibliography) == 0 {
		return
	}
	secDir := ""
	if b != nil && b.Dir != "" {
		secDir = b.Dir
	} else if w.doc.Direction == "rtl" || w.doc.Direction == "ltr" {
		secDir = w.doc.Direction
	} else {
		secDir = res.Dir
	}
	title := docmodel.BibliographyHeading(w.doc, b, res)
	if title != "" {
		hb := &docmodel.Block{
			Kind:    docmodel.KindHeading,
			Level:   2,
			Dir:     secDir,
			Inlines: []*docmodel.Inline{{Kind: docmodel.InlineText, Text: title}},
		}
		w.paragraph(hb, ctx, paraOpts{style: "Heading2", keepNext: true}, hb.Inlines)
	}
	for _, entry := range res.Bibliography {
		eb := &docmodel.Block{
			Kind:  docmodel.KindParagraph,
			Style: "Bibliography",
			Dir:   entry.Dir,
		}
		w.paragraph(eb, ctx, paraOpts{style: "Bibliography", indent: 720, hanging: 720}, parseCiteHTMLInlines(entry.HTML))
	}
}

func (w *docxWriter) span(n *docmodel.Inline, c inlineCtx) {
	cc := c.with(n)
	if d, ok := n.Attrs["dir"].(string); ok && (d == "ltr" || d == "rtl") {
		cc.rtl = d == "rtl"
		cc.forceDir = d
	}
	if n.Style != "" {
		if s := w.res.Styles[n.Style]; s != nil && s.Type == "character" {
			cc.charStyle = n.Style
		}
	}
	var marks []int
	if id, ok := n.Attrs["id"].(string); ok && w.bookmarks[id] != "" {
		marks = w.openMarks([]string{w.bookmarks[id]})
	}
	commentID := -1
	if id, ok := n.Attrs["comment"].(string); ok {
		commentID = w.comment(id)
		if commentID >= 0 {
			fmt.Fprintf(w.out, `<w:commentRangeStart w:id="%d"/>`, commentID)
		}
	}
	closeTag := ""
	if v, ok := n.Attrs["del"].(string); ok {
		author, date := revision(v)
		fmt.Fprintf(w.out, `<w:del w:id="%d" w:author="%s"`, w.nextID(), xs(author))
		if date != "" {
			w.out.WriteString(` w:date="` + date + `"`)
		}
		w.out.WriteString(`>`)
		cc.del = true
		closeTag = `</w:del>`
	} else if v, ok := n.Attrs["ins"].(string); ok {
		author, date := revision(v)
		fmt.Fprintf(w.out, `<w:ins w:id="%d" w:author="%s"`, w.nextID(), xs(author))
		if date != "" {
			w.out.WriteString(` w:date="` + date + `"`)
		}
		w.out.WriteString(`>`)
		closeTag = `</w:ins>`
	}
	w.inlines(n.Children, cc)
	w.out.WriteString(closeTag)
	if term, ok := n.Attrs["index"].(string); ok && strings.TrimSpace(term) != "" {
		term = strings.TrimSpace(term)
		if _, seen := w.index[term]; !seen {
			w.index[term] = w.pageNear(c.b)
		}
		w.out.WriteString(`<w:r><w:fldChar w:fldCharType="begin"/></w:r><w:r><w:instrText xml:space="preserve"> XE "` +
			xs(strings.ReplaceAll(term, `"`, "")) + `" </w:instrText></w:r><w:r><w:fldChar w:fldCharType="end"/></w:r>`)
	}
	if commentID >= 0 {
		fmt.Fprintf(w.out, `<w:commentRangeEnd w:id="%d"/><w:r><w:rPr><w:rStyle w:val="CommentReference"/></w:rPr><w:commentReference w:id="%d"/></w:r>`, commentID, commentID)
	}
	w.closeMarks(marks)
}

func (w *docxWriter) pageNear(b *docmodel.Block) int {
	if b == nil {
		return 1
	}
	if mark := w.blockMark(b); mark != "" {
		if p, ok := w.pages[mark]; ok {
			return p
		}
	}
	best := 1
	for mark, p := range w.pages {
		_ = mark
		if p > best {
			best = p
		}
	}
	return best
}

func (w *docxWriter) link(n *docmodel.Inline, c inlineCtx) {
	href := n.Href
	children := n.Children
	cc := c.with(n)
	if _, ok := w.res.Styles["Hyperlink"]; ok {
		cc.charStyle = "Hyperlink"
	} else {
		cc.charStyle = "Hyperlink"
	}
	if strings.HasPrefix(href, "#") {
		id := strings.TrimPrefix(href, "#")
		mark := w.bookmarks[id]
		label := id
		if a, ok := w.doc.Anchors[id]; ok && a.Label != "" {
			label = a.Label
		}
		// The model fills an empty cross-reference with the target's label.
		if text := docmodel.PlainText(children); text == "" || text == label {
			if mark != "" {
				// An empty cross-reference is a REF field to the target's
				// bookmark, cached with its label ("Figure 1").
				direct, full := w.runProps(cc)
				w.out.WriteString(`<w:hyperlink w:anchor="` + xs(mark) + `" w:history="1">`)
				w.out.WriteString(w.field(`REF `+mark+` \h`, label, w.rPr(direct, full, runOpts{rtl: c.rtl, styleID: cc.charStyle})))
				w.out.WriteString(`</w:hyperlink>`)
				return
			}
			children = []*docmodel.Inline{{Kind: docmodel.InlineText, Text: label}}
		}
		if mark == "" {
			w.inlines(children, c)
			return
		}
		w.out.WriteString(`<w:hyperlink w:anchor="` + xs(mark) + `" w:history="1">`)
		w.inlines(children, cc)
		w.out.WriteString(`</w:hyperlink>`)
		return
	}
	if !docmodel.SafeHref(href) {
		w.inlines(children, c)
		return
	}
	id := w.cur.add("hyperlink", href, true)
	w.out.WriteString(`<w:hyperlink r:id="` + id + `" w:history="1">`)
	w.inlines(children, cc)
	w.out.WriteString(`</w:hyperlink>`)
}

// field writes a complex field with a cached result, so the document reads
// correctly before Word updates its fields.
func (w *docxWriter) field(instr, cached, rpr string) string {
	var out strings.Builder
	out.WriteString(`<w:r>` + rpr + `<w:fldChar w:fldCharType="begin"/></w:r>`)
	out.WriteString(`<w:r>` + rpr + `<w:instrText xml:space="preserve"> ` + xs(instr) + ` </w:instrText></w:r>`)
	out.WriteString(`<w:r>` + rpr + `<w:fldChar w:fldCharType="separate"/></w:r>`)
	if cached != "" {
		out.WriteString(`<w:r>` + rpr + `<w:t xml:space="preserve">` + xs(cached) + `</w:t></w:r>`)
	}
	out.WriteString(`<w:r>` + rpr + `<w:fldChar w:fldCharType="end"/></w:r>`)
	return out.String()
}

var dateFormats = map[string]string{"": "yyyy-MM-dd", "iso": "yyyy-MM-dd", "long": "d MMMM yyyy"}

func (w *docxWriter) fieldInline(n *docmodel.Inline, c inlineCtx) {
	direct, full := w.runProps(c)
	rpr := w.rPr(direct, full, runOpts{rtl: c.rtl, styleID: c.charStyle})
	switch n.Field {
	case "page":
		w.out.WriteString(w.field("PAGE", "1", rpr))
	case "pages":
		w.out.WriteString(w.field("NUMPAGES", strconv.Itoa(max(1, w.totalPages)), rpr))
	case "sectionpages":
		w.out.WriteString(w.field("SECTIONPAGES", "1", rpr))
	case "title":
		w.out.WriteString(w.field("TITLE", w.resolvedTitle(), rpr))
	case "date":
		cached := docmodel.FormatDate(w.d.Date, n.Arg)
		if format, ok := dateFormats[n.Arg]; ok {
			w.out.WriteString(w.field(`DATE \@ "`+format+`"`, cached, rpr))
		} else {
			// Word has no Dhivehi month names, so the date stays text.
			w.textRuns(cached, direct, full, c)
		}
	case "datefield":
		w.out.WriteString(w.dateControl())
	case "pageref":
		mark := w.bookmarks[n.Arg]
		if mark == "" {
			w.textRuns("?", direct, full, c)
			return
		}
		w.out.WriteString(w.field(`PAGEREF `+mark+` \h`, w.pageOf(mark), rpr))
	case "merge":
		w.mergeFieldInline(n, direct, full, c)
	default:
		w.textRuns("{"+n.Field+"}", direct, full, c)
	}
}

func (w *docxWriter) resolvedTitle() string {
	title := w.d.Title
	if w.mergeValues != nil && strings.Contains(title, "{{") {
		resolved, warnings := docmodel.ResolveMergeText(title, w.mergeValues)
		if w.warnUnresolvedMerge {
			for _, warn := range warnings {
				w.warn(warn.Code, warn.Message)
			}
		}
		return resolved
	}
	return title
}

func (w *docxWriter) mergeFieldInline(n *docmodel.Inline, direct, full docmodel.Props, c inlineCtx) {
	dir, _ := n.Attrs["dir"].(string)
	if w.mergeValues != nil {
		var val string
		var resolved bool
		if raw := w.mergeValues[n.Arg]; raw != "" {
			format, _ := n.Attrs["format"].(string)
			val = docmodel.FormatMergeValue(raw, format)
			resolved = true
		} else if def, ok := n.Attrs["default"].(string); ok && def != "" {
			val = def
			resolved = true
		}
		if !resolved {
			if w.warnUnresolvedMerge {
				w.warn(docmodel.WarnUnresolvedMerge, "unresolved merge field "+n.Arg)
			}
			return
		}
		if val == "" {
			return
		}
		w.mergeTextRuns(val, dir, direct, full, c)
		return
	}
	if w.warnUnresolvedMerge {
		w.warn(docmodel.WarnUnresolvedMerge, "unresolved merge field "+n.Arg)
	}
	label := "{{" + n.Arg + "}}"
	if sample, ok := n.Attrs["sample"].(string); ok && sample != "" {
		label = sample
	}
	w.mergeTextRuns(label, dir, direct, full, c)
}

func (w *docxWriter) mergeTextRuns(text, dir string, direct, full docmodel.Props, c inlineCtx) {
	normalized := strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	switch dir {
	case "ltr":
		w.out.WriteString(`<w:r>`)
		w.out.WriteString(w.rPr(direct, full, runOpts{rtl: false, forceLTR: true, styleID: c.charStyle, code: c.code}))
		w.runText(normalized, c.del)
		w.out.WriteString(`</w:r>`)
	case "rtl":
		w.out.WriteString(`<w:r>`)
		w.out.WriteString(w.rPr(direct, full, runOpts{rtl: true, styleID: c.charStyle, code: c.code}))
		w.runText(normalized, c.del)
		w.out.WriteString(`</w:r>`)
	default:
		w.textRuns(normalized, direct, full, c)
	}
}

func (w *docxWriter) checkbox(checked bool) string {
	val, glyph := "0", "☐"
	if checked {
		val, glyph = "1", "☒"
	}
	w.fonts["MS Gothic"] = true
	return fmt.Sprintf(`<w:sdt><w:sdtPr><w:id w:val="%d"/><w14:checkbox><w14:checked w14:val="%s"/>`+
		`<w14:checkedState w14:val="2612" w14:font="MS Gothic"/><w14:uncheckedState w14:val="2610" w14:font="MS Gothic"/></w14:checkbox></w:sdtPr>`+
		`<w:sdtContent><w:r><w:rPr><w:rFonts w:ascii="MS Gothic" w:hAnsi="MS Gothic" w:eastAsia="MS Gothic"/></w:rPr><w:t>%s</w:t></w:r></w:sdtContent></w:sdt>`,
		w.nextID(), val, glyph)
}

func (w *docxWriter) dropdown(options []string) string {
	var out strings.Builder
	fmt.Fprintf(&out, `<w:sdt><w:sdtPr><w:id w:val="%d"/><w:dropDownList>`, w.nextID())
	first := ""
	for _, option := range options {
		option = strings.TrimSpace(option)
		if option == "" {
			continue
		}
		if first == "" {
			first = option
		}
		out.WriteString(`<w:listItem w:displayText="` + xs(option) + `" w:value="` + xs(option) + `"/>`)
	}
	out.WriteString(`</w:dropDownList></w:sdtPr><w:sdtContent><w:r><w:t xml:space="preserve">` + xs(first) + `</w:t></w:r></w:sdtContent></w:sdt>`)
	return out.String()
}

func (w *docxWriter) dateControl() string {
	return fmt.Sprintf(`<w:sdt><w:sdtPr><w:id w:val="%d"/><w:date><w:dateFormat w:val="yyyy-MM-dd"/><w:lid w:val="en-US"/>`+
		`<w:storeMappedDataAs w:val="dateTime"/><w:calendar w:val="gregorian"/></w:date></w:sdtPr>`+
		`<w:sdtContent><w:r><w:rPr><w:u w:val="single"/></w:rPr><w:t xml:space="preserve">`+"          "+`</w:t></w:r></w:sdtContent></w:sdt>`, w.nextID())
}

// ---- simple blocks ----

func (w *docxWriter) code(b *docmodel.Block, ctx blockCtx) {
	text := strings.TrimRight(b.Literal, "\n")
	w.paragraph(b, ctx, paraOpts{ltr: true, align: "left"}, []*docmodel.Inline{{Kind: docmodel.InlineText, Text: text}})
}

func (w *docxWriter) rule(b *docmodel.Block, ctx blockCtx) {
	p := w.res.Block(b)
	e := newElems(pPrOrder)
	bottom := borderXML("w:bottom", "0.75pt solid #999999", 1)
	if v, ok := p["borderBottom"]; ok {
		bottom = borderXML("w:bottom", v, 1)
	} else if v, ok := p["border"]; ok {
		if border, ok := docmodel.ParseBorder(v); ok && !border.None {
			bottom = borderXML("w:bottom", v, 1)
		}
	}
	top := ""
	if v, ok := p["borderTop"]; ok {
		top = borderXML("w:top", v, 1)
	}
	e.set("w:pBdr", `<w:pBdr>`+top+bottom+`</w:pBdr>`)
	before, after := 120, 120
	if v, ok := twips(p["spaceBefore"]); ok {
		before = v
	}
	if v, ok := twips(p["spaceAfter"]); ok {
		after = v
	}
	e.set("w:spacing", fmt.Sprintf(`<w:spacing w:before="%d" w:after="%d" w:line="120" w:lineRule="exact"/>`, before, after))
	if width, ok := twipsOf(p["width"], ctx.width, 240); ok && width > 0 && width < ctx.width {
		margin := ctx.width - width
		switch align, _ := p["align"].(string); align {
		case "center":
			e.set("w:ind", fmt.Sprintf(`<w:ind w:left="%d" w:right="%d"/>`, margin/2, margin/2))
		case "end", "right":
			e.set("w:ind", fmt.Sprintf(`<w:ind w:left="%d"/>`, margin))
		default:
			e.set("w:ind", fmt.Sprintf(`<w:ind w:right="%d"/>`, margin))
		}
	}
	if b.Dir == "rtl" {
		e.set("w:bidi", `<w:bidi/>`)
	}
	marks := w.openMarks(w.takeMarks(b))
	w.out.WriteString(`<w:p>` + e.wrap("w:pPr", false))
	w.closeMarks(marks)
	w.out.WriteString(`</w:p>`)
}

func (w *docxWriter) takeMarks(b *docmodel.Block) []string {
	marks := w.pendingMarks
	w.pendingMarks = nil
	if b != nil {
		if mark := w.blockMark(b); mark != "" {
			marks = append(marks, mark)
		}
	}
	return marks
}

func (w *docxWriter) mathBlock(b *docmodel.Block, ctx blockCtx) {
	w.out.WriteString(`<w:p>`)
	e := newElems(pPrOrder)
	c := inlineCtx{b: b, base: w.baseProps("")}
	if b.Number != "" {
		width := ctx.width
		if width <= 0 {
			width = w.sect.textWidth()
		}
		e.set("w:tabs", tabsXML([]docmodel.TabStop{
			{Pos: width / 2, Align: "center", Leader: "none"},
			{Pos: width, Align: "right", Leader: "none"},
		}))
		w.out.WriteString(e.wrap("w:pPr", false))
		ids := w.openMarks(w.takeMarks(b))
		w.out.WriteString(`<w:r><w:tab/></w:r>`)
		w.out.WriteString(w.omml(b.Literal, false, c))
		w.out.WriteString(`<w:r><w:tab/></w:r>`)
		w.textRuns(b.Number, docmodel.Props{}, c.base, c)
		w.closeMarks(ids)
		w.out.WriteString(`</w:p>`)
		return
	}
	e.set("w:jc", `<w:jc w:val="center"/>`)
	w.out.WriteString(e.wrap("w:pPr", false))
	ids := w.openMarks(w.takeMarks(b))
	w.out.WriteString(w.omml(b.Literal, true, c))
	w.closeMarks(ids)
	w.out.WriteString(`</w:p>`)
}

// ---- table of contents, lists of figures and the index ----

func tocText(b *docmodel.Block) string {
	text := docmodel.PlainText(b.Inlines)
	if b.Number != "" {
		return b.Number + " " + text
	}
	return text
}

func (w *docxWriter) tocTitle(title string, b *docmodel.Block, ctx blockCtx) {
	if title == "" {
		return
	}
	tb := &docmodel.Block{Kind: docmodel.KindParagraph, Dir: b.Dir}
	w.paragraph(tb, ctx, paraOpts{keepNext: true}, []*docmodel.Inline{{Kind: docmodel.InlineStrong,
		Children: []*docmodel.Inline{{Kind: docmodel.InlineText, Text: title}}}})
}

type tocEntry struct {
	level int
	text  string
	mark  string
}

// tocField writes a TOC-type field whose cached result is one hyperlinked
// paragraph per entry with its page, so it reads before any update. The
// document never sets w:updateFields, which would prompt on open.
func (w *docxWriter) tocField(instr string, entries []tocEntry, leader string, rtl bool, ctx blockCtx) {
	tab := docmodel.TabStop{Pos: ctx.width, Align: "end", Leader: leader}
	if len(entries) == 0 {
		entries = []tocEntry{{level: 1}}
	}
	for i, entry := range entries {
		style := "TOC" + strconv.Itoa(min(max(entry.level, 1), 6))
		e := newElems(pPrOrder)
		if w.styleID(style) != "" {
			e.set("w:pStyle", `<w:pStyle w:val="`+style+`"/>`)
		}
		e.set("w:tabs", tabsXML([]docmodel.TabStop{tab}))
		if rtl {
			e.set("w:bidi", `<w:bidi/>`)
		}
		w.out.WriteString(`<w:p>` + e.wrap("w:pPr", false))
		if i == 0 {
			w.out.WriteString(`<w:r><w:fldChar w:fldCharType="begin"/></w:r><w:r><w:instrText xml:space="preserve"> ` + xs(instr) +
				` </w:instrText></w:r><w:r><w:fldChar w:fldCharType="separate"/></w:r>`)
		}
		if entry.text != "" {
			c := inlineCtx{b: &docmodel.Block{}, base: w.baseProps(style), rtl: rtl}
			if entry.mark != "" {
				w.out.WriteString(`<w:hyperlink w:anchor="` + xs(entry.mark) + `" w:history="1">`)
			}
			w.textRuns(entry.text, docmodel.Props{}, c.base, c)
			w.out.WriteString(`<w:r><w:tab/></w:r>`)
			if entry.mark != "" {
				w.out.WriteString(w.field(`PAGEREF `+entry.mark+` \h`, w.pageOf(entry.mark), ""))
				w.out.WriteString(`</w:hyperlink>`)
			}
		}
		if i == len(entries)-1 {
			w.out.WriteString(`<w:r><w:fldChar w:fldCharType="end"/></w:r>`)
		}
		w.out.WriteString(`</w:p>`)
	}
}

func (w *docxWriter) toc(b *docmodel.Block, ctx blockCtx) {
	depth := 3
	if d, ok := b.Attrs["depth"].(int); ok && d > 0 {
		depth = min(d, 6)
	}
	leader := "dot"
	if l, ok := b.Attrs["leader"].(string); ok {
		leader = l
	}
	title, _ := b.Attrs["title"].(string)
	w.tocTitle(title, b, ctx)
	var entries []tocEntry
	eachDocBlock(w.doc.Blocks, func(h *docmodel.Block) {
		if h.Kind != docmodel.KindHeading || h.Level > depth {
			return
		}
		if t, ok := h.Attrs["toc"].(bool); ok && !t {
			return
		}
		entries = append(entries, tocEntry{level: h.Level, text: tocText(h), mark: w.blockMark(h)})
	})
	w.tocField(fmt.Sprintf(`TOC \o "1-%d" \h \z \u`, depth), entries, leader, b.Dir == "rtl", ctx)
}

func (w *docxWriter) listOf(b *docmodel.Block, ctx blockCtx) {
	kind, _ := b.Attrs["kind"].(string)
	if kind == "" {
		kind = "figure"
	}
	title, _ := b.Attrs["title"].(string)
	w.tocTitle(title, b, ctx)
	label := captionLabel(w.layout(), kind)
	var entries []tocEntry
	eachDocBlock(w.doc.Blocks, func(x *docmodel.Block) {
		switch {
		case kind == "figure" && x.Kind == docmodel.KindImage && x.Image != nil && len(x.Image.Caption) > 0:
			entries = append(entries, tocEntry{level: 1, text: docmodel.PlainText(x.Image.Caption), mark: w.blockMark(x)})
		case kind == "table" && x.Kind == docmodel.KindTable && x.Table != nil && len(x.Table.Caption) > 0:
			entries = append(entries, tocEntry{level: 1, text: docmodel.PlainText(x.Table.Caption), mark: w.blockMark(x)})
		case kind == "equation" && x.Kind == docmodel.KindMath && x.Number != "":
			eqLabel := ""
			if x.ID != "" {
				if a, ok := w.doc.Anchors[x.ID]; ok {
					eqLabel = a.Label
				}
			}
			if eqLabel == "" {
				if strings.HasPrefix(x.Number, "(") && strings.HasSuffix(x.Number, ")") {
					eqLabel = "Equation " + strings.TrimSuffix(strings.TrimPrefix(x.Number, "("), ")")
				} else {
					eqLabel = x.Number
				}
			}
			entries = append(entries, tocEntry{level: 1, text: eqLabel, mark: w.blockMark(x)})
		}
	})
	w.tocField(`TOC \h \z \c "`+label+`"`, entries, "dot", b.Dir == "rtl", ctx)
}

func (w *docxWriter) indexBlock(b *docmodel.Block, ctx blockCtx) {
	title, _ := b.Attrs["title"].(string)
	w.tocTitle(title, b, ctx)
	terms := make([]string, 0, len(w.index))
	for term := range w.index {
		terms = append(terms, term)
	}
	// Index spans may sit after the index block, so collect them all first.
	eachDocBlock(w.doc.Blocks, func(x *docmodel.Block) {
		collectIndex(x.Inlines, func(term string) {
			if _, ok := w.index[term]; !ok {
				w.index[term] = w.pageNear(x)
				terms = append(terms, term)
			}
		})
	})
	sort.Strings(terms)
	entries := make([]tocEntry, 0, len(terms))
	for _, term := range terms {
		entries = append(entries, tocEntry{level: 1, text: term + "\t" + strconv.Itoa(w.index[term])})
	}
	rtl := b.Dir == "rtl"
	if len(entries) == 0 {
		entries = []tocEntry{{level: 1}}
	}
	for i, entry := range entries {
		e := newElems(pPrOrder)
		e.set("w:tabs", tabsXML([]docmodel.TabStop{{Pos: ctx.width, Align: "end", Leader: "dot"}}))
		if rtl {
			e.set("w:bidi", `<w:bidi/>`)
		}
		w.out.WriteString(`<w:p>` + e.wrap("w:pPr", false))
		if i == 0 {
			w.out.WriteString(`<w:r><w:fldChar w:fldCharType="begin"/></w:r><w:r><w:instrText xml:space="preserve"> INDEX \e "` + "\t" +
				`" </w:instrText></w:r><w:r><w:fldChar w:fldCharType="separate"/></w:r>`)
		}
		c := inlineCtx{b: &docmodel.Block{}, base: w.baseProps(""), rtl: rtl}
		w.textRuns(entry.text, docmodel.Props{}, c.base, c)
		if i == len(entries)-1 {
			w.out.WriteString(`<w:r><w:fldChar w:fldCharType="end"/></w:r>`)
		}
		w.out.WriteString(`</w:p>`)
	}
}

func collectIndex(list []*docmodel.Inline, fn func(string)) {
	for _, n := range list {
		if t, ok := n.Attrs["index"].(string); ok && strings.TrimSpace(t) != "" {
			fn(strings.TrimSpace(t))
		}
		collectIndex(n.Children, fn)
	}
}

func captionLabel(layout *docmodel.Layout, kind string) string {
	pattern := layout.Numbering.Captions[kind]
	if pattern == "" {
		switch kind {
		case "table":
			pattern = "Table {n}"
		case "equation":
			pattern = "Equation {n}"
		default:
			pattern = "Figure {n}"
		}
	}
	label, _, _ := strings.Cut(pattern, "{n}")
	label = strings.TrimSpace(label)
	if label == "" || label == "(" {
		switch kind {
		case "table":
			label = "Table"
		case "equation":
			label = "Equation"
		default:
			label = "Figure"
		}
	}
	return label
}

// caption writes a Caption paragraph whose number is a SEQ field.
func (w *docxWriter) caption(kind string, number string, caption []*docmodel.Inline, b *docmodel.Block, ctx blockCtx, marks []string) {
	label := captionLabel(w.layout(), kind)
	w.seq[label]++
	text := docmodel.PlainText(caption)
	o := paraOpts{style: "Caption", noMarks: true}
	if kind == "table" {
		o.keepNext = true
	}
	cb := &docmodel.Block{Kind: docmodel.KindParagraph, Dir: b.Dir}
	if align, ok := b.Attrs["align"].(string); ok && kind == "figure" {
		cb.Attrs = docmodel.Props{"align": align}
	}
	w.out.WriteString(`<w:p>`)
	capBase := w.baseProps("Caption")
	var capDirect docmodel.Props
	if len(cb.Attrs) > 0 {
		capDirect = diffProps(cb.Attrs, capBase)
	}
	w.out.WriteString(w.pPr(capDirect, b.Dir == "rtl", o, w.styleID("Caption")))
	ids := w.openMarks(marks)
	c := inlineCtx{b: cb, base: capBase, rtl: b.Dir == "rtl", sameBase: true}
	n := strconv.Itoa(w.seq[label])
	if number != "" && strings.HasPrefix(text, number) && strings.HasSuffix(number, n) {
		prefix := strings.TrimSuffix(number, n)
		w.textRuns(prefix, docmodel.Props{}, c.base, c)
		w.out.WriteString(w.field(`SEQ `+strings.ReplaceAll(label, " ", "_")+` \* ARABIC`, n, ""))
		w.textRuns(strings.TrimPrefix(text, number), docmodel.Props{}, c.base, c)
	} else {
		w.inlines(caption, c)
	}
	w.closeMarks(ids)
	w.out.WriteString(`</w:p>`)
}
