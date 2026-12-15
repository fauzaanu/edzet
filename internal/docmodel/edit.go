package docmodel

import (
	"fmt"
	"strings"
)

// EditOp is one block operation of EditBlocks.
type EditOp struct {
	Op         string         `json:"op"`
	Ref        string         `json:"ref,omitempty"`
	From       string         `json:"from,omitempty"`
	To         string         `json:"to,omitempty"`
	Markdown   string         `json:"markdown,omitempty"`
	Attrs      map[string]any `json:"attrs,omitempty"`
	Match      string         `json:"match,omitempty"`
	Occurrence int            `json:"occurrence,omitempty"`
	Container  string         `json:"container,omitempty"`
	Field      string         `json:"field,omitempty"`
}

// BlockSummary is a compact view of a block for tools.
type BlockSummary struct {
	Ref     string `json:"ref"`
	Kind    string `json:"kind"`
	Depth   int    `json:"depth"`
	Style   string `json:"style,omitempty"`
	ID      string `json:"id,omitempty"`
	Attrs   Props  `json:"attrs,omitempty"`
	Number  string `json:"number,omitempty"`
	Preview string `json:"preview,omitempty"`
	Lines   [2]int `json:"lines"`
}

// Summaries lists every block in document order with its nesting depth.
func Summaries(d *Document) []BlockSummary {
	var out []BlockSummary
	var walk func(blocks []*Block, depth int)
	walk = func(blocks []*Block, depth int) {
		for _, b := range blocks {
			preview := PlainText(b.Inlines)
			switch {
			case b.Literal != "":
				preview = b.Literal
			case b.Image != nil:
				preview = b.Image.Alt
			}
			preview = strings.Join(strings.Fields(preview), " ")
			out = append(out, BlockSummary{Ref: b.Ref, Kind: string(b.Kind), Depth: depth, Style: b.Style, ID: b.ID, Attrs: b.Attrs,
				Number: b.Number, Preview: truncate(preview, 80), Lines: b.Lines})
			walk(b.Children, depth+1)
		}
	}
	walk(d.Blocks, 0)
	for _, id := range noteIDs(d) {
		walk(d.Footnotes[id].Blocks, 1)
	}
	return out
}

type located struct {
	block  *Block
	parent *Block
}

func indexBlocks(d *Document) map[string]located {
	out := map[string]located{}
	var walk func(blocks []*Block, parent *Block)
	walk = func(blocks []*Block, parent *Block) {
		for _, b := range blocks {
			out[b.Ref] = located{b, parent}
			walk(b.Children, b)
		}
	}
	walk(d.Blocks, nil)
	for _, id := range noteIDs(d) {
		walk(d.Footnotes[id].Blocks, nil)
	}
	return out
}

// continuation returns the prefix that continues the line holding offset:
// quote markers and whitespace are kept, list markers become spaces.
func continuation(src string, offset int) string {
	prefix := src[lineStartOf(src, offset):offset]
	var out strings.Builder
	for _, r := range prefix {
		if r == '>' || r == ' ' || r == '\t' {
			out.WriteRune(r)
		} else {
			out.WriteByte(' ')
		}
	}
	return out.String()
}

func withPrefix(md, prefix string) string {
	lines := strings.Split(md, "\n")
	for i := 1; i < len(lines); i++ {
		if lines[i] == "" {
			lines[i] = strings.TrimRight(prefix, " \t")
		} else {
			lines[i] = prefix + lines[i]
		}
	}
	return strings.Join(lines, "\n")
}

func setItem(items []AttrItem, key string, value any) ([]AttrItem, error) {
	var kept []AttrItem
	for _, item := range items {
		if item.Key != key {
			kept = append(kept, item)
		}
	}
	if value == nil {
		return kept, nil
	}
	text, quoted := itemValue(value)
	if text == "" {
		return nil, fmt.Errorf("invalid value for %s", key)
	}
	replaced := false
	for i, item := range items {
		if item.Key == key && !replaced {
			items[i] = AttrItem{Key: key, Value: text, Quoted: quoted && strings.ContainsAny(text, " \t")}
			replaced = true
		}
	}
	if replaced {
		var out []AttrItem
		seen := false
		for _, item := range items {
			if item.Key == key {
				if seen {
					continue
				}
				seen = true
			}
			out = append(out, item)
		}
		return out, nil
	}
	return append(kept, AttrItem{Key: key, Value: text, Quoted: quoted && strings.ContainsAny(text, " \t")}), nil
}

