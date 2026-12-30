package spreadsheets

import (
	"context"
	"math"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func floatPtr(v float64) *float64 { return &v }
func boolPtr(v bool) *bool        { return &v }

func buildDashboardTestWorkbook() (*Workbook, *Sheet) {
	wb := NewWorkbook("Sales", false)
	s := wb.Sheets[0]
	// Columns:
	// A: Region, B: Date, C: Spend, D: Revenue, E: Baseline, F: SecretNote (hidden)
	s.Cells = map[string]string{
		"A1": "Region", "B1": "Date", "C1": "Spend", "D1": "Revenue", "E1": "Baseline", "F1": "SecretNote",
		"A2": "North", "B2": "2026-01-10", "C2": "10", "D2": "20", "E2": "10", "F2": "TOP_SECRET_NORTH_1",
		"A3": "North", "B3": "2026-02-15", "C3": "20", "D3": "40", "E3": "20", "F3": "TOP_SECRET_NORTH_2",
		"A4": "North", "B4": "2026-03-20", "C4": "30", "D4": "60", "E4": "30", "F4": "TOP_SECRET_NORTH_3",
		"A5": "South", "B5": "2026-01-12", "C5": "10", "D5": "100", "E5": "0", "F5": "TOP_SECRET_SOUTH_1",
		"A6": "South", "B6": "2026-02-18", "C6": "20", "D6": "110", "E6": "0", "F6": "TOP_SECRET_SOUTH_2",
		"A7": "South", "B7": "2026-03-25", "C7": "30", "D7": "120", "E7": "0", "F7": "TOP_SECRET_SOUTH_3",
		// Unrelated formula cell that must NEVER be mutated by dashboard filtering.
		"H1": "=SUM(D2:D7)",
	}
	s.Cols = map[string]int{"F": 0} // Hidden column F
	s.Charts = []Chart{
		{
			Schema: ChartSchema,
			ID:     "rev-col",
			Type:   "column",
			Range:  "A1:D7",
			Title:  "Regional Revenue",
		},
		{
			Schema: ChartSchema,
			ID:     "spend-xy",
			Type:   "scatter",
			Range:  "C1:D7",
			Title:  "Spend vs Revenue",
			Series: []ChartSeries{{Column: "D", XColumn: "C", Mark: "points"}},
		},
		{
			Schema: ChartSchema,
			ID:     "pivot-xy",
			Type:   "scatter",
			Range:  "C1:D7",
			Title:  "Pivot Spend vs Revenue",
		},
		{
			Schema: ChartSchema,
			ID:     "island-map",
			Type:   "geomap",
			Range:  "A1:D7",
			Title:  "Atoll Tour",
			Map: &MapOptions{
				Preset:     DefaultMapPreset,
				Key:        "A",
				Value:      "D",
				Projection: "mercator",
				CenterLon:  73.5,
				CenterLat:  4.17,
				Zoom:       6,
			},
		},
	}
	s.Analyses = []AnalysisSpec{
		{
			Schema:   AnalysisSchema,
			ID:       "rev-pivot",
			Method:   "pivot",
			Range:    "A1:D7",
			Groups:   []string{"A"},
			Values:   []string{"C", "D"},
			Measures: []string{"sum"},
		},
		{
			Schema: AnalysisSchema,
			ID:     "spend-reg",
			Method: "regression",
			Range:  "A1:D7",
			Values: []string{"C", "D"},
		},
	}
	return wb, s
}

func TestDashboardSlicerTimelinePivotXYAndNoFormulaMutation(t *testing.T) {
	t.Parallel()
	wb, s := buildDashboardTestWorkbook()
	ctx := context.Background()

	// Check unrelated formula before evaluation.
	beforeEval := NewEvaluator(wb).Value(0, Cell{Row: 0, Col: 7})
	if beforeEval.Kind != KindNumber || beforeEval.Num != 450 {
		t.Fatalf("expected H1=450 before evaluation, got %+v", beforeEval)
	}

	dash := DashboardSpec{
		Schema: DashboardSchema,
		ID:     "exec-dash",
		Title:  "Executive Overview",
		Panels: []DashboardPanel{
			{ID: "p-chart", Kind: "chart", ChartID: "rev-col", Col: 0, Row: 0, ColSpan: 6, RowSpan: 4},
			{ID: "p-xy", Kind: "chart", ChartID: "spend-xy", Col: 6, Row: 0, ColSpan: 6, RowSpan: 4},
			{ID: "p-pivot", Kind: "analysis", AnalysisID: "rev-pivot", Col: 0, Row: 4, ColSpan: 6, RowSpan: 4},
			{ID: "p-pivot-xy", Kind: "chart", ChartID: "pivot-xy", AnalysisID: "rev-pivot", Col: 6, Row: 4, ColSpan: 6, RowSpan: 4},
			{ID: "p-kpi", Kind: "scorecard", Range: "A1:E7", ValueField: "D", BaselineField: "E", Aggregate: "sum", Col: 0, Row: 8, ColSpan: 4, RowSpan: 2},
			{ID: "p-table", Kind: "table", Range: "A1:F7", Columns: []string{"A", "B", "D"}, SortField: "D", SortDir: "desc", PageSize: 2, Col: 4, Row: 8, ColSpan: 8, RowSpan: 3},
		},
		Controls: []DashboardControl{
			{ID: "c-region", Kind: "slicer", Label: "Region", Range: "A1:E7", Field: "A", MultiSelect: true, Private: true},
			{ID: "c-date", Kind: "timeline", Label: "Date Window", Range: "A1:E7", Field: "B"},
		},
		Defaults: SelectionState{
			Slicers: map[string][]TypedFilterValue{
				"c-region": {{Kind: "text", Text: "North"}},
			},
		},
	}

	// 1. Evaluate with saved defaults (Region=North -> 3 rows, Revenue sum = 120, Baseline sum = 60 -> +100%).
	evDef, err := EvaluateDashboard(ctx, wb, s, dash, SelectionState{})
	if err != nil {
		t.Fatalf("EvaluateDashboard defaults failed: %v", err)
	}
	if !evDef.UsingDefaults {
		t.Fatalf("expected UsingDefaults=true")
	}
	byID := map[string]DashboardPanelResult{}
	for _, p := range evDef.Panels {
		byID[p.PanelID] = p
	}
	if byID["p-chart"].MatchedRows != 3 || byID["p-chart"].FilteredOutRows != 3 {
		t.Fatalf("expected 3 matched / 3 filtered out on chart, got %+v", byID["p-chart"])
	}
	if byID["p-xy"].Chart == nil || byID["p-xy"].Chart.Included != 3 {
		t.Fatalf("expected XY scatter chart filtered to 3 points, got %+v", byID["p-xy"].Chart)
	}
	if byID["p-pivot"].Analysis == nil || byID["p-pivot"].MatchedRows != 3 {
		t.Fatalf("expected pivot filtered to 3 rows, got %+v", byID["p-pivot"])
	}
	if byID["p-pivot-xy"].Chart == nil || byID["p-pivot-xy"].Chart.Included != 1 {
		t.Fatalf("expected pivot-backed XY chart to have 1 North group point, got %+v", byID["p-pivot-xy"].Chart)
	}
	if byID["p-kpi"].Scorecard == nil || *byID["p-kpi"].Scorecard.Value != 120 || *byID["p-kpi"].Scorecard.PercentDelta != 100 {
		t.Fatalf("unexpected North KPI scorecard: %+v", byID["p-kpi"].Scorecard)
	}
	// Table: sorted desc by Revenue (60, 40, 20), pageSize=2 -> rows [60 (srcRow 4), 40 (srcRow 3)].
	tbl := byID["p-table"].Table
	if tbl == nil || tbl.TotalRows != 3 || tbl.TotalPages != 2 || len(tbl.Rows) != 2 {
		t.Fatalf("unexpected paged table: %+v", tbl)
	}
	if tbl.Rows[0].SourceRow != 4 || tbl.Rows[1].SourceRow != 3 {
		t.Fatalf("expected stable sorted sourceRows [4,3], got [%d,%d]", tbl.Rows[0].SourceRow, tbl.Rows[1].SourceRow)
	}

	// 2. Apply private session override: Region=South + Timeline [2026-02-01, 2026-03-31] -> 2 rows (110 + 120 = 230, Baseline = 0 -> ZeroBaseline!).
	sessionSel := SelectionState{
		Slicers: map[string][]TypedFilterValue{
			"c-region": {{Kind: "text", Text: "South"}},
		},
		Timelines: map[string]TimelineSelection{
			"c-date": {StartDate: "2026-02-01", EndDate: "2026-03-31"},
		},
	}
	evSess, err := EvaluateDashboard(ctx, wb, s, dash, sessionSel)
	if err != nil {
		t.Fatalf("EvaluateDashboard session failed: %v", err)
	}
	if evSess.UsingDefaults {
		t.Fatalf("expected UsingDefaults=false for session selection")
	}
	if len(evSess.SessionPrivateControlIDs) != 1 || evSess.SessionPrivateControlIDs[0] != "c-region" {
		t.Fatalf("expected private session override tracked for c-region, got %v", evSess.SessionPrivateControlIDs)
	}
	// Ensure saved Defaults were NOT mutated!
	if dash.Defaults.Slicers["c-region"][0].Text != "North" {
		t.Fatalf("session selection mutated saved Defaults!")
	}
	for _, p := range evSess.Panels {
		byID[p.PanelID] = p
	}
	if byID["p-chart"].MatchedRows != 2 {
		t.Fatalf("expected 2 South rows in Feb-Mar window, got %d", byID["p-chart"].MatchedRows)
	}
	sc := byID["p-kpi"].Scorecard
	if sc == nil || *sc.Value != 230 || !sc.ZeroBaseline || sc.PercentDelta != nil {
		t.Fatalf("expected zero-baseline guard with nil PercentDelta, got %+v", sc)
	}

	// 3. Explicit Reset restores saved Defaults (North -> Revenue=120).
	evReset, err := EvaluateDashboard(ctx, wb, s, dash, SelectionState{Reset: true})
	if err != nil {
		t.Fatalf("EvaluateDashboard reset failed: %v", err)
	}
	if !evReset.UsingDefaults {
		t.Fatalf("expected UsingDefaults=true after Reset")
	}
	for _, p := range evReset.Panels {
		if p.PanelID == "p-kpi" && *p.Scorecard.Value != 120 {
			t.Fatalf("expected reset to restore North KPI=120, got %v", *p.Scorecard.Value)
		}
	}

	// 4. Verify unrelated workbook formula cell H1 was never mutated or disturbed!
	if s.Cells["H1"] != "=SUM(D2:D7)" {
		t.Fatalf("unrelated formula cell H1 was mutated to %q", s.Cells["H1"])
	}
	afterEval := NewEvaluator(wb).Value(0, Cell{Row: 0, Col: 7})
	if afterEval.Kind != KindNumber || afterEval.Num != 450 {
		t.Fatalf("expected H1=450 after evaluation, got %+v", afterEval)
	}
}

func TestDashboardRefitModelsTrueVsFalse(t *testing.T) {
	t.Parallel()
	wb, s := buildDashboardTestWorkbook()
	ctx := context.Background()

	// North has D = 2*C (slope = 2.0). South has D = 90 + 1*C (slope = 1.0).
	// Full dataset has mixed slope = 1.5!
	dash := DashboardSpec{
		Schema: DashboardSchema,
		ID:     "refit-test",
		Panels: []DashboardPanel{
			{ID: "reg-fixed", Kind: "analysis", AnalysisID: "spend-reg", RefitModels: false, Col: 0, Row: 0, ColSpan: 6, RowSpan: 4},
			{ID: "reg-refit", Kind: "analysis", AnalysisID: "spend-reg", RefitModels: true, Col: 6, Row: 0, ColSpan: 6, RowSpan: 4},
		},
		Controls: []DashboardControl{
			{ID: "c-reg", Kind: "slicer", Range: "A1:D7", Field: "A"},
		},
	}

	sel := SelectionState{
		Slicers: map[string][]TypedFilterValue{
			"c-reg": {{Kind: "text", Text: "North"}},
		},
	}
	ev, err := EvaluateDashboard(ctx, wb, s, dash, sel)
	if err != nil {
		t.Fatalf("EvaluateDashboard failed: %v", err)
	}

	findSlope := func(rows []AnalysisRow) float64 {
		for _, r := range rows {
			if r.Metric == "slope" && r.Estimate != nil {
				return *r.Estimate
			}
		}
		return math.NaN()
	}

	fixed := ev.Panels[0]
	refit := ev.Panels[1]
	if fixed.RefitApplied {
		t.Fatalf("expected RefitApplied=false when RefitModels=false")
	}
	if !refit.RefitApplied {
		t.Fatalf("expected RefitApplied=true when RefitModels=true")
	}
	fixedSlope := findSlope(fixed.Analysis.Results)
	refitSlope := findSlope(refit.Analysis.Results)
	if math.Abs(fixedSlope-1.5) > 1e-9 {
		t.Fatalf("expected full-population slope 1.5 when RefitModels=false, got %v", fixedSlope)
	}
	if math.Abs(refitSlope-2.0) > 1e-9 {
		t.Fatalf("expected refit North slope 2.0 when RefitModels=true, got %v", refitSlope)
	}
}

func TestDashboardCrossFilterCycleDetection(t *testing.T) {
	t.Parallel()
	wb, s := buildDashboardTestWorkbook()
	_ = wb

	basePanels := []DashboardPanel{
		{ID: "A", Kind: "scorecard", Range: "A1:E7", ValueField: "D", Col: 0, Row: 0, ColSpan: 4, RowSpan: 2},
		{ID: "B", Kind: "scorecard", Range: "A1:E7", ValueField: "D", Col: 4, Row: 0, ColSpan: 4, RowSpan: 2},
		{ID: "C", Kind: "scorecard", Range: "A1:E7", ValueField: "D", Col: 8, Row: 0, ColSpan: 4, RowSpan: 2},
	}

	cases := []struct {
		name      string
		links     []CrossFilterLink
		wantErr   bool
		wantSubstr string
	}{
		{
			name: "self-loop",
			links: []CrossFilterLink{
				{ID: "l1", SourcePanelID: "A", TargetPanelIDs: []string{"A"}, Field: "A", Direction: "oneWay"},
			},
			wantErr:    true,
			wantSubstr: "A -> A",
		},
		{
			name: "opposing-one-way-pair",
			links: []CrossFilterLink{
				{ID: "l1", SourcePanelID: "A", TargetPanelIDs: []string{"B"}, Field: "A", Direction: "oneWay"},
				{ID: "l2", SourcePanelID: "B", TargetPanelIDs: []string{"A"}, Field: "A", Direction: "oneWay"},
			},
			wantErr:    true,
			wantSubstr: "feedback loop",
		},
		{
			name: "bidirectional-plus-retrigger",
			links: []CrossFilterLink{
				{ID: "l1", SourcePanelID: "A", TargetPanelIDs: []string{"B"}, Field: "A", Direction: "bidirectional"},
				{ID: "l2", SourcePanelID: "B", TargetPanelIDs: []string{"A"}, Field: "A", Direction: "oneWay"},
			},
			wantErr:    true,
			wantSubstr: "feedback loop",
		},
		{
			name: "three-node-cycle",
			links: []CrossFilterLink{
				{ID: "l1", SourcePanelID: "A", TargetPanelIDs: []string{"B"}, Field: "A", Direction: "oneWay"},
				{ID: "l2", SourcePanelID: "B", TargetPanelIDs: []string{"C"}, Field: "A", Direction: "oneWay"},
				{ID: "l3", SourcePanelID: "C", TargetPanelIDs: []string{"A"}, Field: "A", Direction: "oneWay"},
			},
			wantErr:    true,
			wantSubstr: "->",
		},
		{
			name: "bidirectional-triangle-cycle",
			links: []CrossFilterLink{
				{ID: "l1", SourcePanelID: "A", TargetPanelIDs: []string{"B"}, Field: "A", Direction: "bidirectional"},
				{ID: "l2", SourcePanelID: "B", TargetPanelIDs: []string{"C"}, Field: "A", Direction: "bidirectional"},
				{ID: "l3", SourcePanelID: "C", TargetPanelIDs: []string{"A"}, Field: "A", Direction: "bidirectional"},
			},
			wantErr:    true,
			wantSubstr: "feedback loop",
		},
		{
			name: "valid-single-bidirectional",
			links: []CrossFilterLink{
				{ID: "l1", SourcePanelID: "A", TargetPanelIDs: []string{"B"}, Field: "A", Direction: "bidirectional"},
			},
			wantErr: false,
		},
		{
			name: "valid-diamond-dag",
			links: []CrossFilterLink{
				{ID: "l1", SourcePanelID: "A", TargetPanelIDs: []string{"B", "C"}, Field: "A", Direction: "oneWay"},
				{ID: "l2", SourcePanelID: "B", TargetPanelIDs: []string{"C"}, Field: "A", Direction: "oneWay"},
			},
			wantErr: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spec := DashboardSpec{
				Schema: DashboardSchema,
				ID:     "cycle-" + tc.name,
				Panels: basePanels,
				Links:  tc.links,
			}
			err := ValidateDashboard(spec, s)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for %s, got nil", tc.name)
				}
				if !strings.Contains(err.Error(), tc.wantSubstr) {
					t.Fatalf("expected error containing %q, got %q", tc.wantSubstr, err.Error())
				}
			} else if err != nil {
				t.Fatalf("unexpected error for %s: %v", tc.name, err)
			}
		})
	}

	// Runtime bidirectional brush propagation: brushing A filters B without re-triggering A,
	// and brushing B filters A without re-triggering B.
	biDash := DashboardSpec{
		Schema: DashboardSchema,
		ID:     "bi-runtime",
		Panels: basePanels[:2],
		Links:  []CrossFilterLink{{ID: "bi-1", SourcePanelID: "A", TargetPanelIDs: []string{"B"}, Field: "A", Direction: "bidirectional"}},
	}
	evA, err := EvaluateDashboard(context.Background(), wb, s, biDash, SelectionState{
		Brushes: map[string]PanelBrushSelection{"A": {Values: []TypedFilterValue{{Kind: "text", Text: "North"}}}},
	})
	if err != nil {
		t.Fatalf("bidirectional brush from A failed: %v", err)
	}
	if evA.Panels[0].FiltersApplied || *evA.Panels[0].Scorecard.Value != 450 {
		t.Fatalf("source panel A should not be re-triggered by its own brush: %+v", evA.Panels[0])
	}
	if !evA.Panels[1].FiltersApplied || *evA.Panels[1].Scorecard.Value != 120 {
		t.Fatalf("target panel B should be filtered to North (120): %+v", evA.Panels[1])
	}
	evB, err := EvaluateDashboard(context.Background(), wb, s, biDash, SelectionState{
		Brushes: map[string]PanelBrushSelection{"B": {Values: []TypedFilterValue{{Kind: "text", Text: "South"}}}},
	})
	if err != nil {
		t.Fatalf("bidirectional brush from B failed: %v", err)
	}
	if !evB.Panels[0].FiltersApplied || *evB.Panels[0].Scorecard.Value != 330 {
		t.Fatalf("panel A should be filtered to South (330): %+v", evB.Panels[0])
	}
	if evB.Panels[1].FiltersApplied || *evB.Panels[1].Scorecard.Value != 450 {
		t.Fatalf("source panel B should not be re-triggered by its own brush: %+v", evB.Panels[1])
	}
}

