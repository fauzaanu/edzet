package export

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"edzet/internal/docmodel"
)

type sectState struct {
	w, h                                       int
	landscape                                  bool
	top, bottom, start, end, header, footer, g int
	cols, colGap                               int
	colRule                                    bool
	colWidths                                  []int
	brk                                        string // nextPage, continuous, oddPage, evenPage
	headerName, footerName                     string
	pageStart                                  int
	pageFormat                                 string
	rtl                                        bool
	vAlign                                     string
	lineNumbers                                bool
}

func (s sectState) textWidth() int {
	width := s.w - s.start - s.end - s.g
	if width < 1440 {
		width = 1440
	}
	return width
}

func (s sectState) colWidth() int {
	if s.cols > 1 {
		return (s.textWidth() - s.colGap*(s.cols-1)) / s.cols
	}
	return s.textWidth()
}

func (s sectState) textHeight() int {
	h := s.h - s.top - s.bottom
	if h < 1440 {
		h = 1440
	}
	return h
}

func (w *docxWriter) baseSection() sectState {
	p := w.layout().Page
	s := sectState{
		w: p.Width, h: p.Height, landscape: p.Width > p.Height,
		top: p.Margins.Top, bottom: p.Margins.Bottom, start: p.Margins.Start, end: p.Margins.End,
		header: p.Margins.Header, footer: p.Margins.Footer, g: p.Margins.Gutter,
		cols: max(p.Columns.Count, 1), colGap: p.Columns.Gap, colRule: p.Columns.Rule,
		brk: "nextPage", headerName: "default", footerName: "default",
		pageStart: w.layout().Numbering.Pages.Start, pageFormat: w.layout().Numbering.Pages.Format,
		rtl: w.rtl, vAlign: p.VerticalAlign,
	}
	if s.w <= 0 || s.h <= 0 {
		s.w, s.h = 11906, 16838
	}
	if s.colGap <= 0 {
		s.colGap = 454
	}
	return s
}

var loadPageSizes = sync.OnceValue(func() map[string][2]int {
	var data struct {
		PageSizes map[string]struct{ Width, Height string } `json:"pageSizes"`
	}
	_ = json.Unmarshal(docmodel.BuiltinJSON(), &data)
	sizes := make(map[string][2]int, len(data.PageSizes))
	for name, size := range data.PageSizes {
		wl, ok1 := docmodel.ParseLength(size.Width)
		hl, ok2 := docmodel.ParseLength(size.Height)
		if ok1 && ok2 {
			sizes[name] = [2]int{wl.V, hl.V}
		}
	}
	return sizes
})

func pageSize(name string) ([2]int, bool) {
	size, ok := loadPageSizes()[name]
	return size, ok
}

// sectionState applies a :::section's attributes over the document page.
func (w *docxWriter) sectionState(attrs docmodel.Props, dir string) sectState {
	s := w.baseSection()
	if name, ok := attrs["size"].(string); ok {
		if size, ok := pageSize(name); ok {
			s.w, s.h = size[0], size[1]
			s.landscape = false
		}
	}
	if o, ok := attrs["orientation"].(string); ok {
		landscape := o == "landscape"
		if landscape != (s.w > s.h) {
			s.w, s.h = s.h, s.w
		}
	}
	s.landscape = s.w > s.h
	if m, ok := attrs["margin"].(string); ok {
		parts := strings.Fields(m)
		if len(parts) == 4 {
			vals := make([]int, 4)
			for i, part := range parts {
				vals[i], _ = twips(part)
			}
			s.top, s.end, s.bottom, s.start = vals[0], vals[1], vals[2], vals[3]
		}
	}
	if n, ok := attrs["columns"].(int); ok && n >= 1 {
		s.cols = n
	}
	if g, ok := twips(attrs["gap"]); ok {
		s.colGap = g
	}
	if r, ok := attrs["rule"].(bool); ok {
		s.colRule = r
	}
	if h, ok := attrs["header"].(string); ok {
		s.headerName = h
	}
	if f, ok := attrs["footer"].(string); ok {
		s.footerName = f
	}
	switch attrs["break"] {
	case "continuous":
		s.brk = "continuous"
	case "odd":
		s.brk = "oddPage"
	case "even":
		s.brk = "evenPage"
	}
	if n, ok := attrs["pageStart"].(int); ok {
		s.pageStart = n
	}
	if f, ok := attrs["pageFormat"].(string); ok {
		s.pageFormat = f
	}
	if v, ok := attrs["verticalAlign"].(string); ok {
		s.vAlign = v
	}
	if v, ok := attrs["lineNumbers"].(bool); ok {
		s.lineNumbers = v
	}
	if dir == "rtl" || dir == "ltr" {
		s.rtl = dir == "rtl"
	}
	return s
}

