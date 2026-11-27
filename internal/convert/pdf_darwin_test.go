//go:build darwin && cgo

package convert

import (
	"strings"
	"testing"

	"fusedocs/internal/export"
	"fusedocs/internal/model"
)

func TestPDFRoundTrip(t *testing.T) {
	const thaana = "މިއީ ދިވެހިބަހުގެ ލިޔުމެއް"
	const arabic = "سلام العالم"
	text := thaana + "\n\nMixed English paragraph\n\n" + arabic
	source := export.Document{Title: "FuseDocs PDF", Language: "dv", Direction: "rtl", Blocks: []export.Block{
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
	assertContains(t, file.Body, "FuseDocs PDF\n", thaana+"\n\nMixed English paragraph", arabic)
	if strings.Count(file.Body, "FuseDocs PDF") != 1 {
		t.Fatalf("PDFKit left overlapping copies of the title")
	}
	if count := strings.Count(file.Body, "and English."); count != 55 {
		t.Errorf("PDFKit extracted %d of 55 repeated lines", count)
	}
}
