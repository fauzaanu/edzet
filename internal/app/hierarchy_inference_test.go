package app_test

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"edzet/internal/ai"
	"edzet/internal/app"
	"edzet/internal/mcp"
	"edzet/internal/model"
	"edzet/internal/spreadsheets"
	"edzet/internal/store"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func strPtr(s string) *string { return &s }
func intPtr(i int) *int       { return &i }

func mustVal[T any](t *testing.T) func(T, error) T {
	t.Helper()
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func openTestWorkspace(t *testing.T) (*app.Workspace, *store.Store, model.OpenFolder) {
	t.Helper()
	ctx := t.Context()
	dbPath := filepath.Join(t.TempDir(), "vault.db")
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	w := app.NewWorkspace(st, nil)
	dir := filepath.Join(t.TempDir(), "vault")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	folder, err := w.OpenFolder(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	return w, st, folder
}

func TestHierarchyLifecycleReopenAndChartJobsPaging(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, st, folder := openTestWorkspace(t)
	doc := mustVal[app.WorkbookDocument](t)(w.CreateSpreadsheet(ctx, app.CreateSpreadsheetRequest{
		Title: "OrgBudget", SheetName: "Org", RTL: true,
	}))
	doc.Workbook.Sheets[0].Cells = map[string]string{
		"A1": "ID", "B1": "Parent", "C1": "Value", "D1": "Label",
		"A2": "co", "B2": "", "C2": "", "D2": "ކުންފުނި",
		"A3": "eng", "B3": "co", "C3": "60", "D3": "Engineering",
		"A4": "eng-fe", "B4": "eng", "C4": "25", "D4": "Core",
		"A5": "eng-be", "B5": "eng", "C5": "35", "D5": "Core",
		"A6": "ops", "B6": "co", "C6": "", "D6": "Operations",
		"A7": "ops-a", "B7": "ops", "C7": "30", "D7": "North",
		"A8": "ops-b", "B8": "ops", "C8": "10", "D8": "South",
	}
	saved := mustVal[app.WorkbookSaved](t)(w.SaveWorkbook(ctx, doc.ID, doc.Version, doc.Workbook))
	target := app.ChartTarget{ID: doc.ID, Sheet: "Org"}

	// ProfileRange for treemap.
	prof := mustVal[app.ChartProfile](t)(w.ProfileRange(ctx, app.ChartProfileRequest{
		ChartTarget: target,
		Type:        "treemap",
		Range:       "A1:D8",
		Hierarchy:   &spreadsheets.HierarchyOptions{ID: "A", Parent: "B", Value: "C", Label: "D", Sort: "descending"},
	}))
	if prof.Profile.Hierarchy == nil || prof.Profile.Hierarchy.NodeCount != 7 || math.Abs(prof.Profile.Hierarchy.TotalValue-100) > 1e-12 {
		t.Fatalf("unexpected hierarchy profile: %+v", prof.Profile.Hierarchy)
	}

	// Create treemap and sunburst in one atomic batch.
	req := app.ChartPreviewRequest{
		ChartTarget: target,
		Version:     saved.Version,
		Changes: []app.ChartChange{
			{
				Op: "create", ChartID: "tm1", Type: strPtr("treemap"), Range: strPtr("A1:D8"), Title: strPtr("Budget & <Tree>"),
				Hierarchy: &spreadsheets.HierarchyOptions{ID: "A", Parent: "B", Value: "C", Label: "D", Sort: "descending"},
			},
			{
				Op: "create", ChartID: "sb1", Type: strPtr("sunburst"), Range: strPtr("A1:D8"), Title: strPtr("Budget Sunburst"),
				Hierarchy: &spreadsheets.HierarchyOptions{ID: "A", Parent: "B", Value: "C", Label: "D", Sort: "source"},
			},
		},
	}
	plan := mustVal[app.ChartPlan](t)(w.PreviewChart(ctx, req))
	if len(plan.Changes) != 2 || len(plan.PreviewHash) != 64 {
		t.Fatalf("unexpected plan: %+v", plan)
	}
	applied := mustVal[app.ChartApplied](t)(w.ApplyChartChanges(ctx, app.ChartApplyRequest{
		ChartPreviewRequest: req,
		PreviewHash:         plan.PreviewHash,
		IdempotencyKey:      "hier-create-1",
	}))
	if applied.Version != saved.Version+1 || !slices.Contains(applied.Changes[0].Fields, "hierarchy") {
		t.Fatalf("unexpected apply: %+v", applied)
	}

	// Reopen from disk and verify persistence, capabilities, SVG export, and drill patch.
	reopened := app.NewWorkspace(st, nil)
	mustVal[model.OpenFolder](t)(reopened.OpenFolder(ctx, folder.Path))
	listed := mustVal[app.ChartList](t)(reopened.ListCharts(ctx, app.ChartListRequest{ChartTarget: target, Capabilities: true}))
	if len(listed.Charts) != 2 {
		t.Fatalf("expected 2 charts after reopen, got %d", len(listed.Charts))
	}
	capNames := make([]string, 0, len(listed.Capabilities))
	for _, c := range listed.Capabilities {
		capNames = append(capNames, c.Value)
	}
	for _, want := range []string{"treemap", "sunburst"} {
		if !slices.Contains(capNames, want) {
			t.Fatalf("missing capability %q", want)
		}
	}
	for _, id := range []string{"tm1", "sb1"} {
		svgFile := mustVal[app.SpreadsheetFile](t)(reopened.RenderChart(ctx, app.ChartRef{ChartTarget: target, ChartID: id}))
		if svgFile.MediaType != "image/svg+xml" || !strings.Contains(string(svgFile.Data), "ކުންފުނި") {
			t.Fatalf("%s invalid svg", id)
		}
		if err := xml.Unmarshal(svgFile.Data, new(struct{})); err != nil {
			t.Fatalf("%s malformed xml: %v", id, err)
		}
	}

	// Patch drill-down rootId and sort order, verify stable drill path.
	patchReq := app.ChartPreviewRequest{
		ChartTarget: target,
		Version:     applied.Version,
		Changes: []app.ChartChange{
			{
				Op: "patch", ChartID: "tm1",
				Hierarchy: &spreadsheets.HierarchyOptions{ID: "A", Parent: "B", Value: "C", Label: "D", Sort: "ascending", RootID: "eng"},
			},
			{Op: "clone", ChartID: "sb-copy", SourceID: "sb1"},
			{Op: "reorder", ChartID: "sb1", Position: intPtr(0)},
		},
	}
	patchPlan := mustVal[app.ChartPlan](t)(reopened.PreviewChart(ctx, patchReq))
	if !slices.Equal(patchPlan.Changes[0].Profile.Hierarchy.DrillPath, []string{"co", "eng"}) {
		t.Fatalf("unexpected drill path after patch: %+v", patchPlan.Changes[0].Profile.Hierarchy)
	}
	patchApplied := mustVal[app.ChartApplied](t)(reopened.ApplyChartChanges(ctx, app.ChartApplyRequest{
		ChartPreviewRequest: patchReq,
		PreviewHash:         patchPlan.PreviewHash,
		IdempotencyKey:      "hier-patch-2",
	}))

	// ChartJobs byte-bounded HierarchyPage streaming + dirty delta + conflict.
	bigDoc := mustVal[app.WorkbookDocument](t)(reopened.CreateSpreadsheet(ctx, app.CreateSpreadsheetRequest{Title: "BigTree", SheetName: "Data"}))
	bs := bigDoc.Workbook.Sheets[0]
	bs.Cells["A1"], bs.Cells["B1"], bs.Cells["C1"], bs.Cells["D1"] = "ID", "Parent", "Value", "Label"
	bs.Cells["A2"], bs.Cells["B2"], bs.Cells["C2"], bs.Cells["D2"] = "root", "", "", "Root"
	for i := 0; i < 600; i++ {
		row := i + 3
		bs.Cells[fmt.Sprintf("A%d", row)] = fmt.Sprintf("n%04d", i)
		bs.Cells[fmt.Sprintf("B%d", row)] = "root"
		bs.Cells[fmt.Sprintf("C%d", row)] = fmt.Sprintf("%d", i+1)
		bs.Cells[fmt.Sprintf("D%d", row)] = strings.Repeat("Z", 420) + fmt.Sprintf("-%d", i)
	}
	bigSaved := mustVal[app.WorkbookSaved](t)(reopened.SaveWorkbook(ctx, bigDoc.ID, bigDoc.Version, bigDoc.Workbook))
	jobs := app.NewChartJobs(reopened)
	spec := &spreadsheets.Chart{
		Schema:    spreadsheets.ChartSchema,
		ID:        "big-tm",
		Type:      "treemap",
		Range:     "A1:D602",
		Hierarchy: &spreadsheets.HierarchyOptions{ID: "A", Parent: "B", Value: "C", Label: "D"},
	}
	openInfo := mustVal[app.ChartJobInfo](t)(jobs.Open(ctx, app.ChartJobRequest{
		ID: bigDoc.ID, Version: bigSaved.Version, Sheet: "Data", Spec: spec,
	}))
	var collected []spreadsheets.HierarchyNode
	offset, seq := 0, 0
	for {
		page := mustVal[spreadsheets.HierarchyScenePage](t)(jobs.HierarchyPage(ctx, app.ChartHierarchyPageRequest{
			ChartJobRef: openInfo.ChartJobRef, Sequence: seq, Offset: offset,
		}))
		raw, err := json.Marshal(page)
		if err != nil || len(raw) > 224<<10 {
			t.Fatalf("page %d exceeded 224 KiB bridge cap: %d %v", seq, len(raw), err)
		}
		collected = append(collected, page.Nodes...)
		seq++
		if page.NextOffset == nil {
			break
		}
		offset = *page.NextOffset
	}
	if seq < 2 || len(collected) != 601 {
		t.Fatalf("unexpected paging result: pages=%d nodes=%d", seq, len(collected))
	}
	// Dirty delta updates reconciled total without saving.
	dirtyInfo := mustVal[app.ChartJobInfo](t)(jobs.Open(ctx, app.ChartJobRequest{
		ID: bigDoc.ID, Version: bigSaved.Version, Sheet: "Data", Spec: spec,
		Deltas: []app.ChartCellDelta{{Ref: "C3", Raw: "5000"}},
	}))
	if dirtyInfo.Profile.Hierarchy.TotalValue == openInfo.Profile.Hierarchy.TotalValue {
		t.Fatal("dirty delta did not recompute hierarchy total")
	}
	// Cancellation & conflict on HierarchyPage.
	cCtx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := jobs.HierarchyPage(cCtx, app.ChartHierarchyPageRequest{ChartJobRef: openInfo.ChartJobRef}); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	mustVal[app.WriteRangeResult](t)(reopened.WriteRange(ctx, app.WriteRangeRequest{
		ID: bigDoc.ID, Version: bigSaved.Version, Range: "C3", Values: [][]string{{"99"}},
	}))
	if _, err := jobs.HierarchyPage(ctx, app.ChartHierarchyPageRequest{ChartJobRef: openInfo.ChartJobRef}); !errors.Is(err, model.ErrConflict) {
		t.Fatalf("expected ErrConflict on stale handle, got %v", err)
	}
	_ = jobs.Release(dirtyInfo.ChartJobRef)
	_ = patchApplied
}

func TestHypothesisSavedRecipeReopenAndDrillThrough(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, st, folder := openTestWorkspace(t)
	doc := mustVal[app.WorkbookDocument](t)(w.CreateSpreadsheet(ctx, app.CreateSpreadsheetRequest{
		Title: "Experiment", SheetName: "Trial",
	}))
	doc.Workbook.Sheets[0].Cells = map[string]string{
		"A1": "Arm", "B1": "Score",
		"A2": "A", "B2": "5.1",
		"A3": "A", "B3": "4.9",
		"A4": "A", "B4": "5.4",
		"A5": "B", "B5": "6.3",
		"A6": "B", "B6": "6.7",
		"A7": "B", "B7": "6.1",
		"A8": "C", "B8": "8.2",
		"A9": "C", "B9": "8.8",
		"A10": "C", "B10": "8.5",
	}
	saved := mustVal[app.WorkbookSaved](t)(w.SaveWorkbook(ctx, doc.ID, doc.Version, doc.Workbook))
	target := app.ChartTarget{ID: doc.ID, Sheet: "Trial"}

	resIdx := 1
	run := app.RunAnalysisRequest{
		ChartTarget: target,
		Version:     saved.Version,
		Spec: spreadsheets.AnalysisSpec{
			Schema:    spreadsheets.AnalysisSchema,
			ID:        "arm-anova",
			Method:    "hypothesis",
			Range:     "A1:B10",
			Groups:    []string{"A"},
			Values:    []string{"B"},
			Inference: &spreadsheets.InferenceOptions{Test: "anova", Adjust: "holm"},
		},
		AnalysisPageRequest: app.AnalysisPageRequest{ResultIndex: &resIdx},
	}
	preview := mustVal[app.AnalysisResult](t)(w.RunAnalysis(ctx, run))
	if preview.Total != 4 || preview.Results[0].Inference == nil || preview.Results[0].Inference.Statistic == nil {
		t.Fatalf("unexpected anova preview: %+v", preview)
	}
	// Contrast 0 (A vs B) should drill to rows 2..7.
	if !slices.Equal(preview.SourceRows, []int{2, 3, 4, 5, 6, 7}) {
		t.Fatalf("unexpected contrast drill rows: %v", preview.SourceRows)
	}

	// Save hypothesis recipe atomically via PreviewChart + ApplyChartChanges.
	saveReq := app.ChartPreviewRequest{
		ChartTarget: target,
		Version:     saved.Version,
		Analyses: []app.AnalysisChange{{
			Op: "create", AnalysisID: "arm-anova", Spec: &preview.Spec, PreviewHash: preview.PreviewHash,
		}},
	}
	plan := mustVal[app.ChartPlan](t)(w.PreviewChart(ctx, saveReq))
	applied := mustVal[app.ChartApplied](t)(w.ApplyChartChanges(ctx, app.ChartApplyRequest{
		ChartPreviewRequest: saveReq, PreviewHash: plan.PreviewHash, IdempotencyKey: "save-hyp-1",
	}))

	// Reopen from disk and recompute saved hypothesis recipe.
	reopened := app.NewWorkspace(st, nil)
	mustVal[model.OpenFolder](t)(reopened.OpenFolder(ctx, folder.Path))
	got := mustVal[app.AnalysisResult](t)(reopened.GetAnalysis(ctx, app.GetAnalysisRequest{
		ChartTarget: target, AnalysisID: "arm-anova",
	}))
	if got.SourceChanged || got.Total != 4 || got.Spec.Inference.Test != "anova" || got.Spec.Inference.Adjust != "holm" {
		t.Fatalf("reopened analysis mismatch: %+v", got)
	}

	// Mutate a source cell -> SourceChanged becomes true and F-statistic changes.
	mustVal[app.WriteRangeResult](t)(reopened.WriteRange(ctx, app.WriteRangeRequest{
		ID: doc.ID, Version: applied.Version, Sheet: "Trial", Range: "B2", Values: [][]string{{"12.0"}},
	}))
	after := mustVal[app.AnalysisResult](t)(reopened.GetAnalysis(ctx, app.GetAnalysisRequest{
		ChartTarget: target, AnalysisID: "arm-anova",
	}))
	if !after.SourceChanged || *after.Results[0].Inference.Statistic == *got.Results[0].Inference.Statistic {
		t.Fatalf("expected source change and updated F-stat: before=%v after=%v", got.Results[0].Inference.Statistic, after.Results[0].Inference.Statistic)
	}
}

type bearerRT struct {
	token string
	base  http.RoundTripper
}

func (b bearerRT) RoundTrip(r *http.Request) (*http.Response, error) {
	req := r.Clone(r.Context())
	req.Header.Set("Authorization", "Bearer "+b.token)
	return b.base.RoundTrip(req)
}

func connectMCP(t *testing.T, url, token string) *sdk.ClientSession {
	t.Helper()
	client := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(t.Context(), &sdk.StreamableClientTransport{
		Endpoint:             url,
		DisableStandaloneSSE: true,
		MaxRetries:           -1,
		HTTPClient:           &http.Client{Timeout: 15 * time.Second, Transport: bearerRT{token: token, base: &http.Transport{}}},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func callDispatch[T any](t *testing.T, session *sdk.ClientSession, name, argsJSON string) T {
	t.Helper()
	var parsed map[string]any
	if err := json.Unmarshal([]byte(argsJSON), &parsed); err != nil {
		t.Fatal(err)
	}
	res, err := session.CallTool(t.Context(), &sdk.CallToolParams{
		Name: "edzet_call_tool",
		Arguments: map[string]any{
			"name":      "edzet_" + name,
			"arguments": parsed,
		},
	})
	if err != nil {
		t.Fatalf("%s transport error: %v", name, err)
	}
	if res.IsError {
		t.Fatalf("%s returned tool error: %+v", name, res.Content)
	}
	text := res.Content[0].(*sdk.TextContent).Text
	var out T
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("%s decode failed (%s): %v", name, text, err)
	}
	return out
}

func TestMCPHierarchyAndInferenceCRUDAndLiveFollow(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, _, folder := openTestWorkspace(t)
	exports := app.NewExports(w, folder.Path)
	loop, err := mcp.StartLoopback(w, exports, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = loop.Close() })

	doc := mustVal[app.WorkbookDocument](t)(w.CreateSpreadsheet(ctx, app.CreateSpreadsheetRequest{
		Title: "MCPHierInf", SheetName: "Sheet1",
	}))
	written := mustVal[app.WriteRangeResult](t)(w.WriteRange(ctx, app.WriteRangeRequest{
		ID: doc.ID, Version: doc.Version, Sheet: "Sheet1", Range: "A1",
		Values: [][]string{
			{"ID", "Parent", "Val", "Label", "Group", "Score"},
			{"root", "", "", "Company", "Treat", "12.4"},
			{"d1", "root", "40", "North", "Treat", "15.1"},
			{"d2", "root", "60", "South", "Treat", "13.8"},
			{"d3", "d2", "60", "Leaf", "Control", "10.2"},
			{"d4", "d1", "40", "Leaf", "Control", "11.8"},
			{"d5", "d1", "0", "Zero", "Control", "9.5"},
		},
	}))

	events := make(chan ai.Event, 64)
	loop.SetFollow(func(ev ai.Event) {
		if ev.ToolName != "edzet_search_tools" {
			events <- ev
		}
	})
	grant := func(projectID string, readOnly bool) ai.Access {
		access, revoke := loop.Grant(ai.WithGrantOptions(ctx, ai.GrantOptions{ProjectID: projectID, RunID: "hier-inf-run"}), readOnly, nil, nil)
		t.Cleanup(revoke)
		return access
	}

	// Read-only grant can preview hierarchy & run hypothesis analysis with live follow, but cannot apply.
	roAcc := grant(doc.ProjectID, true)
	roSess := connectMCP(t, roAcc.URL, roAcc.Token)

	// 1. Profile + preview hierarchy chart (sunburst).
	hProf := callDispatch[app.ChartProfile](t, roSess, "profile_range",
		fmt.Sprintf(`{"id":%q,"sheet":"Sheet1","type":"sunburst","range":"A1:D7","hierarchy":{"id":"A","parent":"B","value":"C","label":"D"}}`, doc.ID))
	if hProf.Profile.Hierarchy == nil || hProf.Profile.Hierarchy.TotalValue != 100 || hProf.Profile.Hierarchy.ZeroCount != 1 {
		t.Fatalf("unexpected MCP hierarchy profile: %+v", hProf.Profile.Hierarchy)
	}
	evRun, evDone := <-events, <-events
	if evRun.ToolName != "edzet_profile_range" || evRun.Status != "Running" || evDone.Status != "Done" {
		t.Fatalf("missing profile_range follow events: %+v %+v", evRun, evDone)
	}

	// 2. Run Welch t-test hypothesis analysis via MCP.
	infRes := callDispatch[app.AnalysisResult](t, roSess, "run_analysis",
		fmt.Sprintf(`{"id":%q,"sheet":"Sheet1","version":%d,"spec":{"schema":1,"id":"t1","method":"hypothesis","range":"E1:F7","groups":["E"],"values":["F"],"inference":{"test":"welch_t"}}}`, doc.ID, written.Version))
	if infRes.Total != 1 || infRes.Results[0].Inference == nil || infRes.Results[0].Inference.PValue == nil || *infRes.Results[0].Inference.PValue >= 0.05 {
		t.Fatalf("unexpected MCP hypothesis result: %+v", infRes)
	}
	evRun, evDone = <-events, <-events
	if evRun.ToolName != "edzet_run_analysis" || evRun.Status != "Running" || evDone.Status != "Done" {
		t.Fatalf("missing run_analysis follow events: %+v %+v", evRun, evDone)
	}

	// 3. Preview saving BOTH the sunburst chart AND the hypothesis recipe atomically.
	specJSON, _ := json.Marshal(infRes.Spec)
	previewReq := fmt.Sprintf(`{"id":%q,"sheet":"Sheet1","version":%d,"changes":[{"op":"create","chartId":"sb-mcp","type":"sunburst","range":"A1:D7","title":"Org Sunburst","hierarchy":{"id":"A","parent":"B","value":"C","label":"D"}}],"analyses":[{"op":"create","analysisId":"t1","spec":%s,"previewHash":%q}]}`,
		doc.ID, written.Version, string(specJSON), infRes.PreviewHash)
	plan := callDispatch[app.ChartPlan](t, roSess, "preview_chart", previewReq)
	if len(plan.PreviewHash) != 64 || len(plan.Changes) != 1 || len(plan.Analyses) != 1 {
		t.Fatalf("unexpected MCP preview plan: %+v", plan)
	}
	evRun, evDone = <-events, <-events
	if evRun.ToolName != "edzet_preview_chart" || evRun.Status != "Running" || evDone.Status != "Done" {
		t.Fatalf("missing preview_chart follow events: %+v %+v", evRun, evDone)
	}

	// Read-only grant must reject apply_chart_changes.
	applyReqMap := map[string]any{}
	_ = json.Unmarshal([]byte(previewReq), &applyReqMap)
	applyReqMap["previewHash"] = plan.PreviewHash
	applyReqMap["idempotencyKey"] = "mcp-hier-inf-1"
	roApplyRes, err := roSess.CallTool(ctx, &sdk.CallToolParams{
		Name:      "edzet_call_tool",
		Arguments: map[string]any{"name": "edzet_apply_chart_changes", "arguments": applyReqMap},
	})
	if err != nil || !roApplyRes.IsError {
		t.Fatalf("read-only grant should fail apply_chart_changes: err=%v res=%+v", err, roApplyRes)
	}

	// Read-write grant commits cleanly with follow events.
	rwAcc := grant(doc.ProjectID, false)
	rwSess := connectMCP(t, rwAcc.URL, rwAcc.Token)
	applyJSON, _ := json.Marshal(applyReqMap)
	applied := callDispatch[app.ChartApplied](t, rwSess, "apply_chart_changes", string(applyJSON))
	if applied.Version != written.Version+1 {
		t.Fatalf("unexpected MCP apply version: %+v", applied)
	}
	evRun, evDone = <-events, <-events
	if evRun.ToolName != "edzet_apply_chart_changes" || evRun.Status != "Running" || evDone.Status != "Done" {
		t.Fatalf("missing apply_chart_changes follow events: %+v %+v", evRun, evDone)
	}

	// Verify get_analysis and export_chart over MCP.
	recomputed := callDispatch[app.AnalysisResult](t, rwSess, "get_analysis",
		fmt.Sprintf(`{"id":%q,"sheet":"Sheet1","analysisId":"t1"}`, doc.ID))
	if recomputed.SourceChanged || recomputed.Total != 1 {
		t.Fatalf("unexpected MCP get_analysis: %+v", recomputed)
	}
	svgExp := callDispatch[model.ExportResult](t, rwSess, "export_chart",
		fmt.Sprintf(`{"id":%q,"sheet":"Sheet1","chartId":"sb-mcp"}`, doc.ID))
	if svgExp.MediaType != "image/svg+xml" || !strings.Contains(svgExp.Content, "Sunburst") {
		t.Fatalf("unexpected MCP sunburst export: %+v", svgExp.MediaType)
	}
}
