package export

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"

	"edzet/internal/docmodel"
)

// gridWidths resolves column widths (lengths or percentages) against the
// table width. Missing or unusable widths share the rest equally.
func gridWidths(widths []string, columns, total int) []int {
	out := make([]int, columns)
	used, free := 0, 0
	for i := 0; i < columns; i++ {
		if i < len(widths) {
			if v, ok := twipsOf(widths[i], total, 240); ok && v > 0 {
				out[i] = v
				used += v
				continue
			}
		}
		free++
	}
	if free > 0 {
		rest := max(total-used, free*360) / free
		for i := range out {
			if out[i] == 0 {
				out[i] = rest
			}
		}
	}
	return out
}

func tableBorders(mode string, border any) string {
	line := `w:val="single" w:sz="6" w:space="0" w:color="808080"`
	if b, ok := docmodel.ParseBorder(border); ok && !b.None {
		x := borderXML("w:top", border, 0)
		line = strings.TrimSuffix(strings.TrimPrefix(x, "<w:top "), "/>")
	}
	none := `w:val="nil"`
	sides := map[string]string{"top": none, "left": none, "bottom": none, "right": none, "insideH": none, "insideV": none}
	switch mode {
	case "", "all":
		for k := range sides {
			sides[k] = line
		}
	case "horizontal":
		sides["top"], sides["bottom"], sides["insideH"] = line, line, line
	case "vertical":
		sides["left"], sides["right"], sides["insideV"] = line, line, line
	case "outer":
		sides["top"], sides["bottom"], sides["left"], sides["right"] = line, line, line, line
	}
	var out strings.Builder
	out.WriteString(`<w:tblBorders>`)
	for _, side := range []string{"top", "left", "bottom", "right", "insideH", "insideV"} {
		out.WriteString(`<w:` + side + ` ` + sides[side] + `/>`)
	}
	out.WriteString(`</w:tblBorders>`)
	return out.String()
}

func cellMargins(pad int) string {
	return fmt.Sprintf(`<w:tblCellMar><w:top w:w="%d" w:type="dxa"/><w:left w:w="%d" w:type="dxa"/><w:bottom w:w="%d" w:type="dxa"/><w:right w:w="%d" w:type="dxa"/></w:tblCellMar>`,
		pad/2, pad, pad/2, pad)
}

func tableJC(align string) string {
	switch align {
	case "center":
		return "center"
	case "end", "right":
		return "right"
	}
	return ""
}

type gridCell struct {
	b       *docmodel.Block
	col     int
	span    int
	rowSpan int
}

