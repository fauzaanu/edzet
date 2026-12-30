package docmodel

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"edzet/internal/citations"
)

// HTMLOptions controls HTML.
type HTMLOptions struct {
	// Title fills {title} fields.
	Title string `json:"title,omitempty"`
	// Date fills {date} fields, as YYYY-MM-DD. Empty leaves them blank.
	Date string `json:"date,omitempty"`
	// Bands renders the default header and footer once (flow mode).
	Bands bool `json:"bands,omitempty"`
	// NoMath skips MathML and shows TeX source.
	NoMath bool `json:"noMath,omitempty"`
	// MergeValues resolves {{name}} merge fields when non-nil; nil renders
	// inline template chips.
	MergeValues map[string]string `json:"mergeValues,omitempty"`
	// WarnUnresolvedMerge emits WarnUnresolvedMerge when a merge field has no
	// value or default (or when MergeValues is nil).
	WarnUnresolvedMerge bool `json:"warnUnresolvedMerge,omitempty"`
	// Citations resolves [@key] citations and :::bibliography blocks when non-nil.
	Citations *citations.Library `json:"citations,omitempty"`
}

var (
	languagePattern = regexp.MustCompile(`^[A-Za-z0-9_+.#-]{1,32}$`)
	schemePattern   = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)
	datePattern     = regexp.MustCompile(`^(\d{4})-(\d{2})-(\d{2})$`)
)

// EscapeHTML escapes text for HTML content and attribute values.
func EscapeHTML(s string) string {
	if !strings.ContainsAny(s, `&<>"'`) {
		return s
	}
	var out strings.Builder
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '&':
			out.WriteString("&amp;")
		case '<':
			out.WriteString("&lt;")
		case '>':
			out.WriteString("&gt;")
		case '"':
			out.WriteString("&quot;")
		case '\'':
			out.WriteString("&#39;")
		default:
			out.WriteByte(s[i])
		}
	}
	return out.String()
}

// SafeHref reports whether a link target may be emitted: http, https,
// mailto, or an internal #id.
func SafeHref(href string) bool {
	lower := strings.ToLower(strings.TrimSpace(href))
	if strings.HasPrefix(href, "#") {
		return ValidName(href[1:])
	}
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "mailto:")
}

// safeImagePath accepts a relative vault path without traversal.
func safeImagePath(src string) bool {
	if src == "" || len(src) > 1024 || strings.HasPrefix(src, "/") || strings.ContainsAny(src, "\\\x00\n\r") || schemePattern.MatchString(src) {
		return false
	}
	for _, part := range strings.Split(src, "/") {
		if part == ".." {
			return false
		}
	}
	return true
}

// SafeImagePath reports whether an image source may be emitted.
func SafeImagePath(src string) bool { return safeImagePath(src) }

// FormatDate formats an ISO date (YYYY-MM-DD) for {date:...} fields.
func FormatDate(iso, format string) string {
	load()
	m := datePattern.FindStringSubmatch(iso)
	if m == nil {
		return ""
	}
	month, _ := strconv.Atoi(m[2])
	day, _ := strconv.Atoi(m[3])
	if month < 1 || month > 12 {
		return ""
	}
	switch format {
	case "long":
		return strconv.Itoa(day) + " " + builtin.Months["en"][month-1] + " " + m[1]
	case "dv":
		return strconv.Itoa(day) + " " + builtin.Months["dv"][month-1] + " " + m[1]
	}
	return iso
}

type attr struct{ name, value string }

func openTag(name string, attrs []attr) string {
	var out strings.Builder
	out.WriteString("<" + name)
	for _, a := range attrs {
		if a.value == "" && a.name != "alt" {
			continue
		}
		out.WriteString(" " + a.name + `="` + EscapeHTML(a.value) + `"`)
	}
	out.WriteString(">")
	return out.String()
}

func classes(names ...string) string {
	var kept []string
	for _, n := range names {
		if n != "" {
			kept = append(kept, n)
		}
	}
	return strings.Join(kept, " ")
}

func styleClass(name string) string {
	if name == "" || !ValidName(name) {
		return ""
	}
	return "ez-style-" + name
}

func anchorID(id string) string {
	if id == "" {
		return ""
	}
	return "ez-" + id
}

type htmlNote struct {
	id      string
	label   string
	endnote bool
	fn      *Footnote
	html    string
	dir     string
}

type htmlWriter struct {
	r         *Resolved
	opts      HTMLOptions
	out       strings.Builder
	warnings  []Warning
	headingID map[*Block]string
	fnSeen    map[string]bool
	notes     []htmlNote
	thStyle   []string
	ids       map[string]bool
	cites     *DocumentCitations
}

// id returns the element id for an anchor, once: a duplicate id (already
// reported as duplicate_id) is left off later elements.
func (w *htmlWriter) id(id string) string {
	if id == "" || w.ids[id] {
		return ""
	}
	w.ids[id] = true
	return anchorID(id)
}

// HTML renders a resolved document. The output is a fragment wrapped in
// <div class="ez-doc">; it pairs with DocumentCSS and CSS.
func HTML(r *Resolved, opts HTMLOptions) (string, []Warning) {
	load()
	w := &htmlWriter{r: r, opts: opts, headingID: map[*Block]string{}, fnSeen: map[string]bool{}, ids: map[string]bool{}}
	doc := r.Doc
	w.cites = ResolveDocumentCitations(doc, opts.Citations)
	if hasKind(doc.Blocks, KindTOC) {
		n := 0
		eachBlock(doc.Blocks, func(b *Block) {
			if b.Kind == KindHeading && b.ID == "" {
				n++
				w.headingID[b] = "ez-h-" + strconv.Itoa(n)
			}
		})
	}
	dir := ""
	if doc.Direction == "rtl" || doc.Direction == "ltr" {
		dir = doc.Direction
	}
	w.out.WriteString(openTag("div", []attr{{"class", "ez-doc"}, {"dir", dir}}) + "\n")
	if opts.Bands {
		w.band(doc.Layout.Headers, "header")
	}
	w.blocks(doc.Blocks, "")
	if w.cites != nil && !w.cites.HasBib && doc.Layout.Citations != nil && doc.Layout.Citations.AutoBibliography && len(w.cites.Result.Bibliography) > 0 {
		w.bibliography(nil, "", "")
	}
	w.footnotes()
	if opts.Bands {
		w.band(doc.Layout.Footers, "footer")
	}
	w.out.WriteString("</div>\n")
	return w.out.String(), w.warnings
}

