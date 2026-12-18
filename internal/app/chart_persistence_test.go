package app

import (
	"edzet/internal/ai"
	"edzet/internal/model"
	"edzet/internal/spreadsheets"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestChartOnlyVaultResyncAndRestore(t *testing.T) {
	ctx := t.Context()
	w, folder, _ := spreadsheetWorkspace(t)
	created := must[WorkbookDocument](t)(w.CreateSpreadsheet(ctx, CreateSpreadsheetRequest{Title: "Chart", SheetName: "Data", RTL: true}))
	sheet := created.Workbook.Sheets[0]
	sheet.Cells["O203"] = "99001"
	sheet.Charts = []spreadsheets.Chart{{ID: "c", Type: "bar", Range: "A1:O203", Title: "ޚަރަދު", Extra: map[string]any{"vendor": "retain"}}}
	saved := must[WorkbookSaved](t)(w.SaveWorkbook(ctx, created.ID, created.Version, created.Workbook))
	path := filepath.Join(folder.Path, "Chart.edzet")
	raw := must[[]byte](t)(os.ReadFile(path))
	edited := strings.Replace(string(raw), "ޚަރަދު", "ބަޖެޓް", 1)
	if edited == string(raw) {
		t.Fatal("chart missing from vault")
	}
	if err := os.WriteFile(path, []byte(edited), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := w.RefreshVault(ctx); err != nil {
		t.Fatal(err)
	}
	doc := must[WorkbookDocument](t)(w.GetWorkbook(ctx, created.ID))
	if doc.Version <= saved.Version || len(doc.Workbook.Sheets[0].Charts) != 1 {
		t.Fatalf("lost chart-only disk edit: %+v", doc)
	}
	c := &doc.Workbook.Sheets[0].Charts[0]
	if c.Type != "column" || c.Title != "ބަޖެޓް" || c.Extra["vendor"] != "retain" {
		t.Fatalf("%+v", c)
	}
	c.Title = "Revised"
	actor := model.WithMutationActor(ctx, model.MutationActor{Source: model.RevisionAI, Kind: "chat", RunID: "chart-turn", ToolName: "edzet_apply_chart_changes"})
	saved = must[WorkbookSaved](t)(w.SaveWorkbook(actor, doc.ID, doc.Version, doc.Workbook))
	w.FinishAIRun(ai.Terminal{Run: ai.Run{RunID: "chart-turn", Status: "done"}})
	revs := must[[]model.RevisionSummary](t)(w.ListRevisionSummaries(ctx, doc.ID))
	for _, r := range revs {
		if r.Kind != model.RevisionKindAIBefore || r.RunID != "chart-turn" {
			continue
		}
		restored := must[model.Document](t)(w.RestoreRevision(ctx, model.RestoreRequest{VersionedID: model.VersionedID{ID: doc.ID, Version: saved.Version}, RevisionID: r.ID}))
		s := spreadsheets.FromStored(restored.Body).Sheets[0]
		if s.Charts[0].Title != "ބަޖެޓް" || s.Cells["O203"] != "99001" {
			t.Fatal("chart restore changed source")
		}
		return
	}
	t.Fatalf("missing chart checkpoint: %+v", revs)
}
