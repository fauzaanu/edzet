package convert

import (
	"strconv"
	"strings"

	"edzet/internal/docmodel"
)

func wordPoints(twips int) string {
	return strconv.FormatFloat(float64(twips)/20, 'f', -1, 64) + "pt"
}

// Word stores the final section as a child of body. Its page setup is the
// document default. Earlier section overrides cannot be applied globally.
func wordPage(section *wordNode, rtl bool) map[string]any {
	page := map[string]any{}
	size := section.child("pgSz")
	w, h := nonnegative(size.attr("w"), 0, 56693), nonnegative(size.attr("h"), 0, 56693)
	if w >= 1440 && h >= 1440 {
		page["size"], page["width"], page["height"] = "custom", wordPoints(w), wordPoints(h)
		if w > h || size.attr("orient") == "landscape" {
			page["orientation"] = "landscape"
		}
	}
	if margin := section.child("pgMar"); margin != nil {
		margins := map[string]string{}
		start, end := "left", "right"
		if rtl {
			start, end = end, start
		}
		for key, attr := range map[string]string{"start": start, "end": end, "top": "top", "bottom": "bottom", "header": "header", "footer": "footer", "gutter": "gutter"} {
			if v := nonnegative(margin.attr(attr), -1, 5669); v >= 0 {
				margins[key] = wordPoints(v)
			}
		}
		page["margins"] = margins
	}
	cols := section.child("cols")
	if count := nonnegative(cols.attr("num"), 0, 4); count > 1 {
		columns := map[string]any{"count": count}
		if gap := nonnegative(cols.attr("space"), -1, 5669); gap >= 0 {
			columns["gap"] = wordPoints(gap)
		}
		switch cols.attr("sep") {
		case "1", "true", "on":
			columns["rule"] = true
		}
		page["columns"] = columns
	}
	return page
}

func richAttrs(items []string) string {
	if len(items) == 0 {
		return ""
	}
	return "{" + strings.Join(items, " ") + "}"
}

func wordParagraph(p *wordNode) string {
	if p == nil || len(p.children) == 0 {
		return ""
	}
	var bidi, jc, keepNext, keepLines, spacing, ind *wordNode
	for _, ch := range p.children {
		switch ch.Name.Local {
		case "bidi":
			if bidi == nil {
				bidi = ch
			}
		case "jc":
			if jc == nil {
				jc = ch
			}
		case "keepNext":
			if keepNext == nil {
				keepNext = ch
			}
		case "keepLines":
			if keepLines == nil {
				keepLines = ch
			}
		case "spacing":
			if spacing == nil {
				spacing = ch
			}
		case "ind":
			if ind == nil {
				ind = ch
			}
		}
	}
	var attrs []string
	if bidi.enabled() {
		attrs = append(attrs, "dir=rtl")
	} else if bidi != nil {
		attrs = append(attrs, "dir=ltr")
	}
	switch jc.attr("val") {
	case "both", "distribute":
		attrs = append(attrs, "align=justify")
	case "left", "start":
		attrs = append(attrs, "align=start")
	case "right", "end":
		attrs = append(attrs, "align=end")
	case "center":
		attrs = append(attrs, "align=center")
	}
	if keepNext.enabled() {
		attrs = append(attrs, "keepNext=true")
	}
	if keepLines.enabled() {
		attrs = append(attrs, "keepTogether=true")
	}
	if spacing != nil {
		if line := nonnegative(spacing.attr("line"), 0, 1200); line >= 120 && (spacing.attr("lineRule") == "" || spacing.attr("lineRule") == "auto") {
			attrs = append(attrs, "lineHeight="+strconv.FormatFloat(float64(line)/240, 'f', 3, 64))
		}
		if n := nonnegative(spacing.attr("before"), -1, 20000); n >= 0 {
			attrs = append(attrs, "spaceBefore="+wordPoints(n))
		}
		if n := nonnegative(spacing.attr("after"), -1, 20000); n >= 0 {
			attrs = append(attrs, "spaceAfter="+wordPoints(n))
		}
	}
	if ind != nil {
		if n := nonnegative(ind.attr("left"), -1, 17007); n >= 0 {
			attrs = append(attrs, "indent="+wordPoints(n))
		}
		if n := nonnegative(ind.attr("right"), -1, 17007); n >= 0 {
			attrs = append(attrs, "indentEnd="+wordPoints(n))
		}
		if n := nonnegative(ind.attr("firstLine"), -1, 17007); n >= 0 {
			attrs = append(attrs, "firstLine="+wordPoints(n))
		}
		if n := nonnegative(ind.attr("hanging"), -1, 17007); n >= 0 {
			attrs = append(attrs, "hanging="+wordPoints(n))
		}
	}
	return richAttrs(attrs)
}