func TestDashboardGaugeStatusesOverLimitUnderLimitMissing(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("KPI", false)
	s := wb.Sheets[0]
	s.Cells = map[string]string{
		"A1": "Group", "B1": "Val",
		"A2": "High", "B2": "150",
		"A3": "Low", "B3": "-10",
		"A4": "Ok", "B4": "65",
		"A5": "Missing", "B5": "",
	}
	dash := DashboardSpec{
		Schema: DashboardSchema,
		ID:     "gauge-dash",
		Panels: []DashboardPanel{
			{
				ID:         "g1",
				Kind:       "gauge",
				Range:      "A1:B5",
				ValueField: "B",
				Aggregate:  "sum",
				Min:        floatPtr(0),
				Max:        floatPtr(100),
				Thresholds: []GaugeThreshold{
					{Label: "low", Value: 0, Color: "#3f8f5a"},
					{Label: "warn", Value: 50, Color: "#d07a2c"},
					{Label: "high", Value: 90, Color: "#b5475c"},
				},
				Col: 0, Row: 0, ColSpan: 4, RowSpan: 3,
			},
		},
		Controls: []DashboardControl{
			{ID: "c-grp", Kind: "slicer", Range: "A1:B5", Field: "A"},
		},
	}

	checks := []struct {
		group      string
		wantStatus string
		wantBand   string
	}{
		{"High", "over_limit", "high"},
		{"Low", "under_limit", ""},
		{"Ok", "ok", "warn"},
		{"Missing", "missing", ""},
	}
	for _, tc := range checks {
		ev, err := EvaluateDashboard(context.Background(), wb, s, dash, SelectionState{
			Slicers: map[string][]TypedFilterValue{"c-grp": {{Kind: "text", Text: tc.group}}},
		})
		if err != nil {
			t.Fatalf("group %s failed: %v", tc.group, err)
		}
		g := ev.Panels[0].Gauge
		if g.Status != tc.wantStatus {
			t.Fatalf("group %s: expected status %q, got %q", tc.group, tc.wantStatus, g.Status)
		}
		if g.ThresholdBand != tc.wantBand {
			t.Fatalf("group %s: expected band %q, got %q", tc.group, tc.wantBand, g.ThresholdBand)
		}
		if tc.wantStatus == "missing" && g.Value != nil {
			t.Fatalf("missing gauge must have nil Value, got %v", *g.Value)
		}
	}
}

