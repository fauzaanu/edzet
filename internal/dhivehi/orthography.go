package dhivehi

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

type runeToken struct {
	r          rune
	byteStart  int
	byteEnd    int
	utf16Start int
	utf16End   int
	skip       bool
}

type wordToken struct {
	text       string
	utf16Start int
	utf16End   int
}

func utf16RuneLen(r rune) int {
	if l := utf16.RuneLen(r); l > 0 {
		return l
	}
	return 1
}

// utf16Offset converts a UTF-8 byte offset in s to a UTF-16 code-unit offset
// matching JavaScript string indexing.
func utf16Offset(s string, byteIdx int) int {
	if byteIdx <= 0 {
		return 0
	}
	if byteIdx > len(s) {
		byteIdx = len(s)
	}
	pos := 0
	for i := 0; i < byteIdx; {
		r, size := utf8.DecodeRuneInString(s[i:byteIdx])
		if size <= 0 {
			break
		}
		pos += utf16RuneLen(r)
		i += size
	}
	return pos
}

func isArabicLeak(r rune) bool {
	if r < 0x0600 || r > 0x06FF {
		return false
	}
	// Allow Dhivehi/Arabic comma, semicolon, question mark, and Arabic-Indic digits.
	if r == 0x060C || r == 0x061B || r == 0x061F {
		return false
	}
	if r >= 0x0660 && r <= 0x0669 {
		return false
	}
	return true
}

func isInvisibleBidi(r rune) bool {
	return r == 0x200E || r == 0x200F ||
		(r >= 0x202A && r <= 0x202E) ||
		(r >= 0x2066 && r <= 0x2069)
}

func asciiToThaanaPunct(r rune) (string, bool) {
	switch r {
	case ',':
		return "،", true
	case '?':
		return "؟", true
	case ';':
		return "؛", true
	default:
		return "", false
	}
}

// tokenizeWithSkips decodes text into runes with exact UTF-16 offsets and marks
// non-prose Markdown/syntax spans as skip=true.
func tokenizeWithSkips(text string) []runeToken {
	tokens := make([]runeToken, 0, len(text)/2)
	u16 := 0
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		ul := utf16RuneLen(r)
		tokens = append(tokens, runeToken{
			r:          r,
			byteStart:  i,
			byteEnd:    i + size,
			utf16Start: u16,
			utf16End:   u16 + ul,
		})
		u16 += ul
		i += size
	}
	n := len(tokens)
	if n == 0 {
		return tokens
	}

	markRange := func(start, end int) {
		if start < 0 {
			start = 0
		}
		if end > n {
			end = n
		}
		for i := start; i < end; i++ {
			tokens[i].skip = true
		}
	}

	matchASCIIAt := func(idx int, s string) bool {
		if idx+len(s) > n {
			return false
		}
		for j := 0; j < len(s); j++ {
			if tokens[idx+j].r != rune(s[j]) {
				return false
			}
		}
		return true
	}

	// 1. YAML frontmatter at very start of document.
	pos := 0
	if matchASCIIAt(0, "---\n") || matchASCIIAt(0, "---\r\n") {
		i := 3
		for i < n && tokens[i].r != '\n' {
			i++
		}
		i++ // past first newline
		closed := false
		for i < n {
			lineStart := i
			if matchASCIIAt(lineStart, "---") {
				after := lineStart + 3
				if after == n || tokens[after].r == '\n' || tokens[after].r == '\r' {
					for after < n && tokens[after].r != '\n' {
						after++
					}
					if after < n {
						after++
					}
					markRange(0, after)
					pos = after
					closed = true
					break
				}
			}
			for i < n && tokens[i].r != '\n' {
				i++
			}
			if i < n {
				i++
			}
		}
		if !closed {
			// Unclosed frontmatter: treat normally from 0.
			pos = 0
		}
	}

	// 2. Line-level fenced code blocks and inline constructs.
	for i := pos; i < n; {
		// Check start-of-line fenced code block (``` or ~~~).
		atLineStart := i == 0 || tokens[i-1].r == '\n'
		if atLineStart {
			j := i
			spaces := 0
			for j < n && tokens[j].r == ' ' && spaces < 3 {
				j++
				spaces++
			}
			if j+2 < n && ((tokens[j].r == '`' && tokens[j+1].r == '`' && tokens[j+2].r == '`') ||
				(tokens[j].r == '~' && tokens[j+1].r == '~' && tokens[j+2].r == '~')) {
				fenceChar := tokens[j].r
				fenceLen := 0
				for j+fenceLen < n && tokens[j+fenceLen].r == fenceChar {
					fenceLen++
				}
				// Advance to end of opening fence line.
				k := j + fenceLen
				for k < n && tokens[k].r != '\n' {
					k++
				}
				if k < n {
					k++
				}
				// Find closing fence.
				for k < n {
					ls := k
					sp := 0
					for ls < n && tokens[ls].r == ' ' && sp < 3 {
						ls++
						sp++
					}
					fl := 0
					for ls+fl < n && tokens[ls+fl].r == fenceChar {
						fl++
					}
					if fl >= fenceLen {
						end := ls + fl
						for end < n && (tokens[end].r == ' ' || tokens[end].r == '\t' || tokens[end].r == '\r') {
							end++
						}
						if end == n || tokens[end].r == '\n' {
							if end < n {
								end++
							}
							k = end
							break
						}
					}
					for k < n && tokens[k].r != '\n' {
						k++
					}
					if k < n {
						k++
					}
				}
				markRange(i, k)
				i = k
				continue
			}
		}

		// Inline code span: `...`
		if tokens[i].r == '`' {
			ticks := 0
			for i+ticks < n && tokens[i+ticks].r == '`' {
				ticks++
			}
			k := i + ticks
			found := -1
			for k < n {
				if tokens[k].r == '\n' && k+1 < n && tokens[k+1].r == '\n' {
					break // paragraph break ends unclosed code span
				}
				if tokens[k].r == '`' {
					c := 0
					for k+c < n && tokens[k+c].r == '`' {
						c++
					}
					if c == ticks {
						found = k + c
						break
					}
					k += c
					continue
				}
				k++
			}
			if found > 0 {
				markRange(i, found)
				i = found
				continue
			}
		}

		// Markdown link/image destination: ](...)
		if i+1 < n && tokens[i].r == ']' && tokens[i+1].r == '(' {
			depth := 1
			k := i + 2
			for k < n && depth > 0 && tokens[k].r != '\n' {
				if tokens[k].r == '\\' && k+1 < n {
					k += 2
					continue
				}
				if tokens[k].r == '(' {
					depth++
				} else if tokens[k].r == ')' {
					depth--
				}
				k++
			}
			if depth == 0 {
				markRange(i+1, k)
				i = k
				continue
			}
		}

		// Bare URLs: https://, http://, mailto:
		if matchASCIIAt(i, "https://") || matchASCIIAt(i, "http://") || matchASCIIAt(i, "mailto:") {
			k := i
			for k < n {
				r := tokens[k].r
				if unicode.IsSpace(r) || r == ')' || r == ']' || r == '>' || r == '"' || r == '\'' {
					break
				}
				k++
			}
			markRange(i, k)
			i = k
			continue
		}

		// HTML tags: <...>
		if tokens[i].r == '<' && i+1 < n {
			next := tokens[i+1].r
			if (next >= 'a' && next <= 'z') || (next >= 'A' && next <= 'Z') || next == '/' || next == '!' || next == '?' {
				k := i + 1
				for k < n && tokens[k].r != '>' && tokens[k].r != '\n' {
					k++
				}
				if k < n && tokens[k].r == '>' {
					markRange(i, k+1)
					i = k + 1
					continue
				}
			}
		}

		// Edzet attribute braces: {...}
		if tokens[i].r == '{' {
			k := i + 1
			for k < n && tokens[k].r != '}' && tokens[k].r != '\n' {
				k++
			}
			if k < n && tokens[k].r == '}' {
				markRange(i, k+1)
				i = k + 1
				continue
			}
		}

		i++
	}

	return tokens
}

