package export

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"strings"

	"github.com/yuin/goldmark/ast"
	gfm "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/util"
)

type wordMarkdown struct {
	vaultMedia bool
	docRTL     bool
	typography Typography
	out        *bytes.Buffer
	source     []byte
	lists      []wordList
	links      []string
}

type wordList struct {
	ordered bool
	start   int
	depth   int
}

type wordBlockStyle struct {
	wordRunStyle
	docRTL     bool
	quoteDepth int
	listDepth  int
	numberID   int
	rule       bool
	alignment  string
}

type wordRunStyle struct {
	heading            int
	bold, italic       bool
	strike, code, link bool
	highlight          bool
	typography         Typography
}

func (w *wordMarkdown) write(body string) {
	w.source = []byte(body)
	w.blocks(parseMarkdown(w.source), wordBlockStyle{
		wordRunStyle: wordRunStyle{typography: w.typography},
		docRTL:       w.docRTL,
	})
}

func (w *wordMarkdown) blocks(parent ast.Node, style wordBlockStyle) {
	for node := parent.FirstChild(); node != nil; node = node.NextSibling() {
		w.block(node, style)
		// Only the first paragraph of a list item carries a marker.
		style.numberID = 0
	}
}

func (w *wordMarkdown) block(node ast.Node, style wordBlockStyle) {
	switch node := node.(type) {
	case *ast.Heading:
		style.heading = node.Level
		w.paragraph(node, style)
	case *ast.Paragraph, *ast.TextBlock:
		w.paragraph(node, style)
	case *ast.Blockquote:
		style.quoteDepth++
		w.blocks(node, style)
	case *ast.List:
		w.list(node, style)
	case *ast.ThematicBreak:
		style.rule = true
		w.paragraph(nil, style)
	case *ast.FencedCodeBlock, *ast.CodeBlock:
		style.code = true
		startWordParagraph(w.out, style)
		code := strings.TrimSuffix(string(node.Lines().Value(w.source)), "\n")
		for index, line := range strings.Split(code, "\n") {
			if index > 0 {
				w.out.WriteString(wordBreak)
			}
			wordRun(w.out, line, style.wordRunStyle, false)
		}
		w.out.WriteString(`</w:p>`)
	case *ast.HTMLBlock:
		startWordParagraph(w.out, style)
		writeWordLines(w.out, strings.TrimSuffix(string(node.Text(w.source)), "\n"), style.wordRunStyle, w.docRTL)
		w.out.WriteString(`</w:p>`)
	case *gfm.Table:
		if style.numberID != 0 {
			w.paragraph(nil, style)
		}
		w.table(node, style)
	}
}

func (w *wordMarkdown) paragraph(node ast.Node, style wordBlockStyle) {
	if node != nil && !w.listsOrdered(style.numberID) {
		if _, task := node.FirstChild().(*gfm.TaskCheckBox); task {
			style.numberID = 0
		}
	}
	startWordParagraph(w.out, style)
	if node != nil {
		w.inlines(node, style.wordRunStyle)
	}
	w.out.WriteString(`</w:p>`)
}

func (w *wordMarkdown) listsOrdered(id int) bool {
	return id > 0 && w.lists[id-1].ordered
}

func (w *wordMarkdown) list(list *ast.List, style wordBlockStyle) {
	if style.numberID != 0 {
		w.paragraph(nil, style)
	}
	style.listDepth++
	w.lists = append(w.lists, wordList{ordered: list.IsOrdered(), start: list.Start, depth: style.listDepth})
	style.numberID = len(w.lists)
	for item := list.FirstChild(); item != nil; item = item.NextSibling() {
		if item.FirstChild() == nil {
			w.paragraph(nil, style)
		} else {
			w.blocks(item, style)
		}
	}
}

func (w *wordMarkdown) table(table *gfm.Table, style wordBlockStyle) {
	w.out.WriteString(`<w:tbl><w:tblPr>`)
	if w.docRTL {
		w.out.WriteString(`<w:bidiVisual/>`)
	}
	w.out.WriteString(`<w:tblW w:w="0" w:type="auto"/><w:tblBorders>`)
	for _, side := range []string{"top", "left", "bottom", "right", "insideH", "insideV"} {
		fmt.Fprintf(w.out, `<w:%s w:val="single" w:sz="4" w:color="CCCCCC"/>`, side)
	}
	w.out.WriteString(`</w:tblBorders></w:tblPr><w:tblGrid>`)
	width := 10000 / max(len(table.Alignments), 1)
	for range table.Alignments {
		fmt.Fprintf(w.out, `<w:gridCol w:w="%d"/>`, width)
	}
	w.out.WriteString(`</w:tblGrid>`)
	for row := table.FirstChild(); row != nil; row = row.NextSibling() {
		style.bold = row.Kind() == gfm.KindTableHeader
		style.numberID = 0
		w.out.WriteString(`<w:tr>`)
		if style.bold {
			w.out.WriteString(`<w:trPr><w:tblHeader/></w:trPr>`)
		}
		for cell := row.FirstChild(); cell != nil; cell = cell.NextSibling() {
			style.alignment = cell.(*gfm.TableCell).Alignment.String()
			w.out.WriteString(`<w:tc>`)
			w.paragraph(cell, style)
			w.out.WriteString(`</w:tc>`)
		}
		w.out.WriteString(`</w:tr>`)
	}
	w.out.WriteString(`</w:tbl>`)
}

