package presentations

import (
	"strings"
	"unicode"
)

// Paragraph is one line of slide text after reading its Markdown.
type Paragraph struct {
	Heading int    // 1 to 6 for "#" headings
	List    string // "", "bullet" or "number"
	Level   int    // indent level from two spaces per level
	Runs    []Run
}

// Run is text with one combination of bold and italic.
type Run struct {
	Text   string
	Bold   bool
	Italic bool
}

// Plain returns the paragraph's text without formatting.
func (p Paragraph) Plain() string {
	var b strings.Builder
	for _, r := range p.Runs {
		b.WriteString(r.Text)
	}
	return b.String()
}

// RTL reports whether the paragraph should flow right to left: its first
// strong letter is Thaana, Arabic or Hebrew, the way dir="auto" decides.
func (p Paragraph) RTL() bool { return IsRTL(p.Plain()) }

// IsRTL reports whether text begins, at its first strong letter, in a
// right-to-left script.
func IsRTL(text string) bool {
	for _, r := range text {
		switch {
		case IsThaana(r) || unicode.Is(unicode.Arabic, r) || unicode.Is(unicode.Hebrew, r):
			return true
		case unicode.IsLetter(r):
			return false
		}
	}
	return false
}

// IsThaana reports whether r is in the Thaana block.
func IsThaana(r rune) bool { return r >= 0x0780 && r <= 0x07BF }

// HasThaana reports whether text contains any Thaana letter.
func HasThaana(text string) bool { return strings.IndexFunc(text, IsThaana) >= 0 }

// Paragraphs reads the Markdown of a text element into paragraphs.
func Paragraphs(text string) []Paragraph {
	var out []Paragraph
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " \t"))
		line = strings.TrimSpace(line)
		p := Paragraph{Level: min(indent/2, 8)}
		switch {
		case strings.HasPrefix(line, "#"):
			level := len(line) - len(strings.TrimLeft(line, "#"))
			if level <= 6 && strings.HasPrefix(line[level:], " ") {
				p.Heading = level
				line = strings.TrimSpace(line[level:])
			}
		case strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* ") || strings.HasPrefix(line, "+ "):
			p.List = "bullet"
			line = strings.TrimSpace(line[2:])
		default:
			digits := len(line) - len(strings.TrimLeft(line, "0123456789"))
			if digits > 0 && digits < 4 && len(line) > digits+1 && (line[digits] == '.' || line[digits] == ')') && line[digits+1] == ' ' {
				p.List = "number"
				line = strings.TrimSpace(line[digits+2:])
			}
		}
		p.Runs = Runs(line)
		out = append(out, p)
	}
	return out
}

// Runs splits inline Markdown into bold and italic runs. Unmatched markers
// stay as text.
func Runs(line string) []Run {
	var runs []Run
	var b strings.Builder
	bold, italic := false, false
	emit := func() {
		if b.Len() > 0 {
			runs = append(runs, Run{Text: b.String(), Bold: bold, Italic: italic})
			b.Reset()
		}
	}
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case c == '\\' && i+1 < len(line) && strings.IndexByte("\\*_`[]#-+.!|", line[i+1]) >= 0:
			b.WriteByte(line[i+1])
			i++
		case (c == '*' || c == '_') && i+1 < len(line) && line[i+1] == c && (bold || strings.Contains(line[i+2:], string([]byte{c, c}))):
			emit()
			bold = !bold
			i++
		case (c == '*' || c == '_') && (italic || strings.IndexByte(line[i+1:], c) >= 0) && !(c == '_' && wordAround(line, i)):
			emit()
			italic = !italic
		default:
			b.WriteByte(c)
		}
	}
	emit()
	return runs
}

func wordAround(line string, i int) bool {
	isWord := func(c byte) bool {
		return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
	}
	return i > 0 && i+1 < len(line) && isWord(line[i-1]) && isWord(line[i+1])
}