func (w *docxWriter) table(b *docmodel.Block, ctx blockCtx) {
	p := w.res.Block(b)
	t := b.Table
	if t == nil {
		t = &docmodel.Table{}
	}
	columns := t.Columns
	for _, row := range b.Children {
		n := 0
		for _, cell := range row.Children {
			if cell.Cell != nil && cell.Cell.Covered {
				continue
			}
			n += max(cellSpan(cell), 1)
		}
		columns = max(columns, n)
	}
	if columns == 0 {
		return
	}
	width := ctx.width
	tblW := `<w:tblW w:w="5000" w:type="pct"/>`
	if v, ok := twipsOf(p["width"], ctx.width, 240); ok && v > 0 {
		width = min(v, ctx.width)
		tblW = fmt.Sprintf(`<w:tblW w:w="%d" w:type="dxa"/>`, width)
	}
	widths := t.Widths
	if len(widths) == 0 {
		if s, ok := p["widths"].(string); ok {
			widths = strings.Split(s, ",")
		}
	}
	grid := gridWidths(widths, columns, width)
	rtl := b.Dir == "rtl"

	marks := w.takeMarks(b)
	if len(t.Caption) > 0 {
		w.caption("table", b.Number, t.Caption, b, ctx, marks)
		marks = nil
	}
	e := newElems(tblPrOrder)
	if b.Style != "" && w.styleID(b.Style) != "" {
		e.set("w:tblStyle", `<w:tblStyle w:val="`+xs(b.Style)+`"/>`)
	}
	if rtl {
		e.set("w:bidiVisual", `<w:bidiVisual/>`)
	}
	e.set("w:tblW", tblW)
	if align, ok := p["align"].(string); ok && tableJC(align) != "" {
		e.set("w:jc", `<w:jc w:val="`+tableJC(align)+`"/>`)
	}
	mode, _ := p["borders"].(string)
	e.set("w:tblBorders", tableBorders(mode, p["border"]))
	e.set("w:tblLayout", `<w:tblLayout w:type="fixed"/>`)
	pad := 100
	if v, ok := twips(p["padding"]); ok {
		pad = v
	}
	e.set("w:tblCellMar", cellMargins(pad))
	e.set("w:tblLook", `<w:tblLook w:val="04A0" w:firstRow="1" w:lastRow="0" w:firstColumn="1" w:lastColumn="0" w:noHBand="0" w:noVBand="1"/>`)
	if caption := docmodel.PlainText(t.Caption); caption != "" {
		e.set("w:tblCaption", `<w:tblCaption w:val="`+xs(caption)+`"/>`)
	}
	w.out.WriteString(`<w:tbl>` + e.wrap("w:tblPr", false))
	w.out.WriteString(`<w:tblGrid>`)
	for _, col := range grid {
		fmt.Fprintf(w.out, `<w:gridCol w:w="%d"/>`, col)
	}
	w.out.WriteString(`</w:tblGrid>`)

	headerRows := max(t.HeaderRows, 0)
	if v, ok := p["headerRows"].(int); ok {
		headerRows = v
	}
	repeat := true
	if v, ok := p["repeatHeader"].(bool); ok {
		repeat = v
	}
	headerBg := hexColor(p["headerBg"])
	stripe := ""
	switch v := p["stripe"].(type) {
	case bool:
		if v {
			stripe = "F2F2F2"
		}
	case string:
		stripe = hexColor(v)
	}

	// Cells under a rowspan are written as w:vMerge continuations; the
	// model's covered cells only mark positions and are skipped.
	type merge struct{ left, span int }
	merges := map[int]merge{}
	bodyRow := 0
	for ri, row := range b.Children {
		if row.Kind != docmodel.KindRow {
			continue
		}
		rp := w.res.Block(row)
		header := ri < headerRows
		if h, ok := row.Attrs["header"].(bool); ok && h {
			header = true
		}
		tr := newElems(trPrOrder)
		if v, ok := rp["cantSplit"].(bool); ok && v {
			tr.set("w:cantSplit", `<w:cantSplit/>`)
		}
		if v, ok := twips(rp["height"]); ok && v > 0 {
			tr.set("w:trHeight", fmt.Sprintf(`<w:trHeight w:val="%d" w:hRule="atLeast"/>`, v))
		}
		if header && repeat {
			tr.set("w:tblHeader", `<w:tblHeader/>`)
		}
		w.out.WriteString(`<w:tr>` + tr.wrap("w:trPr", false))
		var cells []*docmodel.Block
		for _, cell := range row.Children {
			if cell.Cell != nil && cell.Cell.Covered {
				continue
			}
			cells = append(cells, cell)
		}
		col, next := 0, 0
		fill := ""
		if !header && stripe != "" && bodyRow%2 == 1 {
			fill = stripe
		}
		if header && headerBg != "" {
			fill = headerBg
		}
		for col < columns {
			if m, ok := merges[col]; ok && m.left > 0 {
				w.cellXML(nil, grid, col, m.span, "continue", header, fill, ctx, rtl)
				m.left--
				merges[col] = m
				if m.left == 0 {
					delete(merges, col)
				}
				col += m.span
				continue
			}
			if next >= len(cells) {
				// Pad short rows so every row covers the grid.
				w.cellXML(nil, grid, col, 1, "", header, fill, ctx, rtl)
				col++
				continue
			}
			cell := cells[next]
			next++
			span := min(max(cellSpan(cell), 1), columns-col)
			vmerge := ""
			if cell.Cell != nil && cell.Cell.RowSpan > 1 {
				vmerge = "restart"
				merges[col] = merge{left: cell.Cell.RowSpan - 1, span: span}
			}
			w.cellXML(cell, grid, col, span, vmerge, header, fill, ctx, rtl)
			col += span
		}
		w.out.WriteString(`</w:tr>`)
		if !header {
			bodyRow++
		}
	}
	w.out.WriteString(`</w:tbl>`)
	// A table cannot end a cell or sit right before a section break, and
	// its bookmark needs a paragraph when it has no caption.
	if len(marks) > 0 {
		ids := w.openMarks(marks)
		w.out.WriteString(`<w:p>`)
		w.closeMarks(ids)
		w.out.WriteString(`</w:p>`)
	}
}

