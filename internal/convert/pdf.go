package convert

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"edzet/internal/vault"
	"golang.org/x/text/unicode/norm"
)

const maxPDFPages = 2000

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

// ExtractPDFPages extracts cleaned, Unicode-normalized plain text for each
// page of a PDF document (1-to-1 with PDF page order, empty string for
// image-only pages). Extraction is capped at 2,000 pages and 16 MiB of text.
func ExtractPDFPages(data []byte) ([]string, error) {
	return ExtractPDFPagesContext(context.Background(), data)
}

// ExtractPDFPagesContext is like ExtractPDFPages but respects ctx cancellation.
func ExtractPDFPagesContext(ctx context.Context, data []byte) ([]string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("empty PDF data")
	}
	if len(data) > MaxBinaryBytes {
		return nil, fmt.Errorf("PDF exceeds %d MiB", MaxBinaryBytes>>20)
	}
	raw, err := pdf(ctx, data)
	if err != nil {
		return nil, err
	}
	return splitNormalizedPDFPages(raw)
}

// splitNormalizedPDFPages splits extractor output delimited by form feeds into
// cleaned per-page strings while preserving original page indices and enforcing
// the 2,000-page and 16 MiB output caps.
func splitNormalizedPDFPages(value string) ([]string, error) {
	if value == "" {
		return nil, nil
	}
	value = pdfLineReplacer.Replace(value)
	// Both PDFKit and Poppler emit a form feed after each page; strip the single
	// trailing form feed so an empty final page is still preserved accurately.
	value = strings.TrimSuffix(value, "\f")
	parts := strings.Split(value, "\f")
	if len(parts) > maxPDFPages {
		return nil, fmt.Errorf("PDF exceeds 2,000 pages")
	}
	pages := make([]string, len(parts))
	totalBytes := 0
	for i, raw := range parts {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			pages[i] = ""
			continue
		}
		var page strings.Builder
		page.Grow(len(raw))
		first := true
		for line := range strings.SplitSeq(raw, "\n") {
			if !first {
				page.WriteByte('\n')
			}
			first = false
			cleaned := normalizeArabicPresentationForms(line)
			page.WriteString(cleaned)
			if totalBytes+page.Len() > MaxSourceBytes {
				return nil, fmt.Errorf("extracted PDF text exceeds 16 MiB")
			}
		}
		pages[i] = page.String()
		totalBytes += len(pages[i])
	}
	return pages, nil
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
		if pages > maxPDFPages {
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
