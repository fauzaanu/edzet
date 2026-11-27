package export

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"fusedocs/internal/model"
)

var (
	cssComment  = regexp.MustCompile(`(?s)/\*.*?\*/`)
	cssResource = regexp.MustCompile(`(?i)@import\b|javascript\s*:|(?:url|src|image|image-set)\s*\(`)
)

// SanitizeCSS admits self-contained styles. Angle brackets can end an HTML raw
// text element, and CSS escapes could disguise a blocked resource token.
func SanitizeCSS(css string) (string, error) {
	if len(css) > 64<<10 || !utf8.ValidString(css) || strings.ContainsAny(css, "<\\") ||
		strings.ContainsFunc(css, func(r rune) bool {
			return unicode.IsControl(r) && !strings.ContainsRune("\t\n\r\f", r)
		}) || cssResource.MatchString(cssComment.ReplaceAllString(css, "")) {
		return "", &model.Error{Code: model.ErrValidation, Message: "Design CSS must be under 64 KiB and cannot contain HTML, CSS escapes, imports, or resource URLs."}
	}
	return strings.TrimSpace(css), nil
}