func TestStoryExportAuditStripsHiddenColumnsAndSanitizesMarkup(t *testing.T) {
	t.Parallel()
	wb, s := buildDashboardTestWorkbook()
	// Add Thaana text + adversarial XSS/URL payloads to verify safe escaping and BiDi.
	s.Cells["A2"] = "މާލެ <script>alert(1)</script>"
	dash := DashboardSpec{
		Schema: DashboardSchema,
		ID:     "story-dash",
		Title:  `Quarterly "Report" <script>evil()</script>`,
		Panels: []DashboardPanel{
			{ID: "p-kpi", Kind: "scorecard", Title: "Total Revenue", Range: "A1:F7", ValueField: "D", BaselineField: "E", Col: 0, Row: 0, ColSpan: 4, RowSpan: 2},
			{ID: "p-tbl", Kind: "table", Title: "Public Table", Range: "A1:F7", Columns: []string{"A", "D"}, Col: 4, Row: 0, ColSpan: 8, RowSpan: 4},
		},
		Controls: []DashboardControl{
			{ID: "c-reg", Kind: "slicer", Range: "A1:F7", Field: "A"},
		},
	}
	s.Dashboards = []DashboardSpec{dash}

	story := StorySpec{
		Schema:      StorySchema,
		ID:          "q1-story",
		Title:       "މާލެ Q1 Story <img src=x onerror=alert(1)>",
		Description: "Offline narrative check",
		Steps: []StoryStep{
			{
				ID:             "step-1",
				Title:          "Overview",
				Caption:        "Showing public columns only; online=true & safe",
				AltText:        "Executive KPI and public regional revenue table",
				DashboardID:    "story-dash",
				TargetChartIDs: []string{"island-map"},
				Camera:         &MapCameraStep{Projection: "mercator", CenterLon: 73.51, CenterLat: 4.175, Zoom: 9.5},
				HighlightIDs:   []string{"North", "MV-MLE"},
				DurationMs:     1200,
				ReducedMotion:  true,
			},
		},
	}
	s.Stories = []StorySpec{story}

	bundle, err := RenderStorySequence(context.Background(), wb, s, story)
	if err != nil {
		t.Fatalf("RenderStorySequence failed: %v", err)
	}

	// Verify hidden column F and unselected columns C, B were stripped and secret text never leaked.
	if strings.Contains(bundle.HTML, "TOP_SECRET_") || strings.Contains(bundle.SVG, "TOP_SECRET_") {
		t.Fatalf("hidden column secret leaked into exported story!")
	}
	if !bundle.DataAudit.HiddenColsClean || !bundle.DataAudit.ZeroScripts || !bundle.DataAudit.ZeroRemoteURLs || !bundle.DataAudit.ReducedMotion {
		t.Fatalf("unexpected data audit flags: %+v", bundle.DataAudit)
	}
	foundStrippedF := false
	for _, f := range bundle.DataAudit.StrippedFields {
		if f == "F" {
			foundStrippedF = true
		}
	}
	if !foundStrippedF {
		t.Fatalf("expected hidden column F in StrippedFields, got %v", bundle.DataAudit.StrippedFields)
	}

	// Verify zero active <script> or onerror= attributes and proper escaping + BiDi.
	if strings.Contains(strings.ToLower(bundle.HTML), "<script") || strings.Contains(strings.ToLower(bundle.SVG), "<script") {
		t.Fatalf("exported bundle contains raw <script tag!")
	}
	if !strings.Contains(bundle.HTML, `dir="auto"`) || !strings.Contains(bundle.HTML, "<bdi>") {
		t.Fatalf("exported HTML missing Thaana/BiDi dir=auto or <bdi>")
	}
	if !strings.Contains(bundle.HTML, "default-src 'none'") {
		t.Fatalf("exported HTML missing offline CSP meta tag")
	}
	// Verify saved map chart camera was NOT mutated by story camera step!
	if s.Charts[3].Map.Zoom != 6 {
		t.Fatalf("story step camera mutated persisted map chart zoom to %v", s.Charts[3].Map.Zoom)
	}
}

