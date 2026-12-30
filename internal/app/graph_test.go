package app

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"edzet/internal/ai"
	"edzet/internal/model"
	"edzet/internal/spreadsheets"
	"edzet/internal/spreadsheets/graphlayout"
)

func strPtr(s string) *string { return &s }
func intPtr(i int) *int       { return &i }

func TestGraphChartLifecycleAndExport(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, folder, _ := spreadsheetWorkspace(t)
	doc := must[WorkbookDocument](t)(w.CreateSpreadsheet(ctx, CreateSpreadsheetRequest{Title: "Transfers", SheetName: "Data", RTL: true}))
	doc.Workbook.Sheets[0].Cells = map[string]string{
		"A1": "ID", "B1": "Label", "D1": "Source", "E1": "Target", "F1": "Weight",
		"A2": "port", "B2": "ބަނދަރު",
		"A3": "hub", "B3": "Depot",
		"A4": "east", "B4": "Depot",
		"A5": "west", "B5": "West",
		"A6": "solo", "B6": "Isolated",
		"D2": "port", "E2": "hub", "F2": "12",
		"D3": "hub", "E3": "east", "F3": "6",
		"D4": "hub", "E4": "east", "F4": "2",
		"D5": "hub", "E5": "west", "F5": "0",
		"D6": "hub", "E6": "west", "F6": "1",
		// Alluvial columns H..K
		"H1": "Stage1", "I1": "Stage2", "J1": "Stage3", "K1": "Count",
		"H2": "North", "I2": "North", "J2": "Active", "K2": "10",
		"H3": "South", "I3": "Pro", "J3": "Churned", "K3": "5",
	}
	saved := must[WorkbookSaved](t)(w.SaveWorkbook(ctx, doc.ID, doc.Version, doc.Workbook))
	target := ChartTarget{ID: doc.ID, Sheet: "Data"}

	// ProfileRange for sankey graph.
	prof := must[ChartProfile](t)(w.ProfileRange(ctx, ChartProfileRequest{
		ChartTarget: target,
		Type:        "sankey",
		Range:       "D1:F6",
		Graph: &spreadsheets.GraphOptions{
			Source: "D", Target: "E", Weight: "F",
			NodeRange: "A1:B5", NodeID: "A", NodeLabel: "B",
		},
	}))
	if prof.Profile.Graph == nil || prof.Profile.Graph.NodeCount != 4 || prof.Profile.Graph.EdgeCount != 5 || prof.Profile.Graph.ImbalancedCount != 1 {
		t.Fatalf("unexpected graph profile: %+v", prof.Profile.Graph)
	}

	// Create all 4 graph families in one atomic batch.
	req := ChartPreviewRequest{
		ChartTarget: target,
		Version:     saved.Version,
		Changes: []ChartChange{
			{
				Op: "create", ChartID: "net", Type: strPtr("network"), Range: strPtr("D1:F6"), Title: strPtr("Network"),
				Graph: &spreadsheets.GraphOptions{
					Source: "D", Target: "E", Weight: "F",
					NodeRange: "A1:B6", NodeID: "A", NodeLabel: "B",
					Layout: "force", Seed: 17, Iterations: 32, Directed: true,
				},
			},
			{
				Op: "create", ChartID: "flow", Type: strPtr("sankey"), Range: strPtr("D1:F6"), Title: strPtr("Sankey"),
				Graph: &spreadsheets.GraphOptions{
					Source: "D", Target: "E", Weight: "F",
					NodeRange: "A1:B5", NodeID: "A", NodeLabel: "B",
				},
			},
			{
				Op: "create", ChartID: "stages", Type: strPtr("alluvial"), Range: strPtr("H1:K3"), Title: strPtr("Alluvial"),
				Graph: &spreadsheets.GraphOptions{Stages: []string{"H", "I", "J"}, Weight: "K"},
			},
			{
				Op: "create", ChartID: "ring", Type: strPtr("chord"), Range: strPtr("D1:F6"), Title: strPtr("Chord"),
				Graph: &spreadsheets.GraphOptions{
					Source: "D", Target: "E", Weight: "F",
					NodeRange: "A1:B5", NodeID: "A", NodeLabel: "B",
					Directed: true,
				},
			},
		},
	}
	plan := must[ChartPlan](t)(w.PreviewChart(ctx, req))
	if len(plan.Changes) != 4 || len(plan.PreviewHash) != 64 {
		t.Fatalf("unexpected plan: %+v", plan)
	}
	if plan.Changes[0].Profile.Graph.IsolatedCount != 1 || plan.Changes[1].Profile.Graph.ImbalancedCount != 1 || plan.Changes[2].Profile.Graph.StageCount != 3 || !plan.Changes[3].Profile.Graph.Directed {
		t.Fatalf("unexpected graph profiles in plan")
	}

	applied := must[ChartApplied](t)(w.ApplyChartChanges(ctx, ChartApplyRequest{
		ChartPreviewRequest: req,
		PreviewHash:         plan.PreviewHash,
		IdempotencyKey:      "graph-create-1",
	}))
	if applied.Version != saved.Version+1 || len(applied.ChangedIDs) != 4 {
		t.Fatalf("unexpected apply: %+v", applied)
	}
	if !slices.Contains(applied.Changes[0].Fields, "graph") {
		t.Fatalf("missing graph field in receipt: %+v", applied.Changes[0])
	}

	// Reopen workspace from disk and verify persistence + SVG export for all 4 charts.
	reopened := NewWorkspace(w.store, nil)
	must[model.OpenFolder](t)(reopened.OpenFolder(ctx, folder.Path))
	list := must[ChartList](t)(reopened.ListCharts(ctx, ChartListRequest{ChartTarget: target, Capabilities: true}))
	if len(list.Charts) != 4 || list.Version != applied.Version {
		t.Fatalf("reopen list mismatch: %+v", list)
	}
	for _, id := range []string{"net", "flow", "stages", "ring"} {
		file := must[SpreadsheetFile](t)(reopened.RenderChart(ctx, ChartRef{ChartTarget: target, ChartID: id}))
		if file.MediaType != "image/svg+xml" || !strings.Contains(string(file.Data), "<svg") {
			t.Fatalf("%s invalid svg", id)
		}
		if err := xml.Unmarshal(file.Data, new(struct{})); err != nil {
			t.Fatalf("%s malformed xml: %v", id, err)
		}
	}

	// Patch, clone, reorder, and delete operations on graph charts.
	patchReq := ChartPreviewRequest{
		ChartTarget: target,
		Version:     applied.Version,
		Changes: []ChartChange{
			{
				Op: "patch", ChartID: "net",
				Graph: &spreadsheets.GraphOptions{
					Source: "D", Target: "E", Weight: "F",
					NodeRange: "A1:B6", NodeID: "A", NodeLabel: "B",
					Layout: "packed", Seed: 23,
				},
			},
			{Op: "clone", ChartID: "flow-copy", SourceID: "flow"},
			{Op: "reorder", ChartID: "ring", Position: intPtr(0)},
			{Op: "delete", ChartID: "stages"},
		},
	}
	patchPlan := must[ChartPlan](t)(reopened.PreviewChart(ctx, patchReq))
	patchApplied := must[ChartApplied](t)(reopened.ApplyChartChanges(ctx, ChartApplyRequest{
		ChartPreviewRequest: patchReq,
		PreviewHash:         patchPlan.PreviewHash,
		IdempotencyKey:      "graph-patch-2",
	}))
	afterList := must[ChartList](t)(reopened.ListCharts(ctx, ChartListRequest{ChartTarget: target}))
	if afterList.Version != patchApplied.Version || len(afterList.Charts) != 4 || afterList.Charts[0].ID != "ring" {
		t.Fatalf("unexpected post-patch list: %+v", afterList.Charts)
	}
	netDetail := must[ChartDetail](t)(reopened.GetChart(ctx, ChartRef{ChartTarget: target, ChartID: "net"}))
	if netDetail.Chart.Graph.Layout != "packed" || netDetail.Chart.Graph.Seed != 23 || netDetail.Chart.Graph.Iterations != 0 {
		t.Fatalf("patched graph options lost: %+v", netDetail.Chart.Graph)
	}

	// Verify bind rejects Graph field.
	badBind := ChartPreviewRequest{
		ChartTarget: target,
		Version:     patchApplied.Version,
		Changes: []ChartChange{{
			Op: "bind", ChartID: "net", Range: strPtr("D1:F6"),
			Graph: &spreadsheets.GraphOptions{Source: "D", Target: "E", Weight: "F"},
		}},
	}
	if _, err := reopened.PreviewChart(ctx, badBind); err == nil {
		t.Fatal("bind accepted graph options")
	}
	// Verify valid isolated-only network commits cleanly (NodeCount > 0, EdgeCount == 0).
	isoReq := ChartPreviewRequest{
		ChartTarget: target,
		Version:     patchApplied.Version,
		Changes: []ChartChange{{
			Op: "create", ChartID: "iso", Type: strPtr("network"), Range: strPtr("D1:E1"), Headers: strPtr("first"),
			Graph: &spreadsheets.GraphOptions{Source: "D", Target: "E", NodeRange: "A1:B6", NodeID: "A", NodeLabel: "B"},
		}},
	}
	isoPlan := must[ChartPlan](t)(reopened.PreviewChart(ctx, isoReq))
	if _, err := reopened.ApplyChartChanges(ctx, ChartApplyRequest{
		ChartPreviewRequest: isoReq,
		PreviewHash:         isoPlan.PreviewHash,
		IdempotencyKey:      "graph-iso-3",
	}); err != nil {
		t.Fatalf("isolated-only network failed commit: %v", err)
	}
	// Verify exports wrapper writes SVG to disk cleanly.
	exports := NewExports(reopened, folder.Path)
	exp := must[model.ExportResult](t)(exports.ExportChart(ctx, ChartExportRequest{
		ChartRef: ChartRef{ChartTarget: target, ChartID: "flow"},
		Format:   "svg",
	}, "transfer-sankey.svg"))
	if exp.Path != "transfer-sankey.svg" {
		t.Fatalf("unexpected export path: %+v", exp)
	}
	diskSVG := must[[]byte](t)(os.ReadFile(filepath.Join(folder.Path, "exports", exp.Path)))
	if !strings.Contains(string(diskSVG), "Δ +3") {
		t.Fatal("exported sankey SVG missing imbalance callout")
	}
}

