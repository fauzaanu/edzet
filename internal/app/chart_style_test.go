package app

import (
	"slices"
	"testing"

	"edzet/internal/spreadsheets"
)

func TestChartPatchTheme(t *testing.T) {
	t.Parallel()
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

func TestChartPatchScale(t *testing.T) {
	t.Parallel()
	w, req, _, _ := chartSetup(t)
	ctx := t.Context()
	upper := 100000.
	req.Changes[0].Scale = &spreadsheets.ChartScale{Max: &upper, Format: "scientific", Grid: "off"}
	plan := must[ChartPlan](t)(w.PreviewChart(ctx, req))
	scale := plan.Changes[0].Profile.Scale
	if scale == nil || scale.Max != upper || scale.Grid {
		t.Fatal(scale)
	}
	result := must[ChartApplied](t)(w.ApplyChartChanges(ctx, ChartApplyRequest{ChartPreviewRequest: req, PreviewHash: plan.PreviewHash, IdempotencyKey: "bounds"}))
	req.Version = result.Version
	upper = 1000
	req.Changes = []ChartChange{{Op: "patch", ChartID: "a", Scale: &spreadsheets.ChartScale{Max: &upper}}}
	if _, err := w.PreviewChart(ctx, req); err == nil {
		t.Fatal("accepted clipping")
	}
	req.Changes[0].Scale = &spreadsheets.ChartScale{}
	plan = must[ChartPlan](t)(w.PreviewChart(ctx, req))
	if plan.Changes[0].After.Scale != nil || plan.Changes[0].Profile.Scale != nil {
		t.Fatal("reset failed")
	}
}

func TestChartOrientationProfileAndBind(t *testing.T) {
	t.Parallel()
	w, req, _, _ := chartSetup(t)
	ctx := t.Context()
	orientation, ref := "rows", "A1:D3"
	p := must[ChartProfile](t)(w.ProfileRange(ctx, ChartProfileRequest{ChartTarget: req.ChartTarget, Range: ref, Orientation: orientation, Headers: "first"}))
	if p.Profile.Orientation != "rows" || p.Profile.Series != 2 || p.Profile.Rows != 3 {
		t.Fatal(p.Profile)
	}
	req.Changes[0].Orientation = &orientation
	req.Changes[0].Range = &ref
	plan := must[ChartPlan](t)(w.PreviewChart(ctx, req))
	result := must[ChartApplied](t)(w.ApplyChartChanges(ctx, ChartApplyRequest{ChartPreviewRequest: req, PreviewHash: plan.PreviewHash, IdempotencyKey: "orientation"}))
	req.Version = result.Version
	orientation = "columns"
	req.Changes = []ChartChange{{Op: "bind", ChartID: "a", Range: &ref, Orientation: &orientation}}
	plan = must[ChartPlan](t)(w.PreviewChart(ctx, req))
	if plan.Changes[0].Profile.Series != 3 || plan.Changes[0].Before.Orientation != "rows" {
		t.Fatal(plan)
	}
}