// startSection ends the current section (if it has content) and begins next.
// The ended section's properties are written lazily, in an empty paragraph
// just before the next content, so a section at the end of the document
// becomes the body's final w:sectPr instead of leaving a blank page.
func (w *docxWriter) startSection(next sectState) {
	if w.sectContent {
		ended := w.sect
		w.pending = &ended
	}
	w.sect = next
	w.sectContent = false
}

func (w *docxWriter) flushSection() {
	if w.pending == nil {
		return
	}
	sect := w.sectPr(*w.pending)
	w.pending = nil
	w.body.WriteString(`<w:p><w:pPr>` + sect + `</w:pPr></w:p>`)
}

func (w *docxWriter) section(b *docmodel.Block, ctx blockCtx) {
	attrDir, _ := b.Attrs["dir"].(string)
	next := w.sectionState(b.Attrs, attrDir)
	if ctx.parentSect != nil {
		if _, ok := b.Attrs["header"].(string); !ok {
			next.headerName = ctx.parentSect.headerName
		}
		if _, ok := b.Attrs["footer"].(string); !ok {
			next.footerName = ctx.parentSect.footerName
		}
	}
	w.startSection(next)
	inner := ctx
	inner.width = next.colWidth()
	inner.parentSect = &next
	w.blocks(b.Children, inner)
	// Content after the section returns to the document's page setup while
	// preserving any enclosing section's header/footer bands.
	after := w.baseSection()
	if ctx.parentSect != nil {
		after.headerName = ctx.parentSect.headerName
		after.footerName = ctx.parentSect.footerName
		after.pageStart = 0
	}
	w.startSection(after)
}

// columns writes :::columns as continuous section breaks around it.
func (w *docxWriter) columns(b *docmodel.Block, ctx blockCtx) {
	before := w.sect
	next := before
	next.brk = "continuous"
	next.cols = 2
	if n, ok := b.Attrs["count"].(int); ok && n >= 1 {
		next.cols = n
	}
	if g, ok := twips(b.Attrs["gap"]); ok {
		next.colGap = g
	}
	if r, ok := b.Attrs["rule"].(bool); ok {
		next.colRule = r
	}
	next.colWidths = nil
	if widths, ok := b.Attrs["widths"].(string); ok {
		parts := strings.Split(widths, ",")
		if len(parts) == next.cols {
			avail := next.textWidth() - next.colGap*(next.cols-1)
			for _, part := range parts {
				v, ok := twipsOf(strings.TrimSpace(part), avail, 240)
				if !ok {
					next.colWidths = nil
					break
				}
				next.colWidths = append(next.colWidths, v)
			}
		}
	}
	w.startSection(next)
	inner := ctx
	inner.width = next.colWidth()
	w.blocks(b.Children, inner)
	restore := before
	restore.brk = "continuous"
	w.startSection(restore)
}

func pageNumFmt(format string) string {
	switch format {
	case "lower-roman":
		return "lowerRoman"
	case "upper-roman":
		return "upperRoman"
	}
	return "decimal"
}

