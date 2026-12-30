package app

import (
	"edzet/internal/spreadsheets"
	"reflect"
	"testing"
)

func TestPatchOnlyRateMark(t *testing.T) {
	t.Parallel()
	w, req, _, _ := chartSetup(t)
	ctx := t.Context()
	kind, rng, primary, secondary, color, axis := "combo", "A1:C203", "MVR", "Rate (%)", "#7839BF", "secondary"
	req.Changes = []ChartChange{{Op: "create", ChartID: "combo", Type: &kind, Range: &rng, PrimaryTitle: &primary, SecondaryTitle: &secondary, Series: []SeriesPatch{{Column: "C", Axis: &axis, Color: &color}}}}
	apply := func(key string) ChartPlan {
		plan := must[ChartPlan](t)(w.PreviewChart(ctx, req))
		out := must[ChartApplied](t)(w.ApplyChartChanges(ctx, ChartApplyRequest{ChartPreviewRequest: req, PreviewHash: plan.PreviewHash, IdempotencyKey: key}))
		req.Version = out.Version
		return plan
	}
	before := apply("totals")
	line := "line"
	req.Changes = []ChartChange{{Op: "patch", ChartID: "combo", Series: []SeriesPatch{{Column: "C", Mark: &line}}}}
	after := apply("rate")
	a, b := before.Changes[0], after.Changes[0]
	if !reflect.DeepEqual(a.Profile.Axes.Primary, b.Profile.Axes.Primary) || !reflect.DeepEqual(a.Profile.Axes.Secondary, b.Profile.Axes.Secondary) || !reflect.DeepEqual(a.After, b.Before) {
		t.Fatal("mark edit changed scales or mutated previous state")
	}
	reopened := must[WorkbookDocument](t)(w.GetWorkbook(ctx, req.ID)).Workbook.Sheets[0].Charts[0]
	if reopened.PrimaryTitle != primary || reopened.SecondaryTitle != secondary || !reflect.DeepEqual(reopened.Series, []spreadsheets.ChartSeries{{Column: "C", Axis: axis, Color: color, Mark: line}}) {
		t.Fatal(reopened)
	}
}
