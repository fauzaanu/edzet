package export

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"edzet/internal/model"
)

// DesignCSSRules is shared by the inline designer and the chat write tool.
const DesignCSSRules = "UTF-8 up to 64 KiB. No HTML, <, backslashes, controls, @import, javascript:, url() (even local/data), src(), image() or image-set()."

var (
	cssComment  = regexp.MustCompile(`(?s)/\*.*?\*/`)
	cssResource = regexp.MustCompile(`(?i)@import\b|javascript\s*:|(?:url|src|image|image-set)\s*\(`)
)

// SanitizeCSS admits self-contained styles. Angle brackets can end an HTML raw
// text element, and CSS escapes could disguise a blocked resource token.
// Diagnostics also guide AI retries. Never quote arbitrary stylesheet content.
func SanitizeCSS(css string) (string, error) {
	reject := func(reason string) (string, error) {
		return "", &model.Error{Code: model.ErrValidation, Message: "Design CSS " + reason}
	}
	switch {
	case len(css) > 64<<10:
		return reject(fmt.Sprintf("is %d bytes. Shorten it to 64 KiB (65536 bytes) or less.", len(css)))
	case !utf8.ValidString(css):
		return reject("must use valid UTF-8.")
	case strings.Contains(css, "<"):
		return reject("cannot contain <. Remove HTML tags or use max-width for media queries.")
	case strings.Contains(css, "\\"):
		return reject("cannot contain backslashes. Replace CSS escapes with literal characters.")
	case strings.ContainsFunc(css, func(r rune) bool {
		return unicode.IsControl(r) && !strings.ContainsRune("\t\n\r\f", r)
	}):
		return reject("contains a control character. Remove hidden characters.")
	}
	if token := cssResource.FindString(cssComment.ReplaceAllString(css, "")); token != "" {
		switch name := strings.ToLower(strings.TrimSpace(strings.TrimRight(token, "(:"))); name {
		case "@import":
			return reject("cannot use @import. Include the styles directly.")
		case "javascript":
			return reject("cannot contain javascript: links. Remove the script.")
		default:
			return reject("cannot use " + name + "(). Use self-contained styles without linked or embedded resources.")
		}
	}
	return strings.TrimSpace(css), nil
}