func (w *htmlWriter) warn(code, message string, line int) {
	w.warnings = append(w.warnings, Warning{Code: code, Line: line, Message: message})
}

func hasKind(blocks []*Block, kind BlockKind) bool {
	found := false
	eachBlock(blocks, func(b *Block) {
		if b.Kind == kind {
			found = true
		}
	})
	return found
}

func eachBlock(blocks []*Block, fn func(*Block)) {
	for _, b := range blocks {
		fn(b)
		eachBlock(b.Children, fn)
	}
}

func (w *htmlWriter) band(bands map[string]*Band, tag string) {
	band := bands["default"]
	if band == nil || band.None {
		return
	}
	w.out.WriteString(openTag(tag, []attr{{"class", "ez-" + tag}, {"data-ez-rule", boolAttr(band.Rule)}}))
	for _, slot := range []struct {
		name string
		s    *Slot
	}{{"start", band.Start}, {"center", band.Center}, {"end", band.End}} {
		w.out.WriteString(openTag("div", []attr{{"class", "ez-band-" + slot.name}}))
		if slot.s != nil {
			if len(slot.s.Children) > 0 {
				w.blocks(slot.s.Children, "")
			} else {
				w.inlines(slot.s.Inlines, 0)
			}
		}
		w.out.WriteString("</div>")
	}
	w.out.WriteString("</" + tag + ">\n")
}

func boolAttr(b bool) string {
	if b {
		return "true"
	}
	return ""
}

func (w *htmlWriter) dirAttr(b *Block, parent string) string {
	if parent == "" || b.Dir != parent || b.explicit {
		return b.Dir
	}
	return ""
}

func (w *htmlWriter) blocks(blocks []*Block, parentDir string) {
	for _, b := range blocks {
		w.block(b, parentDir)
	}
}

// thaanaStyle returns the inline style for Thaana runs inside an element
// with direct Dhivehi formatting.
func thaanaStyle(p Props) string {
	var decls []string
	if dv, ok := p["dvFont"].(string); ok {
		en, _ := p["enFont"].(string)
		decls = append(decls, "font-family:"+FontStack(en, dv, true))
	}
	if v, ok := p["dvSize"]; ok {
		decls = append(decls, "font-size:"+cssLength(v))
	}
	if v, ok := p["dvLineHeight"]; ok {
		decls = append(decls, "line-height:"+cssNumber(v))
	}
	return strings.Join(decls, ";")
}

func (w *htmlWriter) pushTh(p Props) {
	style := thaanaStyle(p)
	if style == "" && len(w.thStyle) > 0 {
		style = w.thStyle[len(w.thStyle)-1]
	}
	w.thStyle = append(w.thStyle, style)
}

func (w *htmlWriter) popTh() { w.thStyle = w.thStyle[:len(w.thStyle)-1] }

func blockData(b *Block) []attr {
	var out []attr
	if tabs, ok := b.Attrs["tabs"].(string); ok {
		out = append(out, attr{"data-ez-tabs", tabs})
	}
	if toc, ok := b.Attrs["toc"].(bool); ok && !toc {
		out = append(out, attr{"data-ez-toc", "false"})
	}
	if n, ok := b.Attrs["outlineLevel"].(int); ok {
		out = append(out, attr{"data-ez-outline", strconv.Itoa(n)})
	}
	if lang, ok := b.Attrs["lang"].(string); ok {
		out = append(out, attr{"lang", lang})
	}
	return out
}

