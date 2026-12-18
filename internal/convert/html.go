package convert

import (
	"bytes"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"edzet/internal/vault"
	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
)

var markdownEscapes = strings.NewReplacer(
	"\\", "\\\\", "*", "\\*", "_", "\\_", "~", "\\~", "=", "\\=", "`", "\\`",
	"[", "\\[", "]", "\\]", "<", "&lt;", ">", "&gt;", "&", "&amp;",
	"#", "\\#", "!", "\\!", "|", "\\|",
)

func htmlMarkdown(data []byte) (string, error) {
	return new(htmlRenderer).render(data, false)
}

func htmlDocument(data []byte, save AssetSaver) (Result, error) {
	r := htmlRenderer{save: save}
	body, err := r.render(data, true)
	if err != nil || !r.rich {
		return Result{Body: body}, err
	}
	f := vault.File{Body: body}
	if err := f.Set(vault.LayoutKey, map[string]int{"dialect": 2}); err != nil {
		return Result{}, err
	}
	if r.title != "" {
		if err := f.Set("title", r.title); err != nil {
			return Result{}, err
		}
	}
	return Result{File: f, Scripts: &r.counts}, nil
}

func (r *htmlRenderer) render(data []byte, allowRich bool) (string, error) {
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		reader, err := charset.NewReader(bytes.NewReader(data), "")
		if err != nil {
			return "", err
		}
		data, err = io.ReadAll(io.LimitReader(reader, MaxSourceBytes+1))
		if err != nil {
			return "", err
		}
		if len(data) > MaxSourceBytes {
			return "", fmt.Errorf("decoded HTML exceeds 16 MiB")
		}
	}
	root, err := html.Parse(bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	nodes := 0
	var check func(*html.Node, int) bool
	check = func(n *html.Node, depth int) bool {
		nodes++
		if allowRich && n.Type == html.ElementNode {
			switch n.Data {
			case "img":
				src := attribute(n, "src")
				r.rich = r.rich || r.save != nil && len(src) >= 11 && strings.EqualFold(src[:11], "data:image/")
			case "p", "b", "strong", "span", "i", "em":
				r.rich = r.rich || attribute(n, "dir") != "" || attribute(n, "style") != ""
			}
		}
		if nodes > maxMarkupNodes || depth > maxMarkupDepth {
			return false
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			if !check(child, depth+1) {
				return false
			}
		}
		return true
	}
	if !check(root, 0) {
		return "", fmt.Errorf("HTML document is too complex")
	}
	r.work = MaxSourceBytes * 4
	result := r.children(root)
	if r.err != nil {
		return "", r.err
	}
	if r.work < 0 {
		return "", fmt.Errorf("converted HTML document is too complex")
	}
	return strings.TrimSpace(result) + "\n", nil
}

func attribute(n *html.Node, key string) string {
	for _, attr := range n.Attr {
		if attr.Key == key && attr.Namespace == "" {
			return attr.Val
		}
	}
	return ""
}

func discardTag(tag string) bool {
	switch tag {
	case "head", "script", "style", "noscript", "iframe", "template":
		return true
	}
	return false
}

func plainHTML(n *html.Node) string {
	var out strings.Builder
	var visit func(*html.Node)
	visit = func(node *html.Node) {
		if discardTag(node.Data) && node.Type == html.ElementNode {
			return
		}
		if node.Type == html.TextNode {
			out.WriteString(node.Data)
		} else if node.Type == html.ElementNode && node.Data == "br" {
			out.WriteByte('\n')
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
	}
	visit(n)
	return out.String()
}

type htmlRenderer struct {
	work   int
	save   AssetSaver
	saved  map[[32]byte]string
	rich   bool
	counts vault.ScriptCounts
	title  string
	err    error
}

func (r *htmlRenderer) children(n *html.Node) string {
	var out, figures strings.Builder
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if r.err != nil {
			return ""
		}
		value := r.node(child)
		r.work -= len(value)
		if r.work < 0 || out.Len()+figures.Len()+len(value) > MaxSourceBytes {
			r.work = -1
			return ""
		}
		if r.rich && n.Data == "p" && child.Data == "img" && strings.HasPrefix(value, "\n\n") {
			figures.WriteString(value)
		} else {
			out.WriteString(value)
		}
	}
	if r.rich && n.Data == "p" {
		return htmlParagraph(n, figures.String(), out.String())
	}
	return out.String()
}