// EditBlocks applies block operations atomically. Every ref is resolved
// against body first (a stale ref fails the whole request), every attribute
// is validated strictly, and edits apply bottom-up. It returns the new body
// and the warnings of the edited document.
func EditBlocks(body string, layout Layout, ops []EditOp) (string, []Warning, error) {
	load()
	if len(ops) == 0 {
		return body, nil, fmt.Errorf("no operations")
	}
	if len(ops) > schema.Limits.Operations {
		return body, nil, fmt.Errorf("at most %d operations per request", schema.Limits.Operations)
	}
	if layout.Dialect != 2 {
		return body, nil, fmt.Errorf("block operations need a dialect-2 document; upgrade it first")
	}
	doc := Parse(body, layout, Options{})
	index := indexBlocks(doc)
	var problems Problems
	fail := func(i int, format string, args ...any) {
		problems = append(problems, Warning{Code: WarnBadValue, Message: fmt.Sprintf("operation %d: ", i+1) + fmt.Sprintf(format, args...)})
	}
	lookup := func(i int, ref string) *located {
		if ref == "" {
			fail(i, "ref is required")
			return nil
		}
		loc, ok := index[ref]
		if !ok {
			fail(i, "block %s does not exist in this version; read the blocks again", ref)
			return nil
		}
		return &loc
	}
	var edits []textEdit
	type span struct{ start, end, op int }
	var spans []span
	add := func(i, start, end int, text string) {
		edits = append(edits, textEdit{start: start, end: end, text: text, order: i})
		if end > start {
			spans = append(spans, span{start, end, i})
		}
	}
	for i, op := range ops {
		switch op.Op {
		case "set_attributes":
			loc := lookup(i, op.Ref)
			if loc == nil {
				continue
			}
			b := loc.block
			if len(op.Attrs) == 0 {
				fail(i, "attrs is required")
				continue
			}
			if b.Kind == KindListItem || b.Kind == KindRow && b.Name == "" || b.Kind == KindCell && b.Name == "" {
				fail(i, "attributes cannot be set on a %s here; set them on the enclosing list or table", b.Kind)
				continue
			}
			var items []AttrItem
			location := strings.TrimSpace(body[b.AttrStart:b.AttrEnd])
			if b.AttrKind == "line" || b.AttrKind == "heading" || (b.AttrKind == "fence" && location != "") {
				items, _ = ParseAttrList(location)
			}
			bad := false
			keys := make([]string, 0, len(op.Attrs))
			for k := range op.Attrs {
				keys = append(keys, k)
			}
			sortStrings(keys)
			for _, k := range keys {
				var err error
				items, err = setItem(items, k, op.Attrs[k])
				if err != nil {
					fail(i, "%v", err)
					bad = true
				}
			}
			if bad {
				continue
			}
			context := contextFor(b, loc.parent)
			if b.Kind == KindParagraph && b.Image != nil {
				context = "image"
			}
			v := &validation{line: b.Lines[0]}
			v.validateItems(items, context)
			if len(v.warnings) > 0 {
				for _, w := range v.warnings {
					fail(i, "%s", w.Message)
				}
				continue
			}
			list := ""
			if len(items) > 0 {
				list = FormatAttrList(items)
			}
			switch b.AttrKind {
			case "line":
				if list == "" {
					end := b.AttrEnd
					if end < len(body) && body[end] == '\n' {
						end++
					}
					add(i, lineStartOf(body, b.AttrStart), end, "")
				} else {
					add(i, b.AttrStart, b.AttrEnd, list)
				}
			case "heading":
				start := b.AttrStart
				if list == "" {
					for start > 0 && (body[start-1] == ' ' || body[start-1] == '\t') {
						start--
					}
				}
				add(i, start, b.AttrEnd, list)
			case "fence":
				add(i, b.AttrStart, b.AttrEnd, list)
			default:
				if list == "" {
					continue
				}
				add(i, b.Start, b.Start, list+"\n"+continuation(body, b.Start))
			}
		case "replace":
			loc := lookup(i, op.Ref)
			if loc == nil {
				continue
			}
			md := strings.TrimRight(op.Markdown, "\n")
			add(i, loc.block.Start, loc.block.End, withPrefix(md, continuation(body, loc.block.Start)))
		case "insert_after":
			loc := lookup(i, op.Ref)
			if loc == nil {
				continue
			}
			md := strings.TrimRight(op.Markdown, "\n")
			if strings.TrimSpace(md) == "" {
				fail(i, "markdown is required")
				continue
			}
			prefix := continuation(body, loc.block.Start)
			add(i, loc.block.End, loc.block.End, "\n"+strings.TrimRight(prefix, " \t")+"\n"+prefix+withPrefix(md, prefix))
		case "insert_before":
			loc := lookup(i, op.Ref)
			if loc == nil {
				continue
			}
			md := strings.TrimRight(op.Markdown, "\n")
			if strings.TrimSpace(md) == "" {
				fail(i, "markdown is required")
				continue
			}
			prefix := continuation(body, loc.block.Start)
			add(i, loc.block.Start, loc.block.Start, withPrefix(md, prefix)+"\n"+strings.TrimRight(prefix, " \t")+"\n"+prefix)
		case "delete":
			loc := lookup(i, op.Ref)
			if loc == nil {
				continue
			}
			start, end := loc.block.Start, loc.block.End
			if lineStartOf(body, start) == start {
				for end < len(body) && body[end] == '\n' {
					end++
					next := strings.IndexByte(body[end:], '\n')
					if next < 0 || strings.TrimSpace(body[end:end+next]) != "" {
						break
					}
				}
			}
			add(i, start, end, "")
		case "format_text":
			loc := lookup(i, op.Ref)
			if loc == nil {
				continue
			}
			b := loc.block
			if op.Match == "" || strings.ContainsAny(op.Match, "\n[]{}") {
				fail(i, "match must be plain text on one line")
				continue
			}
			if len(op.Attrs) == 0 {
				fail(i, "attrs is required")
				continue
			}
			var items []AttrItem
			keys := make([]string, 0, len(op.Attrs))
			for k := range op.Attrs {
				keys = append(keys, k)
			}
			sortStrings(keys)
			for _, k := range keys {
				var err error
				if op.Attrs[k] == nil {
					continue
				}
				items, err = setItem(items, k, op.Attrs[k])
				if err != nil {
					fail(i, "%v", err)
				}
			}
			v := &validation{line: b.Lines[0]}
			v.validateItems(items, "span")
			if len(v.warnings) > 0 {
				for _, w := range v.warnings {
					fail(i, "%s", w.Message)
				}
				continue
			}
			occurrence := op.Occurrence
			if occurrence <= 0 {
				occurrence = 1
			}
			content := body[b.ContentStart:b.ContentEnd]
			at := -1
			from := 0
			for n := 0; n < occurrence; n++ {
				k := strings.Index(content[from:], op.Match)
				if k < 0 {
					at = -1
					break
				}
				at = from + k
				from = at + len(op.Match)
			}
			if at < 0 {
				fail(i, "%q occurs fewer than %d times in block %s", op.Match, occurrence, op.Ref)
				continue
			}
			start := b.ContentStart + at
			add(i, start, start+len(op.Match), "["+op.Match+"]"+FormatAttrList(items))
		case "make_merge_field":
			loc := lookup(i, op.Ref)
			if loc == nil {
				continue
			}
			b := loc.block
			if op.Match == "" || strings.ContainsAny(op.Match, "\n\r[]{}") {
				fail(i, "match must be plain text on one line")
				continue
			}
			fieldName := strings.TrimSpace(op.Field)
			if !ValidMergeFieldName(fieldName) {
				fail(i, "field must be a valid merge field name (1-100 characters, no {, }, |, or newlines)")
				continue
			}
			validated, errs := validateMergeAttrs(op.Attrs)
			if len(errs) > 0 {
				for _, msg := range errs {
					fail(i, "%s", msg)
				}
				continue
			}
			occurrence := op.Occurrence
			if occurrence <= 0 {
				occurrence = 1
			}
			content := body[b.ContentStart:b.ContentEnd]
			at := findPlainMatchOutsideSyntax(content, op.Match, occurrence)
			if at < 0 {
				fail(i, "%q occurs fewer than %d times in block %s", op.Match, occurrence, op.Ref)
				continue
			}
			start := b.ContentStart + at
			add(i, start, start+len(op.Match), FormatMergeToken(fieldName, validated))
		case "wrap":
			from, to := lookup(i, op.From), lookup(i, op.To)
			if from == nil || to == nil {
				continue
			}
			if from.parent != to.parent || from.block.Start > to.block.Start {
				fail(i, "from and to must be sibling blocks in document order")
				continue
			}
			spec, ok := schema.Containers[op.Container]
			if !ok || spec.Leaf || op.Container == "row" || op.Container == "cell" {
				fail(i, "container %q cannot wrap blocks", op.Container)
				continue
			}
			var items []AttrItem
			keys := make([]string, 0, len(op.Attrs))
			for k := range op.Attrs {
				keys = append(keys, k)
			}
			sortStrings(keys)
			for _, k := range keys {
				if op.Attrs[k] == nil {
					continue
				}
				var err error
				items, err = setItem(items, k, op.Attrs[k])
				if err != nil {
					fail(i, "%v", err)
				}
			}
			v := &validation{}
			v.validateItems(items, "container:"+op.Container)
			if len(v.warnings) > 0 {
				for _, w := range v.warnings {
					fail(i, "%s", w.Message)
				}
				continue
			}
			open := ":::" + op.Container
			if len(items) > 0 {
				open += FormatAttrList(items)
			}
			prefix := continuation(body, from.block.Start)
			add(i, from.block.Start, from.block.Start, open+"\n"+prefix)
			add(i, to.block.End, to.block.End, "\n"+prefix+":::")
		default:
			fail(i, "unknown operation %q", op.Op)
		}
	}
	for a := 0; a < len(spans); a++ {
		for b := a + 1; b < len(spans); b++ {
			if spans[a].start < spans[b].end && spans[b].start < spans[a].end {
				problems = append(problems, Warning{Code: WarnBadValue, Message: fmt.Sprintf("operations %d and %d change the same text", spans[a].op+1, spans[b].op+1)})
			}
		}
	}
	if len(problems) > 0 {
		return body, nil, problems
	}
	out := applyEdits(body, edits)
	result := Parse(out, layout, Options{})
	return out, result.Warnings, nil
}