// ScanOrthography scans Markdown text for Thaana orthography, foreign-script
// leak, ASCII punctuation, and invisible bidi issues, returning UTF-16 anchored issues.
func ScanOrthography(text string, checkPunctuation bool) []Issue {
	tokens := tokenizeWithSkips(text)
	return scanTokens(text, tokens, checkPunctuation)
}

func scanTokens(text string, tokens []runeToken, checkPunctuation bool) []Issue {
	n := len(tokens)
	if n == 0 {
		return nil
	}
	hasThaanaDoc := false
	for _, t := range tokens {
		if !t.skip && IsThaanaLetter(t.r) {
			hasThaanaDoc = true
			break
		}
	}

	var issues []Issue
	at := func(idx int) rune {
		if idx >= 0 && idx < n && !tokens[idx].skip {
			return tokens[idx].r
		}
		return 0
	}

	// Track words already flagged with missing_fili or foreign_leak to avoid
	// duplicate highlights on the same word.
	flaggedWordEnd := -1

	wordBoundsAt := func(idx int, pred func(rune) bool) (startIdx, endIdx int) {
		startIdx = idx
		for startIdx > 0 && !tokens[startIdx-1].skip && pred(tokens[startIdx-1].r) {
			startIdx--
		}
		endIdx = idx + 1
		for endIdx < n && !tokens[endIdx].skip && pred(tokens[endIdx].r) {
			endIdx++
		}
		return startIdx, endIdx
	}

	isWordChar := func(r rune) bool {
		return IsThaanaLetter(r) || isArabicLeak(r)
	}

	for i := 0; i < n; i++ {
		tok := tokens[i]
		if tok.skip {
			continue
		}
		r := tok.r

		if checkPunctuation && isInvisibleBidi(r) {
			issues = append(issues, Issue{
				Kind:     IssueInvisibleBidi,
				Severity: SeverityInfo,
				Start:    tok.utf16Start,
				End:      tok.utf16End,
				Message:  fmt.Sprintf("Stray invisible directional character (U+%04X)", r),
				Fixes:    []Fix{{Label: "Remove invisible directional mark", Text: ""}},
			})
			continue
		}

		if checkPunctuation {
			if repl, ok := asciiToThaanaPunct(r); ok {
				if i > 0 && !tokens[i-1].skip && IsThaanaLetter(tokens[i-1].r) {
					issues = append(issues, Issue{
						Kind:     IssueASCIIPunctuation,
						Severity: SeverityInfo,
						Start:    tok.utf16Start,
						End:      tok.utf16End,
						Word:     string(r),
						Message:  fmt.Sprintf("Use Thaana punctuation %q instead of ASCII %q", repl, string(r)),
						Fixes:    []Fix{{Label: fmt.Sprintf("Replace with %s", repl), Text: repl}},
					})
					continue
				}
			}
		}

		if isArabicLeak(r) {
			adjacentThaana := IsThaanaLetter(at(i-1)) || IsThaanaLetter(at(i+1))
			if hasThaanaDoc || adjacentThaana {
				ws, we := wordBoundsAt(i, isWordChar)
				if we > flaggedWordEnd {
					word := text[tokens[ws].byteStart:tokens[we-1].byteEnd]
					issues = append(issues, Issue{
						Kind:     IssueForeignLeak,
						Severity: SeverityError,
						Start:    tokens[ws].utf16Start,
						End:      tokens[we-1].utf16End,
						Word:     word,
						Message:  fmt.Sprintf("Non-Thaana Arabic letter %q in Thaana prose", string(r)),
					})
					flaggedWordEnd = we
				}
			}
			continue
		}

		if IsThaanaConsonant(r) {
			next := at(i + 1)
			// Bare prenasalized noon/naa (ނ / ޱ) before another Thaana consonant is valid;
			// if the following consonant itself lacks a fili, that consonant is flagged instead.
			// Also allow modern Dhivehi "-ing" loanword endings (...ިންގ / ...ިނގ) where
			// word-final ގ omits sukun.
			valid := IsFili(next) ||
				((r == 'ނ' || r == 'ޱ') && IsThaanaConsonant(next)) ||
				isLoanwordIngEnding(at, i)
			if !valid {
				ws, we := wordBoundsAt(i, IsThaanaLetter)
				if we > flaggedWordEnd {
					word := text[tokens[ws].byteStart:tokens[we-1].byteEnd]
					issues = append(issues, Issue{
						Kind:     IssueMissingFili,
						Severity: SeverityError,
						Start:    tokens[ws].utf16Start,
						End:      tokens[we-1].utf16End,
						Word:     word,
						Message:  fmt.Sprintf("Consonant %q is missing a vowel sign or sukun (fili)", string(r)),
					})
					flaggedWordEnd = we
				}
			}
			continue
		}

		if IsFili(r) {
			prev := at(i - 1)
			if !IsThaanaConsonant(prev) {
				kind := IssueOrphanFili
				msg := "Orphan vowel sign or sukun (fili) without a base consonant"
				if IsFili(prev) {
					kind = IssueStackedFili
					msg = "Stacked vowel sign or sukun (fili)"
				}
				issues = append(issues, Issue{
					Kind:     kind,
					Severity: SeverityError,
					Start:    tok.utf16Start,
					End:      tok.utf16End,
					Message:  msg,
					Fixes:    []Fix{{Label: "Remove extra fili", Text: ""}},
				})
			}
		}
	}

	return issues
}

