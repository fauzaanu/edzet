package app

import (
	"slices"
	"testing"

	"edzet/internal/spreadsheets"
)

func TestChartPatchTheme(t *testing.T) {
	w, req, _, _ := chartSetup(t)
	ctx := t.Context()
	points := []spreadsheets.ChartPoint{{Column: "O", Category: "އައްޑޫ", Color: "#883344"}}
	req.Changes[0].Points = &points
	theme := "ocean"
	for i, key := range []string{"point", "palette", "clear"} {
		plan := must[ChartPlan](t)(w.PreviewChart(ctx, req))
		result := must[ChartApplied](t)(w.ApplyChartChanges(ctx, ChartApplyRequest{ChartPreviewRequest: req, PreviewHash: plan.PreviewHash, IdempotencyKey: key}))
		fields := result.Changes[0].Fields
		if i == 1 && (!slices.Equal(fields, []string{"theme"}) || !slices.Equal(plan.Changes[0].After.Points, points)) {
			t.Fatal(fields)
		}
		if i == 2 && (!slices.Equal(fields, []string{"points"}) || len(plan.Changes[0].After.Points) != 0) {
			t.Fatal(fields)
		}
		req.Version = result.Version
		req.Changes = []ChartChange{{Op: "patch", ChartID: "a", Theme: &theme}}
		if i == 1 {
			req.Changes[0].Points = &[]spreadsheets.ChartPoint{}
		}
	}
}
