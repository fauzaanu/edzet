package desktop

import (
	"bytes"
	"encoding/base64"
	"testing"

	"edzet/internal/app"
	"edzet/internal/store"
)

func TestChartBindingsShareWorkspace(t *testing.T) {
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
	service := NewSpreadsheetService(NewTestCoreGate(), workspace)
	doc, err := service.CreateSpreadsheet(ctx, app.CreateSpreadsheetRequest{Title: "Chart"})
	if err != nil {
		t.Fatal(err)
	}
	doc.Workbook.Sheets[0].Cells = map[string]string{"A1": "Label", "B1": "Value", "A2": "East", "B2": "18"}
	saved, err := service.SaveWorkbook(ctx, doc.ID, doc.Version, doc.Workbook)
	if err != nil {
		t.Fatal(err)
	}
	kind, rng := "pie", "A1:B2"
	target := app.ChartTarget{ID: doc.ID}
	profile, err := service.ProfileRange(ctx, app.ChartProfileRequest{ChartTarget: target, Range: rng})
	if err != nil || profile.Profile.Included != 1 {
		t.Fatalf("profile %v %v", profile, err)
	}
	req := app.ChartPreviewRequest{ChartTarget: target, Version: saved.Version, Changes: []app.ChartChange{{Op: "create", ChartID: "a", Range: &rng, Type: &kind}}}
	plan, err := service.PreviewChart(ctx, req)
	if err != nil || *plan.Changes[0].Profile.Denominator != 18 {
		t.Fatalf("preview %v %v", plan, err)
	}
	applied, err := service.ApplyChartChanges(ctx, app.ChartApplyRequest{ChartPreviewRequest: req, PreviewHash: plan.PreviewHash, IdempotencyKey: "one"})
	if err != nil {
		t.Fatal(err)
	}
	ref := app.ChartRef{ChartTarget: target, ChartID: "a"}
	list, err := service.ListCharts(ctx, app.ChartListRequest{ChartTarget: target})
	if err != nil || list.Version != applied.Version || len(list.Charts) != 1 {
		t.Fatal("chart list", err)
	}
	detail, err := service.GetChart(ctx, ref)
	if err != nil || detail.Chart.Type != "pie" {
		t.Fatal("chart detail", err)
	}
	file, err := service.ExportChart(ctx, app.ChartExportRequest{ChartRef: ref})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := base64.StdEncoding.DecodeString(file.DataBase64)
	if err != nil || file.MediaType != "image/svg+xml" || !bytes.Contains(raw, []byte("<svg")) {
		t.Fatal("chart desktop export", err)
	}
	actual, err := workspace.RenderChart(ctx, ref)
	if err != nil || !bytes.Equal(raw, actual.Data) {
		t.Fatal("desktop and saved SVG differ", err)
	}
}
