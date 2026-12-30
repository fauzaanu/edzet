//go:build darwin && cgo

package export

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"edzet/internal/model"
)

// TestNativeRichPDF runs the paged WebKit engine end to end in the hidden
// helper process: paginator injected with content JavaScript off, one
// capture per page, redrawn at 0.75 scale with link annotations restored.
func TestNativeRichPDF(t *testing.T) {
	t.Parallel()
	var body strings.Builder
	body.WriteString("# Opening {#opening}\n\nSee [the web](https://edzet.com) and [the end](#closing).\n\n")
	for i := 0; i < 60; i++ {
		body.WriteString("ދިވެހި ބަސް English paragraph that fills the page with enough words to wrap across lines.\n\n")
	}
	body.WriteString("# Closing {#closing}\n\nDone.\n")
	d := Document{Title: "Paged", Language: "dv", Source: body.String(), Dialect: 2, Date: "2026-01-15",
		Layout: map[string]any{
			"dialect": 2,
			"page":    map[string]any{"size": "A5"},
			"footers": map[string]any{"default": map[string]any{"center": "Page {page} of {pages}"}},
		}}
	data, warnings, err := RenderWithWarnings(t.Context(), d, model.ExportPDF, "")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(data, []byte("%PDF-")) {
		t.Fatal("not a PDF")
	}
	pages := bytes.Count(data, []byte("/Type /Page\n")) + bytes.Count(data, []byte("/Type /Page ")) + bytes.Count(data, []byte("/Type /Page>")) + bytes.Count(data, []byte("/Type /Page/"))
	if pages < 2 {
		t.Fatalf("expected several pages, got %d (warnings %v)", pages, warnings)
	}
	box := regexp.MustCompile(`/MediaBox \[\s*0 0 ([0-9.]+) ([0-9.]+)\s*\]`).FindSubmatch(data)
	if box == nil {
		t.Fatal("no MediaBox")
	}
	if w, h := string(box[1]), string(box[2]); !strings.HasPrefix(w, "419") || !strings.HasPrefix(h, "595") {
		t.Fatalf("A5 page expected, MediaBox %s x %s", w, h)
	}
	if !bytes.Contains(data, []byte("https://edzet.com")) {
		t.Error("external link annotation missing")
	}
	if extractor, err := exec.LookPath("pdftotext"); err == nil {
		path := filepath.Join(t.TempDir(), "paged.pdf")
		_ = os.WriteFile(path, data, 0o600)
		text, err := exec.CommandContext(t.Context(), extractor, path, "-").Output()
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(text), "Page 1 of") || !strings.Contains(string(text), "Closing") {
			t.Errorf("page fields or content missing:\n%.600s", text)
		}
	}
}

// Each paragraph wraps at a preserved space just outside the inline margin.
// WebKit includes that hanging space in Range.getClientRects(). All twelve
// lines fit on a single page even though the text rectangles look too wide.
func TestRichPDFHangingSpacesDoNotBreakPages(t *testing.T) {
	t.Parallel()
	d := Document{
		Title: "Wrapped lines", Language: "en", Dialect: 2,
		Typography: Typography{English: "Courier New"},
		Source:     strings.Repeat(strings.Repeat("loop ", 18)+"done.\n\n", 6),
		Layout: map[string]any{
			"dialect":  2,
			"defaults": map[string]any{"size": "12pt"},
			"page":     map[string]any{"size": "A4", "margins": map[string]any{"start": "23mm", "end": "23mm"}},
		},
	}
	data, _, err := RenderWithWarnings(t.Context(), d, model.ExportHTMLPDF, "")
	if err != nil {
		t.Fatal(err)
	}
	if pages := len(regexp.MustCompile(`/Type\s*/Page\b`).FindAll(data, -1)); pages != 1 {
		t.Fatalf("six two-line paragraphs should fit on one page, got %d", pages)
	}
}
