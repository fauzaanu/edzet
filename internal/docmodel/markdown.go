package docmodel

import (
	"strconv"
	"strings"

	"edzet/internal/citations"
)

// PlainMarkdownOptions configures PlainMarkdownWithOptions.
type PlainMarkdownOptions struct {
	MergeValues map[string]string
	Citations   *citations.Library
}

// PlainMarkdown degrades a dialect-2 document to portable Markdown: attribute
// lines, ids and layout are dropped, spans keep their text (with ** and ~~
// equivalents), containers are unwrapped, tables become GFM, tabs become an
// em space, form fields become blanks and boxes, page fields and breaks are
// removed, and footnotes and math are kept.
func PlainMarkdown(d *Document) string {
	return PlainMarkdownWithOptions(d, PlainMarkdownOptions{})
}

// PlainMarkdownWithMerge degrades a dialect-2 document to portable Markdown,
// resolving {{name}} merge fields with values when non-nil (or preserving
// {{name}} placeholders when values is nil).
func PlainMarkdownWithMerge(d *Document, values map[string]string) string {
	return PlainMarkdownWithOptions(d, PlainMarkdownOptions{MergeValues: values})
}

// PlainMarkdownWithOptions degrades a dialect-2 document to portable Markdown
// with optional merge values and citation library resolution.
func PlainMarkdownWithOptions(d *Document, opts PlainMarkdownOptions) string {
	m := &mdWriter{
		doc:    d,
		values: opts.MergeValues,
		lib:    opts.Citations,
		cites:  ResolveDocumentCitations(d, opts.Citations),
	}
	parts := m.blocks(d.Blocks)
	if m.cites != nil && !m.cites.HasBib && d.Layout.Citations != nil && d.Layout.Citations.AutoBibliography && len(m.cites.Result.Bibliography) > 0 {
		if bib := m.bibliography(nil); bib != "" {
			parts = append(parts, bib)
		}
	}
	for _, id := range noteIDs(d) {
		note := d.Footnotes[id]
		if note.Label == "" {
			continue
		}
		body := strings.Join(m.blocks(note.Blocks), "\n\n")
		lines := strings.Split(body, "\n")
		for i := 1; i < len(lines); i++ {
			if lines[i] != "" {
				lines[i] = "    " + lines[i]
			}
		}
		parts = append(parts, "[^"+id+"]: "+strings.Join(lines, "\n"))
	}
	for _, cn := range m.citeNotes {
		parts = append(parts, "[^"+cn.id+"]: "+cn.text)
	}
	return strings.Join(parts, "\n\n") + "\n"
}

type mdCiteNote struct {
	id   string
	text string
}

type mdWriter struct {
	doc       *Document
	values    map[string]string
	lib       *citations.Library
	cites     *DocumentCitations
	citeNotes []mdCiteNote
}