func TestDashboardStoryPersistenceRoundTripAndDiff(t *testing.T) {
	t.Parallel()
	wb, s := buildDashboardTestWorkbook()
	dash := DashboardSpec{
		Schema: DashboardSchema,
		ID:     "d1",
		Title:  "Ops Dashboard",
		Panels: []DashboardPanel{
			{ID: "p1", Kind: "scorecard", Range: "A1:E7", ValueField: "D", Col: 0, Row: 0, ColSpan: 4, RowSpan: 2},
		},
		Extra: map[string]any{"customVendorFlag": true},
	}
	story := StorySpec{
		Schema: StorySchema,
		ID:     "s1",
		Title:  "Ops Story",
		Steps: []StoryStep{
			{ID: "st1", Title: "Step 1", DashboardID: "d1", HighlightIDs: []string{"North"}},
		},
		Extra: map[string]any{"narratorNote": "keep-me"},
	}

	beforeWB := wb.Clone()

	// Dashboard-only diff check.
	dashOnlyWB := wb.Clone()
	dashOnlyWB.Sheets[0].Dashboards = []DashboardSpec{dash}
	dDiff := DiffWorkbooks(beforeWB, dashOnlyWB, 100)
	if dDiff.TotalChangedDashboards != 1 || dDiff.Sheets[0].Status != "modified" || len(dDiff.Sheets[0].DashboardIDs) != 1 || dDiff.Sheets[0].DashboardIDs[0] != "d1" {
		t.Fatalf("dashboard-only diff not detected cleanly: %+v", dDiff)
	}

	// Story-only diff check.
	storyOnlyWB := dashOnlyWB.Clone()
	storyOnlyWB.Sheets[0].Stories = []StorySpec{story}
	sDiff := DiffWorkbooks(dashOnlyWB, storyOnlyWB, 100)
	if sDiff.TotalChangedStories != 1 || sDiff.TotalChangedDashboards != 0 || sDiff.Sheets[0].Status != "modified" || len(sDiff.Sheets[0].StoryIDs) != 1 || sDiff.Sheets[0].StoryIDs[0] != "s1" {
		t.Fatalf("story-only diff not detected cleanly: %+v", sDiff)
	}

	// Stored format round-trip + YAML round-trip preserving Extra!
	stored, err := Stored(storyOnlyWB)
	if err != nil {
		t.Fatalf("Stored failed: %v", err)
	}
	reopened := FromStored(stored)
	if len(reopened.Sheets[0].Dashboards) != 1 || len(reopened.Sheets[0].Stories) != 1 {
		t.Fatalf("round-trip lost dashboards or stories: %+v", reopened.Sheets[0])
	}
	if reopened.Sheets[0].Dashboards[0].Extra["customVendorFlag"] != true {
		t.Fatalf("dashboard Extra lost across Stored round-trip: %+v", reopened.Sheets[0].Dashboards[0].Extra)
	}
	if reopened.Sheets[0].Stories[0].Extra["narratorNote"] != "keep-me" {
		t.Fatalf("story Extra lost across Stored round-trip: %+v", reopened.Sheets[0].Stories[0].Extra)
	}

	meta, body := Encode(storyOnlyWB)
	rawYAML, err := yaml.Marshal(meta)
	if err != nil {
		t.Fatalf("yaml.Marshal failed: %v", err)
	}
	var decodedMeta Meta
	if err := yaml.Unmarshal(rawYAML, &decodedMeta); err != nil {
		t.Fatalf("yaml.Unmarshal failed: %v", err)
	}
	yamlWB := Decode(decodedMeta, body)
	if len(yamlWB.Sheets[0].Dashboards) != 1 || yamlWB.Sheets[0].Dashboards[0].Extra["customVendorFlag"] != true {
		t.Fatalf("YAML round-trip lost dashboard or Extra: %+v", yamlWB.Sheets[0].Dashboards)
	}
	if len(yamlWB.Sheets[0].Stories) != 1 || yamlWB.Sheets[0].Stories[0].Extra["narratorNote"] != "keep-me" {
		t.Fatalf("YAML round-trip lost story or Extra: %+v", yamlWB.Sheets[0].Stories)
	}
	_ = s
}

