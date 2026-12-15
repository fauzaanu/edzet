package mailmerge

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// MaxFilenameRunes caps the rendered base filename (excluding suffix and
	// extension) in Unicode runes.
	MaxFilenameRunes = 120

	// maxFilenameBytes keeps UTF-8 encoded base filenames safely within 255-byte
	// filesystem component limits even for 4-byte Unicode characters.
	maxFilenameBytes = 240
)

var placeholderPattern = regexp.MustCompile(`\{\{([^{}]+)\}\}`)

var windowsReservedNames = map[string]bool{
	"CON":  true,
	"PRN":  true,
	"AUX":  true,
	"NUL":  true,
	"COM1": true,
	"COM2": true,
	"COM3": true,
	"COM4": true,
	"COM5": true,
	"COM6": true,
	"COM7": true,
	"COM8": true,
	"COM9": true,
	"LPT1": true,
	"LPT2": true,
	"LPT3": true,
	"LPT4": true,
	"LPT5": true,
	"LPT6": true,
	"LPT7": true,
	"LPT8": true,
	"LPT9": true,
}

// RenderFilename renders pattern with {{col}} placeholders resolved from values
// (with case-insensitive fallback), strictly sanitizes the result for cross-
// platform filesystem safety, applies a fallback name if empty, appends the
// exact extension ext, and deduplicates collisions via used.
func RenderFilename(pattern string, values map[string]string, fallbackBase string, recordIndex int, ext string, used map[string]int) string {
	normExt := normalizeExtension(ext)

	var sortedKeys []string
	if len(values) > 0 {
		sortedKeys = make([]string, 0, len(values))
		for k := range values {
			sortedKeys = append(sortedKeys, k)
		}
		sort.Strings(sortedKeys)
	}

	rendered := ""
	if strings.TrimSpace(pattern) != "" {
		rendered = placeholderPattern.ReplaceAllStringFunc(pattern, func(match string) string {
			sub := placeholderPattern.FindStringSubmatch(match)
			if len(sub) < 2 {
				return ""
			}
			return lookupFilenameValue(sub[1], values, sortedKeys)
		})
	}

	// Avoid duplicating extension when the pattern already includes it.
	if normExt != "" && len(rendered) >= len(normExt) && strings.EqualFold(rendered[len(rendered)-len(normExt):], normExt) {
		rendered = rendered[:len(rendered)-len(normExt)]
	}

	base := sanitizeFilenameBase(rendered)
	if base == "" {
		fb := sanitizeFilenameBase(fallbackBase)
		if fb == "" {
			fb = "document"
		}
		idx := recordIndex
		if idx < 0 {
			idx = 0
		}
		suffix := fmt.Sprintf("-%03d", idx+1)
		base = truncateFilenameBase(fb, MaxFilenameRunes-utf8.RuneCountInString(suffix), maxFilenameBytes-len(suffix)) + suffix
	}

	if used == nil {
		return base + normExt
	}

	candidate := base + normExt
	baseKey := strings.ToLower(candidate)
	if used[baseKey] == 0 {
		used[baseKey] = 1
		return candidate
	}

	n := used[baseKey] + 1
	for {
		suffix := fmt.Sprintf("-%d", n)
		trimmedBase := truncateFilenameBase(base, MaxFilenameRunes-utf8.RuneCountInString(suffix), maxFilenameBytes-len(suffix))
		if trimmedBase == "" {
			trimmedBase = "document"
		}
		candidate = trimmedBase + suffix + normExt
		candKey := strings.ToLower(candidate)
		if used[candKey] == 0 {
			used[baseKey] = n
			used[candKey] = 1
			return candidate
		}
		n++
	}
}

func lookupFilenameValue(key string, values map[string]string, sortedKeys []string) string {
	if len(values) == 0 {
		return ""
	}
	if v, ok := values[key]; ok {
		return v
	}
	trimmed := strings.TrimSpace(key)
	if trimmed == "" {
		return ""
	}
	if v, ok := values[trimmed]; ok {
		return v
	}
	for _, k := range sortedKeys {
		if strings.EqualFold(strings.TrimSpace(k), trimmed) {
			return values[k]
		}
	}
	norm := normalizeIdentifier(trimmed)
	if norm != "" {
		for _, k := range sortedKeys {
			if normalizeIdentifier(k) == norm {
				return values[k]
			}
		}
	}
	return ""
}

func sanitizeFilenameBase(raw string) string {
	if raw == "" {
		return ""
	}

	var b strings.Builder
	b.Grow(len(raw))
	for _, r := range raw {
		switch {
		case unicode.Is(unicode.Cf, r):
			continue
		case r == 0 || unicode.IsControl(r):
			b.WriteByte('_')
		case r == '/' || r == '\\' || r == ':' || r == '*' || r == '?' || r == '"' || r == '<' || r == '>' || r == '|':
			b.WriteByte('_')
		default:
			b.WriteRune(r)
		}
	}

	s := b.String()
	for strings.Contains(s, "..") {
		s = strings.ReplaceAll(s, "..", "_")
	}

	// Collapse consecutive underscores and spaces created by sanitization.
	s = collapseRuns(s, '_')
	s = collapseRuns(s, ' ')

	// Strip leading/trailing dots, spaces, and sanitization underscores.
	s = strings.Trim(s, ". _")
	if s == "" {
		return ""
	}

	// Ensure at least one non-punctuation/non-separator rune remains.
	hasMeaningful := false
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) || unicode.IsSymbol(r) {
			hasMeaningful = true
			break
		}
	}
	if !hasMeaningful {
		return ""
	}

	s = truncateFilenameBase(s, MaxFilenameRunes, maxFilenameBytes)
	s = strings.TrimRight(s, ". ")
	if s == "" {
		return ""
	}

	if isWindowsReserved(s) {
		s = "_" + s
		s = truncateFilenameBase(s, MaxFilenameRunes, maxFilenameBytes)
	}

	return s
}

func truncateFilenameBase(s string, maxRunes, maxBytes int) string {
	if maxRunes <= 0 || maxBytes <= 0 || s == "" {
		return ""
	}
	var b strings.Builder
	runes := 0
	for _, r := range s {
		rl := utf8.RuneLen(r)
		if rl < 0 {
			continue
		}
		if runes+1 > maxRunes || b.Len()+rl > maxBytes {
			break
		}
		b.WriteRune(r)
		runes++
	}
	return strings.TrimRight(b.String(), ". ")
}

func isWindowsReserved(base string) bool {
	stem, _, _ := strings.Cut(base, ".")
	stem = strings.ToUpper(strings.TrimRight(stem, " ."))
	return windowsReservedNames[stem]
}

func collapseRuns(s string, target byte) string {
	var b strings.Builder
	b.Grow(len(s))
	prev := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == target {
			if prev {
				continue
			}
			prev = true
		} else {
			prev = false
		}
		b.WriteByte(c)
	}
	return b.String()
}

func normalizeExtension(ext string) string {
	ext = strings.TrimSpace(ext)
	if ext == "" {
		return ""
	}
	ext = strings.TrimLeft(ext, ".")
	var b strings.Builder
	for _, r := range ext {
		if r == 0 || unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || strings.ContainsRune(`/\:*?"<>|`, r) || unicode.IsSpace(r) {
			continue
		}
		b.WriteRune(r)
	}
	cleaned := strings.Trim(b.String(), ".")
	if cleaned == "" {
		return ""
	}
	return "." + cleaned
}