func (w *wordMarkdown) inlines(parent ast.Node, style wordRunStyle) {
	for child := parent.FirstChild(); child != nil; child = child.NextSibling() {
		w.inline(child, style)
	}
}

func (w *wordMarkdown) inline(node ast.Node, style wordRunStyle) {
	switch node := node.(type) {
	case *ast.Text:
		value := node.Value(w.source)
		if !node.IsRaw() {
			value = util.ResolveEntityNames(util.ResolveNumericReferences(util.UnescapePunctuations(value)))
		}
		writeWordRuns(w.out, string(value), style, w.docRTL)
		if node.HardLineBreak() || node.SoftLineBreak() {
			w.out.WriteString(wordBreak)
		}
	case *ast.String:
		writeWordRuns(w.out, string(node.Value), style, w.docRTL)
	case *ast.RawHTML:
		writeWordRuns(w.out, string(node.Text(w.source)), style, w.docRTL)
	case *ast.Emphasis:
		style.bold = style.bold || node.Level == 2
		style.italic = style.italic || node.Level == 1
		w.inlines(node, style)
	case *gfm.Strikethrough:
		style.strike = true
		w.inlines(node, style)
	case *markdownHighlight:
		style.highlight = true
		w.inlines(node, style)
	case *ast.CodeSpan:
		style.code = true
		for child := node.FirstChild(); child != nil; child = child.NextSibling() {
			code := string(child.(*ast.Text).Value(w.source))
			if strings.HasSuffix(code, "\n") {
				code = strings.TrimSuffix(code, "\n") + " "
			}
			wordRun(w.out, code, style, false)
		}
	case *gfm.TaskCheckBox:
		marker := "☐ "
		if node.IsChecked {
			marker = "☑ "
		}
		wordRun(w.out, marker, style, false)
	case *ast.Image:
		label := string(node.Text(w.source))
		if w.vaultMedia {
			if name, _ := markdownMedia(node.Destination); name != "" {
				label = mediaCaption(name, label)
			}
		}
		writeWordRuns(w.out, label, style, w.docRTL)
	case *ast.Link:
		style.link = w.startLink(safeLink(node.Destination, true))
		w.inlines(node, style)
		if style.link {
			w.out.WriteString(`</w:hyperlink>`)
		}
	case *ast.AutoLink:
		style.link = w.startLink(autolinkURL(node, w.source))
		writeWordRuns(w.out, string(node.Label(w.source)), style, w.docRTL)
		if style.link {
			w.out.WriteString(`</w:hyperlink>`)
		}
	default:
		w.inlines(node, style)
	}
}

func (w *wordMarkdown) startLink(url string) bool {
	if url == "" {
		return false
	}
	w.links = append(w.links, url)
	fmt.Fprintf(w.out, `<w:hyperlink r:id="link%d">`, len(w.links))
	return true
}

func (w *wordMarkdown) relationships() string {
	var out strings.Builder
	out.WriteString(`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`)
	if len(w.lists) > 0 {
		fmt.Fprintf(&out, `<Relationship Id="numbering" Type="%s/numbering" Target="numbering.xml"/>`, relationshipNS)
	}
	for index, url := range w.links {
		fmt.Fprintf(&out, `<Relationship Id="link%d" Type="%s/hyperlink" TargetMode="External" Target="`, index+1, relationshipNS)
		_ = xml.EscapeText(&out, []byte(url))
		out.WriteString(`"/>`)
	}
	out.WriteString(`</Relationships>`)
	return out.String()
}

func (w *wordMarkdown) numbering() string {
	var out strings.Builder
	fmt.Fprintf(&out, `<w:numbering xmlns:w="%s">`, wordNS)
	align, side := "left", "left"
	if w.docRTL {
		align, side = "right", "right"
	}
	// Each list has its own sequence, including nested lists and non-1 starts.
	for index, list := range w.lists {
		format, label, start := "bullet", "•", 1
		if list.ordered {
			format, label, start = "decimal", "%1.", list.start
		}
		fmt.Fprintf(&out, `<w:abstractNum w:abstractNumId="%d"><w:multiLevelType w:val="singleLevel"/><w:lvl w:ilvl="0"><w:start w:val="%d"/><w:numFmt w:val="%s"/><w:suff w:val="space"/><w:lvlText w:val="%s"/><w:lvlJc w:val="%s"/><w:pPr><w:ind w:%s="%d" w:hanging="240"/></w:pPr></w:lvl></w:abstractNum>`,
			index, start, format, label, align, side, 360*list.depth)
	}
	for index := range w.lists {
		fmt.Fprintf(&out, `<w:num w:numId="%d"><w:abstractNumId w:val="%d"/></w:num>`, index+1, index)
	}
	out.WriteString(`</w:numbering>`)
	return out.String()
}