func (r *htmlRenderer) node(n *html.Node) string {
	switch n.Type {
	case html.TextNode:
		var previousSpace bool
		value := strings.Map(func(r rune) rune {
			if strings.ContainsRune(" \t\n\r\f", r) {
				if previousSpace {
					return -1
				}
				previousSpace = true
				return ' '
			}
			previousSpace = false
			return r
		}, n.Data)
		if r.rich {
			r.counts.Add(value)
			return richText(value)
		}
		return escapeMarkdown(value)
	case html.DocumentNode:
		return r.children(n)
	case html.ElementNode:
		if discardTag(n.Data) || n.Namespace != "" {
			return ""
		}
	default:
		return ""
	}

	switch n.Data {
	case "pre":
		code := strings.TrimSuffix(plainHTML(n), "\n")
		fence := strings.Repeat("`", max(3, longestTicks(code)+1))
		return block(fence + "\n" + code + "\n" + fence)
	case "code", "kbd", "samp":
		code := strings.ReplaceAll(plainHTML(n), "\n", " ")
		fence := strings.Repeat("`", longestTicks(code)+1)
		if strings.Trim(code, " ") != "" && (strings.HasPrefix(code, " ") || strings.HasSuffix(code, " ") || strings.HasPrefix(code, "`") || strings.HasSuffix(code, "`")) {
			code = " " + code + " "
		}
		return fence + code + fence
	case "ul", "ol":
		return r.list(n)
	case "table":
		return r.table(n)
	case "hr":
		return block("---")
	case "br":
		return "  \n"
	case "img":
		if r.rich {
			if r.save == nil {
				return richText(attribute(n, "alt"))
			}
			return r.image(n)
		}
		return escapeMarkdown(attribute(n, "alt"))
	}

	value := r.children(n)
	if r.rich {
		switch n.Data {
		case "span", "b", "strong", "i", "em":
			value = htmlRun(n, value)
		}
	}
	switch n.Data {
	case "h1", "h2", "h3", "h4", "h5", "h6":
		if r.rich && n.Data == "h1" && r.title == "" && len(value) <= 4096 {
			r.title = strings.Join(strings.Fields(plainHTML(n)), " ")
		}
		return block(strings.Repeat("#", int(n.Data[1]-'0')) + " " + strings.Join(strings.Fields(value), " "))
	case "p", "div", "section", "article", "header", "footer", "main", "aside", "figure", "figcaption", "address":
		if r.rich && n.Data == "p" {
			return value
		}
		return block(strings.TrimSpace(value))
	case "b", "strong":
		return wrap(value, "**")
	case "i", "em":
		return wrap(value, "*")
	case "s", "del", "strike":
		return wrap(value, "~~")
	case "mark":
		return wrap(value, "==")
	case "span":
		// textutil emits inline CSS for some rich-text run properties.
		return htmlSpan(value, attribute(n, "style"))
	case "blockquote":
		return block(prefixLines(strings.TrimSpace(value), "> "))
	case "a":
		return markdownLink(value, attribute(n, "href"))
	default:
		return value
	}
}

func htmlSpan(value, style string) string {
	var bold, italic, strike bool
	for declaration := range strings.SplitSeq(strings.ToLower(style), ";") {
		name, setting, _ := strings.Cut(declaration, ":")
		name, setting = strings.TrimSpace(name), strings.TrimSpace(setting)
		switch {
		case name == "font-weight" && (setting == "bold" || setting == "700"):
			bold = true
		case name == "font-style" && setting == "italic":
			italic = true
		case name == "text-decoration" && strings.Contains(setting, "line-through"):
			strike = true
		}
	}
	if bold {
		value = wrap(value, "**")
	}
	if italic {
		value = wrap(value, "*")
	}
	if strike {
		value = wrap(value, "~~")
	}
	return value
}

func escapeMarkdown(value string) string {
	value = markdownEscapes.Replace(value)
	// In plain prose, prevent an ordered marker, thematic break, block marker
	// or Setext underline from being interpreted as document structure.
	if trimmed := strings.TrimLeft(value, " \t"); trimmed != "" {
		offset := len(value) - len(trimmed)
		if trimmed[0] == '-' || trimmed[0] == '+' {
			value = value[:offset] + "\\" + trimmed
		} else {
			digits := strings.TrimLeft(trimmed, "0123456789")
			if len(digits) < len(trimmed) && len(digits) > 1 && (digits[0] == '.' || digits[0] == ')') && digits[1] == ' ' {
				at := len(value) - len(digits)
				value = value[:at] + "\\" + value[at:]
			}
		}
	}
	return value
}