func (w *docxWriter) sectPr(s sectState) string {
	e := newElems(sectPrOrder)
	layout := w.layout()
	for _, kind := range []struct {
		footer bool
		bands  map[string]*docmodel.Band
		name   string
		tag    string
	}{{false, layout.Headers, s.headerName, "w:headerReference"}, {true, layout.Footers, s.footerName, "w:footerReference"}} {
		defaultName := kind.name
		if _, ok := kind.bands[defaultName]; !ok && defaultName != "none" {
			defaultName = "default"
		}
		// An absent first or even band means "same as default".
		refs := []struct{ typ, name string }{{"default", defaultName}}
		for _, typ := range []string{"first", "even"} {
			if !w.hasBand(typ) {
				continue
			}
			name := defaultName
			if defaultName != "default" && defaultName != "none" {
				if _, ok := kind.bands[defaultName+"_"+typ]; ok {
					name = defaultName + "_" + typ
				} else if _, ok := kind.bands[typ]; ok && !strings.HasPrefix(defaultName, "rec_") {
					name = typ
				}
			} else if _, ok := kind.bands[typ]; ok {
				name = typ
			}
			refs = append(refs, struct{ typ, name string }{typ, name})
		}
		for _, ref := range refs {
			if id := w.bandPart(kind.footer, ref.name, kind.bands, s); id != "" {
				e.add(kind.tag, `<`+kind.tag+` w:type="`+ref.typ+`" r:id="`+id+`"/>`)
			}
		}
	}
	if s.brk != "" && s.brk != "nextPage" {
		e.set("w:type", `<w:type w:val="`+s.brk+`"/>`)
	}
	orient := ""
	if s.landscape {
		orient = ` w:orient="landscape"`
	}
	e.set("w:pgSz", fmt.Sprintf(`<w:pgSz w:w="%d" w:h="%d"%s/>`, s.w, s.h, orient))
	// Page margins are physical: the start margin is on the right of an RTL section.
	left, right := s.start, s.end
	if s.rtl {
		left, right = s.end, s.start
	}
	e.set("w:pgMar", fmt.Sprintf(`<w:pgMar w:top="%d" w:right="%d" w:bottom="%d" w:left="%d" w:header="%d" w:footer="%d" w:gutter="%d"/>`,
		s.top, right, s.bottom, left, s.header, s.footer, s.g))
	if border := layout.Page.Border; border != nil {
		display := map[string]string{"first": "firstPage", "notFirst": "notFirstPage"}[border.Pages]
		if display == "" {
			display = "allPages"
		}
		space := max(border.Offset/20, 0)
		sides := borderXML("w:top", border.Line, space) + borderXML("w:left", border.Line, space) +
			borderXML("w:bottom", border.Line, space) + borderXML("w:right", border.Line, space)
		if sides != "" {
			e.set("w:pgBorders", `<w:pgBorders w:offsetFrom="page" w:display="`+display+`">`+sides+`</w:pgBorders>`)
		}
	}
	if s.lineNumbers {
		e.set("w:lnNumType", `<w:lnNumType w:countBy="1" w:restart="newPage"/>`)
	}
	if s.pageStart > 0 || s.pageFormat != "" {
		attrs := ` w:fmt="` + pageNumFmt(s.pageFormat) + `"`
		if s.pageFormat == "thaana" || s.pageFormat == "arabic-indic" {
			w.warn(docmodel.WarnDocxFallback, "Word has no "+s.pageFormat+" page numbers; decimal numbers are used")
		}
		if s.pageStart > 0 {
			attrs += ` w:start="` + strconv.Itoa(s.pageStart) + `"`
		}
		e.set("w:pgNumType", `<w:pgNumType`+attrs+`/>`)
	}
	sep := ""
	if s.colRule {
		sep = ` w:sep="1"`
	}
	if len(s.colWidths) == s.cols && s.cols > 1 {
		var cols strings.Builder
		fmt.Fprintf(&cols, `<w:cols w:num="%d" w:space="%d"%s w:equalWidth="0">`, s.cols, s.colGap, sep)
		for i, width := range s.colWidths {
			space := s.colGap
			if i == len(s.colWidths)-1 {
				space = 0
			}
			fmt.Fprintf(&cols, `<w:col w:w="%d" w:space="%d"/>`, width, space)
		}
		cols.WriteString(`</w:cols>`)
		e.set("w:cols", cols.String())
	} else {
		e.set("w:cols", fmt.Sprintf(`<w:cols w:num="%d" w:space="%d"%s/>`, max(s.cols, 1), s.colGap, sep))
	}
	switch s.vAlign {
	case "center", "bottom":
		e.set("w:vAlign", `<w:vAlign w:val="`+s.vAlign+`"/>`)
	}
	if w.hasBand("first") {
		e.set("w:titlePg", `<w:titlePg/>`)
	}
	if s.rtl {
		e.set("w:bidi", `<w:bidi/>`)
	}
	return e.wrap("w:sectPr", true)
}

func (w *docxWriter) hasBand(name string) bool {
	if _, h := w.layout().Headers[name]; h {
		return true
	}
	if _, f := w.layout().Footers[name]; f {
		return true
	}
	suffix := "_" + name
	for k := range w.layout().Headers {
		if strings.HasSuffix(k, suffix) {
			return true
		}
	}
	for k := range w.layout().Footers {
		if strings.HasSuffix(k, suffix) {
			return true
		}
	}
	return false
}