func (w *htmlWriter) block(b *Block, parentDir string) {
	dir := w.dirAttr(b, parentDir)
	style := StyleAttr(b.Attrs)
	id := w.id(b.ID)
	w.pushTh(b.Attrs)
	defer w.popTh()
	switch b.Kind {
	case KindParagraph:
		cls := classes("ez-p", styleClass(b.Style))
		if n, ok := b.Attrs["dropCap"].(int); ok && n > 0 {
			cls += " ez-dropcap"
		}
		attrs := append([]attr{{"class", cls}, {"id", id}, {"dir", dir}, {"style", style}}, blockData(b)...)
		w.out.WriteString(openTag("p", attrs))
		w.inlines(b.Inlines, b.Lines[0])
		w.out.WriteString("</p>\n")
	case KindHeading:
		level := b.Level
		if level < 1 {
			level = 1
		}
		if level > 6 {
			level = 6
		}
		tag := "h" + strconv.Itoa(level)
		if id == "" {
			id = w.headingID[b]
		}
		name := b.Style
		if name == "" {
			name = "Heading" + strconv.Itoa(level)
		}
		attrs := append([]attr{{"class", classes("ez-h", styleClass(name))}, {"id", id}, {"dir", dir}, {"style", style}}, blockData(b)...)
		w.out.WriteString(openTag(tag, attrs))
		if b.Number != "" {
			w.out.WriteString(`<span class="ez-num">` + w.text(b.Number) + `</span>`)
		}
		w.inlines(b.Inlines, b.Lines[0])
		w.out.WriteString("</" + tag + ">\n")
	case KindList:
		tag := "ul"
		format := "bullet"
		if len(b.Children) > 0 && !isBullet(b, b.Children[0].Number) {
			tag = "ol"
			format = listFormat(b)
		}
		w.out.WriteString(openTag(tag, []attr{{"class", classes("ez-list", "ez-list-"+format, styleClass(b.Style))}, {"id", id}, {"dir", dir}, {"style", style}}) + "\n")
		for _, item := range b.Children {
			w.listItem(item, b.Dir)
		}
		w.out.WriteString("</" + tag + ">\n")
	case KindQuote:
		w.out.WriteString(openTag("blockquote", []attr{{"class", classes("ez-quote", styleClass(b.Style))}, {"id", id}, {"dir", dir}, {"style", style}}) + "\n")
		w.blocks(b.Children, b.Dir)
		w.out.WriteString("</blockquote>\n")
	case KindCode:
		lang := ""
		if b.Name != "" && languagePattern.MatchString(b.Name) {
			lang = "language-" + b.Name
		}
		w.out.WriteString(openTag("pre", []attr{{"class", classes("ez-code", styleClass(b.Style))}, {"id", id}, {"dir", "ltr"}, {"style", style}}))
		w.out.WriteString(openTag("code", []attr{{"class", lang}}) + EscapeHTML(b.Literal) + "</code></pre>\n")
	case KindMath:
		if b.Number != "" {
			w.out.WriteString(openTag("div", []attr{{"class", "ez-math ez-math-numbered"}, {"id", id}, {"dir", "ltr"}, {"style", style}}))
			w.out.WriteString(`<span class="ez-math-body">`)
			w.math(b.Literal, true, b.Lines[0])
			w.out.WriteString(`</span><span class="ez-eq-num">` + w.text(b.Number) + `</span></div>` + "\n")
		} else {
			w.out.WriteString(openTag("div", []attr{{"class", "ez-math"}, {"id", id}, {"dir", "ltr"}, {"style", style}}))
			w.math(b.Literal, true, b.Lines[0])
			w.out.WriteString("</div>\n")
		}
	case KindRule:
		w.out.WriteString(openTag("hr", []attr{{"class", "ez-rule"}, {"id", id}, {"style", ruleStyle(b.Attrs)}}) + "\n")
	case KindTable:
		w.table(b, dir)
	case KindImage:
		w.figure(b, dir)
	case KindSection:
		data := []attr{{"class", classes("ez-section", styleClass(b.Style))}, {"id", id}, {"dir", dir}}
		for _, key := range []string{"size", "orientation", "margin", "columns", "gap", "rule", "header", "footer", "watermark", "break", "pageStart", "pageFormat", "verticalAlign", "lineNumbers"} {
			if v, ok := b.Attrs[key]; ok {
				data = append(data, attr{"data-ez-" + strings.ToLower(key), attrValue(v)})
			}
		}
		if n, ok := b.Attrs["columns"].(int); ok && n > 1 {
			css := "column-count:" + strconv.Itoa(n)
			if g := cssLength(b.Attrs["gap"]); g != "" {
				css += ";column-gap:" + g
			}
			data = append(data, attr{"style", css})
		}
		w.out.WriteString(openTag("section", data) + "\n")
		w.blocks(b.Children, b.Dir)
		w.out.WriteString("</section>\n")
	case KindColumns:
		count := 2
		if n, ok := b.Attrs["count"].(int); ok {
			count = n
		}
		css := []string{"column-count:" + strconv.Itoa(count)}
		if g := cssLength(b.Attrs["gap"]); g != "" {
			css = append(css, "column-gap:"+g)
		}
		if s := StyleAttr(dropKeys(b.Attrs, "gap")); s != "" {
			css = append(css, s)
		}
		rule := ""
		if r, ok := b.Attrs["rule"].(bool); ok && r {
			rule = "ez-rule-between"
		}
		data := []attr{{"class", classes("ez-columns", rule, styleClass(b.Style))}, {"id", id}, {"dir", dir}, {"style", strings.Join(css, ";")}}
		if widths, ok := b.Attrs["widths"].(string); ok {
			data = append(data, attr{"data-ez-widths", widths})
		}
		if bal, ok := b.Attrs["balance"].(bool); ok {
			data = append(data, attr{"data-ez-balance", strconv.FormatBool(bal)})
		}
		w.out.WriteString(openTag("div", data) + "\n")
		w.blocks(b.Children, b.Dir)
		w.out.WriteString("</div>\n")
	case KindCallout:
		kind := "info"
		if t, ok := b.Attrs["type"].(string); ok {
			kind = t
		}
		w.out.WriteString(openTag("aside", []attr{{"class", classes("ez-callout", "ez-callout-"+kind, styleClass(b.Style))}, {"id", id}, {"dir", dir}, {"role", "note"}, {"style", style}}) + "\n")
		if title, ok := b.Attrs["title"].(string); ok && title != "" {
			w.out.WriteString(`<p class="ez-callout-title">` + w.text(title) + "</p>\n")
		}
		w.blocks(b.Children, b.Dir)
		w.out.WriteString("</aside>\n")
	case KindBox:
		css := []string{}
		if s := style; s != "" {
			css = append(css, s)
		}
		if v := cssLength(b.Attrs["width"]); v != "" {
			css = append(css, "width:"+v)
		}
		if v := cssLength(b.Attrs["radius"]); v != "" {
			css = append(css, "border-radius:"+v)
		}
		if v := cssLength(b.Attrs["x"]); v != "" {
			css = append(css, "inset-inline-start:"+v)
		}
		if v := cssLength(b.Attrs["y"]); v != "" {
			css = append(css, "top:"+v)
		}
		extra := []string{}
		if f, ok := b.Attrs["float"].(string); ok {
			extra = append(extra, "ez-float-"+f)
		}
		if p, ok := b.Attrs["position"].(string); ok {
			extra = append(extra, "ez-position-"+p)
		}
		if a, ok := b.Attrs["align"].(string); ok {
			extra = append(extra, "ez-align-"+a)
		}
		w.out.WriteString(openTag("div", []attr{{"class", classes(append([]string{"ez-box"}, append(extra, styleClass(b.Style))...)...)}, {"id", id}, {"dir", dir}, {"style", strings.Join(css, ";")}}) + "\n")
		w.blocks(b.Children, b.Dir)
		w.out.WriteString("</div>\n")
	case KindGrid:
		css := []string{}
		if cols, ok := b.Attrs["cols"].(string); ok {
			css = append(css, "grid-template-columns:"+tracksCSS(cols))
		}
		if g := cssLength(b.Attrs["gap"]); g != "" {
			css = append(css, "column-gap:"+g)
		}
		if v, ok := b.Attrs["valign"].(string); ok {
			css = append(css, "align-items:"+map[string]string{"top": "start", "middle": "center", "bottom": "end"}[v])
		}
		w.out.WriteString(openTag("div", []attr{{"class", classes("ez-grid", styleClass(b.Style))}, {"id", id}, {"dir", dir}, {"style", strings.Join(css, ";")}}) + "\n")
		for _, cell := range b.Children {
			if cell.Kind != KindCell {
				w.block(cell, b.Dir)
				continue
			}
			w.gridCell(cell, b.Dir)
		}
		w.out.WriteString("</div>\n")
	case KindCell:
		w.gridCell(b, parentDir)
	case KindKeep:
		w.out.WriteString(openTag("div", []attr{{"class", classes("ez-keep", styleClass(b.Style))}, {"id", id}, {"dir", dir}}) + "\n")
		w.blocks(b.Children, b.Dir)
		w.out.WriteString("</div>\n")
	case KindPageBreak:
		w.out.WriteString(openTag("div", []attr{{"class", "ez-pagebreak"}, {"id", id}, {"role", "separator"}, {"aria-label", "Page break"}}) + "</div>\n")
	case KindColumnBreak:
		w.out.WriteString(openTag("div", []attr{{"class", "ez-colbreak"}, {"id", id}}) + "</div>\n")
	case KindTOC:
		w.toc(b, id, dir)
	case KindListOf:
		w.listOf(b, id, dir)
	case KindIndex:
		w.index(b, id, dir)
	case KindBibliography:
		w.bibliography(b, id, dir)
	case KindRow:
		w.blocks(b.Children, parentDir)
	default:
		w.out.WriteString(openTag("div", []attr{{"class", "ez-unknown"}, {"id", id}, {"dir", dir}, {"data-ez-name", b.Name}}) + "\n")
		w.blocks(b.Children, b.Dir)
		w.out.WriteString("</div>\n")
	}
}