func cellSpan(cell *docmodel.Block) int {
	if cell.Cell != nil && cell.Cell.ColSpan > 1 {
		return cell.Cell.ColSpan
	}
	return 1
}

func (w *docxWriter) cellXML(cell *docmodel.Block, grid []int, col, span int, vmerge string, header bool, fill string, ctx blockCtx, rtl bool) {
	width := 0
	for i := col; i < col+span && i < len(grid); i++ {
		width += grid[i]
	}
	e := newElems(tcPrOrder)
	e.set("w:tcW", fmt.Sprintf(`<w:tcW w:w="%d" w:type="dxa"/>`, width))
	if span > 1 {
		e.set("w:gridSpan", `<w:gridSpan w:val="`+strconv.Itoa(span)+`"/>`)
	}
	switch vmerge {
	case "restart":
		e.set("w:vMerge", `<w:vMerge w:val="restart"/>`)
	case "continue":
		e.set("w:vMerge", `<w:vMerge/>`)
	}
	var p docmodel.Props
	if cell != nil {
		p = w.res.Block(cell)
		own := cell.Attrs
		var sides []string
		for _, side := range []struct{ key, tag string }{{"borderTop", "w:top"}, {"borderStart", "w:left"}, {"borderBottom", "w:bottom"}, {"borderEnd", "w:right"}} {
			if v, ok := own["border"]; ok {
				if x := borderXML(side.tag, v, 0); x != "" {
					sides = append(sides, x)
					continue
				}
			}
			if v, ok := own[side.key]; ok {
				sides = append(sides, borderXML(side.tag, v, 0))
			}
		}
		if len(sides) > 0 {
			e.set("w:tcBorders", `<w:tcBorders>`+strings.Join(sides, "")+`</w:tcBorders>`)
		}
		if c := hexColor(own["bg"]); c != "" {
			fill = c
		}
		if pad, ok := twips(own["padding"]); ok {
			e.set("w:tcMar", fmt.Sprintf(`<w:tcMar><w:top w:w="%d" w:type="dxa"/><w:left w:w="%d" w:type="dxa"/><w:bottom w:w="%d" w:type="dxa"/><w:right w:w="%d" w:type="dxa"/></w:tcMar>`, pad, pad, pad, pad))
		}
		switch own["valign"] {
		case "middle":
			e.set("w:vAlign", `<w:vAlign w:val="center"/>`)
		case "bottom":
			e.set("w:vAlign", `<w:vAlign w:val="bottom"/>`)
		case "top":
			e.set("w:vAlign", `<w:vAlign w:val="top"/>`)
		}
	}
	if fill != "" {
		e.set("w:shd", shdXML(fill))
	}
	w.out.WriteString(`<w:tc>` + e.wrap("w:tcPr", false))
	inner := ctx.inner()
	inner.nested = true
	inner.width = max(width-200, 360)
	if !w.inGrid {
		inner.style = "TableText"
		if header {
			inner.style = "TableHeader"
		}
	}
	wrote := false
	if cell != nil {
		start := w.out.Len()
		if len(cell.Children) > 0 {
			w.blocks(cell.Children, inner)
		} else {
			o := paraOpts{}
			if header {
				o.style = "TableHeader"
			}
			w.paragraph(cell, inner, o, cell.Inlines)
		}
		wrote = w.out.Len() > start
		_ = p
	}
	// A cell must end with a paragraph, including after a nested table.
	if !wrote || endsWithTable(w.out.Bytes()) {
		w.out.WriteString(`<w:p/>`)
	}
	w.out.WriteString(`</w:tc>`)
}

