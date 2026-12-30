package desktop

import (
	"errors"
	"reflect"
	"testing"

	"edzet/internal/app"
	"edzet/internal/model"
	"edzet/internal/spreadsheets"
	"edzet/internal/store"
)

func TestSpreadsheetServiceAnalysisVisualGateAndDelegation(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	workspace := app.NewWorkspace(db, nil)
	if _, err := workspace.OpenFolder(ctx, t.TempDir()); err != nil {
		t.Fatal(err)
	}

	// Real CoreGate refuses unverified calls to RunAnalysis, GetAnalysis, and ReadAnalysisVisual.
	realGate, err := NewCoreGate()
	if err != nil {
		t.Fatal(err)
	}
	gatedService := NewSpreadsheetService(realGate, workspace)
	if _, err := gatedService.RunAnalysis(ctx, app.RunAnalysisRequest{}); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatalf("RunAnalysis without core capability: got %v want ErrUnauthorized", err)
	}
	if _, err := gatedService.GetAnalysis(ctx, app.GetAnalysisRequest{}); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatalf("GetAnalysis without core capability: got %v want ErrUnauthorized", err)
	}
	if _, err := gatedService.ReadAnalysisVisual(ctx, app.AnalysisVisualRequest{}); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatalf("ReadAnalysisVisual without core capability: got %v want ErrUnauthorized", err)
	}

	// Verified context passes CoreGate and delegates cleanly to workspace.
	coreCtx := realGate.WithCore(ctx)
	doc, err := gatedService.CreateSpreadsheet(coreCtx, app.CreateSpreadsheetRequest{Title: "AnalysisVisual"})
	if err != nil {
		t.Fatal(err)
	}
	doc.Workbook.Sheets[0].Cells = map[string]string{
		"A1": "Group", "B1": "X", "C1": "Y", "D1": "W",
		"A2": "East", "B2": "10", "C2": "20", "D2": "2",
		"A3": "East", "B3": "30", "C3": "40", "D3": "3",
		"A4": "East", "B4": "bad", "C4": "50", "D4": "1",
		"A5": "West", "B5": "5", "C5": "15", "D5": "4",
	}
	saved, err := gatedService.SaveWorkbook(coreCtx, doc.ID, doc.Version, doc.Workbook)
	if err != nil {
		t.Fatal(err)
	}
	target := app.ChartTarget{ID: doc.ID}
	spec := spreadsheets.AnalysisSpec{
		Schema:  1,
		ID:      "desktop-corr",
		Method:  "correlation",
		Range:   "A1:D5",
		Headers: "first",
		Groups:  []string{"A"},
		Values:  []string{"B", "C"},
		Weight:  "D",
	}

	preview, err := gatedService.RunAnalysis(coreCtx, app.RunAnalysisRequest{
		ChartTarget: target,
		Version:     saved.Version,
		Spec:        spec,
	})
	if err != nil {
		t.Fatal(err)
	}
	if preview.Visual != nil || preview.Total != 8 {
		t.Fatalf("unexpected preview: total=%d visual=%v", preview.Total, preview.Visual)
	}

	visReq := app.AnalysisVisualRequest{
		ChartTarget: target,
		Version:     saved.Version,
		Spec:        spec,
		PreviewHash: preview.PreviewHash,
		Index:       0,
		Offset:      0,
	}
	got, err := gatedService.ReadAnalysisVisual(coreCtx, visReq)
	if err != nil {
		t.Fatal(err)
	}
	direct, err := workspace.ReadAnalysisVisual(ctx, visReq)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, direct) {
		t.Fatalf("desktop ReadAnalysisVisual diverged from workspace:\ngot:  %+v\nwant: %+v", got, direct)
	}
	if got.Visual == nil || got.Visual.Total != 3 || !reflect.DeepEqual(got.Visual.SourceRows, []int{2, 3, 4}) {
		t.Fatalf("unexpected East visual: %+v", got.Visual)
	}
	if got.Visual.Values[0][2] != nil {
		t.Fatalf("expected nil for text cell B4, got %v", *got.Visual.Values[0][2])
	}

	// Stale version and previewHash propagate model.ErrConflict.
	staleVer := visReq
	staleVer.Version--
	if _, err := gatedService.ReadAnalysisVisual(coreCtx, staleVer); !errors.Is(err, model.ErrConflict) {
		t.Fatalf("stale version: got %v want ErrConflict", err)
	}
	staleHash := visReq
	staleHash.PreviewHash = "stale"
	if _, err := gatedService.ReadAnalysisVisual(coreCtx, staleHash); !errors.Is(err, model.ErrConflict) {
		t.Fatalf("stale previewHash: got %v want ErrConflict", err)
	}

	// Non-summary/non-correlation method propagates model.ErrValidation.
	badMethod := visReq
	badMethod.Spec.Method = "regression"
	if _, err := gatedService.ReadAnalysisVisual(coreCtx, badMethod); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("regression visual: got %v want ErrValidation", err)
	}

	// Persist recipe and verify GetAnalysis delegation through SpreadsheetService.
	previewReq := app.ChartPreviewRequest{
		ChartTarget: target,
		Version:     saved.Version,
		Analyses:    []app.AnalysisChange{{Op: "create", AnalysisID: spec.ID, Spec: &preview.Spec, PreviewHash: preview.PreviewHash}},
	}
	plan, err := gatedService.PreviewChart(coreCtx, previewReq)
	if err != nil {
		t.Fatal(err)
	}
	applied, err := gatedService.ApplyChartChanges(coreCtx, app.ChartApplyRequest{
		ChartPreviewRequest: previewReq,
		PreviewHash:         plan.PreviewHash,
		IdempotencyKey:      "save-desktop-corr",
	})
	if err != nil {
		t.Fatal(err)
	}
	fetched, err := gatedService.GetAnalysis(coreCtx, app.GetAnalysisRequest{
		ChartTarget: target,
		AnalysisID:  spec.ID,
		Version:     applied.Version,
	})
	if err != nil {
		t.Fatal(err)
	}
	if fetched.Total != preview.Total || fetched.SourceChanged {
		t.Fatalf("unexpected GetAnalysis result: %+v", fetched)
	}
}
