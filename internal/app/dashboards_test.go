package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"edzet/internal/model"
	"edzet/internal/spreadsheets"
)

func TestDashboardVaultLifecycleUndoAndConflicts(t *testing.T) {
	t.Parallel()
	w, folder, _ := spreadsheetWorkspace(t)
	vaultDir := folder.Path
	exports := NewExports(w, filepath.Join(t.TempDir(), "exports"))
	ctx := t.Context()

	doc, err := w.CreateSpreadsheet(ctx, CreateSpreadsheetRequest{Title: "DashBook", SheetName: "Data"})
	if err != nil {
		t.Fatal(err)
	}
	written, err := w.WriteRange(ctx, WriteRangeRequest{
		ID:      doc.ID,
		Version: doc.Version,
		Range:   "A1",
		Values: [][]string{
			{"Region", "Date", "Revenue", "Target", "Hidden"},
			{"North", "2026-01-10", "120", "100", "PRIVATE_ROW_1"},
			{"South", "2026-02-10", "80", "0", "PRIVATE_ROW_2"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	dashSpec := spreadsheets.DashboardSpec{
		Schema: spreadsheets.DashboardSchema,
		ID:     "d-main",
		Title:  "Sales Dashboard",
		Panels: []spreadsheets.DashboardPanel{
			{ID: "kpi", Kind: "scorecard", Range: "A1:E3", ValueField: "C", BaselineField: "D", Col: 0, Row: 0, ColSpan: 4, RowSpan: 2},
			{ID: "tbl", Kind: "table", Range: "A1:E3", Columns: []string{"A", "C"}, Col: 4, Row: 0, ColSpan: 8, RowSpan: 4},
		},
		Controls: []spreadsheets.DashboardControl{
			{ID: "s-reg", Kind: "slicer", Range: "A1:E3", Field: "A", Private: true},
		},
	}
	storySpec := spreadsheets.StorySpec{
		Schema: spreadsheets.StorySchema,
		ID:     "st-main",
		Title:  "Sales Story",
		Steps: []spreadsheets.StoryStep{
			{ID: "step-1", Title: "Overview", Caption: "Public metrics only", DashboardID: "d-main", ReducedMotion: true},
		},
	}

	target := ChartTarget{ID: doc.ID, Sheet: "Data"}
	previewReq := DashboardPreviewRequest{
		ChartTarget: target,
		Version:     written.Version,
		Dashboards:  []DashboardChange{{Op: "create", DashboardID: "d-main", Spec: &dashSpec}},
		Stories:     []StoryChange{{Op: "create", StoryID: "st-main", Spec: &storySpec}},
	}
	plan, err := w.PreviewDashboard(ctx, previewReq)
	if err != nil {
		t.Fatalf("PreviewDashboard failed: %v", err)
	}
	if len(plan.PreviewHash) != 64 {
		t.Fatalf("expected 64-char previewHash, got %q", plan.PreviewHash)
	}

	// Mismatched previewHash fails with conflict without mutating.
	_, err = w.ApplyDashboardChanges(ctx, DashboardApplyRequest{
		DashboardPreviewRequest: previewReq,
		PreviewHash:             strings.Repeat("0", 64),
		IdempotencyKey:          "bad-hash",
	})
	if !errors.Is(err, model.ErrConflict) {
		t.Fatalf("expected conflict for bad previewHash, got %v", err)
	}

	// Apply succeeds and persists to vault .edzet file.
	applyReq := DashboardApplyRequest{
		DashboardPreviewRequest: previewReq,
		PreviewHash:             plan.PreviewHash,
		IdempotencyKey:          "create-dash-1",
	}
	applied, err := w.ApplyDashboardChanges(ctx, applyReq)
	if err != nil {
		t.Fatalf("ApplyDashboardChanges failed: %v", err)
	}
	if applied.Version != written.Version+1 || applied.RevisionID == "" {
		t.Fatalf("unexpected apply result: %+v", applied)
	}

	// Idempotent replay returns exact prior result without bumping version.
	replayed, err := w.ApplyDashboardChanges(ctx, applyReq)
	if err != nil || replayed.Version != applied.Version || replayed.RevisionID != applied.RevisionID {
		t.Fatalf("idempotent replay mismatch: %+v err=%v", replayed, err)
	}

	// Reusing idempotencyKey with a different payload returns conflict.
	differentTitle := "Other"
	_, err = w.ApplyDashboardChanges(ctx, DashboardApplyRequest{
		DashboardPreviewRequest: DashboardPreviewRequest{
			ChartTarget: target,
			Version:     applied.Version,
			Dashboards:  []DashboardChange{{Op: "patch", DashboardID: "d-main", Title: &differentTitle}},
		},
		PreviewHash:    plan.PreviewHash,
		IdempotencyKey: "create-dash-1",
	})
	if !errors.Is(err, model.ErrConflict) {
		t.Fatalf("expected conflict on reused idempotencyKey with different request, got %v", err)
	}

	// Verify persisted .edzet file in vault contains dashboards & stories.
	edzetBytes, err := os.ReadFile(filepath.Join(vaultDir, "DashBook.edzet"))
	if err != nil {
		t.Fatalf("failed reading vault .edzet: %v", err)
	}
	if !strings.Contains(string(edzetBytes), "d-main") || !strings.Contains(string(edzetBytes), "st-main") {
		t.Fatalf("vault .edzet missing persisted dashboard or story")
	}

	// List & evaluate with session slicer.
	listed, err := w.ListDashboards(ctx, DashboardListRequest{ChartTarget: target})
	if err != nil || len(listed.Dashboards) != 1 || len(listed.Stories) != 1 {
		t.Fatalf("ListDashboards unexpected: %+v err=%v", listed, err)
	}
	evalResp, err := w.EvaluateDashboard(ctx, DashboardEvalRequest{
		ChartTarget: target,
		DashboardID: "d-main",
		Selection: spreadsheets.SelectionState{
			Slicers: map[string][]spreadsheets.TypedFilterValue{
				"s-reg": {{Kind: "text", Text: "South"}},
			},
		},
	})
	if err != nil {
		t.Fatalf("EvaluateDashboard failed: %v", err)
	}
	if !evalResp.Evaluation.Panels[0].Scorecard.ZeroBaseline {
		t.Fatalf("expected zero-baseline warning for South")
	}

	// Export story as HTML inline and verify Private column E stripped + zero scripts.
	exported, err := exports.ExportStory(ctx, StoryExportRequest{ChartTarget: target, StoryID: "st-main", Format: "html"}, "")
	if err != nil {
		t.Fatalf("ExportStory HTML failed: %v", err)
	}
	if strings.Contains(exported.Export.Content, "PRIVATE_ROW_") {
		t.Fatalf("unselected column E leaked into story export")
	}
	if !exported.DataAudit.ZeroScripts || !exported.DataAudit.ZeroRemoteURLs {
		t.Fatalf("unexpected dataAudit: %+v", exported.DataAudit)
	}

	// Undo / restore to before-snapshot removes dashboard & story cleanly.
	restored, err := w.RestoreRevision(ctx, model.RestoreRequest{
		VersionedID: model.VersionedID{ID: doc.ID, Version: applied.Version},
		RevisionID:  applied.RevisionID,
	})
	if err != nil {
		t.Fatalf("RestoreRevision failed: %v", err)
	}
	afterUndo, err := w.ListDashboards(ctx, DashboardListRequest{ChartTarget: target})
	if err != nil || len(afterUndo.Dashboards) != 0 || len(afterUndo.Stories) != 0 || afterUndo.Version != restored.Version {
		t.Fatalf("expected empty dashboards/stories after undo, got %+v err=%v", afterUndo, err)
	}
}