// boxTable writes a callout or box as a single-cell table with borders and
// shading. A floating box uses w:tblpPr; position=page anchors it to the page.
func (w *docxWriter) boxTable(b *docmodel.Block, ctx blockCtx) {
	p := w.res.Block(b)
	own := b.Attrs
	rtl := b.Dir == "rtl"
	width := ctx.width
	tblW := `<w:tblW w:w="5000" w:type="pct"/>`
	if v, ok := twipsOf(own["width"], ctx.width, 240); ok && v > 0 {
		width = min(v, ctx.width)
		tblW = fmt.Sprintf(`<w:tblW w:w="%d" w:type="dxa"/>`, width)
	}
	border := own["border"]
	fill := hexColor(own["bg"])
	if b.Kind == docmodel.KindCallout {
		kind, _ := own["type"].(string)
		color := map[string]string{"info": "#2f6fb2", "note": "#6b6b6b", "tip": "#2e7d32", "warning": "#b26a00", "danger": "#b3261e"}[kind]
		if color == "" {
			color = "#2f6fb2"
		}
		if border == nil {
			border = "1pt solid " + color
		}
		if fill == "" {
			fill = map[string]string{"info": "EEF4FB", "note": "F3F3F3", "tip": "EDF7EE", "warning": "FFF4E5", "danger": "FDECEA"}[kind]
			if fill == "" {
				fill = "EEF4FB"
			}
		}
	} else if border == nil {
		border = "0.75pt solid #808080"
	}
	e := newElems(tblPrOrder)
	if float, ok := own["float"].(string); ok {
		x := "left"
		if (float == "end") != rtl {
			x = "right"
		}
		e.set("w:tblpPr", `<w:tblpPr w:leftFromText="180" w:rightFromText="180" w:vertAnchor="text" w:horzAnchor="margin" w:tblpXSpec="`+x+`" w:tblpY="1"/>`)
		e.set("w:tblOverlap", `<w:tblOverlap w:val="never"/>`)
	} else if pos, _ := own["position"].(string); pos == "page" {
		xv, _ := twips(own["x"])
		yv, _ := twips(own["y"])
		e.set("w:tblpPr", fmt.Sprintf(`<w:tblpPr w:vertAnchor="page" w:horzAnchor="page" w:tblpX="%d" w:tblpY="%d"/>`, xv, yv))
	}
	if rtl {
		e.set("w:bidiVisual", `<w:bidiVisual/>`)
	}
	e.set("w:tblW", tblW)
	if align, ok := own["align"].(string); ok && tableJC(align) != "" {
		e.set("w:jc", `<w:jc w:val="`+tableJC(align)+`"/>`)
	}
	e.set("w:tblBorders", tableBorders("outer", border))
	e.set("w:tblLayout", `<w:tblLayout w:type="fixed"/>`)
	pad := 160
	if v, ok := twips(own["padding"]); ok {
		pad = v
	}
	e.set("w:tblCellMar", cellMargins(pad))
	w.out.WriteString(`<w:tbl>` + e.wrap("w:tblPr", false))
	fmt.Fprintf(w.out, `<w:tblGrid><w:gridCol w:w="%d"/></w:tblGrid><w:tr>`, width)
	tc := newElems(tcPrOrder)
	tc.set("w:tcW", fmt.Sprintf(`<w:tcW w:w="%d" w:type="dxa"/>`, width))
	if fill != "" {
		tc.set("w:shd", shdXML(fill))
	}
	w.out.WriteString(`<w:tc>` + tc.wrap("w:tcPr", false))
	inner := ctx.inner()
	inner.nested = true
	inner.width = max(width-2*pad, 360)
	marks := w.takeMarks(b)
	w.pendingMarks = marks
	if title, ok := own["title"].(string); ok && title != "" || b.Kind == docmodel.KindCallout {
		if title == "" {
			kind, _ := own["type"].(string)
			title = map[string]string{"info": "Info", "note": "Note", "tip": "Tip", "warning": "Warning", "danger": "Danger"}[kind]
		}
		if title != "" {
			tb := &docmodel.Block{Kind: docmodel.KindParagraph, Dir: b.Dir}
			w.paragraph(tb, inner, paraOpts{keepNext: true}, []*docmodel.Inline{{Kind: docmodel.InlineStrong,
				Children: []*docmodel.Inline{{Kind: docmodel.InlineText, Text: title}}}})
		}
	}
	start := w.out.Len()
	w.blocks(b.Children, inner)
	if w.out.Len() == start && len(w.pendingMarks) == 0 || endsWithTable(w.out.Bytes()) {
		w.out.WriteString(`<w:p/>`)
	}
	if len(w.pendingMarks) > 0 {
		ids := w.openMarks(w.pendingMarks)
		w.pendingMarks = nil
		w.out.WriteString(`<w:p>`)
		w.closeMarks(ids)
		w.out.WriteString(`</w:p>`)
	}
	_ = p
	w.out.WriteString(`</w:tc></w:tr></w:tbl>`)
}