// applyWordRunProps scans rPr children in a single pass and applies Markdown
// emphasis wrappers plus rich span attributes in canonical order.
func applyWordRunProps(value string, p *wordNode) string {
	var bNode, bCsNode, iNode, iCsNode, strikeNode, dstrikeNode *wordNode
	var highlightNode, fontsNode, szNode, szCsNode, rtlNode, colorNode, uNode *wordNode
	for _, ch := range p.children {
		switch ch.Name.Local {
		case "b":
			if bNode == nil {
				bNode = ch
			}
		case "bCs":
			if bCsNode == nil {
				bCsNode = ch
			}
		case "i":
			if iNode == nil {
				iNode = ch
			}
		case "iCs":
			if iCsNode == nil {
				iCsNode = ch
			}
		case "strike":
			if strikeNode == nil {
				strikeNode = ch
			}
		case "dstrike":
			if dstrikeNode == nil {
				dstrikeNode = ch
			}
		case "highlight":
			if highlightNode == nil {
				highlightNode = ch
			}
		case "rFonts":
			if fontsNode == nil {
				fontsNode = ch
			}
		case "sz":
			if szNode == nil {
				szNode = ch
			}
		case "szCs":
			if szCsNode == nil {
				szCsNode = ch
			}
		case "rtl":
			if rtlNode == nil {
				rtlNode = ch
			}
		case "color":
			if colorNode == nil {
				colorNode = ch
			}
		case "u":
			if uNode == nil {
				uNode = ch
			}
		}
	}
	if bNode.enabled() || bCsNode.enabled() {
		value = wrap(value, "**")
	}
	if iNode.enabled() || iCsNode.enabled() {
		value = wrap(value, "*")
	}
	if strikeNode.enabled() || dstrikeNode.enabled() {
		value = wrap(value, "~~")
	}
	if highlight := highlightNode.attr("val"); highlight != "" && highlight != "none" {
		value = wrap(value, "==")
	}
	if attrs := wordRunFromNodes(fontsNode, szNode, szCsNode, rtlNode, colorNode, uNode); attrs != "" {
		value = "[" + value + "]" + attrs
	}
	return value
}

func wordRunFromNodes(fonts, sz, szCs, rtl, colorNode, uNode *wordNode) string {
	var attrs []string
	if fonts != nil {
		latin := fonts.attr("ascii")
		if latin == "" {
			latin = fonts.attr("hAnsi")
		}
		if font, ok := docmodel.SafeFontFamily(latin); ok {
			attrs = append(attrs, "enFont="+strconv.Quote(font))
		}
		if font, ok := docmodel.SafeFontFamily(fonts.attr("cs")); ok {
			attrs = append(attrs, "dvFont="+strconv.Quote(font))
		}
	}
	if sz != nil {
		if n := nonnegative(sz.attr("val"), 0, 800); n >= 8 {
			attrs = append(attrs, "size="+wordPoints(n*10))
		}
	}
	if szCs != nil {
		if n := nonnegative(szCs.attr("val"), 0, 800); n >= 8 {
			attrs = append(attrs, "dvSize="+wordPoints(n*10))
		}
	}
	if rtl.enabled() {
		attrs = append(attrs, "dir=rtl")
	}
	if colorNode != nil {
		if color := colorNode.attr("val"); isHex6(color) {
			attrs = append(attrs, "color=#"+color)
		}
	}
	if uNode != nil {
		switch u := uNode.attr("val"); u {
		case "single", "double", "dotted", "dashed", "wave", "thick":
			attrs = append(attrs, "u="+u)
		}
	}
	return richAttrs(attrs)
}

