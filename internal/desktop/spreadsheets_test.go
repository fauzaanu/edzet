package desktop

import (
	"bytes"
	"encoding/base64"
	"testing"

	"edzet/internal/app"
	"edzet/internal/spreadsheets"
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
	// Graph chart job + ReadChartGraphPage bridge path.
	wbDoc, err := service.GetWorkbook(ctx, doc.ID)
	if err != nil {
		t.Fatal(err)
	}
	wbDoc.Workbook.Sheets[0].Cells = map[string]string{
		"A1": "Src", "B1": "Dst", "C1": "W",
		"A2": "port", "B2": "hub", "C2": "12",
		"A3": "hub", "B3": "east", "C3": "9",
	}
	wbSaved, err := service.SaveWorkbook(ctx, doc.ID, wbDoc.Version, wbDoc.Workbook)
	if err != nil {
		t.Fatal(err)
	}
	jobInfo, err := service.OpenChartJob(ctx, app.ChartJobRequest{
		ID:      doc.ID,
		Version: wbSaved.Version,
		Spec: &spreadsheets.Chart{
			Schema: spreadsheets.ChartSchema,
			ID:     "g",
			Type:   "sankey",
			Range:  "A1:C3",
			Graph:  &spreadsheets.GraphOptions{Source: "A", Target: "B", Weight: "C"},
		},
	})
	if err != nil || jobInfo.Profile.Graph == nil || jobInfo.Profile.Graph.ImbalancedCount != 1 {
		t.Fatalf("graph job open: %+v %v", jobInfo, err)
	}
	gpage, err := service.ReadChartGraphPage(ctx, app.ChartGraphPageRequest{
		ChartJobRef: jobInfo.ChartJobRef,
		Sequence:    1,
		Offset:      0,
	})
	if err != nil || len(gpage.FlowNodes) != 3 || len(gpage.FlowLinks) != 2 || gpage.NextOffset != nil {
		t.Fatalf("graph job page: %+v %v", gpage, err)
	}
	if err := service.ReleaseChartJob(ctx, jobInfo.ChartJobRef); err != nil {
		t.Fatal(err)
	}
	// Map chart job + ReadChartMapPage bridge path.
	wbDoc2, err := service.GetWorkbook(ctx, doc.ID)
	if err != nil {
		t.Fatal(err)
	}
	wbDoc2.Workbook.Sheets[0].Cells = map[string]string{
		"A1": "ID", "B1": "Score",
		"A2": "'001", "B2": "42",
		"A3": "'003", "B3": "0",
	}
	wbSaved2, err := service.SaveWorkbook(ctx, doc.ID, wbDoc2.Version, wbDoc2.Workbook)
	if err != nil {
		t.Fatal(err)
	}
	mapJob, err := service.OpenChartJob(ctx, app.ChartJobRequest{
		ID:      doc.ID,
		Version: wbSaved2.Version,
		Spec: &spreadsheets.Chart{
			Schema: spreadsheets.ChartSchema,
			ID:     "m",
			Type:   "geomap",
			Range:  "A1:B3",
			Map:    &spreadsheets.MapOptions{Preset: spreadsheets.DefaultMapPreset, Key: "A", Value: "B"},
		},
	})
	if err != nil || mapJob.Profile.Map == nil || mapJob.Profile.Map.MatchedCount != 2 || mapJob.Profile.Map.ZeroValueCount != 1 {
		t.Fatalf("map job open: %+v %v", mapJob, err)
	}
	mpage, err := service.ReadChartMapPage(ctx, app.ChartMapPageRequest{
		ChartJobRef: mapJob.ChartJobRef,
		Sequence:    1,
		Offset:      0,
	})
	if err != nil || len(mpage.Marks) == 0 || mpage.Summary.FeatureCount != 8 {
		t.Fatalf("map job page: %+v %v", mpage, err)
	}
	if err := service.ReleaseChartJob(ctx, mapJob.ChartJobRef); err != nil {
		t.Fatal(err)
	}
}
