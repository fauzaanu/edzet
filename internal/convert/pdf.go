package convert

import (
	"fmt"
	"strings"
	"sync"

	"edzet/internal/vault"
	"golang.org/x/text/unicode/norm"
)

var pdfLineReplacer = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\u2028", "\n", "\u2029", "\n\n")

var arabicPresNFKC = sync.OnceValue(func() map[rune]string {
	m := make(map[rune]string, 720)
	for r := rune(0xfb50); r <= 0xfdff; r++ {
		m[r] = norm.NFKC.String(string(r))
	}
	for r := rune(0xfe70); r <= 0xfefc; r++ {
		m[r] = norm.NFKC.String(string(r))
	}
	return m
})

func normalizeArabicPresentationForms(line string) string {
	hasPres := false
	for _, r := range line {
		if r >= 0xfb50 && r <= 0xfdff || r >= 0xfe70 && r <= 0xfefc {
			hasPres = true
			break
		}
	}
	if !hasPres {
		return line
	}
	table := arabicPresNFKC()
	var clean strings.Builder
	clean.Grow(len(line))
	for _, r := range line {
		if r >= 0xfb50 && r <= 0xfdff || r >= 0xfe70 && r <= 0xfefc {
			clean.WriteString(table[r])
		} else {
			clean.WriteRune(r)
		}
	}
	return clean.String()
}

// Both extractors delimit pages with a form feed. Only the converter can
// create rich page breaks. Text resembling Edzet markup remains literal.
func pdfPages(value string) (Result, error) {
	value = pdfLineReplacer.Replace(value)
	var body strings.Builder
	var counts vault.ScriptCounts
	pages := 0
	for raw := range strings.SplitSeq(value, "\f") {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		pages++
		if pages > 2000 {
			return Result{}, fmt.Errorf("PDF exceeds 2,000 text pages")
		}
		if pages > 1 {
			body.WriteString("\n:::pagebreak\n\n")
		}
		for line := range strings.SplitSeq(raw, "\n") {
			// Restore Arabic presentation forms without folding unrelated scripts.
			cleaned := normalizeArabicPresentationForms(line)
			counts.Add(cleaned)
			body.WriteString(richText(cleaned))
			body.WriteByte('\n')
			if body.Len() > MaxSourceBytes {
				return Result{}, fmt.Errorf("converted PDF exceeds 16 MiB")
			}
		}
	}
	if pages == 0 {
		return Result{}, fmt.Errorf("PDF contains no selectable text. Run OCR first, then import again")
	}
	file := vault.File{Body: body.String()}
	if err := file.Set(vault.LayoutKey, map[string]any{"dialect": 2}); err != nil {
		return Result{}, err
	}
	return Result{File: file, Scripts: &counts}, nil
}