// findPlainMatchOutsideSyntax returns the byte offset of the 1-based
// occurrence-th match of needle in s, skipping existing {{...}} merge tokens
// (quote-aware), inline code spans (`...`), and {...} attribute lists/fields.
func findPlainMatchOutsideSyntax(s, needle string, occurrence int) int {
	if needle == "" || occurrence <= 0 {
		return -1
	}
	seen := 0
	for i := 0; i < len(s); {
		if s[i] == '\\' && i+1 < len(s) {
			if s[i+1] == '\\' || s[i+1] == '`' {
				i += 2
				continue
			}
			if i+2 < len(s) && s[i+1] == '{' && s[i+2] == '{' {
				i += 3
				continue
			}
		}
		if s[i] == '{' && i+1 < len(s) && s[i+1] == '{' {
			if end := mergeTokenEnd(s, i); end > i {
				i = end
				continue
			}
		}
		if s[i] == '`' {
			if _, _, end := codeSpanEnd(s, i); end > i {
				i = end
				continue
			}
		}
		if s[i] == '{' {
			if end := braceAttrEnd(s, i); end > i {
				i = end
				continue
			}
		}
		if strings.HasPrefix(s[i:], needle) {
			seen++
			if seen == occurrence {
				return i
			}
			i += len(needle)
			continue
		}
		i++
	}
	return -1
}

// braceAttrEnd returns the byte offset just past a single-line quote-aware
// {...} attribute list or field token starting at s[i] == '{', or -1 if none.
func braceAttrEnd(s string, i int) int {
	if i >= len(s) || s[i] != '{' {
		return -1
	}
	quoted := false
	for j := i + 1; j < len(s); {
		c := s[j]
		if c == '\n' || c == '\r' {
			return -1
		}
		if quoted {
			if c == '\\' {
				if j+1 >= len(s) || s[j+1] == '\n' || s[j+1] == '\r' {
					return -1
				}
				j += 2
				continue
			}
			if c == '"' {
				quoted = false
			}
			j++
			continue
		}
		switch c {
		case '"':
			quoted = true
			j++
		case '{':
			return -1
		case '}':
			return j + 1
		default:
			j++
		}
	}
	return -1
}