type bandPart struct {
	file    string
	footer  bool
	content string
	rels    *relSet
}

// bandPart returns the relationship id of the header or footer part for a
// band, writing the part the first time. A missing or "none" band is an
// empty part. Headers also carry the watermark. It returns "" when there is
// nothing to reference.
func (w *docxWriter) bandPart(footer bool, name string, bands map[string]*docmodel.Band, s sectState) string {
	band := bands[name]
	watermark := !footer && w.layout().Watermark != nil
	if band == nil && name != "none" && name != "first" && name != "even" && !watermark {
		return ""
	}
	key := fmt.Sprintf("%v/%s/%d/%v", footer, name, s.textWidth(), s.rtl)
	if id, ok := w.bandRIDs[key]; ok {
		return id
	}
	kind, root := "header", "w:hdr"
	if footer {
		kind, root = "footer", "w:ftr"
	}
	count := 0
	for _, p := range w.bandParts {
		if p.footer == footer {
			count++
		}
	}
	file := kind + strconv.Itoa(count+1) + ".xml"
	rels := &relSet{}
	saveOut, saveRels, saveSect := w.out, w.cur, w.sect
	var buf bytes.Buffer
	w.out, w.cur, w.sect = &buf, rels, s
	buf.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n")
	buf.WriteString(`<` + root + ` ` + wordNamespaces + `>`)
	before := buf.Len()
	if watermark {
		buf.WriteString(w.watermark(s))
	}
	if band != nil && !band.None {
		w.bandContent(band, footer, s)
	}
	if buf.Len() == before || watermark && (band == nil || band.None) {
		// Every story needs at least one paragraph.
		buf.WriteString(`<w:p><w:pPr><w:pStyle w:val="` + map[bool]string{false: "Header", true: "Footer"}[footer] + `"/></w:pPr></w:p>`)
	}
	buf.WriteString(`</` + root + `>`)
	w.out, w.cur, w.sect = saveOut, saveRels, saveSect
	w.bandParts = append(w.bandParts, bandPart{file: file, footer: footer, content: buf.String(), rels: rels})
	id := w.rels.add(kind, file, false)
	w.bandRIDs[key] = id
	return id
}

// bandContent writes the three logical slots of a band as one paragraph
// with a center and an end tab stop. A slot with blocks (a letterhead) is
// written as its blocks instead.
func (w *docxWriter) bandContent(band *docmodel.Band, footer bool, s sectState) {
	style := "Header"
	if footer {
		style = "Footer"
	}
	if band.Style != "" && w.styleID(band.Style) != "" {
		style = band.Style
	}
	slots := []*docmodel.Slot{band.Start, band.Center, band.End}
	ctx := blockCtx{width: s.textWidth(), nested: true}
	hasBlocks := false
	for _, slot := range slots {
		if slot != nil && len(slot.Children) > 0 {
			hasBlocks = true
			w.blocks(slot.Children, ctx)
		}
	}
	if hasBlocks {
		return
	}
	width := s.textWidth()
	e := newElems(pPrOrder)
	e.set("w:pStyle", `<w:pStyle w:val="`+xs(style)+`"/>`)
	if band.Rule {
		if footer {
			e.set("w:pBdr", `<w:pBdr><w:top w:val="single" w:sz="4" w:space="4" w:color="808080"/></w:pBdr>`)
		} else {
			e.set("w:pBdr", `<w:pBdr><w:bottom w:val="single" w:sz="4" w:space="4" w:color="808080"/></w:pBdr>`)
		}
	}
	e.set("w:tabs", tabsXML([]docmodel.TabStop{{Pos: width / 2, Align: "center", Leader: "none"}, {Pos: width, Align: "end", Leader: "none"}}))
	if s.rtl {
		e.set("w:bidi", `<w:bidi/>`)
	}
	w.out.WriteString(`<w:p>` + e.wrap("w:pPr", false))
	dir := "ltr"
	if s.rtl {
		dir = "rtl"
	}
	b := &docmodel.Block{Kind: docmodel.KindParagraph, Dir: dir}
	c := inlineCtx{b: b, base: w.baseProps(style), rtl: s.rtl}
	for i, slot := range slots {
		if i > 0 {
			w.out.WriteString(`<w:r><w:tab/></w:r>`)
		}
		if slot != nil {
			w.inlines(slot.Inlines, c)
		}
	}
	w.out.WriteString(`</w:p>`)
}