// grid writes :::grid as a borderless fixed table, one cell per :::cell.
func (w *docxWriter) grid(b *docmodel.Block, ctx blockCtx) {
	var cells []*docmodel.Block
	for _, child := range b.Children {
		if child.Kind == docmodel.KindCell {
			cells = append(cells, child)
		}
	}
	if len(cells) == 0 {
		w.blocks(b.Children, ctx.inner())
		return
	}
	tracks := []string{}
	if cols, ok := b.Attrs["cols"].(string); ok {
		tracks = strings.Fields(cols)
	}
	n := max(len(tracks), 1)
	if len(tracks) == 0 {
		n = len(cells)
	}
	gap := 0
	if v, ok := twips(b.Attrs["gap"]); ok {
		gap = v
	}
	avail := ctx.width
	fr, fixed := 0.0, 0
	vals := make([]float64, n)
	for i := 0; i < n; i++ {
		track := "1fr"
		if i < len(tracks) {
			track = tracks[i]
		}
		switch {
		case strings.HasSuffix(track, "fr"):
			f, _ := strconv.ParseFloat(strings.TrimSuffix(track, "fr"), 64)
			if f <= 0 {
				f = 1
			}
			vals[i] = -f
			fr += f
		case track == "auto":
			vals[i] = -1
			fr++
		default:
			if v, ok := twipsOf(track, avail, 240); ok {
				vals[i] = float64(v)
				fixed += v
			} else {
				vals[i] = -1
				fr++
			}
		}
	}
	grid := make([]int, n)
	for i, v := range vals {
		if v >= 0 {
			grid[i] = int(v)
		} else {
			grid[i] = int(float64(max(avail-fixed, n*360)) * -v / fr)
		}
	}
	rtl := b.Dir == "rtl"
	e := newElems(tblPrOrder)
	if rtl {
		e.set("w:bidiVisual", `<w:bidiVisual/>`)
	}
	e.set("w:tblW", `<w:tblW w:w="5000" w:type="pct"/>`)
	e.set("w:tblBorders", tableBorders("none", nil))
	e.set("w:tblLayout", `<w:tblLayout w:type="fixed"/>`)
	e.set("w:tblCellMar", cellMargins(gap))
	w.out.WriteString(`<w:tbl>` + e.wrap("w:tblPr", false) + `<w:tblGrid>`)
	for _, col := range grid {
		fmt.Fprintf(w.out, `<w:gridCol w:w="%d"/>`, col)
	}
	w.out.WriteString(`</w:tblGrid>`)
	valign, _ := b.Attrs["valign"].(string)
	for start := 0; start < len(cells); start += n {
		w.out.WriteString(`<w:tr>`)
		for i := 0; i < n; i++ {
			var cell *docmodel.Block
			if start+i < len(cells) {
				cell = cells[start+i]
			}
			if cell != nil && valign != "" {
				if _, ok := cell.Attrs["valign"]; !ok {
					if cell.Attrs == nil {
						cell.Attrs = docmodel.Props{}
					}
					cell.Attrs["valign"] = valign
				}
			}
			w.inGrid = true
			w.cellXML(cell, grid, i, 1, "", false, "", ctx, rtl)
			w.inGrid = false
		}
		w.out.WriteString(`</w:tr>`)
	}
	w.out.WriteString(`</w:tbl>`)
}

func endsWithTable(b []byte) bool { return bytes.HasSuffix(b, []byte("</w:tbl>")) }