var (
	mdEscaper      = strings.NewReplacer(`\`, `\\`, "`", "\\`", `*`, `\*`, `_`, `\_`, `[`, `\[`, `]`, `\]`, `<`, `\<`, `~`, `\~`, `|`, `\|`)
	mdMergeEscaper = strings.NewReplacer(`\`, `\\`, "`", "\\`", `*`, `\*`, `_`, `\_`, `[`, `\[`, `]`, `\]`, `<`, `\<`, `~`, `\~`, `|`, `\|`, `!`, `\!`)
	mdNewlineClean = strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ")
)

func isAtLineStart(s string) bool {
	i := strings.LastIndexByte(s, '\n')
	tail := s[i+1:]
	for j := 0; j < len(tail); j++ {
		if tail[j] != ' ' && tail[j] != '\t' {
			return false
		}
	}
	return true
}

func mdEscapeMergeValue(val string, atLineStart bool) string {
	if val == "" {
		return ""
	}
	clean := mdNewlineClean.Replace(val)
	escaped := mdMergeEscaper.Replace(clean)
	if !atLineStart {
		return escaped
	}
	idx := 0
	for idx < len(escaped) && (escaped[idx] == ' ' || escaped[idx] == '\t') {
		idx++
	}
	if idx >= len(escaped) {
		return escaped
	}
	switch escaped[idx] {
	case '#', '>', '-', '+', '=':
		return escaped[:idx] + `\` + escaped[idx:]
	}
	if escaped[idx] >= '0' && escaped[idx] <= '9' {
		j := idx
		for j < len(escaped) && escaped[j] >= '0' && escaped[j] <= '9' {
			j++
		}
		if j < len(escaped) && (escaped[j] == '.' || escaped[j] == ')') {
			return escaped[:j] + `\` + escaped[j:]
		}
	}
	return escaped
}

func (m *mdWriter) blocks(blocks []*Block) []string {
	var out []string
	for _, b := range blocks {
		if s := m.block(b); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func prefixLines(s, first, rest string) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		p := rest
		if i == 0 {
			p = first
		}
		if line == "" {
			lines[i] = strings.TrimRight(p, " ")
		} else {
			lines[i] = p + line
		}
	}
	return strings.Join(lines, "\n")
}

func (m *mdWriter) block(b *Block) string {
	switch b.Kind {
	case KindParagraph:
		return m.inlines(b.Inlines)
	case KindHeading:
		level := b.Level
		if level < 1 {
			level = 1
		}
		if level > 6 {
			level = 6
		}
		text := m.inlines(b.Inlines)
		if b.Number != "" {
			text = b.Number + " " + text
		}
		return strings.Repeat("#", level) + " " + strings.ReplaceAll(text, "\n", " ")
	case KindList:
		var items []string
		n := 1
		if b.List != nil && b.List.Start > 0 {
			n = b.List.Start
		}
		ordered := !isBullet(b, "")
		for _, item := range b.Children {
			marker := "-"
			if ordered {
				marker = strconv.Itoa(n) + "."
				n++
			}
			body := strings.Join(m.blocks(item.Children), "\n\n")
			switch item.Task {
			case "open":
				body = "[ ] " + body
			case "done":
				body = "[x] " + body
			}
			indent := strings.Repeat(" ", len(marker)+1)
			items = append(items, prefixLines(body, marker+" ", indent))
		}
		sep := "\n"
		if b.List != nil && b.List.Loose {
			sep = "\n\n"
		}
		return strings.Join(items, sep)
	case KindQuote:
		return prefixLines(strings.Join(m.blocks(b.Children), "\n\n"), "> ", "> ")
	case KindCode:
		fence := "```"
		for strings.Contains(b.Literal, fence) {
			fence += "`"
		}
		return fence + b.Name + "\n" + b.Literal + "\n" + fence
	case KindMath:
		return "$$\n" + b.Literal + "\n$$"
	case KindRule:
		return "---"
	case KindImage:
		out := "![" + mdEscaper.Replace(b.Image.Alt) + "](" + b.Image.Src + ")"
		if len(b.Image.Caption) > 0 {
			out += "\n\n*" + m.inlines(b.Image.Caption) + "*"
		}
		return out
	case KindTable:
		return m.table(b)
	case KindCallout:
		body := strings.Join(m.blocks(b.Children), "\n\n")
		if title, ok := b.Attrs["title"].(string); ok && title != "" {
			body = "**" + mdEscaper.Replace(title) + "**\n\n" + body
		}
		return prefixLines(body, "> ", "> ")
	case KindPageBreak, KindColumnBreak:
		return ""
	case KindTOC:
		var items []string
		eachBlock(m.doc.Blocks, func(h *Block) {
			if h.Kind != KindHeading {
				return
			}
			text := m.inlines(stripNotes(h.Inlines))
			if h.Number != "" {
				text = h.Number + " " + text
			}
			indent := strings.Repeat("  ", maxInt(h.Level-1, 0))
			if h.ID != "" {
				items = append(items, indent+"- ["+text+"](#"+h.ID+")")
			} else {
				items = append(items, indent+"- "+text)
			}
		})
		return strings.Join(items, "\n")
	case KindListOf, KindIndex:
		return ""
	case KindBibliography:
		return m.bibliography(b)
	}
	return strings.Join(m.blocks(b.Children), "\n\n")
}

func (m *mdWriter) bibliography(b *Block) string {
	if m.cites == nil || m.lib == nil {
		return ""
	}
	res := m.cites.Result
	if override := BibliographyCitationStyle(b); override != "" && override != res.Style {
		opts := m.cites.Options
		opts.Style = override
		res = citations.FormatDocument(*m.lib, m.cites.Groups, opts)
	}
	if len(res.Bibliography) == 0 {
		return ""
	}
	var parts []string
	if title := BibliographyHeading(m.doc, b, res); title != "" {
		parts = append(parts, "## "+title)
	}
	for _, entry := range res.Bibliography {
		parts = append(parts, entry.Text)
	}
	return strings.Join(parts, "\n\n")
}

func (m *mdWriter) table(b *Block) string {
	if len(b.Children) == 0 || b.Table == nil {
		return ""
	}
	cols := b.Table.Columns
	var rows []string
	for r, row := range b.Children {
		cells := make([]string, 0, cols)
		for _, cell := range row.Children {
			text := ""
			if cell.Cell == nil || !cell.Cell.Covered {
				if len(cell.Children) > 0 {
					text = strings.Join(m.blocks(cell.Children), "; ")
				} else {
					text = m.inlines(cell.Inlines)
				}
			}
			text = strings.ReplaceAll(strings.ReplaceAll(text, "\n", " "), "|", `\|`)
			cells = append(cells, text)
			if cell.Cell != nil && cell.Cell.ColSpan > 1 && b.Table.Form == "blocks" {
				for k := 1; k < cell.Cell.ColSpan; k++ {
					cells = append(cells, "")
				}
			}
		}
		for len(cells) < cols {
			cells = append(cells, "")
		}
		rows = append(rows, "| "+strings.Join(cells, " | ")+" |")
		if r == 0 {
			delims := make([]string, cols)
			for c := range delims {
				delims[c] = "---"
				if c < len(row.Children) {
					switch row.Children[c].Attrs["align"] {
					case "left", "start":
						delims[c] = ":--"
					case "right", "end":
						delims[c] = "--:"
					case "center":
						delims[c] = ":-:"
					}
				}
			}
			rows = append(rows, "| "+strings.Join(delims, " | ")+" |")
		}
	}
	out := strings.Join(rows, "\n")
	if len(b.Table.Caption) > 0 {
		out = "*" + m.inlines(b.Table.Caption) + "*\n\n" + out
	}
	return out
}

