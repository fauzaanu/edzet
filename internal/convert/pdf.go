package convert

import (
	"fmt"
	"strings"

	"edzet/internal/vault"
	"golang.org/x/text/unicode/norm"
)

// Both extractors delimit pages with a form feed. Only the converter can
// create rich page breaks. Text resembling Edzet markup remains literal.
func pdfPages(value string) (Result, error) {
	value = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\u2028", "\n", "\u2029", "\n\n").Replace(value)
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
			var clean strings.Builder
			for _, r := range line {
				if r >= 0xfb50 && r <= 0xfdff || r >= 0xfe70 && r <= 0xfefc {
					clean.WriteString(norm.NFKC.String(string(r)))
				} else {
					clean.WriteRune(r)
				}
			}
			counts.Add(clean.String())
			body.WriteString(richText(clean.String()))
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