func wordRun(p *wordNode) string {
	if p == nil || len(p.children) == 0 {
		return ""
	}
	var fontsNode, szNode, szCsNode, rtlNode, colorNode, uNode *wordNode
	for _, ch := range p.children {
		switch ch.Name.Local {
		case "rFonts":
			if fontsNode == nil {
				fontsNode = ch
			}
		case "sz":
			if szNode == nil {
				szNode = ch
			}
		case "szCs":
			if szCsNode == nil {
				szCsNode = ch
			}
		case "rtl":
			if rtlNode == nil {
				rtlNode = ch
			}
		case "color":
			if colorNode == nil {
				colorNode = ch
			}
		case "u":
			if uNode == nil {
				uNode = ch
			}
		}
	}
	return wordRunFromNodes(fontsNode, szNode, szCsNode, rtlNode, colorNode, uNode)
}

func wordImageAttrs(drawing, section *wordNode) string {
	anchor := drawing.child("anchor")
	frame := anchor
	if frame == nil {
		frame = drawing.child("inline")
	}
	extent := frame.child("extent")
	var attrs []string
	for _, dimension := range []struct{ attr, key string }{{"cx", "width"}, {"cy", "height"}} {
		// 635 English Metric Units equal one twip.
		if emu := nonnegative(extent.attr(dimension.attr), 0, 72000000); emu >= 635 {
			attrs = append(attrs, dimension.key+"="+wordPoints((emu+317)/635))
		}
	}
	if anchor != nil {
		var side string
		pos := anchor.child("positionH")
		if align := pos.child("align"); align != nil {
			side = strings.TrimSpace(align.text.String())
		}
		wrap := anchor.child("wrapSquare")
		if wrap == nil {
			wrap = anchor.child("wrapTight")
		}
		if wrap == nil {
			wrap = anchor.child("wrapThrough")
		}
		if side == "" {
			// wrapText identifies the text side, opposite the picture.
			switch wrap.attr("wrapText") {
			case "left":
				side = "right"
			case "right":
				side = "left"
			}
		}
		if side == "" && wrap != nil {
			side = wordOffsetSide(pos, extent, section)
		}
		// Word horizontal anchors are physical. Keep the figure's direction
		// independent of the surrounding paragraph's reading direction.
		switch side {
		case "left", "right":
			logical := "start"
			if side == "right" {
				logical = "end"
			}
			attrs = append(attrs, "dir=ltr", "align="+logical)
			if wrap != nil {
				attrs = append(attrs, "wrap="+logical, "spaceBefore=0pt")
			}
		case "center":
			attrs = append(attrs, "align=center")
		}
	}
	return richAttrs(attrs)
}

// Rich syntax must remain literal when it comes from a source text run.
// Single-pass escaping keeps literal HTML entities (like "&lt;") intact instead
// of round-tripping through "&amp;" and unescaping them back to "<".
var richMarkdownEscapes = strings.NewReplacer(
	"\\", "\\\\", "*", "\\*", "_", "\\_", "~", "\\~", "=", "\\=", "`", "\\`",
	"[", "\\[", "]", "\\]", "<", `\<`, ">", `\>`,
	"#", "\\#", "!", "\\!", "|", "\\|",
	"{", `\{`, "$", `\$`, "^", `\^`, ":::", `\:::`,
)

func escapeLeadingBlockMarker(value string) string {
	if trimmed := strings.TrimLeft(value, " \t"); trimmed != "" {
		offset := len(value) - len(trimmed)
		if trimmed[0] == '-' || trimmed[0] == '+' {
			return value[:offset] + "\\" + trimmed
		}
		digits := strings.TrimLeft(trimmed, "0123456789")
		if len(digits) < len(trimmed) && len(digits) > 1 && (digits[0] == '.' || digits[0] == ')') && digits[1] == ' ' {
			at := len(value) - len(digits)
			return value[:at] + "\\" + value[at:]
		}
	}
	return value
}

