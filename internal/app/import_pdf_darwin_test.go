//go:build darwin && cgo

package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"edzet/internal/export"
	"edzet/internal/model"
	"edzet/internal/testutil"
)

func TestPDFImportIntoDocs(t *testing.T) {
	t.Parallel()
	testutil.RequireDesktopSession(t)
	ctx := t.Context()
	w, opened, _ := spreadsheetWorkspace(t)
	text := "ދިވެހި"
	data, err := export.Render(ctx, export.Document{Title: "English", Language: "dv", Direction: "rtl", Blocks: []export.Block{{Text: text}}}, model.ExportPDF)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(opened.Path, "sample.pdf")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	sources, err := w.ListImportSources(ctx, opened.Workspace.ID)
	if err != nil || len(sources) != 1 {
		t.Fatalf("sources: %v %v", sources, err)
	}
	id, err := w.ImportProjectFile(ctx, opened.Workspace.ID, sources[0].Key)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := w.GetDocument(ctx, id)
	if err != nil || doc.Kind != model.DocumentNote || !strings.Contains(doc.Body, text) || !strings.Contains(doc.Body, "English") {
		t.Fatalf("PDF import: %q %v", doc.Body, err)
	}
}
