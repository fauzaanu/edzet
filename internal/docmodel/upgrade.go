package docmodel

import (
	"sort"
	"strings"
)

// Change describes one edit made by Upgrade.
type Change struct {
	Line    int    `json:"line"`
	Kind    string `json:"kind"` // fence, escape, trim
	Message string `json:"message"`
}

type textEdit struct {
	start, end int
	text       string
	order      int
}

func applyEdits(src string, edits []textEdit) string {
	sort.SliceStable(edits, func(i, j int) bool {
		if edits[i].start != edits[j].start {
			return edits[i].start > edits[j].start
		}
		return edits[i].order > edits[j].order
	})
	out := src
	for _, e := range edits {
		out = out[:e.start] + e.text + out[e.end:]
	}
	return out
}

func lineStartOf(src string, offset int) int {
	return strings.LastIndexByte(src[:offset], '\n') + 1
}

func lineNumber(src string, offset int) int {
	return strings.Count(src[:offset], "\n") + 1
}

// Upgrade converts a dialect-1 body to dialect 2 without changing its
// rendered text: indented code blocks become fenced, lines that would now
// parse as directives or attribute lines are escaped, inline text that would
// now parse as spans, fields, math or footnote references is escaped, and
// paragraph whitespace that dialect 1 dropped is removed.
func Upgrade(body string) (string, []Change) {
	doc := Parse(body, Layout{Dialect: 1}, Options{Dialect: 1})
	var edits []textEdit
	var changes []Change
	order := 0
	add := func(e textEdit, c Change) {
		order++
		e.order = order
		edits = append(edits, e)
		changes = append(changes, c)
	}
	var walk func(blocks []*Block)
	walk = func(blocks []*Block) {
		for _, b := range blocks {
			switch {
			case b.Kind == KindCode && b.AttrKind == "indented":
				first := lineStartOf(body, b.Start)
				prefixLen := b.Start - first
				var lines []string
				prefix := body[first:b.Start]
				for _, raw := range strings.Split(body[first:b.End], "\n") {
					raw = strings.TrimSuffix(raw, "\r")
					content := raw
					p := prefix
					if len(raw) >= prefixLen {
						p, content = raw[:prefixLen], raw[prefixLen:]
					} else {
						content = ""
						p = raw
					}
					stripped := stripCols(srcLine{text: content}, 4).text
					lines = append(lines, p+stripped)
				}
				fenceText := "```"
				for strings.Contains(b.Literal, fenceText) {
					fenceText += "`"
				}
				replacement := fenceText + "\n" + strings.Join(lines, "\n") + "\n" + prefix + fenceText
				add(textEdit{start: b.Start, end: b.End, text: replacement}, Change{Line: b.Lines[0], Kind: "fence", Message: "indented code block became a fenced code block"})
			case b.Kind == KindParagraph || b.Kind == KindHeading:
				// Setext heading lines behave like paragraph lines; an ATX
				// heading's content never starts a line.
				lines := b.Kind == KindParagraph || len(b.segments) > 0 && !strings.HasPrefix(strings.TrimLeft(body[lineStartOf(body, b.segments[0][0]):b.segments[0][0]+min(1, b.segments[0][1]-b.segments[0][0])], " \t>"), "#")
				for _, seg := range b.segments {
					escapeSegment(body, seg, lines, lines, add)
				}
			case b.Kind == KindTable:
				for _, row := range b.Children {
					escapeSegment(body, [2]int{row.Start, row.End}, false, true, add)
				}
			}
			walk(b.Children)
		}
	}
	walk(doc.Blocks)
	if len(edits) == 0 {
		return body, nil
	}
	return applyEdits(body, edits), changes
}

func escapeSegment(body string, seg [2]int, paragraph, lineLevel bool, add func(textEdit, Change)) {
	text := body[seg[0]:seg[1]]
	line := lineNumber(body, seg[0])
	start := 0
	if paragraph {
		trimmed := strings.TrimLeft(text, " \t")
		if lead := len(text) - len(trimmed); lead > 0 {
			add(textEdit{start: seg[0], end: seg[0] + lead}, Change{Line: line, Kind: "trim", Message: "leading whitespace that dialect 1 ignored was removed"})
			start = lead
		}
		if tail := strings.TrimRight(text, " \t"); len(tail) < len(text) && len(tail) >= start {
			if strings.ContainsRune(text[len(tail):], '\t') {
				add(textEdit{start: seg[0] + len(tail), end: seg[1]}, Change{Line: line, Kind: "trim", Message: "trailing tab that dialect 1 ignored was removed"})
			}
		}
	}
	if lineLevel {
		rest := text[start:]
		if containerOpenPat.MatchString(rest) || containerClosePat.MatchString(rest) || isMathFence(rest) || footnoteDefPat.MatchString(rest) {
			add(textEdit{start: seg[0] + start, end: seg[0] + start, text: `\`}, Change{Line: line, Kind: "escape", Message: "line would now start a directive"})
			start++
		} else if _, ok := attrLine(rest); ok {
			add(textEdit{start: seg[0] + start, end: seg[0] + start, text: `\`}, Change{Line: line, Kind: "escape", Message: "line would now be an attribute line"})
			start++
		}
	}
	for i := start; i < len(text); i++ {
		c := text[i]
		switch c {
		case '\\':
			i++
		case '`':
			_, _, end := codeSpanEnd(text, i)
			i = end - 1
		case '<':
			if m := autolinkPat.FindString(text[i:]); m != "" {
				i += len(m) - 1
			}
		case ']':
			if i+1 < len(text) && text[i+1] == '(' {
				if _, _, end, ok := destination(text, i+1); ok {
					i = end - 1
				}
			}
		case '$':
			if i+1 < len(text) && !isSpaceByte(text[i+1]) {
				add(textEdit{start: seg[0] + i, end: seg[0] + i, text: `\`}, Change{Line: line, Kind: "escape", Message: "$ would now start math"})
			}
		case '{':
			escape := false
			rest := text[i:]
			if strings.HasPrefix(rest, "{{") {
				if node, _, _ := parseMergeToken(text, i, line); node != nil {
					escape = true
				}
			} else if fieldTokenPat.MatchString(rest) || blankTokenPat.MatchString(rest) || selectTokenPat.MatchString(rest) || pagerefPat.MatchString(rest) {
				escape = true
			} else if end := attrListEnd(text, i); end > 0 {
				if _, ok := ParseAttrList(text[i:end]); ok {
					escape = true
				}
			}
			if escape {
				add(textEdit{start: seg[0] + i, end: seg[0] + i, text: `\`}, Change{Line: line, Kind: "escape", Message: "{ would now start a field or attribute list"})
			}
		case '[':
			if footnoteRefPat.MatchString(text[i:]) {
				add(textEdit{start: seg[0] + i, end: seg[0] + i, text: `\`}, Change{Line: line, Kind: "escape", Message: "[^ would now be a footnote reference"})
			}
		case '\t':
		}
	}
}

// RenderedText returns the visible text of a document, block by block. It is
// what Upgrade preserves.
func RenderedText(d *Document) string {
	var out []string
	var walk func(blocks []*Block)
	walk = func(blocks []*Block) {
		for _, b := range blocks {
			switch {
			case b.Kind == KindCode || b.Kind == KindMath:
				out = append(out, b.Literal)
			case b.Image != nil:
				out = append(out, b.Image.Alt)
			case len(b.Inlines) > 0:
				out = append(out, PlainText(b.Inlines))
			}
			walk(b.Children)
		}
	}
	walk(d.Blocks)
	return strings.Join(out, "\n")
}
