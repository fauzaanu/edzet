package vault

import (
	stdhtml "html"
	"regexp"
	"unicode"
)

// ScriptCounts tallies the letters of visible document text by script.
type ScriptCounts struct {
	Thaana, Arabic, Other int
}

var markdownDestination = regexp.MustCompile(`\]\((?:<[^>]*>|[^()\s]*)\)`)

// Add counts the letters of Markdown text. Link and asset destinations are
// ignored, so only their descriptions contribute to the language.
func (c *ScriptCounts) Add(text string) {
	visible := markdownDestination.ReplaceAllString(text, "]")
	for _, r := range stdhtml.UnescapeString(visible) {
		switch {
		case !unicode.IsLetter(r):
		case unicode.Is(unicode.Thaana, r):
			c.Thaana++
		case unicode.Is(unicode.Arabic, r):
			c.Arabic++
		default:
			c.Other++
		}
	}
}

// Language returns the frontmatter lang and dir for the counted text.
// Text without a Thaana or Arabic majority is English, left to right.
func (c ScriptCounts) Language() (lang, dir string) {
	switch {
	case c.Thaana > c.Other && c.Thaana >= c.Arabic:
		return "dv", "rtl"
	case c.Arabic > c.Other && c.Arabic > c.Thaana:
		return "ar", "rtl"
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
