package app

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"edzet/internal/model"
	"edzet/internal/spreadsheets"
	"edzet/internal/store"
)

func spreadsheetWorkspace(t *testing.T) (*Workspace, model.OpenFolder, *[]WorkspaceChangedEvent) {
	t.Helper()
	db, err := store.Open(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	events := &[]WorkspaceChangedEvent{}
	w := NewWorkspace(db, EventPublisher(func(event WorkspaceChangedEvent) { *events = append(*events, event) }))
	opened, err := w.OpenFolder(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return w, opened, events
}

func TestSpreadsheetVaultFileAndResync(t *testing.T) {
	ctx := t.Context()
	w, opened, events := spreadsheetWorkspace(t)
	created, err := w.CreateSpreadsheet(ctx, CreateSpreadsheetRequest{Title: "Budget", SheetName: "ހަރަދު", RTL: true})
	if err != nil {
		t.Fatal(err)
	}
	wb := created.Workbook
	wb.Sheets[0].Cells["A1"] = "ބަތް"
	wb.Sheets[0].Cells["B1"] = "12"
	wb.Sheets[0].Cells["B2"] = "=B1*2"
	wb.Sheets[0].Freeze = spreadsheets.Freeze{Rows: 1}
	saved, err := w.SaveWorkbook(ctx, created.ID, created.Version, wb)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range *events {
		data := strings.Join(event.DocumentIDs, "")
		if strings.Contains(data, "ބަތް") {
			t.Fatal("an event carried cell data")
		}
	}
	if _, err := w.SaveWorkbook(ctx, created.ID, created.Version, wb); !errors.Is(err, model.ErrConflict) {
		t.Fatalf("stale save: %v", err)
	}

	path := filepath.Join(opened.Path, "Budget.edzet")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{"edzet: 1", "kind: spreadsheet", "workbook:", "rtl: true", "freeze:", "## ހަރަދު\n\nA1\tބަތް\nB1\t12\nB2\t=B1*2\n"} {
		if !strings.Contains(text, want) {
			t.Fatalf("vault file lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "edzet:workbook") {
		t.Fatal("the stored header leaked into the vault file")
	}

	// Another tool adds frontmatter keys and edits a cell on disk.
	edited := strings.Replace(text, "workbook:\n", "tags: [finance]\nworkbook:\n  owner: ledger-app\n", 1)
	edited = strings.Replace(edited, "B1\t12\n", "B1\t20\n", 1)
	if err := os.WriteFile(path, []byte(edited), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := w.RefreshVault(ctx); err != nil {
		t.Fatal(err)
	}
	reloaded, err := w.GetWorkbook(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Version <= saved.Version || reloaded.Workbook.Sheets[0].Cells["B1"] != "20" || !reloaded.Workbook.Sheets[0].RTL {
		t.Fatalf("reloaded = %+v", reloaded.Workbook.Sheets[0])
	}
	read, err := w.ReadRange(ctx, created.ID, "", "B2", 0)
	if err != nil || read.Rows[0][0] != "40" {
		t.Fatalf("read = %+v %v", read, err)
	}

	// A save from the desktop keeps the foreign keys.
	reloaded.Workbook.Extra = nil
	reloaded.Workbook.Sheets[0].Cells["C1"] = "new"
	if _, err := w.SaveWorkbook(ctx, created.ID, reloaded.Version, reloaded.Workbook); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(path)
	for _, want := range []string{"tags: [finance]", "owner: ledger-app", "C1\tnew"} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("save dropped %q:\n%s", want, raw)
		}
	}
	list, err := w.ListSpreadsheets(ctx, "")
	if err != nil || len(list) != 1 || list[0].Sheets[0] != "ހަރަދު" {
		t.Fatalf("list = %+v %v", list, err)
	}
	if _, err := w.GetWorkbook(ctx, mustNote(t, w, opened)); err == nil {
		t.Fatal("a note opened as a spreadsheet")
	}
}

func mustNote(t *testing.T, w *Workspace, opened model.OpenFolder) string {
	t.Helper()
	doc, err := w.CreateDocument(t.Context(), model.Document{ProjectID: opened.Workspace.ID, Kind: model.DocumentNote, Title: "Note"})
	if err != nil {
		t.Fatal(err)
	}
	return doc.ID
}

func TestSpreadsheetRangesAndSheets(t *testing.T) {
	ctx := t.Context()
	w, _, _ := spreadsheetWorkspace(t)
	created, err := w.CreateSpreadsheet(ctx, CreateSpreadsheetRequest{Title: "Scores"})
	if err != nil {
		t.Fatal(err)
	}
	written, err := w.WriteRange(ctx, WriteRangeRequest{ID: created.ID, Version: created.Version, Range: "A1",
		Values: [][]string{{"name", "score"}, {"Aisha", "88"}, {"Total", "=SUM(B2:B2)"}}})
	if err != nil {
		t.Fatal(err)
	}
	if written.Version != created.Version+1 || len(written.Changes) != 6 || written.Changes[5].Value != "88" || written.Changes[5].Before != "" {
		t.Fatalf("write = %+v", written)
	}
	if _, err := w.WriteRange(ctx, WriteRangeRequest{ID: created.ID, Version: created.Version, Range: "A1", Values: [][]string{{"x"}}}); !errors.Is(err, model.ErrConflict) {
		t.Fatalf("stale write: %v", err)
	}
	added, err := w.AddSheet(ctx, SheetChange{ID: created.ID, Version: written.Version, Name: "Notes"})
	if err != nil || len(added.Sheets) != 2 {
		t.Fatalf("add = %+v %v", added, err)
	}
	written, err = w.WriteRange(ctx, WriteRangeRequest{ID: created.ID, Version: added.Version, Sheet: "Notes", Range: "A1", Values: [][]string{{"=Sheet1!B3*2"}}})
	if err != nil || written.Changes[0].Value != "176" {
		t.Fatalf("cross-sheet write = %+v %v", written, err)
	}
	renamed, err := w.RenameSheet(ctx, SheetChange{ID: created.ID, Version: written.Version, Sheet: "Sheet1", Name: "Class 7"})
	if err != nil {
		t.Fatal(err)
	}
	read, err := w.ReadRange(ctx, created.ID, "Notes", "A1", 0)
	if err != nil || read.Cells[0].Formula != "='Class 7'!B3*2" || read.Rows[0][0] != "176" {
		t.Fatalf("after rename = %+v %v", read, err)
	}
	rtl := true
	flipped, err := w.SetSheetRTL(ctx, SheetChange{ID: created.ID, Version: renamed.Version, Sheet: "Notes", RTL: &rtl})
	if err != nil || !flipped.Sheets[1].RTL {
		t.Fatalf("rtl = %+v %v", flipped, err)
	}
	deleted, err := w.DeleteSheet(ctx, SheetChange{ID: created.ID, Version: flipped.Version, Sheet: "Notes"})
	if err != nil || len(deleted.Sheets) != 1 {
		t.Fatalf("delete = %+v %v", deleted, err)
	}
	if _, err := w.DeleteSheet(ctx, SheetChange{ID: created.ID, Version: deleted.Version, Sheet: "Class 7"}); err == nil {
		t.Fatal("deleted the last sheet")
	}

	file, err := w.RenderSpreadsheet(ctx, created.ID, "csv", "")
	if err != nil || string(file.Data) != "name,score\r\nAisha,88\r\nTotal,88\r\n" || file.Filename != "Scores.csv" {
		t.Fatalf("csv = %q %+v %v", file.Data, file, err)
	}
	xlsx, err := w.RenderSpreadsheet(ctx, created.ID, "xlsx", "")
	if err != nil || !bytes.HasPrefix(xlsx.Data, []byte("PK")) {
		t.Fatalf("xlsx = %v", err)
	}
	imported, err := w.ImportSpreadsheet(ctx, "", "Copy.xlsx", xlsx.Data)
	if err != nil || imported.Workbook.Sheets[0].Name != "Class 7" || imported.Workbook.Sheets[0].Cells["B3"] != "=SUM(B2:B2)" {
		t.Fatalf("import = %+v %v", imported, err)
	}
	csv, err := w.ImportSpreadsheet(ctx, "", "ލިސްޓު.csv", []byte("\xef\xbb\xbfނަން,ޢުމުރު\nއަލީ,12\n"))
	if err != nil || csv.Title != "ލިސްޓު" || !csv.Workbook.Sheets[0].RTL || csv.Workbook.Sheets[0].Cells["A2"] != "އަލީ" {
		t.Fatalf("csv import = %+v %v", csv, err)
	}
	if _, err := w.ImportSpreadsheet(ctx, "", "notes.pdf", []byte("x")); err == nil {
		t.Fatal("imported a pdf as a spreadsheet")
	}
}