func codeFence(s string) string {
	fence := "`"
	for strings.Contains(s, fence) {
		fence += "`"
	}
	return fence
}

func (m *mdWriter) inlines(in []*Inline) string {
	return m.inlinesAt(in, true)
}

func (m *mdWriter) inlinesAt(in []*Inline, lineStart bool) string {
	var out strings.Builder
	for _, n := range in {
		curStart := false
		if out.Len() == 0 {
			curStart = lineStart
		} else {
			curStart = isAtLineStart(out.String())
		}
		out.WriteString(m.inline(n, curStart))
	}
	return out.String()
}

func (m *mdWriter) inline(n *Inline, atLineStart bool) string {
	switch n.Kind {
	case InlineText:
		return mdEscaper.Replace(n.Text)
	case InlineEmph:
		return "*" + m.inlinesAt(n.Children, false) + "*"
	case InlineStrong:
		return "**" + m.inlinesAt(n.Children, false) + "**"
	case InlineStrike:
		return "~~" + m.inlinesAt(n.Children, false) + "~~"
	case InlineHighlight:
		return "==" + m.inlinesAt(n.Children, false) + "=="
	case InlineCode:
		fence := codeFence(n.Text)
		pad := ""
		if strings.HasPrefix(n.Text, "`") || strings.HasSuffix(n.Text, "`") {
			pad = " "
		}
		return fence + pad + n.Text + pad + fence
	case InlineLink:
		text := m.inlinesAt(n.Children, false)
		title := ""
		if n.Arg != "" {
			title = ` "` + strings.ReplaceAll(n.Arg, `"`, `\"`) + `"`
		}
		return "[" + text + "](" + n.Href + title + ")"
	case InlineImage:
		return "![" + mdEscaper.Replace(n.Text) + "](" + n.Href + ")"
	case InlineMath:
		if n.Field == "display" {
			return "$$" + n.Text + "$$"
		}
		return "$" + n.Text + "$"
	case InlineTab:
		return " "
	case InlineBreak:
		return "\n"
	case InlineBlank, InlineSelect:
		return "______"
	case InlineCheck:
		if c, _ := n.Attrs["checked"].(bool); c {
			return "[x]"
		}
		return "[ ]"
	case InlineField:
		if n.Field == "merge" {
			if m.values != nil {
				val, _ := resolveMergeNode(n, m.values)
				return mdEscapeMergeValue(val, atLineStart)
			}
			return "{{" + n.Arg + "}}"
		}
		return ""
	case InlineFootnoteRef:
		return "[^" + n.Arg + "]"
	case InlineCitation:
		if m.cites != nil {
			if idx, ok := m.cites.Indices[n]; ok && idx < len(m.cites.Result.Citations) {
				rc := m.cites.Result.Citations[idx]
				if rc.IsNote {
					id := "cite-" + strconv.Itoa(rc.NoteNumber)
					m.citeNotes = append(m.citeNotes, mdCiteNote{id: id, text: rc.Text})
					return "[^" + id + "]"
				}
				return rc.Text
			}
		}
		return n.Text
	case InlineSpan:
		if _, del := n.Attrs["del"]; del {
			return ""
		}
		p := n.Attrs
		wrapped := false
		if v, _ := p["sup"].(bool); v {
			wrapped = true
		}
		if v, _ := p["sub"].(bool); v {
			wrapped = true
		}
		if s, ok := p["strike"].(string); ok && s != "" {
			wrapped = true
		}
		if v, _ := p["italic"].(bool); v {
			wrapped = true
		}
		if v, _ := p["bold"].(bool); v {
			wrapped = true
		} else if w, ok := p["weight"].(int); ok && w >= 600 {
			wrapped = true
		}
		text := m.inlinesAt(n.Children, atLineStart && !wrapped)
		if text == "" {
			return ""
		}
		if v, _ := p["sup"].(bool); v {
			text = "^" + text + "^"
		}
		if v, _ := p["sub"].(bool); v {
			text = "~" + text + "~"
		}
		if s, ok := p["strike"].(string); ok && s != "" {
			text = "~~" + text + "~~"
		}
		if v, _ := p["italic"].(bool); v {
			text = "*" + text + "*"
		}
		if v, _ := p["bold"].(bool); v {
			text = "**" + text + "**"
		} else if w, ok := p["weight"].(int); ok && w >= 600 {
			text = "**" + text + "**"
		}
		return text
	}
	return ""
}
