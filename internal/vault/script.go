package vault

import (
	stdhtml "html"
	"regexp"
	"strings"
	"unicode"
)

// ScriptCounts tallies the letters of visible document text by script.
type ScriptCounts struct {
	Thaana, Arabic, OtherRTL, Other int
}

var (
	markdownDestination = regexp.MustCompile(`\]\((?:<[^>]*>|[^()\s]*)\)`)
	markdownInlineCode  = regexp.MustCompile("`+[^`\\n]*`+")
)

func stripFencedCode(text string) string {
	var out strings.Builder
	var fence byte
	var fenceLength int
	for line := range strings.SplitSeq(text, "\n") {
		trimmed := strings.TrimLeft(line, " ")
		if len(line)-len(trimmed) <= 3 && len(trimmed) >= 3 && (trimmed[0] == '`' || trimmed[0] == '~') {
			marker := trimmed[0]
			end := 1
			for end < len(trimmed) && trimmed[end] == marker {
				end++
			}
			if end >= 3 {
				if fence == 0 {
					fence, fenceLength = marker, end
					continue
				}
				if marker == fence && end >= fenceLength && strings.TrimSpace(trimmed[end:]) == "" {
					fence = 0
					continue
				}
			}
		}
		if fence != 0 {
			continue
		}
		out.WriteString(line)
		out.WriteByte('\n')
	}
	return out.String()
}

// Add counts the letters of Markdown text. Fenced code blocks, inline code, and
// link/asset destinations are ignored so only prose contributes to direction.
func (c *ScriptCounts) Add(text string) {
	visible := strings.ReplaceAll(text, "\r\n", "\n")
	visible = stripFencedCode(visible)
	visible = markdownInlineCode.ReplaceAllString(visible, "")
	visible = markdownDestination.ReplaceAllString(visible, "]")
	for _, r := range stdhtml.UnescapeString(visible) {
		switch {
		case !unicode.IsLetter(r):
		case unicode.Is(unicode.Thaana, r):
			c.Thaana++
		case unicode.Is(unicode.Arabic, r):
			c.Arabic++
		case unicode.In(r, unicode.Hebrew, unicode.Syriac, unicode.Nko):
			c.OtherRTL++
		default:
			c.Other++
		}
	}
}

// Language returns the frontmatter lang and dir for the counted text.
// Text without a Thaana, Arabic, or other RTL majority is English, left to right.
func (c ScriptCounts) Language() (lang, dir string) {
	rtl := c.Thaana + c.Arabic + c.OtherRTL
	if rtl > c.Other {
		switch {
		case c.Thaana >= c.Arabic && c.Thaana >= c.OtherRTL:
			return "dv", "rtl"
		case c.Arabic >= c.OtherRTL:
			return "ar", "rtl"
		default:
			return "he", "rtl"
		}
	}
	return "en", "ltr"
}

// DetectLanguage returns the lang and dir for Markdown text.
func DetectLanguage(texts ...string) (lang, dir string) {
	var counts ScriptCounts
	for _, text := range texts {
		counts.Add(text)
	}
	return counts.Language()
}