func extractThaanaWords(text string, tokens []runeToken) []wordToken {
	var words []wordToken
	n := len(tokens)
	for i := 0; i < n; i++ {
		if tokens[i].skip || !IsThaanaLetter(tokens[i].r) {
			continue
		}
		start := i
		hasConsonant := false
		for i < n && !tokens[i].skip && IsThaanaLetter(tokens[i].r) {
			if IsThaanaConsonant(tokens[i].r) {
				hasConsonant = true
			}
			i++
		}
		end := i
		if !hasConsonant {
			continue
		}
		// Skip single-consonant isolated letters (e.g. list markers or abbreviations).
		wordText := text[tokens[start].byteStart:tokens[end-1].byteEnd]
		if CountThaanaConsonants(wordText) < 2 {
			continue
		}
		words = append(words, wordToken{
			text:       wordText,
			utf16Start: tokens[start].utf16Start,
			utf16End:   tokens[end-1].utf16End,
		})
	}
	return words
}

func isLoanwordIngEnding(at func(int) rune, i int) bool {
	if at(i) != 'ގ' || IsThaanaLetter(at(i+1)) {
		return false
	}
	if at(i-1) == 'ް' && at(i-2) == 'ނ' && at(i-3) == 'ި' {
		return true
	}
	if at(i-1) == 'ނ' && at(i-2) == 'ި' {
		return true
	}
	return false
}

// CleanWord trims surrounding whitespace and common punctuation from a lookup word.
func CleanWord(word string) string {
	return strings.TrimFunc(word, func(r rune) bool {
		return unicode.IsSpace(r) || (unicode.IsPunct(r) && !IsThaanaLetter(r))
	})
}