func TestEvaluateDashboardLinkedChartPanelBrushValuesWithoutSlicer(t *testing.T) {
	t.Parallel()
	wb, s := buildDashboardTestWorkbook()
	dash := DashboardSpec{
		Schema: DashboardSchema,
		ID:     "d-chart-brush",
		Title:  "Linked Chart Without Slicer",
		Panels: []DashboardPanel{
			{ID: "p-chart", Kind: "chart", ChartID: "rev-col", Col: 0, Row: 0, ColSpan: 6, RowSpan: 4},
			{ID: "p-kpi", Kind: "scorecard", Range: "A1:E7", ValueField: "D", Col: 6, Row: 0, ColSpan: 6, RowSpan: 2},
		},
		Links: []CrossFilterLink{
			{ID: "l1", SourcePanelID: "p-chart", TargetPanelIDs: []string{"p-kpi"}, Field: "Region", Direction: "oneWay"},
		},
	}

	ev, err := EvaluateDashboard(context.Background(), wb, s, dash, SelectionState{})
	if err != nil {
		t.Fatalf("EvaluateDashboard failed: %v", err)
	}
	if len(ev.Panels) != 2 {
		t.Fatalf("expected 2 panels, got %d", len(ev.Panels))
	}
	chartRes := ev.Panels[0]
	if chartRes.BrushField != "Region" {
		t.Fatalf("expected BrushField 'Region', got %q", chartRes.BrushField)
	}
	if len(chartRes.BrushValues) != 2 {
		t.Fatalf("expected 2 distinct brush values (North, South), got %+v", chartRes.BrushValues)
	}
	if chartRes.BrushValues[0].Kind != "text" || chartRes.BrushValues[0].Text != "North" ||
		chartRes.BrushValues[1].Kind != "text" || chartRes.BrushValues[1].Text != "South" {
		t.Fatalf("unexpected brush values: %+v", chartRes.BrushValues)
	}

	// Brushing using one of the returned BrushValues filters the linked scorecard.
	brushedEv, err := EvaluateDashboard(context.Background(), wb, s, dash, SelectionState{
		Brushes: map[string]PanelBrushSelection{
			"p-chart": {
				Field:  chartRes.BrushField,
				Values: []TypedFilterValue{chartRes.BrushValues[0]},
			},
		},
	})
	if err != nil {
		t.Fatalf("EvaluateDashboard with brush failed: %v", err)
	}
	kpiRes := brushedEv.Panels[1]
	if !kpiRes.FiltersApplied || kpiRes.MatchedRows != 3 {
		t.Fatalf("expected linked KPI to match 3 North rows, got filtersApplied=%v matched=%d", kpiRes.FiltersApplied, kpiRes.MatchedRows)
	}
	if len(brushedEv.Panels[0].BrushValues) != 2 {
		t.Fatalf("expected chart panel brush options to stay intact while brushed, got %+v", brushedEv.Panels[0].BrushValues)
	}
}

