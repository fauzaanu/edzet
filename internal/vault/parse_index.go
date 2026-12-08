package vault

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"edzet/internal/model"
)

// IndexedTask is one Markdown task list item of a body.
type IndexedTask struct {
	Line    int // 1-based
	Offset  int // of the checkbox bracket, in UTF-16 code units
	Checked bool
	Text    string
}

// BodyIndex is what ParseIndex finds in one Markdown body.
type BodyIndex struct {
	Links    []model.WikiLink
	Tags     []string // without the leading #, lowercased, in first-seen order
	Tasks    []IndexedTask
	Headings []model.DocumentHeading
}

// ParseIndex scans a Markdown body once for [[wikilinks]], #tags, task list
// items and ATX headings. Fenced code blocks and inline code spans are
// skipped. Offsets count UTF-16 code units, as JavaScript strings index, and
// lines are 1-based. Any script works: a tag is a run of letters, marks and
// digits, so Thaana consonants keep their vowel signs.
func ParseIndex(body string) BodyIndex {
	var out BodyIndex
	seenTags := map[string]bool{}
	var fence byte // the fence character while inside a fenced block
	fenceLen := 0
	offset := 0 // UTF-16 offset of the current line
	for number := 1; len(body) > 0 || number == 1; number++ {
		line, rest, more := strings.Cut(body, "\n")
		body = rest
		text := strings.TrimSuffix(line, "\r")
		lineOffset := offset
		offset += utf16Len(line) + 1

		if char, count, info := fenceMarker(text); count > 0 {
			if fence == 0 {
				// A backtick fence cannot carry backticks in its info string.
				if char != '`' || !strings.Contains(info, "`") {
					fence, fenceLen = char, count
					goto next
				}
			} else if char == fence && count >= fenceLen && strings.TrimSpace(info) == "" {
				fence = 0
				goto next
			}
		}
		if fence != 0 {
			goto next
		}
		{
			masked := maskInlineCode(text)
			if heading, ok := parseHeading(text); ok {
				heading.Line, heading.Offset = number, lineOffset+utf16Len(text[:indentOf(text)])
				out.Headings = append(out.Headings, heading)
			}
			if task, ok := parseTask(text); ok {
				task.Line = number
				task.Offset += lineOffset
				out.Tasks = append(out.Tasks, task)
			}
			masked = scanLinks(masked, number, lineOffset, &out.Links)
			for _, tag := range scanTags(masked) {
				if key := strings.ToLower(tag); !seenTags[key] {
					seenTags[key] = true
					out.Tags = append(out.Tags, key)
				}
			}
		}
	next:
		if !more {
			break
		}
	}
	return out
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// indentOf returns the length of the leading spaces and tabs.
func indentOf(s string) int {
	return len(s) - len(strings.TrimLeft(s, " \t"))
}

// fenceMarker reports a code fence line: its character, run length and the
// text after the run. count is 0 for any other line.
func fenceMarker(line string) (char byte, count int, info string) {
	indent := indentOf(line)
	if indent > 3 || strings.Contains(line[:indent], "\t") {
		return 0, 0, ""
	}
	rest := line[indent:]
	if rest == "" || (rest[0] != '`' && rest[0] != '~') {
		return 0, 0, ""
	}
	char = rest[0]
	for count < len(rest) && rest[count] == char {
		count++
	}
	if count < 3 {
		return 0, 0, ""
	}
	return char, count, rest[count:]
}

// maskInlineCode blanks every inline code span of a line with spaces, keeping
// byte positions. A span opens with a backtick run and closes with the next
// run of the same length on the line.
func maskInlineCode(line string) string {
	if !strings.Contains(line, "`") {
		return line
	}
	out := []byte(line)
	for i := 0; i < len(line); {
		if line[i] != '`' {
			i++
			continue
		}
		open := i
		for i < len(line) && line[i] == '`' {
			i++
		}
		width := i - open
		closing := -1
		for j := i; j < len(line); {
			if line[j] != '`' {
				j++
				continue
			}
			start := j
			for j < len(line) && line[j] == '`' {
				j++
			}
			if j-start == width {
				closing = j
				break
			}
		}
		if closing < 0 {
			continue
		}
		for k := open; k < closing; k++ {
			out[k] = ' '
		}
		i = closing
	}
	return string(out)
}

func parseHeading(line string) (model.DocumentHeading, bool) {
	indent := indentOf(line)
	if indent > 3 || strings.Contains(line[:indent], "\t") {
		return model.DocumentHeading{}, false
	}
	rest := line[indent:]
	level := 0
	for level < len(rest) && rest[level] == '#' {
		level++
	}
	if level == 0 || level > 6 || (level < len(rest) && rest[level] != ' ' && rest[level] != '\t') {
		return model.DocumentHeading{}, false
	}
	text := strings.TrimSpace(rest[level:])
	// A closing run of # after a space is decoration.
	if trimmed := strings.TrimRight(text, "#"); trimmed != text && (trimmed == "" || strings.HasSuffix(trimmed, " ")) {
		text = strings.TrimSpace(trimmed)
	}
	return model.DocumentHeading{Level: level, Text: text, Slug: HeadingSlug(text)}, true
}

// HeadingSlug turns heading text into an anchor: lowercased letters, marks
// and digits of any script, with runs of spaces and hyphens as one hyphen.
func HeadingSlug(text string) string {
	var b strings.Builder
	hyphen := false
	for _, r := range strings.ToLower(text) {
		switch {
		case unicode.IsLetter(r) || unicode.IsMark(r) || unicode.IsDigit(r) || r == '_':
			if hyphen && b.Len() > 0 {
				b.WriteByte('-')
			}
			hyphen = false
			b.WriteRune(r)
		case unicode.IsSpace(r) || r == '-':
			hyphen = true
		}
	}
	return b.String()
}

// parseTask reads "- [ ] text", "* [x] text", "+ [X] text" and "1. [ ] text".
// Offset is relative to the line.
func parseTask(line string) (IndexedTask, bool) {
	i := indentOf(line)
	// Tasks inside a block quote count too.
	for i < len(line) && line[i] == '>' {
		i++
		i += indentOf(line[i:])
	}
	rest := line[i:]
	marker := 0
	switch {
	case rest == "":
		return IndexedTask{}, false
	case rest[0] == '-' || rest[0] == '*' || rest[0] == '+':
		marker = 1
	default:
		for marker < len(rest) && marker < 9 && rest[marker] >= '0' && rest[marker] <= '9' {
			marker++
		}
		if marker == 0 || marker >= len(rest) || (rest[marker] != '.' && rest[marker] != ')') {
			return IndexedTask{}, false
		}
		marker++
	}
	after := rest[marker:]
	gap := indentOf(after)
	box := after[gap:]
	if gap == 0 || len(box) < 3 || box[0] != '[' || box[2] != ']' {
		return IndexedTask{}, false
	}
	checked := box[1] == 'x' || box[1] == 'X'
	if !checked && box[1] != ' ' {
		return IndexedTask{}, false
	}
	if len(box) > 3 && box[3] != ' ' && box[3] != '\t' {
		return IndexedTask{}, false
	}
	return IndexedTask{Offset: utf16Len(line[:i+marker+gap]), Checked: checked, Text: strings.TrimSpace(box[3:])}, true
}

// scanLinks appends the wikilinks of a masked line and returns the line with
// those links blanked, so a heading anchor inside one is not read as a tag.
func scanLinks(masked string, number, lineOffset int, links *[]model.WikiLink) string {
	if !strings.Contains(masked, "[[") {
		return masked
	}
	out := []byte(masked)
	for from := 0; ; {
		open := strings.Index(masked[from:], "[[")
		if open < 0 {
			break
		}
		open += from
		end := strings.Index(masked[open+2:], "]]")
		if end < 0 {
			break
		}
		inner := masked[open+2 : open+2+end]
		// The innermost opening wins: "[[a [[b]]" links to b.
		if nested := strings.LastIndex(inner, "[["); nested >= 0 {
			from = open + 2 + nested
			continue
		}
		closing := open + 2 + end + 2
		from = closing
		if strings.ContainsAny(inner, "[]") {
			continue
		}
		target, alias, _ := strings.Cut(inner, "|")
		target = strings.TrimSuffix(target, `\`) // an escaped pipe inside a table cell
		target, heading, _ := strings.Cut(target, "#")
		link := model.WikiLink{Target: strings.TrimSpace(target), Heading: strings.TrimSpace(heading),
			Alias: strings.TrimSpace(alias), Line: number, Offset: lineOffset + utf16Len(masked[:open])}
		if link.Target == "" && link.Heading == "" {
			continue
		}
		link.Embed = open > 0 && masked[open-1] == '!'
		*links = append(*links, link)
		for k := open; k < closing; k++ {
			out[k] = ' '
		}
	}
	return string(out)
}

func tagRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsMark(r) || unicode.IsDigit(r) || r == '_' || r == '-' || r == '/'
}

// scanTags returns the #tags of a masked line. A tag starts the line or
// follows a space or an opening bracket, and holds at least one letter, so
// "#1" and URL fragments are not tags.
func scanTags(masked string) []string {
	if !strings.Contains(masked, "#") {
		return nil
	}
	var tags []string
	previous := ' '
	for i := 0; i < len(masked); {
		r, size := utf8.DecodeRuneInString(masked[i:])
		if r != '#' || !(unicode.IsSpace(previous) || strings.ContainsRune("([{>,;", previous)) {
			previous = r
			i += size
			continue
		}
		start := i + 1
		end, letter := start, false
		for end < len(masked) {
			c, width := utf8.DecodeRuneInString(masked[end:])
			if !tagRune(c) {
				break
			}
			letter = letter || unicode.IsLetter(c)
			end += width
		}
		tag := strings.TrimRight(masked[start:end], "-/")
		if letter && tag != "" {
			tags = append(tags, tag)
		}
		if end == start {
			previous = '#'
			i = start
			continue
		}
		previous, _ = utf8.DecodeLastRuneInString(masked[:end])
		i = end
	}
	return tags
}

// NormalizeTag trims a tag, drops its leading # and lowercases it.
func NormalizeTag(tag string) string {
	return strings.ToLower(strings.TrimLeft(strings.TrimSpace(tag), "#"))
}
