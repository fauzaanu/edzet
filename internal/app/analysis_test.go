package app

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"edzet/internal/model"
	"edzet/internal/spreadsheets"
)

func TestAnalysisAtomicRecipeLifecycle(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, req, events, path := chartSetup(t)
	n := len(*events)
	index := 0
	run := RunAnalysisRequest{ChartTarget: req.ChartTarget, Version: req.Version, Spec: spreadsheets.AnalysisSpec{Schema: 1, ID: "monthly", Method: "summary", Range: "A1:O203", Values: []string{"O"}, Headers: "first"}, AnalysisPageRequest: AnalysisPageRequest{ResultIndex: &index, Limit: 1}}
	page := must[AnalysisResult](t)(w.RunAnalysis(ctx, run))
	if page.SourceCount < 1 || page.Total <= 1 || len(page.Results) != 1 || page.Profile.Rows != 202 || len(*events) != n {
		t.Fatal(page)
	}
	run.Offset = 1
	if next := must[AnalysisResult](t)(w.RunAnalysis(ctx, run)); next.PreviewHash != page.PreviewHash || reflect.DeepEqual(next.Results, page.Results) {
		t.Fatal(next)
	}
	req.Analyses = []AnalysisChange{{Op: "create", AnalysisID: "monthly", Spec: &page.Spec, PreviewHash: page.PreviewHash}}
	plan := must[ChartPlan](t)(w.PreviewChart(ctx, req))
	if plan.Analyses[0].ResultCount != page.Total || len(plan.Changes) != 1 {
		t.Fatal(plan)
	}
	apply := ChartApplyRequest{ChartPreviewRequest: req, PreviewHash: plan.PreviewHash, IdempotencyKey: "save-recipe"}
	page.Spec.Values = []string{"B"}
	if _, err := w.ApplyChartChanges(ctx, apply); !errors.Is(err, model.ErrConflict) || len(*events) != n {
		t.Fatal(err)
	}
	page.Spec.Values = []string{"O"}
	saved := must[ChartApplied](t)(w.ApplyChartChanges(ctx, apply))
	if len(saved.Changes) != 2 || saved.Changes[0].AnalysisID != "monthly" || saved.Version != req.Version+1 {
		t.Fatal(saved)
	}
	raw := string(must[[]byte](t)(os.ReadFile(path)))
	if !strings.Contains(raw, "analyses:") || strings.Contains(raw, "estimate:") || strings.Contains(raw, "sourceRows:") {
		t.Fatal("missing recipe or stored results")
	}
	w = NewWorkspace(w.store, nil)
	must[model.OpenFolder](t)(w.OpenFolder(ctx, filepath.Dir(path)))
	if replay := must[ChartApplied](t)(w.ApplyChartChanges(ctx, apply)); !reflect.DeepEqual(replay, saved) {
		t.Fatal(replay)
	}
	get := GetAnalysisRequest{ChartTarget: req.ChartTarget, AnalysisID: "monthly"}
	if got := must[AnalysisResult](t)(w.GetAnalysis(ctx, get)); got.SourceChanged || got.Total != page.Total {
		t.Fatal(got)
	}
	written := must[WriteRangeResult](t)(w.WriteRange(ctx, WriteRangeRequest{ID: req.ID, Version: saved.Version, Sheet: req.Sheet, Range: "O203", Values: [][]string{{"45"}}}))
	if _, err := w.RunAnalysis(ctx, run); !errors.Is(err, model.ErrConflict) {
		t.Fatal(err)
	}
	refreshed := must[AnalysisResult](t)(w.GetAnalysis(ctx, get))
	if !refreshed.SourceChanged || refreshed.Spec.SourceHash == page.Spec.SourceHash {
		t.Fatal(refreshed)
	}
	req.Version = written.Version
	req.Changes = nil
	req.Analyses = []AnalysisChange{{Op: "replace", AnalysisID: "monthly", Spec: &refreshed.Spec, PreviewHash: refreshed.PreviewHash}}
	commit := func(key string) ChartApplied {
		plan := must[ChartPlan](t)(w.PreviewChart(ctx, req))
		return must[ChartApplied](t)(w.ApplyChartChanges(ctx, ChartApplyRequest{ChartPreviewRequest: req, PreviewHash: plan.PreviewHash, IdempotencyKey: key}))
	}
	req.Version = commit("refresh").Version
	req.Analyses = []AnalysisChange{{Op: "delete", AnalysisID: "monthly"}}
	deleted := commit("remove")
	if _, err := w.GetAnalysis(ctx, get); err == nil {
		t.Fatal("deleted recipe")
	}
	must[model.Document](t)(w.RestoreRevision(ctx, model.RestoreRequest{VersionedID: model.VersionedID{ID: req.ID, Version: deleted.Version}, RevisionID: deleted.RevisionID}))
	if got := must[AnalysisResult](t)(w.GetAnalysis(ctx, get)); got.SourceChanged {
		t.Fatal("restored stale recipe")
	}
}