func TestEvaluateDashboardTypedAnalysisCrossFilterValues(t *testing.T) {
	t.Parallel()
	s := NewSheet("Data", false)
	s.Cells = map[string]string{
		"A1": "Year", "B1": "Active", "C1": "Notes", "D1": "Amount",
		"A2": "2024", "B2": "TRUE", "C2": "", "D2": "100",
		"A3": "2024", "B3": "FALSE", "C3": "ok", "D3": "50",
		"A4": "2025", "B4": "TRUE", "C4": "", "D4": "200",
	}
	s.Analyses = []AnalysisSpec{
		{
			Schema: AnalysisSchema,
			ID:     "an-year",
			Method: "pivot",
			Range:  "A1:D4",
			Groups: []string{"A"},
			Values: []string{"D"},
		},
	}
	wb := &Workbook{Active: 0, Sheets: []*Sheet{s}}
	dash := DashboardSpec{
		Schema: DashboardSchema,
		ID:     "d-typed",
		Panels: []DashboardPanel{
			{ID: "p-an", Kind: "analysis", AnalysisID: "an-year", Col: 0, Row: 0, ColSpan: 6, RowSpan: 4},
			{ID: "p-kpi", Kind: "scorecard", Range: "A1:D4", ValueField: "D", Col: 6, Row: 0, ColSpan: 6, RowSpan: 2},
		},
		Links: []CrossFilterLink{
			{ID: "l-yr", SourcePanelID: "p-an", TargetPanelIDs: []string{"p-kpi"}, Field: "Year", Direction: "oneWay"},
		},
	}

	num2024 := 2024.0
	evNum, err := EvaluateDashboard(context.Background(), wb, s, dash, SelectionState{
		Brushes: map[string]PanelBrushSelection{
			"p-an": {Field: "Year", Values: []TypedFilterValue{{Kind: "number", Num: &num2024}}},
		},
	})
	if err != nil {
		t.Fatalf("numeric brush failed: %v", err)
	}
	if evNum.Panels[1].MatchedRows != 2 || evNum.Panels[1].Scorecard == nil || evNum.Panels[1].Scorecard.Value == nil || *evNum.Panels[1].Scorecard.Value != 150 {
		t.Fatalf("expected numeric brush to match 2 rows with sum 150, got %+v", evNum.Panels[1])
	}

	// Bool brush
	dash.Links[0].Field = "Active"
	bTrue := true
	evBool, err := EvaluateDashboard(context.Background(), wb, s, dash, SelectionState{
		Brushes: map[string]PanelBrushSelection{
			"p-an": {Field: "Active", Values: []TypedFilterValue{{Kind: "bool", Bool: &bTrue}}},
		},
	})
	if err != nil {
		t.Fatalf("bool brush failed: %v", err)
	}
	if evBool.Panels[1].MatchedRows != 2 || evBool.Panels[1].Scorecard == nil || evBool.Panels[1].Scorecard.Value == nil || *evBool.Panels[1].Scorecard.Value != 300 {
		t.Fatalf("expected bool brush to match 2 rows with sum 300, got %+v", evBool.Panels[1])
	}

	// Empty brush
	dash.Links[0].Field = "Notes"
	evEmpty, err := EvaluateDashboard(context.Background(), wb, s, dash, SelectionState{
		Brushes: map[string]PanelBrushSelection{
			"p-an": {Field: "Notes", Values: []TypedFilterValue{{Kind: "empty"}}},
		},
	})
	if err != nil {
		t.Fatalf("empty brush failed: %v", err)
	}
	if evEmpty.Panels[1].MatchedRows != 2 || evEmpty.Panels[1].Scorecard == nil || evEmpty.Panels[1].Scorecard.Value == nil || *evEmpty.Panels[1].Scorecard.Value != 300 {
		t.Fatalf("expected empty brush to match 2 blank rows with sum 300, got %+v", evEmpty.Panels[1])
	}
}

