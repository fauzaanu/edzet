//go:build darwin && cgo

package convert

import (
	"strings"
	"testing"

	"edzet/internal/export"
	"edzet/internal/model"
	"edzet/internal/testutil"
)

func TestPDFRoundTrip(t *testing.T) {
	t.Parallel()
	testutil.RequireDesktopSession(t)
	const thaana = "މިއީ ދިވެހިބަހުގެ ލިޔުމެއް"
	const arabic = "سلام العالم"
	text := thaana + "\n\nMixed English paragraph\n\n" + arabic
	source := export.Document{Title: "Edzet PDF", Language: "dv", Direction: "rtl", Blocks: []export.Block{
		{Text: text + strings.Repeat("\n\n"+thaana+" and English.", 55)},
	}}
	data, err := export.Render(t.Context(), source, model.ExportPDF)
	if err != nil {
		t.Fatal(err)
	}
	file, err := Document(t.Context(), "export.pdf", data, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertContains(t, file.Body, "Edzet PDF\n", thaana+"\n\nMixed English paragraph", arabic)
	if strings.Count(file.Body, "Edzet PDF") != 1 {
		t.Fatalf("PDFKit left overlapping copies of the title")
	}
	if count := strings.Count(file.Body, "and English."); count != 55 {
		t.Errorf("PDFKit extracted %d of 55 repeated lines", count)
	}

	pages, err := ExtractPDFPagesContext(t.Context(), data)
	if err != nil {
		t.Fatalf("ExtractPDFPagesContext: %v", err)
	}
	if len(pages) < 2 {
		t.Fatalf("expected multi-page PDF, got %d page(s)", len(pages))
	}
	joined := strings.Join(pages, "\n\n")
	assertContains(t, joined, "Edzet PDF", thaana, "Mixed English paragraph", arabic)
}
