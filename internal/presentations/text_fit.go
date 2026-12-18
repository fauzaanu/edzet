package presentations

import (
	"fmt"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"
)

var asciiAdvance [128]float64

func init() {
	for r := rune(0); r < 128; r++ {
		switch {
		case unicode.IsMark(r), unicode.Is(unicode.Cf, r):
			asciiAdvance[r] = 0
		case strings.ContainsRune("ilI.,:;!'|", r):
			asciiAdvance[r] = .27
		case strings.ContainsRune("MWmw@", r):
			asciiAdvance[r] = .85
		case unicode.IsUpper(r):
			asciiAdvance[r] = .68
		case strings.ContainsRune("frt()[]", r):
			asciiAdvance[r] = .36
		default:
			asciiAdvance[r] = .53
		}
	}
}

func isCJK(r rune) bool {
	if r < 0x1100 {
		return false
	}
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
}

// Estimate advances in ems without requiring a browser or installed deck fonts.
// Combining vowel signs (including Thaana fili) travel with their base letter.
func advanceEM(r rune) float64 {
	if r >= 0 && r < 128 {
		return asciiAdvance[r]
	}
	switch {
	case unicode.IsMark(r), unicode.Is(unicode.Cf, r):
		return 0
	case isCJK(r):
		return 1
	case unicode.IsUpper(r), IsThaana(r):
		return .68
	default:
		return .53
	}
}

func forEachWord(s string, fn func(word string)) {
	i := 0
	n := len(s)
	for i < n {
		// Skip whitespace.
		for i < n {
			b := s[i]
			if b < 0x80 {
				if b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\v' || b == '\f' {
					i++
					continue
				}
				break
			}
			r, sz := utf8.DecodeRuneInString(s[i:])
			if unicode.IsSpace(r) {
				i += sz
				continue
			}
			break
		}
		if i >= n {
			break
		}
		start := i
		for i < n {
			b := s[i]
			if b < 0x80 {
				if b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\v' || b == '\f' {
					break
				}
				i++
				continue
			}
			r, sz := utf8.DecodeRuneInString(s[i:])
			if unicode.IsSpace(r) {
				break
			}
			i += sz
		}
		fn(s[start:i])
	}
}

func countWords(s string) int {
	count := 0
	forEachWord(s, func(_ string) { count++ })
	return count
}

// Mirror the textbox padding, paragraph spacing and overflow-wrap rules in
// presentations/render.ts. Wrap whole words first, then break oversized words.
func checkTextFit(el Element, ps []Paragraph, size float64, bold bool, typ ThemeType) []Finding {
	if el.W <= 0 || el.H <= 0 || len(ps) == 0 {
		return nil
	}
	title := el.Placeholder == "title"
	height := .4 * size
	lines := 0
	var widest string
	var minWidth float64
	hasThaana := HasThaana(el.Text)
	for i, p := range ps {
		plain := p.Plain()
		em, leading, gap := size, 1.48, .45
		if hasThaana {
			leading = typ.LineHeight.Thaana
		}
		if p.List != "" {
			gap = .3
		}
		if p.Heading > 0 {
			leading = 1.3
			if p.Heading <= 3 {
				em *= [...]float64{1, 1.6, 1.4, 1.25}[p.Heading]
				leading = [...]float64{0, 1.18, 1.2, 1.24}[p.Heading]
				gap = .32
			}
		}
		if title {
			leading, gap = 1.18, 0
		}
		if IsRTL(plain) {
			leading = 1.65
			if title || p.Heading > 0 {
				leading = 1.5
			}
		}
		inset := .7*size + float64(p.Level)*1.4*em
		if p.List != "" {
			inset += 1.25 * em
		}
		available := math.Max(1, el.W-inset)
		scale := em
		if bold || p.Heading > 0 {
			scale *= 1.07
		}
		n, used := 1, 0.0
		forEachWord(plain, func(word string) {
			if used > 0 {
				used += .28 * em
			}
			// Allow breaks after hyphens, URL separators and CJK glyphs.
			start, width := 0, 0.0
			for end := 0; end < len(word); {
				var r rune
				var length int
				if b := word[end]; b < 0x80 {
					r, length = rune(b), 1
				} else {
					r, length = utf8.DecodeRuneInString(word[end:])
				}
				end += length
				width += advanceEM(r) * scale

				if end < len(word) && r != '-' && r != '/' && r != '\u200b' && !isCJK(r) {
					continue
				}
				if used > 0 && used+width > available {
					n++
					used = 0
				}
				if width > available {
					if width+inset > minWidth && !isCJK(r) {
						widest, minWidth = word[start:end], width+inset
					}
					for _, ch := range word[start:end] {
						w := advanceEM(ch) * scale
						if used > 0 && used+w > available {
							n++
							used = 0
						}
						used += w
					}
				} else {
					used += width
				}
				start, width = end, 0
			}
		})
		lines += n
		height += float64(n) * em * leading
		if i+1 < len(ps) {
			height += gap * em
		}
	}
	var issues []Finding
	if widest != "" {
		issues = append(issues, Finding{Severity: "warning", Code: "word_split",
			Message:    fmt.Sprintf("Word %.40q may break mid-word in the %.0fpx box", widest, el.W),
			Suggestion: fmt.Sprintf("Widen the box to about %.0fpx or shorten the word", math.Ceil(minWidth))})
	}
	if height > el.H+2 {
		issues = append(issues, Finding{Severity: "warning", Code: "text_overflow",
			Message:    fmt.Sprintf("Estimated %d lines of %q need %.0fpx height in a %.0fx%.0fpx box", lines, el.ID, math.Ceil(height), el.W, el.H),
			Suggestion: fmt.Sprintf("Allow about %.0fpx height, widen the box, or shorten the copy. Check adjacent elements", math.Ceil(height))})
	}
	return issues
}