func BenchmarkEvaluateDashboard(b *testing.B) {
	wb, s := buildDashboardTestWorkbook()
	dash := DashboardSpec{
		Schema: DashboardSchema,
		ID:     "bench-dash",
		Panels: []DashboardPanel{
			{ID: "p-chart", Kind: "chart", ChartID: "rev-col", Col: 0, Row: 0, ColSpan: 6, RowSpan: 4},
			{ID: "p-kpi", Kind: "scorecard", Range: "A1:E7", ValueField: "D", BaselineField: "E", Col: 6, Row: 0, ColSpan: 3, RowSpan: 2},
			{ID: "p-tbl", Kind: "table", Range: "A1:E7", Columns: []string{"A", "D"}, SortField: "D", SortDir: "desc", Col: 6, Row: 2, ColSpan: 6, RowSpan: 4},
		},
		Controls: []DashboardControl{
			{ID: "c-reg", Kind: "slicer", Range: "A1:E7", Field: "A"},
		},
	}
	sel := SelectionState{Slicers: map[string][]TypedFilterValue{"c-reg": {{Kind: "text", Text: "North"}}}}
	ctx := context.Background()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := EvaluateDashboard(ctx, wb, s, dash, sel); err != nil {
			b.Fatal(err)
		}
	}
}