func escapeEntityAmpersands(s string) string {
	if !strings.ContainsRune(s, '&') {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 4)
	for i := 0; i < len(s); i++ {
		if s[i] == '&' && i+1 < len(s) {
			next := s[i+1]
			if next == '#' || (next >= 'a' && next <= 'z') || (next >= 'A' && next <= 'Z') {
				b.WriteString(`\&`)
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func richText(s string) string {
	return escapeLeadingBlockMarker(escapeEntityAmpersands(richMarkdownEscapes.Replace(s)))
}

func wordTitle(n *wordNode) string {
	var title strings.Builder
	var collect func(*wordNode)
	collect = func(node *wordNode) {
		if node.Name.Local == "t" {
			title.WriteString(node.text.String())
		}
		for _, child := range node.children {
			collect(child)
		}
	}
	collect(n)
	if title.Len() > 4096 {
		return ""
	}
	return strings.Join(strings.Fields(title.String()), " ")
}

func wordTableAttrs(table *wordNode, columns int) string {
	props := table.child("tblPr")
	var attrs []string
	if props.child("bidiVisual").enabled() {
		attrs = append(attrs, "dir=rtl")
	}
	switch align := props.val("jc"); align {
	case "left", "right", "center", "start", "end":
		attrs = append(attrs, "align="+align)
	}
	width := props.child("tblW")
	switch width.attr("type") {
	case "dxa":
		if n := nonnegative(width.attr("w"), 0, 56693); n > 0 {
			attrs = append(attrs, "width="+wordPoints(n))
		}
	case "pct":
		if n := nonnegative(width.attr("w"), 0, 5000); n > 0 {
			attrs = append(attrs, "width="+strconv.FormatFloat(float64(n)/50, 'f', -1, 64)+"%")
		}
	}
	if grid := table.child("tblGrid"); grid != nil && len(grid.children) == columns && columns <= 128 {
		var widths []string
		for _, col := range grid.children {
			if n := nonnegative(col.attr("w"), 0, 56693); n > 0 {
				widths = append(widths, wordPoints(n))
			}
		}
		if len(widths) == columns {
			attrs = append(attrs, "widths="+strconv.Quote(strings.Join(widths, ",")))
		}
	}
	if props.child("tblBorders") == nil && props.child("tblStyle") == nil {
		attrs = append(attrs, "borders=none")
	}
	if table.child("tr").child("trPr").child("tblHeader").enabled() {
		attrs = append(attrs, "repeatHeader=true")
	} else {
		attrs = append(attrs, "headerRows=0")
	}
	return richAttrs(attrs)
}

// Approximate offset-based wrapped pictures at the closer edge of their
// reference frame. Absolute coordinates and arbitrary contours do not survive.
func wordOffsetSide(pos, extent, section *wordNode) string {
	offset := pos.child("posOffset")
	if offset == nil {
		return ""
	}
	x, err := strconv.Atoi(strings.TrimSpace(offset.text.String()))
	if err != nil || x < -72000000 || x > 72000000 {
		return ""
	}
	width := nonnegative(section.child("pgSz").attr("w"), 0, 56693)
	switch pos.attr("relativeFrom") {
	case "page":
	case "column", "margin":
		margin := section.child("pgMar")
		width -= nonnegative(margin.attr("left"), 0, 5669) + nonnegative(margin.attr("right"), 0, 5669)
		if pos.attr("relativeFrom") == "column" {
			cols := section.child("cols")
			count := max(1, nonnegative(cols.attr("num"), 1, 4))
			width = (width - (count-1)*nonnegative(cols.attr("space"), 0, 5669)) / count
		}
	default:
		return ""
	}
	if width <= 0 {
		return ""
	}
	if 2*x+nonnegative(extent.attr("cx"), 0, 72000000) > width*635 {
		return "right"
	}
	return "left"
}