func TestChartJobsGraphPagingConflictAndCancellation(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, _, _ := spreadsheetWorkspace(t)
	doc := must[WorkbookDocument](t)(w.CreateSpreadsheet(ctx, CreateSpreadsheetRequest{Title: "BigGraph", SheetName: "Data"}))
	s := doc.Workbook.Sheets[0]
	half := graphlayout.MaxNodes / 2
	s.Cells["A1"] = "ID"
	s.Cells["B1"] = "Label"
	for i := range graphlayout.MaxNodes {
		row := strconv.Itoa(i + 2)
		s.Cells["A"+row] = fmt.Sprintf("n%03d", i)
		s.Cells["B"+row] = fmt.Sprintf("Node %03d", i)
	}
	s.Cells["D1"] = "Src"
	s.Cells["E1"] = "Dst"
	s.Cells["F1"] = "W"
	for i := range graphlayout.MaxEdges {
		row := strconv.Itoa(i + 2)
		s.Cells["D"+row] = fmt.Sprintf("n%03d", i%half)
		s.Cells["E"+row] = fmt.Sprintf("n%03d", half+(i+i/half)%half)
		s.Cells["F"+row] = strconv.Itoa(i%5 + 1)
	}
	saved := must[WorkbookSaved](t)(w.SaveWorkbook(ctx, doc.ID, doc.Version, doc.Workbook))

	jobs := NewChartJobs(w)
	spec := &spreadsheets.Chart{
		Schema: spreadsheets.ChartSchema,
		ID:     "big-sankey",
		Type:   "sankey",
		Range:  fmt.Sprintf("D1:F%d", graphlayout.MaxEdges+1),
		Graph: &spreadsheets.GraphOptions{
			Source: "D", Target: "E", Weight: "F",
			NodeRange: fmt.Sprintf("A1:B%d", graphlayout.MaxNodes+1),
			NodeID:    "A", NodeLabel: "B",
		},
	}
	openInfo := must[ChartJobInfo](t)(jobs.Open(ctx, ChartJobRequest{
		ID:      doc.ID,
		Version: saved.Version,
		Sheet:   "Data",
		Spec:    spec,
	}))
	if openInfo.Profile.Graph == nil || openInfo.Profile.Graph.NodeCount != graphlayout.MaxNodes || openInfo.Profile.Graph.EdgeCount != graphlayout.MaxEdges {
		t.Fatalf("unexpected open info: %+v", openInfo.Profile.Graph)
	}

	// Stream all pages and verify every single page stays <= maxChartResponse (224 KiB) with exact reassembly.
	var (
		nodes  []graphlayout.Block
		links  []graphlayout.Ribbon
		offset int
		seq    int
	)
	for {
		page := must[spreadsheets.GraphScenePage](t)(jobs.GraphPage(ctx, ChartGraphPageRequest{
			ChartJobRef: openInfo.ChartJobRef,
			Sequence:    seq,
			Offset:      offset,
		}))
		raw, err := json.Marshal(page)
		if err != nil || len(raw) > maxChartResponse {
			t.Fatalf("page %d exceeded maxChartResponse (%d > %d): %v", seq, len(raw), maxChartResponse, err)
		}
		nodes = append(nodes, page.FlowNodes...)
		links = append(links, page.FlowLinks...)
		seq++
		if page.NextOffset == nil {
			break
		}
		offset = *page.NextOffset
	}
	if seq < 2 || len(nodes) != graphlayout.MaxNodes || len(links) != graphlayout.MaxEdges {
		t.Fatalf("incomplete reassembly: pages=%d nodes=%d links=%d", seq, len(nodes), len(links))
	}

	// Dirty delta recalculates weight without persisting.
	dirtyInfo := must[ChartJobInfo](t)(jobs.Open(ctx, ChartJobRequest{
		ID:      doc.ID,
		Version: saved.Version,
		Sheet:   "Data",
		Spec:    spec,
		Deltas:  []ChartCellDelta{{Ref: "F2", Raw: "50"}},
	}))
	if dirtyInfo.Profile.Fingerprint == openInfo.Profile.Fingerprint || dirtyInfo.Profile.Graph.TotalWeight == openInfo.Profile.Graph.TotalWeight {
		t.Fatal("dirty delta did not recompute graph")
	}

	// Project scope check, cancellation, and backpressure.
	denied := ai.WithGrantOptions(ctx, ai.GrantOptions{ProjectID: "other-project"})
	if _, err := jobs.GraphPage(denied, ChartGraphPageRequest{ChartJobRef: openInfo.ChartJobRef}); err == nil {
		t.Fatal("scope bypass on GraphPage")
	}
	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := jobs.GraphPage(cancelCtx, ChartGraphPageRequest{ChartJobRef: openInfo.ChartJobRef}); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	jobs.workers <- struct{}{}
	jobs.workers <- struct{}{}
	if _, err := jobs.GraphPage(ctx, ChartGraphPageRequest{ChartJobRef: openInfo.ChartJobRef}); !errors.Is(err, model.ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable backpressure, got %v", err)
	}
	<-jobs.workers
	<-jobs.workers

	// Mutating workbook invalidates active job handle with ErrConflict.
	must[WriteRangeResult](t)(w.WriteRange(ctx, WriteRangeRequest{
		ID: doc.ID, Version: saved.Version, Range: "F2", Values: [][]string{{"9"}},
	}))
	if _, err := jobs.GraphPage(ctx, ChartGraphPageRequest{ChartJobRef: openInfo.ChartJobRef}); !errors.Is(err, model.ErrConflict) {
		t.Fatalf("stale handle accepted: %v", err)
	}
	if err := jobs.Release(dirtyInfo.ChartJobRef); err != nil {
		t.Fatal(err)
	}
	if reflect.DeepEqual(len(jobs.jobs), 1) {
		t.Fatal("expected zero retained jobs")
	}
}