func dropKeys(p Props, keys ...string) Props {
	out := copyProps(p)
	for _, k := range keys {
		delete(out, k)
	}
	return out
}

func attrValue(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case bool:
		return strconv.FormatBool(x)
	case int:
		return strconv.Itoa(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return ""
}

func tracksCSS(cols string) string {
	parts := strings.Fields(cols)
	for i, part := range parts {
		if l, ok := CanonicalLength(part); ok {
			parts[i] = l.CSS()
		}
	}
	return strings.Join(parts, " ")
}

func ruleStyle(p Props) string {
	var css []string
	line := ""
	for _, key := range []string{"borderBottom", "borderTop", "border"} {
		if b, ok := ParseBorder(p[key]); ok {
			if !b.None {
				line = b.CSS()
			}
			break
		}
	}
	if line != "" {
		css = append(css, "border:0", "border-top:"+line)
	} else if _, ok := p["border"]; ok {
		css = append(css, "border:0")
	}
	if c, ok := p["color"].(string); ok {
		css = append(css, "border-top-color:"+c)
	}
	if v := cssLength(p["width"]); v != "" {
		css = append(css, "width:"+v)
	}
	switch p["align"] {
	case "center":
		css = append(css, "margin-inline:auto")
	case "end", "right":
		css = append(css, "margin-inline-start:auto")
	}
	if v := cssLength(p["spaceBefore"]); v != "" {
		css = append(css, "margin-block-start:"+v)
	}
	if v := cssLength(p["spaceAfter"]); v != "" {
		css = append(css, "margin-block-end:"+v)
	}
	return strings.Join(css, ";")
}

func isBullet(list *Block, marker string) bool {
	if list.List != nil && len(list.List.Formats) > 0 {
		return listFormat(list) == "bullet"
	}
	return list.List == nil || !list.List.Ordered
}

func listFormat(list *Block) string {
	if list.List == nil {
		return "bullet"
	}
	if list.List.Format != "" {
		return list.List.Format
	}
	if len(list.List.Formats) > 0 {
		k := list.Level - 1
		if k < 0 {
			k = 0
		}
		if k >= len(list.List.Formats) {
			k = len(list.List.Formats) - 1
		}
		return list.List.Formats[k]
	}
	if list.List.Ordered {
		return "decimal"
	}
	return "bullet"
}

func (w *htmlWriter) listItem(item *Block, parentDir string) {
	dir := w.dirAttr(item, parentDir)
	w.out.WriteString(openTag("li", []attr{{"class", "ez-li"}, {"id", w.id(item.ID)}, {"dir", dir}}))
	w.out.WriteString(`<span class="ez-marker" aria-hidden="true">` + w.text(item.Number) + `</span>`)
	if item.Task != "" {
		checked := strconv.FormatBool(item.Task == "done")
		mark := "☐"
		if item.Task == "done" {
			mark = "☑"
		}
		w.out.WriteString(`<span class="ez-task" role="checkbox" aria-checked="` + checked + `">` + mark + `</span>`)
	}
	w.out.WriteString("\n")
	w.blocks(item.Children, item.Dir)
	w.out.WriteString("</li>\n")
}

func (w *htmlWriter) gridCell(cell *Block, parentDir string) {
	css := []string{}
	if s := StyleAttr(dropKeys(cell.Attrs, "valign")); s != "" {
		css = append(css, s)
	}
	valign := ""
	if v, ok := cell.Attrs["valign"].(string); ok {
		valign = "ez-valign-" + v
	}
	w.out.WriteString(openTag("div", []attr{{"class", classes("ez-grid-cell", valign, styleClass(cell.Style))}, {"id", w.id(cell.ID)}, {"dir", w.dirAttr(cell, parentDir)}, {"style", strings.Join(css, ";")}}) + "\n")
	w.blocks(cell.Children, cell.Dir)
	w.out.WriteString("</div>\n")
}

func (w *htmlWriter) table(b *Block, dir string) {
	effective := Props{}
	if b.Style != "" {
		if s := w.r.Styles[b.Style]; s != nil {
			mergeProps(effective, s.Chain)
		}
	}
	mergeProps(effective, b.Attrs)
	borders := "all"
	if v, ok := effective["borders"].(string); ok {
		borders = v
	}
	css := []string{}
	if v := cssLength(effective["width"]); v != "" {
		css = append(css, "width:"+v)
	}
	switch effective["align"] {
	case "center":
		css = append(css, "margin-inline:auto")
	case "end", "right":
		css = append(css, "margin-inline-start:auto")
	}
	if v := cssBorder(effective["border"]); v != "" {
		css = append(css, "border:"+v)
	}
	if s := StyleAttr(dropKeys(b.Attrs, "border", "padding", "align", "bg")); s != "" {
		css = append(css, s)
	}
	data := []attr{{"class", classes("ez-table", "ez-borders-"+borders, styleClass(b.Style))}, {"id", w.id(b.ID)}, {"dir", dir}, {"style", strings.Join(css, ";")}}
	if r, ok := effective["repeatHeader"].(bool); ok {
		data = append(data, attr{"data-ez-repeat-header", strconv.FormatBool(r)})
	}
	w.out.WriteString(openTag("table", data) + "\n")
	if b.Table != nil && len(b.Table.Caption) > 0 {
		w.out.WriteString("<caption>")
		w.inlines(b.Table.Caption, b.Lines[0])
		w.out.WriteString("</caption>\n")
	}
	if b.Table != nil && len(b.Table.Widths) > 0 {
		w.out.WriteString("<colgroup>")
		for _, width := range b.Table.Widths {
			w.out.WriteString(openTag("col", []attr{{"style", "width:" + cssLength(width)}}))
		}
		w.out.WriteString("</colgroup>\n")
	}
	headerBg, _ := effective["headerBg"].(string)
	stripe := ""
	switch s := effective["stripe"].(type) {
	case string:
		stripe = s
	case bool:
		if s {
			stripe = "#f5f5f5"
		}
	}
	padding := cssLength(effective["padding"])
	headCount := 0
	for _, row := range b.Children {
		if header, _ := row.Attrs["header"].(bool); !header {
			break
		}
		headCount++
	}
	for r, row := range b.Children {
		header := r < headCount
		if r == 0 && header {
			w.out.WriteString("<thead>\n")
		}
		if r == headCount {
			if headCount > 0 {
				w.out.WriteString("</thead>\n")
			}
			w.out.WriteString("<tbody>\n")
		}
		w.row(b, row, header, r-headCount+1, headerBg, stripe, padding)
	}
	if headCount == len(b.Children) && headCount > 0 {
		w.out.WriteString("</thead>\n")
	} else if len(b.Children) > headCount {
		w.out.WriteString("</tbody>\n")
	}
	w.out.WriteString("</table>\n")
}

func (w *htmlWriter) row(b, row *Block, header bool, bodyRow int, headerBg, stripe, padding string) {
	rowCSS := []string{}
	if v := cssLength(row.Attrs["height"]); v != "" {
		rowCSS = append(rowCSS, "height:"+v)
	}
	if c, ok := row.Attrs["bg"].(string); ok {
		rowCSS = append(rowCSS, "background-color:"+c)
	}
	rowData := []attr{{"class", "ez-row"}, {"id", w.id(row.ID)}, {"style", strings.Join(rowCSS, ";")}}
	if cs, ok := row.Attrs["cantSplit"].(bool); ok && cs {
		rowData = append(rowData, attr{"data-ez-cant-split", "true"})
	}
	w.out.WriteString(openTag("tr", rowData))
	for _, cell := range row.Children {
		if cell.Cell != nil && cell.Cell.Covered {
			continue
		}
		tag := "td"
		if header || (cell.Cell != nil && cell.Cell.Header) {
			tag = "th"
		}
		cellCSS := []string{}
		if tag == "th" && headerBg != "" {
			cellCSS = append(cellCSS, "background-color:"+headerBg)
		} else if tag == "td" && stripe != "" && bodyRow%2 == 0 {
			cellCSS = append(cellCSS, "background-color:"+stripe)
		}
		if padding != "" {
			cellCSS = append(cellCSS, "padding:"+padding)
		}
		if s := StyleAttr(dropKeys(cell.Attrs, "valign")); s != "" {
			cellCSS = append(cellCSS, s)
		}
		valign := ""
		if v, ok := cell.Attrs["valign"].(string); ok {
			valign = "ez-valign-" + v
		}
		cs, rs := "", ""
		if cell.Cell != nil && cell.Cell.ColSpan > 1 {
			cs = strconv.Itoa(cell.Cell.ColSpan)
		}
		if cell.Cell != nil && cell.Cell.RowSpan > 1 {
			rs = strconv.Itoa(cell.Cell.RowSpan)
		}
		w.pushTh(cell.Attrs)
		w.out.WriteString(openTag(tag, []attr{{"class", classes("ez-cell", valign, styleClass(cell.Style))}, {"id", w.id(cell.ID)}, {"dir", w.dirAttr(cell, b.Dir)}, {"colspan", cs}, {"rowspan", rs}, {"style", strings.Join(cellCSS, ";")}}))
		if len(cell.Children) > 0 {
			w.out.WriteString("\n")
			w.blocks(cell.Children, cell.Dir)
		} else {
			w.inlines(cell.Inlines, cell.Lines[0])
		}
		w.popTh()
		w.out.WriteString("</" + tag + ">")
	}
	w.out.WriteString("</tr>\n")
}

func (w *htmlWriter) figure(b *Block, dir string) {
	cls := []string{"ez-figure"}
	if a, ok := b.Attrs["align"].(string); ok {
		cls = append(cls, "ez-align-"+a)
	}
	if wr, ok := b.Attrs["wrap"].(string); ok && wr != "none" {
		cls = append(cls, "ez-wrap-"+wr)
	}
	cls = append(cls, styleClass(b.Style))
	figCSS := []string{}
	if v := cssLength(b.Attrs["spaceBefore"]); v != "" {
		figCSS = append(figCSS, "margin-block-start:"+v)
	}
	if v := cssLength(b.Attrs["spaceAfter"]); v != "" {
		figCSS = append(figCSS, "margin-block-end:"+v)
	}
	w.out.WriteString(openTag("figure", []attr{{"class", classes(cls...)}, {"id", w.id(b.ID)}, {"dir", dir}, {"style", strings.Join(figCSS, ";")}}))
	w.image(b.Image.Src, b.Image.Alt, b.Image.Title, b.Attrs, b.Lines[0])
	if len(b.Image.Caption) > 0 {
		w.out.WriteString("<figcaption>")
		w.inlines(b.Image.Caption, b.Lines[0])
		w.out.WriteString("</figcaption>")
	}
	w.out.WriteString("</figure>\n")
}

func (w *htmlWriter) image(src, alt, title string, p Props, line int) {
	if !safeImagePath(src) {
		w.warn(WarnUnsafeImage, "image source "+src+" is not a vault path", line)
		w.out.WriteString(`<span class="ez-image-missing">` + w.text(alt) + `</span>`)
		return
	}
	css := []string{}
	if v := cssLength(p["width"]); v != "" {
		css = append(css, "width:"+v)
	}
	if v := cssLength(p["height"]); v != "" {
		css = append(css, "height:"+v)
	}
	if v := cssBorder(p["border"]); v != "" {
		css = append(css, "border:"+v)
	}
	w.out.WriteString(openTag("img", []attr{{"class", "ez-img"}, {"src", src}, {"alt", alt}, {"title", title}, {"style", strings.Join(css, ";")}}))
}

func (w *htmlWriter) headingEntries(depth int) []*Block {
	var out []*Block
	eachBlock(w.r.Doc.Blocks, func(b *Block) {
		if b.Kind != KindHeading || b.Level > depth {
			return
		}
		if toc, ok := b.Attrs["toc"].(bool); ok && !toc {
			return
		}
		out = append(out, b)
	})
	return out
}

func (w *htmlWriter) toc(b *Block, id, dir string) {
	depth := 3
	if n, ok := b.Attrs["depth"].(int); ok {
		depth = n
	}
	leader := "dot"
	if l, ok := b.Attrs["leader"].(string); ok {
		leader = l
	}
	w.out.WriteString(openTag("nav", []attr{{"class", "ez-toc"}, {"id", id}, {"dir", dir}, {"data-ez-depth", strconv.Itoa(depth)}, {"data-ez-leader", leader}}) + "\n")
	if title, ok := b.Attrs["title"].(string); ok && title != "" {
		w.out.WriteString(`<p class="ez-toc-title">` + w.text(title) + "</p>\n")
	}
	w.out.WriteString("<ol>\n")
	for _, h := range w.headingEntries(depth) {
		target := anchorID(h.ID)
		if target == "" {
			target = w.headingID[h]
		}
		w.out.WriteString(openTag("li", []attr{{"class", "ez-toc-entry ez-toc-l" + strconv.Itoa(h.Level)}}))
		w.out.WriteString(openTag("a", []attr{{"href", "#" + target}}))
		if h.Number != "" {
			w.out.WriteString(`<span class="ez-num">` + w.text(h.Number) + `</span>`)
		}
		w.inlines(stripNotes(h.Inlines), h.Lines[0])
		w.out.WriteString(`</a><span class="ez-toc-leader"></span>`)
		w.out.WriteString(openTag("span", []attr{{"class", "ez-toc-page"}, {"data-ez-pageref", target}}) + "</span></li>\n")
	}
	w.out.WriteString("</ol>\n</nav>\n")
}

func stripNotes(in []*Inline) []*Inline {
	var out []*Inline
	for _, n := range in {
		if n.Kind == InlineFootnoteRef {
			continue
		}
		out = append(out, n)
	}
	return out
}

func (w *htmlWriter) listOf(b *Block, id, dir string) {
	kind := "figure"
	if k, ok := b.Attrs["kind"].(string); ok {
		kind = k
	}
	w.out.WriteString(openTag("nav", []attr{{"class", "ez-listof"}, {"id", id}, {"dir", dir}, {"data-ez-kind", kind}}) + "\n")
	if title, ok := b.Attrs["title"].(string); ok && title != "" {
		w.out.WriteString(`<p class="ez-toc-title">` + w.text(title) + "</p>\n")
	}
	w.out.WriteString("<ol>\n")
	want := KindImage
	switch kind {
	case "table":
		want = KindTable
	case "equation":
		want = KindMath
	}
	eachBlock(w.r.Doc.Blocks, func(t *Block) {
		if t.Kind != want || t.Number == "" {
			return
		}
		w.out.WriteString(`<li class="ez-toc-entry">`)
		if t.ID != "" {
			w.out.WriteString(openTag("a", []attr{{"href", "#" + anchorID(t.ID)}}))
		}
		if t.Kind == KindMath {
			eqLabel := ""
			if t.ID != "" {
				if a, ok := w.r.Doc.Anchors[t.ID]; ok {
					eqLabel = a.Label
				}
			}
			if eqLabel == "" {
				if strings.HasPrefix(t.Number, "(") && strings.HasSuffix(t.Number, ")") {
					eqLabel = "Equation " + strings.TrimSuffix(strings.TrimPrefix(t.Number, "("), ")")
				} else {
					eqLabel = t.Number
				}
			}
			w.out.WriteString(w.text(eqLabel))
		} else {
			var caption []*Inline
			if t.Image != nil {
				caption = t.Image.Caption
			} else if t.Table != nil {
				caption = t.Table.Caption
			}
			w.inlines(caption, t.Lines[0])
		}
		if t.ID != "" {
			w.out.WriteString("</a>")
		}
		w.out.WriteString(`<span class="ez-toc-leader"></span>`)
		w.out.WriteString(openTag("span", []attr{{"class", "ez-toc-page"}, {"data-ez-pageref", anchorID(t.ID)}}) + "</span></li>\n")
	})
	w.out.WriteString("</ol>\n</nav>\n")
}

func (w *htmlWriter) index(b *Block, id, dir string) {
	terms := map[string]bool{}
	var collect func(in []*Inline)
	collect = func(in []*Inline) {
		for _, n := range in {
			if t, ok := n.Attrs["index"].(string); ok && n.Kind == InlineSpan && strings.TrimSpace(t) != "" {
				terms[strings.TrimSpace(t)] = true
			}
			collect(n.Children)
		}
	}
	eachInlines(w.r.Doc.Blocks, collect)
	list := make([]string, 0, len(terms))
	for t := range terms {
		list = append(list, t)
	}
	sort.Strings(list)
	w.out.WriteString(openTag("nav", []attr{{"class", "ez-index"}, {"id", id}, {"dir", dir}}) + "\n")
	if title, ok := b.Attrs["title"].(string); ok && title != "" {
		w.out.WriteString(`<p class="ez-toc-title">` + w.text(title) + "</p>\n")
	}
	w.out.WriteString("<ul>\n")
	for _, t := range list {
		w.out.WriteString(`<li class="ez-index-entry">` + w.text(t) + "</li>\n")
	}
	w.out.WriteString("</ul>\n</nav>\n")
}

func (w *htmlWriter) bibliography(b *Block, id, dir string) {
	if w.cites == nil || w.opts.Citations == nil {
		return
	}
	res := w.cites.Result
	if override := BibliographyCitationStyle(b); override != "" && override != res.Style {
		opts := w.cites.Options
		opts.Style = override
		res = citations.FormatDocument(*w.opts.Citations, w.cites.Groups, opts)
	}
	if len(res.Bibliography) == 0 {
		return
	}
	secDir := dir
	if secDir == "" {
		if w.r.Doc.Direction == "rtl" || w.r.Doc.Direction == "ltr" {
			secDir = w.r.Doc.Direction
		} else {
			secDir = res.Dir
		}
	}
	cls := "ez-bibliography"
	if b != nil && b.Style != "" && BibliographyCitationStyle(b) == "" {
		cls = classes(cls, styleClass(b.Style))
	}
	w.out.WriteString(openTag("section", []attr{{"class", cls}, {"role", "doc-bibliography"}, {"id", id}, {"dir", secDir}}) + "\n")
	title := BibliographyHeading(w.r.Doc, b, res)
	if title != "" {
		w.out.WriteString(`<h2 class="ez-bib-title">` + w.text(title) + "</h2>\n")
	}
	w.out.WriteString(`<div class="ez-bib-list">` + "\n")
	for _, entry := range res.Bibliography {
		w.out.WriteString(openTag("p", []attr{
			{"class", "ez-bib-entry ez-style-Bibliography"},
			{"id", "ez-ref-" + entry.ID},
			{"data-ez-cite-key", entry.ID},
			{"dir", entry.Dir},
		}))
		w.out.WriteString(entry.HTML)
		w.out.WriteString("</p>\n")
	}
	w.out.WriteString("</div>\n</section>\n")
}

func (w *htmlWriter) footnotes() {
	if len(w.notes) == 0 {
		return
	}
	for _, endnotes := range []bool{false, true} {
		var notes []htmlNote
		for _, n := range w.notes {
			if n.endnote == endnotes {
				notes = append(notes, n)
			}
		}
		if len(notes) == 0 {
			continue
		}
		cls := "ez-footnotes"
		if endnotes {
			cls = "ez-endnotes"
		}
		w.out.WriteString(openTag("section", []attr{{"class", cls}, {"role", "doc-endnotes"}}) + "\n<ol>\n")
		for _, n := range notes {
			w.out.WriteString(openTag("li", []attr{{"id", "ez-fn-" + n.id}}))
			w.out.WriteString(`<span class="ez-note-label">` + w.text(n.label) + "</span>\n")
			if n.fn != nil {
				w.blocks(n.fn.Blocks, "")
			} else {
				w.out.WriteString(openTag("p", []attr{{"class", "ez-p"}, {"dir", n.dir}}) + n.html + "</p>\n")
			}
			w.out.WriteString(openTag("a", []attr{{"class", "ez-backref"}, {"href", "#ez-fnref-" + n.id}, {"aria-label", "Back to reference"}}) + "↩</a></li>\n")
		}
		w.out.WriteString("</ol>\n</section>\n")
	}
}

func (w *htmlWriter) math(tex string, display bool, line int) {
	if !w.opts.NoMath {
		if out, err := RenderMath(tex, display); err == nil {
			w.out.WriteString(out)
			return
		}
		w.warn(WarnMathError, "formula could not be rendered: "+truncate(tex, 40), line)
	}
	w.out.WriteString(`<code class="ez-math-error">` + EscapeHTML(tex) + "</code>")
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// text escapes plain text and wraps Thaana runs in <span class="ez-th">.
func (w *htmlWriter) text(s string) string {
	style := ""
	if len(w.thStyle) > 0 {
		style = w.thStyle[len(w.thStyle)-1]
	}
	return thaanaWrap(s, style)
}

// ThaanaRuns splits text into alternating non-Thaana and Thaana runs. A
// Thaana run starts and ends with a Thaana character and may hold spaces
// and punctuation, but no other letters or digits.
func ThaanaRuns(s string) [][2]int {
	var runs [][2]int
	i := 0
	for i < len(s) {
		r, size := decodeRune(s, i)
		if !IsThaana(r) {
			i += size
			continue
		}
		start, end := i, i+size
		j := end
		for j < len(s) {
			r2, size2 := decodeRune(s, j)
			if IsThaana(r2) {
				j += size2
				end = j
				continue
			}
			if unicode.IsLetter(r2) || unicode.IsDigit(r2) {
				break
			}
			j += size2
		}
		runs = append(runs, [2]int{start, end})
		i = end
	}
	return runs
}

func decodeRune(s string, i int) (rune, int) { return utf8.DecodeRuneInString(s[i:]) }

func thaanaWrap(s, style string) string {
	runs := ThaanaRuns(s)
	if len(runs) == 0 {
		return EscapeHTML(s)
	}
	var out strings.Builder
	last := 0
	open := `<span class="ez-th" lang="dv">`
	if style != "" {
		open = `<span class="ez-th" lang="dv" style="` + EscapeHTML(style) + `">`
	}
	for _, run := range runs {
		out.WriteString(EscapeHTML(s[last:run[0]]))
		out.WriteString(open + EscapeHTML(s[run[0]:run[1]]) + "</span>")
		last = run[1]
	}
	out.WriteString(EscapeHTML(s[last:]))
	return out.String()
}

func (w *htmlWriter) inlines(in []*Inline, line int) {
	for _, n := range in {
		w.inline(n, line)
	}
}

func (w *htmlWriter) inline(n *Inline, line int) {
	switch n.Kind {
	case InlineText:
		w.out.WriteString(w.text(n.Text))
	case InlineEmph:
		w.wrap("em", nil, n.Children, line)
	case InlineStrong:
		w.wrap("strong", nil, n.Children, line)
	case InlineStrike:
		w.wrap("s", nil, n.Children, line)
	case InlineHighlight:
		w.wrap("mark", nil, n.Children, line)
	case InlineCode:
		w.out.WriteString("<code>" + EscapeHTML(n.Text) + "</code>")
	case InlineLink:
		if !SafeHref(n.Href) {
			w.warn(WarnUnsafeLink, "link target "+truncate(n.Href, 60)+" is not allowed", line)
			w.inlines(n.Children, line)
			return
		}
		href := n.Href
		attrs := []attr{}
		if strings.HasPrefix(href, "#") {
			href = "#" + anchorID(href[1:])
			attrs = append(attrs, attr{"href", href})
		} else {
			attrs = append(attrs, attr{"href", href}, attr{"rel", "noopener noreferrer"})
		}
		attrs = append(attrs, attr{"title", n.Arg})
		w.wrap("a", attrs, n.Children, line)
	case InlineImage:
		w.image(n.Href, n.Text, n.Arg, n.Attrs, line)
	case InlineMath:
		w.out.WriteString(`<span class="ez-math">`)
		w.math(n.Text, n.Field == "display", line)
		w.out.WriteString("</span>")
	case InlineTab:
		w.out.WriteString("<span class=\"ez-tab\">\t</span>")
	case InlineBreak:
		w.out.WriteString("<br>")
	case InlineField:
		switch n.Field {
		case "title":
			w.out.WriteString(`<span class="ez-field" data-ez-field="title">` + w.text(w.opts.Title) + "</span>")
		case "date":
			format := n.Arg
			w.out.WriteString(openTag("span", []attr{{"class", "ez-field"}, {"data-ez-field", "date"}, {"data-ez-format", format}}) + w.text(FormatDate(w.opts.Date, format)) + "</span>")
		case "datefield":
			w.out.WriteString(`<span class="ez-datefield" data-ez-field="datefield"></span>`)
		case "pageref":
			w.out.WriteString(openTag("a", []attr{{"class", "ez-pageref"}, {"href", "#" + anchorID(n.Arg)}, {"data-ez-pageref", anchorID(n.Arg)}}) + "</a>")
		case "merge":
			w.mergeField(n, line)
		default:
			w.out.WriteString(openTag("span", []attr{{"class", "ez-field"}, {"data-ez-field", n.Field}}) + "</span>")
		}
	case InlineBlank:
		w.out.WriteString(openTag("span", []attr{{"class", "ez-blank"}, {"style", "width:" + cssLength(n.Attrs["width"])}}) + "</span>")
	case InlineCheck:
		if c, _ := n.Attrs["checked"].(bool); c {
			w.out.WriteString(`<span class="ez-check" role="checkbox" aria-checked="true">☑</span>`)
		} else {
			w.out.WriteString(`<span class="ez-check" role="checkbox" aria-checked="false">☐</span>`)
		}
	case InlineSelect:
		options := strings.Split(n.Arg, "|")
		w.out.WriteString(openTag("span", []attr{{"class", "ez-select"}, {"data-ez-options", n.Arg}}) + w.text(options[0]) + "</span>")
	case InlineFootnoteRef:
		note := w.r.Doc.Footnotes[n.Arg]
		id := ""
		if !w.fnSeen[n.Arg] {
			w.fnSeen[n.Arg] = true
			id = "ez-fnref-" + n.Arg
			if note != nil {
				w.notes = append(w.notes, htmlNote{id: note.ID, label: note.Label, endnote: note.Endnote, fn: note})
			}
		}
		w.out.WriteString(openTag("sup", []attr{{"class", "ez-fnref"}, {"id", id}}) + openTag("a", []attr{{"href", "#ez-fn-" + n.Arg}}) + w.text(n.Text) + "</a></sup>")
	case InlineCitation:
		w.citation(n)
	case InlineSpan:
		w.span(n, line)
	}
}

func (w *htmlWriter) citation(n *Inline) {
	if w.cites != nil {
		if idx, ok := w.cites.Indices[n]; ok && idx < len(w.cites.Result.Citations) {
			rc := w.cites.Result.Citations[idx]
			if rc.IsNote {
				noteID := "cite-" + strconv.Itoa(rc.NoteNumber)
				label := strconv.Itoa(rc.NoteNumber)
				w.notes = append(w.notes, htmlNote{id: noteID, label: label, html: rc.HTML, dir: rc.Dir})
				w.out.WriteString(openTag("sup", []attr{{"class", "ez-fnref ez-cite-fnref"}, {"id", "ez-fnref-" + noteID}, {"data-ez-keys", n.Arg}}) +
					openTag("a", []attr{{"href", "#ez-fn-" + noteID}}) + w.text(label) + "</a></sup>")
				return
			}
			cls := "ez-cite"
			if len(rc.MissingKeys) > 0 {
				cls += " ez-cite-missing"
			}
			w.out.WriteString(openTag("span", []attr{{"class", cls}, {"data-ez-keys", n.Arg}, {"dir", rc.Dir}}) + rc.HTML + "</span>")
			return
		}
	}
	w.out.WriteString(openTag("span", []attr{{"class", "ez-cite"}, {"data-ez-keys", n.Arg}, {"dir", "ltr"}}) + "<bdi>" + w.text(n.Text) + "</bdi></span>")
}

func (w *htmlWriter) wrap(tag string, attrs []attr, children []*Inline, line int) {
	w.out.WriteString(openTag(tag, attrs))
	w.inlines(children, line)
	w.out.WriteString("</" + tag + ">")
}

func (w *htmlWriter) span(n *Inline, line int) {
	p := n.Attrs
	attrs := []attr{{"class", classes("ez-span", styleClass(n.Style))}}
	if id, ok := p["id"].(string); ok {
		attrs = append(attrs, attr{"id", w.id(id)})
	}
	if d, ok := p["dir"].(string); ok {
		attrs = append(attrs, attr{"dir", d})
	}
	if l, ok := p["lang"].(string); ok {
		attrs = append(attrs, attr{"lang", l})
	}
	attrs = append(attrs, attr{"style", StyleAttr(p)})
	if c, ok := p["comment"].(string); ok {
		attrs = append(attrs, attr{"data-ez-comment", c})
	}
	if t, ok := p["index"].(string); ok {
		attrs = append(attrs, attr{"data-ez-index", t})
	}
	w.pushTh(p)
	defer w.popTh()
	inner := func() {
		w.out.WriteString(openTag("span", attrs))
		w.inlines(n.Children, line)
		w.out.WriteString("</span>")
	}
	if rev, ok := p["del"].(string); ok {
		w.out.WriteString(openTag("del", []attr{{"data-ez-rev", rev}}))
		inner()
		w.out.WriteString("</del>")
		return
	}
	if rev, ok := p["ins"].(string); ok {
		w.out.WriteString(openTag("ins", []attr{{"data-ez-rev", rev}}))
		inner()
		w.out.WriteString("</ins>")
		return
	}
	inner()
}

func (w *htmlWriter) mergeField(n *Inline, line int) {
	dir, _ := n.Attrs["dir"].(string)
	if w.opts.MergeValues != nil {
		val, resolved := resolveMergeNode(n, w.opts.MergeValues)
		if !resolved {
			if w.opts.WarnUnresolvedMerge {
				w.warn(WarnUnresolvedMerge, "unresolved merge field "+n.Arg, line)
			}
			return
		}
		if val == "" {
			return
		}
		w.out.WriteString(openTag("bdi", []attr{{"dir", dir}}))
		normalized := strings.ReplaceAll(strings.ReplaceAll(val, "\r\n", "\n"), "\r", "\n")
		lines := strings.Split(normalized, "\n")
		for i, part := range lines {
			if i > 0 {
				w.out.WriteString("<br>")
			}
			w.out.WriteString(w.text(part))
		}
		w.out.WriteString("</bdi>")
		return
	}
	if w.opts.WarnUnresolvedMerge {
		w.warn(WarnUnresolvedMerge, "unresolved merge field "+n.Arg, line)
	}
	format, _ := n.Attrs["format"].(string)
	def, _ := n.Attrs["default"].(string)
	sample, _ := n.Attrs["sample"].(string)
	attrs := []attr{
		{"class", "ez-merge-field"},
		{"data-ez-merge", n.Arg},
		{"data-ez-format", format},
		{"data-ez-dir", dir},
		{"data-ez-default", def},
		{"data-ez-sample", sample},
	}
	label := "{{" + n.Arg + "}}"
	if sample != "" {
		label = sample
	}
	w.out.WriteString(openTag("span", attrs) + openTag("bdi", []attr{{"dir", dir}}) + w.text(label) + "</bdi></span>")
}
