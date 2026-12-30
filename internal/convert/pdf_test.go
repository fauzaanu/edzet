package convert

import (
	"strings"
	"testing"
)

func TestPDFPages(t *testing.T) {
	t.Parallel()
	got, err := pdfPages("English\r\n\r\n:::pagebreak\f\fދިވެހި\f")
	if err != nil {
		t.Fatal(err)
	}
	if got.File.Body != "English\n\n\\:::pagebreak\n\n:::pagebreak\n\nދިވެހި\n" || got.File.Layout() == nil {
		t.Fatalf("%q, %+v", got.File.Body, got.File.Layout())
	}
	for _, s := range []string{" \f\n", strings.Repeat("a\f", 2001)} {
		if _, err := pdfPages(s); err == nil {
			t.Fatal("expected an empty or oversized PDF to fail")
		}
	}
}

func TestSplitNormalizedPDFPages(t *testing.T) {
	t.Parallel()
	// Preserves exact page indices across blank/image-only pages and normalizes
	// Arabic presentation forms without escaping Markdown syntax.
	raw := "Page 1 :::literal\r\n\uFE8D\uFE91\f\fPage 3\f\f"
	pages, err := splitNormalizedPDFPages(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 4 {
		t.Fatalf("len(pages) = %d, want 4 (%q)", len(pages), pages)
	}
	if pages[0] != "Page 1 :::literal\nاب" {
		t.Fatalf("page 1 = %q", pages[0])
	}
	if pages[1] != "" {
		t.Fatalf("page 2 = %q, want empty string", pages[1])
	}
	if pages[2] != "Page 3" {
		t.Fatalf("page 3 = %q, want Page 3", pages[2])
	}
	if pages[3] != "" {
		t.Fatalf("page 4 = %q, want empty string", pages[3])
	}

	// Empty extractor output yields no pages without error (scanned PDF signal).
	if empty, err := splitNormalizedPDFPages(""); err != nil || len(empty) != 0 {
		t.Fatalf("empty = %v, %v", empty, err)
	}

	// Single blank page (scanned 1-page PDF) yields 1 empty page entry.
	if blank, err := splitNormalizedPDFPages("\f"); err != nil || len(blank) != 1 || blank[0] != "" {
		t.Fatalf("blank = %#v, %v", blank, err)
	}

	// Caps at 2,000 pages.
	if _, err := splitNormalizedPDFPages(strings.Repeat("a\f", 2001)); err == nil {
		t.Fatal("expected >2000 pages to fail")
	}

	// Caps at 16 MiB.
	if _, err := splitNormalizedPDFPages(strings.Repeat("x", MaxSourceBytes+1) + "\f"); err == nil {
		t.Fatal("expected >16 MiB output to fail")
	}

	// Invalid PDF inputs fail cleanly.
	if _, err := ExtractPDFPages(nil); err == nil {
		t.Fatal("expected empty PDF bytes to fail")
	}
	if _, err := ExtractPDFPages([]byte("not a pdf")); err == nil {
		t.Fatal("expected invalid PDF header to fail")
	}
}