func longestTicks(value string) int {
	longest, count := 0, 0
	for _, r := range value {
		if r == '`' {
			count++
			longest = max(longest, count)
		} else {
			count = 0
		}
	}
	return longest
}

func wrap(value, marker string) string {
	start := strings.TrimLeftFunc(value, unicode.IsSpace)
	center := strings.TrimRightFunc(start, unicode.IsSpace)
	if center == "" {
		return value
	}
	return value[:len(value)-len(start)] + marker + center + marker + start[len(center):]
}

func block(value string) string {
	if value == "" {
		return ""
	}
	return "\n\n" + value + "\n\n"
}

func prefixLines(value, prefix string) string {
	return prefix + strings.ReplaceAll(value, "\n", "\n"+prefix)
}

func markdownLink(label, destination string) string {
	label = strings.TrimSpace(label)
	link, err := url.Parse(strings.TrimSpace(destination))
	if err != nil || label == "" || strings.ContainsAny(destination, "\\<>\r\n\t") {
		return label
	}
	switch strings.ToLower(link.Scheme) {
	case "http", "https":
		if link.Hostname() == "" {
			return label
		}
	case "mailto":
		if link.Opaque == "" {
			return label
		}
	default:
		return label
	}
	return "[" + label + "](<" + strings.ReplaceAll(link.String(), " ", "%20") + ">)"
}

func listLine(value, marker string) string {
	value = strings.TrimSpace(value)
	first, rest, multiline := strings.Cut(value, "\n")
	if multiline {
		return marker + first + "\n" + prefixLines(rest, strings.Repeat(" ", len(marker)))
	}
	return marker + first
}

func (r *htmlRenderer) list(n *html.Node) string {
	var out strings.Builder
	index, err := strconv.Atoi(attribute(n, "start"))
	if err != nil || index < 0 || index > 999_999_999 {
		index = 1
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if child.Type != html.ElementNode || child.Data != "li" {
			continue
		}
		marker := "- "
		if n.Data == "ol" {
			if explicit, err := strconv.Atoi(attribute(child, "value")); err == nil && explicit >= 0 && explicit <= 999_999_999 {
				index = explicit
			}
			marker = strconv.Itoa(index) + ". "
			index = min(index+1, 999_999_999)
		}
		if out.Len() != 0 {
			out.WriteByte('\n')
		}
		out.WriteString(listLine(r.children(child), marker))
	}
	return block(out.String())
}

func (r *htmlRenderer) table(n *html.Node) string {
	var rows [][]string
	var visit func(*html.Node)
	visit = func(parent *html.Node) {
		for child := parent.FirstChild; child != nil; child = child.NextSibling {
			switch child.Data {
			case "thead", "tbody", "tfoot":
				visit(child)
			case "tr":
				var row []string
				for cell := child.FirstChild; cell != nil; cell = cell.NextSibling {
					if cell.Type == html.ElementNode && (cell.Data == "td" || cell.Data == "th") {
						row = append(row, r.children(cell))
					}
				}
				rows = append(rows, row)
			}
		}
	}
	visit(n)
	return markdownTable(rows)
}

func markdownTable(rows [][]string) string {
	width := 0
	for _, row := range rows {
		width = max(width, len(row))
	}
	if width == 0 {
		return ""
	}
	var out strings.Builder
	for i, row := range rows {
		out.WriteString("|")
		for _, cell := range row {
			value := strings.TrimSpace(cell)
			value = strings.ReplaceAll(value, "\n", "<br>")
			out.WriteString(" " + tableCell(value) + " |")
		}
		if i == 0 {
			out.WriteString(strings.Repeat("   |", width-len(row)))
		}
		out.WriteByte('\n')
		if i == 0 {
			out.WriteString("|" + strings.Repeat(" --- |", width) + "\n")
		}
	}
	return block(strings.TrimSuffix(out.String(), "\n"))
}

func tableCell(value string) string {
	if !strings.Contains(value, "|") {
		return value
	}
	var result strings.Builder
	escaped := false
	for _, r := range value {
		if r == '|' && !escaped {
			result.WriteByte('\\')
		}
		result.WriteRune(r)
		escaped = r == '\\' && !escaped
	}
	return result.String()
}