func TestAnalysisRegressionDiagnosticsPage(t *testing.T) {
	t.Parallel()
	w, req, _, _ := chartSetup(t)
	rows := make([][]string, 202)
	for i := range rows {
		rows[i] = []string{strconv.Itoa(i), strconv.Itoa(2*i + i%3)}
	}
	req.Version = must[WriteRangeResult](t)(w.WriteRange(t.Context(), WriteRangeRequest{ID: req.ID, Version: req.Version, Range: "B2", Values: rows})).Version
	index := 0
	in := RunAnalysisRequest{ChartTarget: req.ChartTarget, Version: req.Version, Spec: spreadsheets.AnalysisSpec{Schema: 1, ID: "fit", Method: "regression", Range: "A1:O203", Headers: "first", Values: []string{"B", "C"}}}
	preview := must[AnalysisResult](t)(w.RunAnalysis(t.Context(), in))
	if preview.Total != 20 || len(preview.Diagnostics) > 0 {
		t.Fatal("summary leaked observations")
	}
	in.ResultIndex = &index
	got := must[AnalysisResult](t)(w.RunAnalysis(t.Context(), in))
	if got.SourceCount != 202 || len(got.Diagnostics) != 200 || len(got.Diagnostics) != len(got.SourceRows) || got.PreviewHash != preview.PreviewHash {
		t.Fatal(got.SourceCount, len(got.Diagnostics))
	}
	for i, d := range got.Diagnostics {
		if d.Row != got.SourceRows[i] {
			t.Fatal(d.Row)
		}
	}
	in.SourceOffset = got.SourceCount - 1
	last := must[AnalysisResult](t)(w.RunAnalysis(t.Context(), in))
	if len(last.Diagnostics) != 1 || last.Diagnostics[0].Row != last.SourceRows[0] {
		t.Fatal(last.Diagnostics)
	}
}

func TestProjectedAnalysisAdapters(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, req, _, _ := chartSetup(t)
	rows := [][]string{{"Month", "Group", "Count", "Time"}}
	for i := 1; i <= 208; i++ {
		rows = append(rows, []string{"45360", "A", strconv.Itoa(i + i%3), strconv.Itoa(i)})
	}
	version := must[WriteRangeResult](t)(w.WriteRange(ctx, WriteRangeRequest{ID: req.ID, Version: req.Version, Range: "A1", Values: rows})).Version
	zero := 0
	run := func(s spreadsheets.AnalysisSpec) AnalysisResult {
		s.ID = "report"
		s.Schema = 1
		s.Range = "A1:D209"
		s.Headers = "first"
		return must[AnalysisResult](t)(w.RunAnalysis(ctx, RunAnalysisRequest{ChartTarget: req.ChartTarget, Version: version, Spec: s, AnalysisPageRequest: AnalysisPageRequest{ResultIndex: &zero, SourceOffset: 200}}))
	}
	pivot := run(spreadsheets.AnalysisSpec{Method: "pivot", Groups: []string{"A"}, DateBins: map[string]string{"A": "week"}, Values: []string{"C"}, Totals: true, ShowAs: "percent"})
	if len(pivot.Results) != 2 || pivot.SourceCount != 208 || len(pivot.SourceRows) != 8 || pivot.SourceRows[7] != 209 || pivot.Results[0].Denominator == nil || *pivot.Results[0].Raw != *pivot.Results[1].Raw {
		t.Fatal(pivot)
	}
	tab := run(spreadsheets.AnalysisSpec{Method: "crosstab", Values: []string{"A", "B"}, Weight: "D"})
	if len(tab.Results) != 4 || tab.Results[0].Frequency != 21736 || len(tab.SourceRows) != 8 || tab.Spec.WeightMeaning != "frequency" {
		t.Fatal(tab)
	}
	fitted := run(spreadsheets.AnalysisSpec{Method: "model", Values: []string{"C", "D"}, Model: &spreadsheets.ModelOptions{Family: "linear"}})
	if len(fitted.Diagnostics) != 8 || fitted.Diagnostics[7].Row != 209 || fitted.Diagnostics[0].PredictionLower95 == nil {
		t.Fatal(fitted)
	}
}
