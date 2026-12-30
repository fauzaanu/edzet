package app

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"edzet/internal/ai"
	"edzet/internal/model"
	"edzet/internal/spreadsheets"
)

func chartSetup(t *testing.T) (*Workspace, ChartPreviewRequest, *[]WorkspaceChangedEvent, string) {
	t.Helper()
	w, folder, events := spreadsheetWorkspace(t)
	ctx := t.Context()
	doc := must[WorkbookDocument](t)(w.CreateSpreadsheet(ctx, CreateSpreadsheetRequest{Title: "Chart", SheetName: "އަދަދު", RTL: true}))
	raw := must[[]byte](t)(os.ReadFile("../spreadsheets/testdata/chart_mixed.json"))
	var fixture struct {
		Range string
		Cells map[string]string
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	doc.Workbook.Sheets[0].Cells = fixture.Cells
	saved := must[WorkbookSaved](t)(w.SaveWorkbook(ctx, doc.ID, doc.Version, doc.Workbook))
	kind := "column"
	return w, ChartPreviewRequest{ChartTarget: ChartTarget{ID: doc.ID, Sheet: "އަދަދު"}, Version: saved.Version, Changes: []ChartChange{{Op: "create", ChartID: "a", Type: &kind, Range: &fixture.Range}}}, events, filepath.Join(folder.Path, "Chart.edzet")
}

func TestChartBatchReplayAndRestore(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, req, events, path := chartSetup(t)
	n := len(*events)
	plan := must[ChartPlan](t)(w.PreviewChart(ctx, req))
	p := plan.Changes[0].Profile
	if len(*events) != n || plan.EstimatedCells != 203*15 || p.Series != 14 || p.Rows != 202 || *p.Max != 90000 || p.Excluded["error"] == 0 || p.Excluded["blank"] == 0 {
		t.Fatalf("wrong profile %+v", p)
	}
	apply := ChartApplyRequest{ChartPreviewRequest: req, PreviewHash: plan.PreviewHash, IdempotencyKey: "retry-private"}
	result := must[ChartApplied](t)(w.ApplyChartChanges(ctx, apply))
	if result.Version != req.Version+1 || len(*events) != n+1 || result.RevisionID == "" {
		t.Fatal(result)
	}
	if replay := must[ChartApplied](t)(w.ApplyChartChanges(ctx, apply)); !reflect.DeepEqual(result, replay) || len(*events) != n+1 {
		t.Fatal("retry changed the document")
	}
	data := must[[]byte](t)(os.ReadFile(path))
	if strings.Contains(string(data), "retry-private") || !strings.Contains(string(data), "charts:") {
		t.Fatal("vault receipt or missing chart")
	}
	w = NewWorkspace(w.store, nil)
	must[model.OpenFolder](t)(w.OpenFolder(ctx, filepath.Dir(path)))
	if replay := must[ChartApplied](t)(w.ApplyChartChanges(ctx, apply)); !reflect.DeepEqual(result, replay) {
		t.Fatal("reopen lost the receipt")
	}
	title, kind, rng, pos := "ހަރަދު", "line", "A1:B3", 0
	req.Version = result.Version
	req.Changes = []ChartChange{{Op: "clone", ChartID: "b", SourceID: "a"}, {Op: "patch", ChartID: "b", Title: &title, Type: &kind}, {Op: "bind", ChartID: "b", Range: &rng}, {Op: "reorder", ChartID: "b", Position: &pos}, {Op: "delete", ChartID: "a"}}
	plan = must[ChartPlan](t)(w.PreviewChart(ctx, req))
	apply.ChartPreviewRequest = req
	apply.PreviewHash = plan.PreviewHash
	if _, err := w.ApplyChartChanges(ctx, apply); !errors.Is(err, model.ErrConflict) {
		t.Fatalf("key reuse: %v", err)
	}
	apply.IdempotencyKey = "edit"
	result = must[ChartApplied](t)(w.ApplyChartChanges(ctx, apply))
	charts := must[ChartList](t)(w.ListCharts(ctx, ChartListRequest{ChartTarget: req.ChartTarget}))
	if len(charts.Charts) != 1 || charts.Charts[0].Title != title || charts.Charts[0].Type != kind || charts.Charts[0].Range != rng || charts.Charts[0].ID != "b" {
		t.Fatal(charts)
	}
	restored := must[model.Document](t)(w.RestoreRevision(ctx, model.RestoreRequest{VersionedID: model.VersionedID{ID: req.ID, Version: result.Version}, RevisionID: result.RevisionID}))
	old := spreadsheets.FromStored(restored.Body).Sheets[0].Charts
	if len(old) != 1 || old[0].ID != "a" || old[0].Range != "A1:O203" {
		t.Fatal(old)
	}
}

func TestChartFailureIsAtomic(t *testing.T) {
	t.Parallel()
	w, req, events, _ := chartSetup(t)
	ctx := t.Context()
	count := len(*events)
	plan := must[ChartPlan](t)(w.PreviewChart(ctx, req))
	apply := ChartApplyRequest{ChartPreviewRequest: req, PreviewHash: plan.PreviewHash, IdempotencyKey: "one"}
	title := "different"
	req.Changes[0].Title = &title
	if _, err := w.ApplyChartChanges(ctx, apply); !errors.Is(err, model.ErrConflict) {
		t.Fatalf("modified preview accepted: %v", err)
	}
	req.Changes[0].Title = nil
	bad := req
	bad.Changes = append(bad.Changes, ChartChange{Op: "delete", ChartID: "missing"})
	if _, err := w.PreviewChart(ctx, bad); !errors.Is(err, model.ErrValidation) {
		t.Fatal(err)
	}
	wrong := ai.WithGrantOptions(ctx, ai.GrantOptions{ProjectID: "not-this-project"})
	if _, err := w.ApplyChartChanges(wrong, apply); !errors.Is(err, model.ErrValidation) {
		t.Fatal(err)
	}
	if len(*events) != count {
		t.Fatal("failed edit emitted event")
	}
	must[WriteRangeResult](t)(w.WriteRange(ctx, WriteRangeRequest{ID: req.ID, Version: req.Version, Range: "B2", Values: [][]string{{"27"}}}))
	if _, err := w.ApplyChartChanges(ctx, apply); !errors.Is(err, model.ErrConflict) {
		t.Fatalf("stale preview accepted: %v", err)
	}
	got := must[ChartList](t)(w.ListCharts(ctx, ChartListRequest{ChartTarget: req.ChartTarget}))
	if len(got.Charts) != 0 || len(*events) != count+1 {
		t.Fatal("failed edit published a change")
	}
}

func TestChartAgentTurn(t *testing.T) {
	t.Parallel()
	w, req, _, _ := chartSetup(t)
	ctx := model.WithMutationActor(t.Context(), model.MutationActor{Source: model.RevisionAI, RunID: "chart-turn", ToolName: "edzet_apply_chart_changes"})
	var revision string
	for _, key := range []string{"create", "edit"} {
		plan := must[ChartPlan](t)(w.PreviewChart(ctx, req))
		out := must[ChartApplied](t)(w.ApplyChartChanges(ctx, ChartApplyRequest{ChartPreviewRequest: req, PreviewHash: plan.PreviewHash, IdempotencyKey: key}))
		if out.RevisionID == "" || revision != "" && revision != out.RevisionID {
			t.Fatal("turn checkpoint changed")
		}
		revision = out.RevisionID
		req.Version = out.Version
		title := "final"
		req.Changes = []ChartChange{{Op: "patch", ChartID: "a", Title: &title}}
	}
	w.FinishAIRun(ai.Terminal{Run: ai.Run{RunID: "chart-turn", Status: "done"}})
	revs := must[[]model.RevisionSummary](t)(w.ListRevisionSummaries(ctx, req.ID))
	if len(revs) < 2 || revs[0].Kind != model.RevisionKindAIAfter || revs[1].ID != revision {
		t.Fatal(revs)
	}
}

func TestChartConcurrentRetry(t *testing.T) {
	t.Parallel()
	w, req, events, _ := chartSetup(t)
	ctx := t.Context()
	plan := must[ChartPlan](t)(w.PreviewChart(ctx, req))
	in := ChartApplyRequest{ChartPreviewRequest: req, PreviewHash: plan.PreviewHash, IdempotencyKey: "parallel"}
	count := len(*events)
	type outcome struct {
		result ChartApplied
		err    error
	}
	results := make(chan outcome, 4)
	for range cap(results) {
		go func() { out, err := w.ApplyChartChanges(ctx, in); results <- outcome{out, err} }()
	}
	var revision string
	for range cap(results) {
		got := <-results
		if got.err != nil || got.result.Version != req.Version+1 || got.result.RevisionID == "" || revision != "" && got.result.RevisionID != revision {
			t.Fatalf("duplicate chart retry: %+v, %v", got.result, got.err)
		}
		revision = got.result.RevisionID
	}
	if len(*events) != count+1 {
		t.Fatal("concurrent retry emitted more than one change")
	}
}

func TestChartWriteRollsBackWithVault(t *testing.T) {
	t.Parallel()
	w, req, events, path := chartSetup(t)
	ctx := t.Context()
	plan := must[ChartPlan](t)(w.PreviewChart(ctx, req))
	in := ChartApplyRequest{ChartPreviewRequest: req, PreviewHash: plan.PreviewHash, IdempotencyKey: "rollback"}
	before := must[[]byte](t)(os.ReadFile(path))
	edited := append(append([]byte{}, before...), []byte("D204\t90001\n")...)
	if err := os.WriteFile(path, edited, 0600); err != nil {
		t.Fatal(err)
	}
	count := len(*events)
	revisions := must[[]model.RevisionSummary](t)(w.ListRevisionSummaries(ctx, req.ID))
	if _, err := w.ApplyChartChanges(ctx, in); err == nil {
		t.Fatal("overwrote external edit")
	}
	if string(must[[]byte](t)(os.ReadFile(path))) != string(edited) || len(*events) != count || len(must[[]model.RevisionSummary](t)(w.ListRevisionSummaries(ctx, req.ID))) != len(revisions) {
		t.Fatal("failed write leaked into history or file")
	}
	if err := os.WriteFile(path, before, 0600); err != nil {
		t.Fatal(err)
	}
	must[ChartApplied](t)(w.ApplyChartChanges(ctx, in))
	if len(*events) != count+1 || !strings.Contains(string(must[[]byte](t)(os.ReadFile(path))), "charts:") {
		t.Fatal("rollback left a stale receipt")
	}
}

func TestChartRefusesEmptyCrossSheetBinding(t *testing.T) {
	t.Parallel()
	w, req, events, _ := chartSetup(t)
	ctx := t.Context()
	plan := must[ChartPlan](t)(w.PreviewChart(ctx, req))
	saved := must[ChartApplied](t)(w.ApplyChartChanges(ctx, ChartApplyRequest{ChartPreviewRequest: req, PreviewHash: plan.PreviewHash, IdempotencyKey: "create"}))
	empty := "Empty"
	added := must[SheetsResult](t)(w.AddSheet(ctx, SheetChange{ID: req.ID, Version: saved.Version, Name: empty}))
	req.Version = added.Version
	req.Changes = []ChartChange{{Op: "bind", ChartID: "a", Range: req.Changes[0].Range, SourceSheet: &empty}}
	n := len(*events)
	plan = must[ChartPlan](t)(w.PreviewChart(ctx, req))
	if plan.Changes[0].Profile.Included != 0 {
		t.Fatal("unexpected data")
	}
	_, err := w.ApplyChartChanges(ctx, ChartApplyRequest{ChartPreviewRequest: req, PreviewHash: plan.PreviewHash, IdempotencyKey: "empty"})
	if !errors.Is(err, model.ErrValidation) || len(*events) != n {
		t.Fatalf("changed binding to empty data: %v", err)
	}
}

func TestDistributionProfileAndEdit(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, req, _, _ := chartSetup(t)
	index := 0
	kind, rng := "pareto", "O1:O203"
	options := &spreadsheets.DistributionOptions{Edges: []float64{100}}
	in := ChartProfileRequest{ChartTarget: req.ChartTarget, Version: req.Version, Range: rng, Headers: "first", Type: kind, Distribution: options, MarkIndex: &index}
	got := must[ChartProfile](t)(w.ProfileRange(ctx, in))
	if len(got.Profile.Distribution.Bins) != 2 || got.SourceCount == 0 || len(got.SourceCells) != got.SourceCount {
		t.Fatal(got)
	}
	req.Changes[0].Type = &kind
	req.Changes[0].Range = &rng
	req.Changes[0].Distribution = options
	plan := must[ChartPlan](t)(w.PreviewChart(ctx, req))
	apply := ChartApplyRequest{ChartPreviewRequest: req, PreviewHash: plan.PreviewHash, IdempotencyKey: "dist"}
	options.Edges[0] = 1
	if _, err := w.ApplyChartChanges(ctx, apply); !errors.Is(err, model.ErrConflict) {
		t.Fatal(err)
	}
	options.Edges[0] = 100
	saved := must[ChartApplied](t)(w.ApplyChartChanges(ctx, apply))
	if _, err := w.ProfileRange(ctx, in); !errors.Is(err, model.ErrConflict) {
		t.Fatal(err)
	}
	req.Version = saved.Version
	req.Changes = []ChartChange{{Op: "patch", ChartID: "a", Distribution: &spreadsheets.DistributionOptions{Bins: 3}}}
	plan = must[ChartPlan](t)(w.PreviewChart(ctx, req))
	if plan.Changes[0].Before.Distribution.Edges[0] != 100 || plan.Changes[0].After.Distribution.Bins != 3 {
		t.Fatal(plan)
	}
}

func TestWaterfallBatchWithSubtotal(t *testing.T) {
	t.Parallel()
	w, req, _, _ := chartSetup(t)
	ctx := t.Context()
	req.Version = must[WriteRangeResult](t)(w.WriteRange(ctx, WriteRangeRequest{ID: req.ID, Version: req.Version, Range: "A1", Values: [][]string{{"Stage", "Change"}, {"Opening", "10"}, {"Sales", "7"}, {"Subtotal", "17"}, {"Costs", "-4"}}})).Version
	kind, ref := "waterfall", "A1:B5"
	totals := []string{"B4"}
	req.Changes = []ChartChange{{Op: "create", ChartID: "net", Type: &kind, Range: &ref, Subtotals: &totals}}
	plan := must[ChartPlan](t)(w.PreviewChart(ctx, req))
	if stages := plan.Changes[0].Profile.Stages; len(stages) != 4 || stages[3].End != 13 {
		t.Fatal(stages)
	}
	req.Version = must[ChartApplied](t)(w.ApplyChartChanges(ctx, ChartApplyRequest{ChartPreviewRequest: req, PreviewHash: plan.PreviewHash, IdempotencyKey: "waterfall"})).Version
	totals = []string{"B3"}
	req.Changes = []ChartChange{{Op: "patch", ChartID: "net", Subtotals: &totals}}
	if _, err := w.PreviewChart(ctx, req); err == nil {
		t.Fatal("accepted incorrect subtotal")
	}
	totals = nil
	plan = must[ChartPlan](t)(w.PreviewChart(ctx, req))
	if plan.Changes[0].Profile.Stages[3].End != 30 {
		t.Fatal("failed to clear subtotal")
	}
}

func TestStockExplicitRolesAndProfile(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, req, _, _ := chartSetup(t)
	req.Version = must[WriteRangeResult](t)(w.WriteRange(ctx, WriteRangeRequest{ID: req.ID, Version: req.Version, Range: "A1", Values: [][]string{{"Day", "Volume", "Close", "Low", "High", "Open"}, {"Jun", "900000", "80", "70", "90", "84"}, {"=1/0", "100", "18", "10", "26", "12"}}})).Version
	kind, rng := "stock", "A1:F3"
	req.Changes = []ChartChange{{Op: "create", ChartID: "stock", Type: &kind, Range: &rng}}
	if _, err := w.PreviewChart(ctx, req); err == nil {
		t.Fatal("guessed stock roles")
	}
	m := &spreadsheets.MarketOptions{Open: "F", Close: "C", High: "E", Low: "D", Volume: "B", Candles: true}
	req.Changes[0].Market = m
	plan := must[ChartPlan](t)(w.PreviewChart(ctx, req))
	p := plan.Changes[0].Profile
	if p.Market.Count != 1 || p.Market.Missing != 1 || p.Market.Min != 70 || p.Market.Max != 90 || p.Market.MaxVolume != 900000 || p.Diagnostics[0].Ref != "A3" {
		t.Fatal(p)
	}
	req.Version = must[ChartApplied](t)(w.ApplyChartChanges(ctx, ChartApplyRequest{ChartPreviewRequest: req, PreviewHash: plan.PreviewHash, IdempotencyKey: "stock"})).Version
	m.Candles = false
	req.Changes = []ChartChange{{Op: "patch", ChartID: "stock", Market: m}}
	plan = must[ChartPlan](t)(w.PreviewChart(ctx, req))
	if !plan.Changes[0].Before.Market.Candles || plan.Changes[0].After.Market.Candles {
		t.Fatal(plan)
	}
	m.High, m.Low = m.Low, m.High
	if _, err := w.PreviewChart(ctx, req); err == nil {
		t.Fatal("accepted reversed high and low")
	}
}
