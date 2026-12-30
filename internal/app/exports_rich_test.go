package app

import (
	"strings"
	"testing"

	"edzet/internal/model"
	"edzet/internal/presentations"
)

// Decks and spreadsheets keep their own export tools; export_document names them.
func TestExportDocumentRejectsDecksAndSheetsForDocumentFormats(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, opened, _ := spreadsheetWorkspace(t)
	exports := NewExports(w, t.TempDir())

	deck := presentations.Deck{Settings: presentations.DefaultSettings("")}
	deck.Normalize()
	deck.Slides = append(deck.Slides, deck.NewSlide(presentations.LayoutTitle))
	pres, err := w.CreatePresentation(ctx, opened.Workspace.ID, nil, "Deck", deck)
	if err != nil {
		t.Fatal(err)
	}
	sheet, err := w.CreateSpreadsheet(ctx, CreateSpreadsheetRequest{Title: "Budget", SheetName: "One"})
	if err != nil {
		t.Fatal(err)
	}
	for _, format := range []model.ExportFormat{model.ExportDOCX, model.ExportPDF} {
		_, err := exports.ExportDocument(ctx, model.ExportRequest{DocumentID: pres.ID, Format: format})
		checkError(t, err, model.ErrValidation)
		if !strings.Contains(err.Error(), "edzet_export_presentation") {
			t.Errorf("%s: %v", format, err)
		}
	}
	for _, format := range []model.ExportFormat{model.ExportMarkdown, model.ExportHTML, model.ExportDOCX, model.ExportPDF} {
		_, err := exports.ExportDocument(ctx, model.ExportRequest{DocumentID: sheet.ID, Format: format})
		checkError(t, err, model.ErrValidation)
		if !strings.Contains(err.Error(), "edzet_export_spreadsheet") {
			t.Errorf("%s: %v", format, err)
		}
	}
	// export_presentation still exports decks as Markdown and HTML through here.
	if _, err := exports.ExportDocument(ctx, model.ExportRequest{DocumentID: pres.ID, Format: model.ExportMarkdown}); err != nil {
		t.Fatal(err)
	}
}

// A dialect-2 document exports through the rich engines and reports warnings.
func TestExportRichDocumentReturnsWarnings(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, opened, _ := spreadsheetWorkspace(t)
	exports := NewExports(w, t.TempDir())
	body := "Intro paragraph.\n\n![Missing](assets/none.png)\n"
	doc, err := w.CreateDocument(ctx, model.Document{ProjectID: opened.Workspace.ID, Kind: model.DocumentNote, Title: "Rich", Body: body,
		Layout: map[string]any{"dialect": 2, "page": map[string]any{"size": "A5"}}})
	if err != nil {
		t.Fatal(err)
	}
	result, err := exports.ExportDocument(ctx, model.ExportRequest{DocumentID: doc.ID, Format: model.ExportHTML})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.Content, "@layer ez-layout") || !strings.Contains(result.Content, "@page { size: 419.55pt 595.3pt") {
		t.Fatalf("rich HTML expected:\n%.1500s", result.Content)
	}
	if len(result.Warnings) == 0 || !strings.Contains(strings.Join(result.Warnings, "\n"), "image_skipped") {
		t.Fatalf("warnings = %v", result.Warnings)
	}
	docx, err := exports.ExportDocument(ctx, model.ExportRequest{DocumentID: doc.ID, Format: model.ExportDOCX})
	if err != nil || docx.Encoding != "base64" {
		t.Fatalf("docx: %v %v", err, docx.Encoding)
	}
}