// watermark writes a VML text watermark, or an image anchored behind the
// text, centered on the page.
func (w *docxWriter) watermark(s sectState) string {
	wm := w.layout().Watermark
	if wm.Image != "" {
		width := s.textWidth()
		if v, ok := twipsOf(wm.Width, s.textWidth(), 240); ok && v > 0 {
			width = v
		}
		drawing, ok := w.drawing(wm.Image, "Watermark", docmodel.Props{"width": strconv.Itoa(width) + "tw"}, s.textWidth(), "behind")
		if !ok {
			return ""
		}
		return `<w:p><w:pPr><w:pStyle w:val="Header"/></w:pPr><w:r>` + drawing + `</w:r></w:p>`
	}
	color := hexColor(wm.Color)
	if color == "" {
		color = "C0C0C0"
	}
	opacity := wm.Opacity
	if opacity <= 0 || opacity > 1 {
		opacity = 0.3
	}
	size := 96.0
	if l, ok := docmodel.ParseLength(wm.Size); ok && l.Unit == "tw" {
		size = float64(l.V) / 20
	}
	angle := wm.Angle
	if angle == 0 {
		angle = -45
	}
	rotation := (360 + angle) % 360
	text := wm.Text
	if w.sectionWatermarks != nil {
		if override, ok := w.sectionWatermarks[s.headerName]; ok {
			text = override
		}
	} else if w.mergeValues != nil && strings.Contains(text, "{{") {
		resolved, warnings := docmodel.ResolveMergeText(text, w.mergeValues)
		if w.warnUnresolvedMerge {
			for _, warn := range warnings {
				w.warn(warn.Code, warn.Message)
			}
		}
		text = resolved
	}
	widthPt := float64(len([]rune(text))) * size * 0.6
	heightPt := size * 1.2
	return `<w:p><w:pPr><w:pStyle w:val="Header"/></w:pPr><w:r><w:pict>` +
		`<v:shapetype id="_x0000_t136" coordsize="21600,21600" o:spt="136" adj="10800" path="m@7,l@8,m@5,21600l@6,21600e">` +
		`<v:formulas><v:f eqn="sum #0 0 10800"/><v:f eqn="prod #0 2 1"/><v:f eqn="sum 21600 0 @1"/><v:f eqn="sum 0 0 @2"/>` +
		`<v:f eqn="sum 21600 0 @3"/><v:f eqn="if @0 @3 0"/><v:f eqn="if @0 21600 @1"/><v:f eqn="if @0 0 @2"/>` +
		`<v:f eqn="if @0 @4 21600"/><v:f eqn="mid @5 @6"/><v:f eqn="mid @8 @5"/><v:f eqn="mid @7 @8"/>` +
		`<v:f eqn="mid @6 @7"/><v:f eqn="sum @6 0 @5"/></v:formulas>` +
		`<v:path textpathok="t" o:connecttype="custom" o:connectlocs="@9,0;@10,10800;@11,21600;@12,10800" o:connectangles="270,180,90,0"/>` +
		`<v:textpath on="t" fitshape="t"/><v:handles><v:h position="#0,bottom" xrange="6629,14971"/></v:handles>` +
		`<o:lock v:ext="edit" text="t" shapetype="t"/></v:shapetype>` +
		fmt.Sprintf(`<v:shape id="EdzetWatermark" o:spid="_x0000_s2049" type="#_x0000_t136" style="position:absolute;margin-left:0;margin-top:0;width:%.0fpt;height:%.0fpt;rotation:%d;z-index:-251657216;mso-position-horizontal:center;mso-position-horizontal-relative:margin;mso-position-vertical:center;mso-position-vertical-relative:margin" o:allowincell="f" fillcolor="#%s" stroked="f">`,
			widthPt, heightPt, rotation, color) +
		fmt.Sprintf(`<v:fill opacity="%.2f"/>`, opacity) +
		`<v:textpath style="font-family:&quot;Calibri&quot;;font-size:1pt" string="` + xs(text) + `"/>` +
		`<w10:wrap anchorx="margin" anchory="margin"/></v:shape></w:pict></w:r></w:p>`
}
