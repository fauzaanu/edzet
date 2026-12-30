package spreadsheets

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"math"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"edzet/internal/spreadsheets/graphlayout"
)

func graphCloseTo(a, b float64) bool {
	return math.Abs(a-b) <= 1e-9*max(1, math.Abs(a), math.Abs(b))
}

type graphRefFixture struct {
	Nodes []struct {
		ID    string `json:"id"`
		Label string `json:"label"`
		Ref   string `json:"ref"`
	} `json:"nodes"`
	Edges []struct {
		Source string  `json:"source"`
		Target string  `json:"target"`
		Weight float64 `json:"weight"`
		Ref    string  `json:"ref"`
	} `json:"edges"`
	Difference     map[string]float64 `json:"difference"`
	Heights        map[string]float64 `json:"heights"`
	EndpointCounts map[string]float64 `json:"endpointCounts"`
}

func loadGraphReference(t *testing.T) (graphRefFixture, *Workbook) {
	t.Helper()
	raw, err := os.ReadFile("testdata/graph_reference.json")
	if err != nil {
		t.Fatal(err)
	}
	var fx graphRefFixture
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatal(err)
	}
	wb := NewWorkbook("Transfers", true)
	s := wb.Sheets[0]
	s.Cells["A1"] = "ID"
	s.Cells["B1"] = "Label"
	for i, n := range fx.Nodes {
		row := strconv.Itoa(i + 2)
		s.Cells["A"+row] = n.ID
		s.Cells["B"+row] = n.Label
	}
	s.Cells["D1"] = "Source"
	s.Cells["E1"] = "Target"
	s.Cells["F1"] = "Weight"
	for i, e := range fx.Edges {
		row := strconv.Itoa(i + 2)
		s.Cells["D"+row] = e.Source
		s.Cells["E"+row] = e.Target
		if i == 0 {
			// Verify formula evaluation in edge weight.
			s.Cells["F"+row] = "=6*2"
		} else {
			s.Cells["F"+row] = strconv.FormatFloat(e.Weight, 'g', -1, 64)
		}
	}
	return fx, wb
}

func TestGraphReferenceFixture(t *testing.T) {
	t.Parallel()
	fx, wb := loadGraphReference(t)
	s := wb.Sheets[0]

	sankeyChart := Chart{
		Schema: ChartSchema,
		ID:     "transfer-sankey",
		Type:   "sankey",
		Range:  "D1:F6",
		Title:  "Cargo transfer",
		Graph: &GraphOptions{
			Source:    "D",
			Target:    "E",
			Weight:    "F",
			NodeRange: "A1:B5",
			NodeID:    "A",
			NodeLabel: "B",
		},
	}
	p, err := PreviewChart(wb, s, sankeyChart)
	if err != nil {
		t.Fatal(err)
	}
	if p.Graph == nil || p.Graph.Kind != "sankey" || p.Graph.NodeCount != 4 || p.Graph.EdgeCount != 5 || !graphCloseTo(p.Graph.TotalWeight, 21) || p.Graph.ImbalancedCount != 1 || p.Graph.IsolatedCount != 0 || p.Graph.StageCount != 3 {
		t.Fatalf("unexpected sankey summary: %+v", p.Graph)
	}
	if !p.Header || p.Rows != 5 || p.Included != 5 {
		t.Fatalf("unexpected preview counts: header=%v rows=%d included=%d", p.Header, p.Rows, p.Included)
	}
	// Verify ProfileOnly drops raw labels and internal scene while retaining GraphSummary.
	profRaw, err := json.Marshal(p.ProfileOnly())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(profRaw), "ބަނދަރު") || strings.Contains(string(profRaw), "Depot") {
		t.Fatalf("profile leaked raw node labels: %s", profRaw)
	}

	page, err := p.GraphPage(t.Context(), 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	if page.NextOffset != nil || len(page.FlowNodes) != 4 || len(page.FlowLinks) != 5 {
		t.Fatalf("unexpected flow page: %+v", page)
	}
	for _, b := range page.FlowNodes {
		if !graphCloseTo(b.Difference, fx.Difference[b.ID]) || b.Imbalanced != (b.ID == "hub") || !graphCloseTo(b.Span.End-b.Span.Start, fx.Heights[b.ID]) {
			t.Fatalf("block mismatch for %s: %+v", b.ID, b)
		}
	}
	zeroFound := false
	parallelCount := 0
	for _, link := range page.FlowLinks {
		if !graphCloseTo(link.From.End-link.From.Start, link.Weight/12) || !graphCloseTo(link.To.End-link.To.Start, link.Weight/12) {
			t.Fatalf("ribbon thickness mismatch: %+v", link)
		}
		if link.Weight == 0 {
			zeroFound = true
		}
		if link.Source == "hub" && link.Target == "east" {
			parallelCount++
		}
	}
	if !zeroFound || parallelCount != 2 {
		t.Fatalf("zeroFound=%v parallelCount=%d", zeroFound, parallelCount)
	}

	// Chord on the same hand-calculated fixture.
	chordChart := sankeyChart
	chordChart.ID = "transfer-chord"
	chordChart.Type = "chord"
	chordChart.Graph = sankeyChart.Graph.Clone()
	chordChart.Graph.Directed = true
	cp, err := PreviewChart(wb, s, chordChart)
	if err != nil {
		t.Fatal(err)
	}
	cpage, err := cp.GraphPage(t.Context(), 2, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, sec := range cpage.ChordSectors {
		wantSpan := (2*math.Pi - 0.12) * fx.EndpointCounts[sec.ID] / 42
		if !graphCloseTo(sec.Arc.End-sec.Arc.Start, wantSpan) {
			t.Fatalf("chord sector %s arc %.6f != %.6f", sec.ID, sec.Arc.End-sec.Arc.Start, wantSpan)
		}
	}

	// Check SVG exposes Thaana label, 3-unit imbalance callout, and warning banner.
	svg, err := ChartSVG(sankeyChart, p)
	if err != nil {
		t.Fatal(err)
	}
	if err := xml.Unmarshal(svg, new(struct{})); err != nil {
		t.Fatal(err)
	}
	svgStr := string(svg)
	for _, want := range []string{"ބަނދަރު", "Δ +3", "imbalanced", "no synthetic balancing links", `unicode-bidi="plaintext"`, `unicode-bidi="isolate"`} {
		if !strings.Contains(svgStr, want) {
			t.Fatalf("sankey SVG missing %q", want)
		}
	}
}

func TestGraphNetworkModesAndIsolatedNodes(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("Net", false)
	s := wb.Sheets[0]
	nodesSheet, err := wb.AddSheet("Nodes", true, -1)
	if err != nil {
		t.Fatal(err)
	}
	nodesSheet.Cells = map[string]string{
		"A1": "ID", "B1": "Name",
		"A2": "alpha", "B2": "Alpha <1>",
		"A3": "beta", "B3": "މާލެ",
		"A4": "gamma", "B4": "Gamma",
		"A5": "solo", "B5": "Isolated & Alone",
	}
	s.Cells = map[string]string{
		"A1": "Src", "B1": "Dst", "C1": "Weight",
		"A2": "alpha", "B2": "beta", "C2": "4",
		"A3": "beta", "B3": "gamma", "C3": "=C2+2",
		"A4": "gamma", "B4": "alpha", "C4": "0",
	}
	base := Chart{
		Schema: ChartSchema,
		ID:     "net-1",
		Type:   "network",
		Range:  "A1:C4",
		Graph: &GraphOptions{
			Source:     "A",
			Target:     "B",
			Weight:     "C",
			NodeRange:  "A1:B5",
			NodeSheet:  "Nodes",
			NodeID:     "A",
			NodeLabel:  "B",
			Layout:     "force",
			Seed:       17,
			Iterations: 50,
			Directed:   true,
		},
	}
	p1, err := PreviewChart(wb, s, base)
	if err != nil {
		t.Fatal(err)
	}
	p2, err := PreviewChart(wb, s, base)
	if err != nil {
		t.Fatal(err)
	}
	if p1.Graph.NodeCount != 4 || p1.Graph.EdgeCount != 3 || p1.Graph.IsolatedCount != 1 || p1.Graph.Layout != "force" || p1.Graph.Seed != 17 || p1.Graph.Iterations != 50 || !p1.Graph.Directed || p1.Graph.NodeSheet != "Nodes" {
		t.Fatalf("unexpected network summary: %+v", p1.Graph)
	}
	if !reflect.DeepEqual(p1.graph.network, p2.graph.network) || p1.Fingerprint != p2.Fingerprint {
		t.Fatal("seeded network layout was not deterministic")
	}

	// Different seed changes positions.
	diffSeed := base
	diffSeed.Graph = base.Graph.Clone()
	diffSeed.Graph.Seed = 99
	pDiff, err := PreviewChart(wb, s, diffSeed)
	if err != nil {
		t.Fatal(err)
	}
	if reflect.DeepEqual(p1.graph.network.Nodes, pDiff.graph.network.Nodes) {
		t.Fatal("different seed produced identical positions")
	}

	// Changing a node label in NodeSheet invalidates Fingerprint.
	nodesSheet.Cells["B5"] = "Still Alone"
	pMut, err := PreviewChart(wb, s, base)
	if err != nil {
		t.Fatal(err)
	}
	if pMut.Fingerprint == p1.Fingerprint {
		t.Fatal("node sheet edit did not invalidate fingerprint")
	}

	// Unweighted network assigns weight = 1 explicitly.
	unweighted := base
	unweighted.Range = "A1:B4"
	unweighted.Graph = &GraphOptions{Source: "A", Target: "B", NodeRange: "A1:B5", NodeSheet: "Nodes", NodeID: "A", NodeLabel: "B"}
	pu, err := PreviewChart(wb, s, unweighted)
	if err != nil {
		t.Fatal(err)
	}
	if pu.Graph.TotalWeight != 3 || pu.Graph.Iterations != 64 || pu.Graph.Layout != "force" {
		t.Fatalf("unexpected unweighted summary: %+v", pu.Graph)
	}
	for _, e := range pu.graph.network.Edges {
		if e.Weight != 1 {
			t.Fatalf("expected weight 1, got %v", e.Weight)
		}
	}

	// Radial and packed modes.
	for _, mode := range []string{"radial", "packed"} {
		mc := base
		mc.Graph = base.Graph.Clone()
		mc.Graph.Layout = mode
		mc.Graph.Iterations = 0
		pm, err := PreviewChart(wb, s, mc)
		if err != nil {
			t.Fatalf("%s: %v", mode, err)
		}
		if pm.Graph.Layout != mode || pm.Graph.Iterations != 0 {
			t.Fatalf("%s summary: %+v", mode, pm.Graph)
		}
		svg, err := ChartSVG(mc, pm)
		if err != nil {
			t.Fatalf("%s svg: %v", mode, err)
		}
		if err := xml.Unmarshal(svg, new(struct{})); err != nil {
			t.Fatalf("%s xml: %v", mode, err)
		}
	}

	// Isolated-only network (0 edges, explicit nodes).
	s.Cells["A5"] = ""
	isoChart := Chart{
		Schema:  ChartSchema,
		ID:      "iso-only",
		Type:    "network",
		Range:   "A1:B1",
		Headers: "first",
		Graph:   &GraphOptions{Source: "A", Target: "B", NodeRange: "A1:B5", NodeSheet: "Nodes", NodeID: "A", NodeLabel: "B"},
	}
	pIso, err := PreviewChart(wb, s, isoChart)
	if err != nil {
		t.Fatal(err)
	}
	if pIso.Graph.NodeCount != 4 || pIso.Graph.EdgeCount != 0 || pIso.Graph.IsolatedCount != 4 {
		t.Fatalf("isolated-only summary: %+v", pIso.Graph)
	}
	if svg, err := ChartSVG(isoChart, pIso); err != nil || !strings.Contains(string(svg), "isolated") {
		t.Fatalf("isolated-only SVG: %v", err)
	}

	// Dangling node ID rejected with exact edge ref.
	s.Cells["B4"] = "ghost"
	if _, err := PreviewChart(wb, s, base); err == nil || !strings.Contains(err.Error(), "ghost") || !strings.Contains(err.Error(), "A4") {
		t.Fatalf("expected dangling node error with ref A4, got: %v", err)
	}
	s.Cells["B4"] = "alpha"

	// Duplicate node ID rejected.
	nodesSheet.Cells["A5"] = "alpha"
	if _, err := PreviewChart(wb, s, base); err == nil || !strings.Contains(err.Error(), "duplicate node") {
		t.Fatalf("expected duplicate node error, got: %v", err)
	}
}

func TestGraphSankeyCycleAndExclusions(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("Flow", false)
	s := wb.Sheets[0]
	s.Cells = map[string]string{
		"A1": "From", "B1": "To", "C1": "Amt",
		"A2": "a", "B2": "b", "C2": "10",
		"A3": "b", "B3": "c", "C3": "5",
		"A4": "c", "B4": "a", "C4": "0", // zero-weight cycle still rejected!
	}
	c := Chart{
		Schema: ChartSchema,
		ID:     "sankey-cycle",
		Type:   "sankey",
		Range:  "A1:C4",
		Graph:  &GraphOptions{Source: "A", Target: "B", Weight: "C"},
	}
	if _, err := PreviewChart(wb, s, c); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("expected cycle error, got: %v", err)
	}

	// Replace cycle with valid row + blank/error/text exclusions + negative weight check.
	s.Cells["A4"] = "b"
	s.Cells["B4"] = "d"
	s.Cells["C4"] = "0"
	s.Cells["A5"] = "x"
	s.Cells["B5"] = "y"
	s.Cells["C5"] = "=1/0"
	s.Cells["A6"] = "p"
	s.Cells["B6"] = "q"
	s.Cells["C6"] = "text"
	s.Cells["A7"] = ""
	s.Cells["B7"] = "z"
	s.Cells["C7"] = "3"
	c.Range = "A1:C7"
	p, err := PreviewChart(wb, s, c)
	if err != nil {
		t.Fatal(err)
	}
	if p.Graph.EdgeCount != 3 || p.Excluded["error"] != 1 || p.Excluded["text"] != 1 || p.Excluded["blank"] != 1 || len(p.Diagnostics) != 3 {
		t.Fatalf("unexpected exclusions: graph=%+v excluded=%+v diag=%+v", p.Graph, p.Excluded, p.Diagnostics)
	}

	// Negative weight fails with exact cell ref.
	s.Cells["C3"] = "-2"
	if _, err := PreviewChart(wb, s, c); err == nil || !strings.Contains(err.Error(), "C3") {
		t.Fatalf("expected negative weight error at C3, got: %v", err)
	}
}

func TestGraphAlluvialMultiStage(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("Cohort", true)
	s := wb.Sheets[0]
	s.Cells = map[string]string{
		"A1": "Region", "B1": "Plan", "C1": "Status", "D1": "Users",
		"A2": "North", "B2": "North", "C2": "Active", "D2": "40", // repeated name across different stages
		"A3": "North", "B3": "Pro", "C3": "Churned", "D3": "15",
		"A4": "މާލެ", "B4": "Pro", "C4": "Active", "D4": "25",
		"A5": "South", "B5": "", "C5": "Active", "D5": "10", // incomplete stage row excluded
		"A6": "South", "B6": "Basic", "C6": "Active", "D6": "=1/0", // error weight excluded
	}
	c := Chart{
		Schema: ChartSchema,
		ID:     "cohort",
		Type:   "alluvial",
		Range:  "A1:D6",
		Title:  "Cohort flow",
		Graph:  &GraphOptions{Stages: []string{"A", "B", "C"}, Weight: "D"},
	}
	p, err := PreviewChart(wb, s, c)
	if err != nil {
		t.Fatal(err)
	}
	// 3 valid rows -> 3 * 2 = 6 transitions; total path weight = 40+15+25 = 80.
	// Stage 0: North, މާލެ (2); Stage 1: North, Pro (2); Stage 2: Active, Churned (2) -> 6 nodes!
	if p.Graph.Kind != "alluvial" || p.Graph.NodeCount != 6 || p.Graph.EdgeCount != 6 || p.Graph.StageCount != 3 || !graphCloseTo(p.Graph.TotalWeight, 80) {
		t.Fatalf("unexpected alluvial summary: %+v", p.Graph)
	}
	if p.Excluded["blank"] != 1 || p.Excluded["error"] != 1 {
		t.Fatalf("unexpected alluvial exclusions: %+v", p.Excluded)
	}
	page, err := p.GraphPage(t.Context(), 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(page.StageNames, []string{"Region", "Plan", "Status"}) {
		t.Fatalf("stage names: %+v", page.StageNames)
	}
	foundStage0North, foundStage1North := false, false
	for _, n := range page.FlowNodes {
		if n.ID == "00:North" && n.Ref == "A2" {
			foundStage0North = true
		}
		if n.ID == "01:North" && n.Ref == "B2" {
			foundStage1North = true
		}
	}
	if !foundStage0North || !foundStage1North {
		t.Fatalf("repeated stage names collided or lost refs: %+v", page.FlowNodes)
	}
	svg, err := ChartSVG(c, p)
	if err != nil {
		t.Fatal(err)
	}
	if err := xml.Unmarshal(svg, new(struct{})); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(svg), "މާލެ") || !strings.Contains(string(svg), "Region") {
		t.Fatal("alluvial SVG missing stage header or Thaana label")
	}
}

func TestGraphChordAsymmetricAndSelfLoops(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("Trade", false)
	s := wb.Sheets[0]
	s.Cells = map[string]string{
		"A1": "From", "B1": "To", "C1": "Value",
		"A2": "A", "B2": "B", "C2": "10",
		"A3": "B", "B3": "A", "C3": "2",
		"A4": "A", "B4": "A", "C4": "4", // self-loop!
	}
	directedChart := Chart{
		Schema: ChartSchema,
		ID:     "chord-dir",
		Type:   "chord",
		Range:  "A1:C4",
		Graph:  &GraphOptions{Source: "A", Target: "B", Weight: "C", Directed: true},
	}
	undirectedChart := directedChart
	undirectedChart.ID = "chord-undir"
	undirectedChart.Graph = directedChart.Graph.Clone()
	undirectedChart.Graph.Directed = false

	pd, err := PreviewChart(wb, s, directedChart)
	if err != nil {
		t.Fatal(err)
	}
	pu, err := PreviewChart(wb, s, undirectedChart)
	if err != nil {
		t.Fatal(err)
	}
	if !pd.Graph.Directed || pu.Graph.Directed || pd.Graph.TotalWeight != 16 || pu.Graph.TotalWeight != 16 {
		t.Fatalf("chord summary mismatch: dir=%+v undir=%+v", pd.Graph, pu.Graph)
	}
	// Self-loop on A contributes twice to degree: A->B (1), B->A (1), A->A (2) = degree 4.
	if pd.graph.chord.Nodes[0].ID != "A" || pd.graph.chord.Nodes[0].Degree != 4 {
		t.Fatalf("unexpected degree for A: %+v", pd.graph.chord.Nodes[0])
	}
	// Directed and undirected ribbon angular placements differ while weights remain independently inspectable.
	if reflect.DeepEqual(pd.graph.chord.Links, pu.graph.chord.Links) {
		t.Fatal("directed and undirected chord ribbon layouts should differ")
	}
	for _, tc := range []struct {
		c Chart
		p *ChartPreview
	}{{directedChart, pd}, {undirectedChart, pu}} {
		svg, err := ChartSVG(tc.c, tc.p)
		if err != nil {
			t.Fatal(err)
		}
		if err := xml.Unmarshal(svg, new(struct{})); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(svg), "NaN") || strings.Contains(string(svg), "Inf") {
			t.Fatal("nonfinite chord SVG coordinates")
		}
	}
}

func TestGraphValidationCloneAndXLSXLoss(t *testing.T) {
	t.Parallel()
	validNet := Chart{
		Schema: ChartSchema,
		ID:     "g1",
		Type:   "network",
		Range:  "A1:C5",
		Graph: &GraphOptions{
			Source: "A", Target: "B", Weight: "C",
			NodeRange: "E1:F5", NodeID: "E", NodeLabel: "F",
			Layout: "force", Seed: 7, Iterations: 20, Directed: true,
		},
	}
	if err := ValidateChart(validNet); err != nil {
		t.Fatal(err)
	}
	badCases := []func(*Chart){
		func(c *Chart) { c.Graph = nil },
		func(c *Chart) { c.Type = "column" },
		func(c *Chart) { c.Orientation = "rows" },
		func(c *Chart) { c.Graph.Source = "a" },
		func(c *Chart) { c.Graph.Source = "D" },
		func(c *Chart) { c.Graph.Target = "A" },
		func(c *Chart) { c.Graph.Weight = "B" },
		func(c *Chart) { c.Graph.Stages = []string{"A", "B"} },
		func(c *Chart) { c.Graph.Layout = "grid" },
		func(c *Chart) { c.Graph.Layout = "radial"; c.Graph.Iterations = 10 },
		func(c *Chart) { c.Graph.Layout = "packed"; c.Graph.Iterations = 1 },
		func(c *Chart) { c.Graph.Iterations = graphlayout.MaxIterations + 1 },
		func(c *Chart) { c.Graph.Iterations = -1 },
		func(c *Chart) { c.Graph.Seed = math.MaxUint32 + 1 },
		func(c *Chart) { c.Graph.NodeRange = ""; c.Graph.NodeID = "E" },
		func(c *Chart) { c.Graph.NodeRange = "E1:E5,G1:G5" },
		func(c *Chart) { c.Graph.NodeRange = "bad" },
		func(c *Chart) { c.Graph.NodeSheet = "bad/name" },
		func(c *Chart) { c.Graph.NodeID = "G" },
		func(c *Chart) { c.Graph.NodeLabel = "E" },
		func(c *Chart) { c.Type = "sankey"; c.Graph.Weight = ""; c.Graph.Layout = ""; c.Graph.Iterations = 0; c.Graph.Seed = 0; c.Graph.Directed = false },
		func(c *Chart) { c.Type = "sankey"; c.Graph.Layout = ""; c.Graph.Iterations = 0; c.Graph.Seed = 0; c.Graph.Directed = true },
		func(c *Chart) { c.Type = "chord"; c.Graph.Weight = ""; c.Graph.Layout = ""; c.Graph.Iterations = 0; c.Graph.Seed = 0 },
		func(c *Chart) { c.Type = "chord"; c.Graph.Layout = "radial"; c.Graph.Iterations = 0 },
		func(c *Chart) { c.Type = "alluvial"; c.Graph = &GraphOptions{Stages: []string{"A"}, Weight: "B"} },
		func(c *Chart) { c.Type = "alluvial"; c.Graph = &GraphOptions{Stages: []string{"A", "A"}, Weight: "C"} },
		func(c *Chart) { c.Type = "alluvial"; c.Graph = &GraphOptions{Stages: []string{"A", "B"}, Weight: "B"} },
		func(c *Chart) { c.Type = "alluvial"; c.Graph = &GraphOptions{Stages: []string{"A", "B"}, Weight: "C", Directed: true} },
		func(c *Chart) { c.Type = "alluvial"; c.Graph = &GraphOptions{Stages: []string{"A", "B"}, Weight: "C", NodeRange: "E1:F5"} },
		func(c *Chart) { c.Extra = map[string]any{"graph": true} },
	}
	for i, edit := range badCases {
		c := validNet
		c.Graph = validNet.Graph.Clone()
		edit(&c)
		if err := ValidateChart(c); err == nil {
			t.Fatalf("case %d unexpectedly passed validation: %+v (%+v)", i, c, c.Graph)
		}
	}

	// Workbook Clone isolation, YAML/JSON roundtrip, #REF! repairable card, and XLSX loss report.
	wb := NewWorkbook("Graphs", false)
	s := wb.Sheets[0]
	s.Cells = map[string]string{
		"A1": "S", "B1": "T", "C1": "W",
		"A2": "u", "B2": "v", "C2": "5",
	}
	s.Charts = []Chart{
		{Schema: ChartSchema, ID: "n", Type: "network", Range: "A1:C2", Graph: &GraphOptions{Source: "A", Target: "B", Weight: "C"}},
		{Schema: ChartSchema, ID: "s", Type: "sankey", Range: "A1:C2", Graph: &GraphOptions{Source: "A", Target: "B", Weight: "C"}},
		{Schema: ChartSchema, ID: "a", Type: "alluvial", Range: "A1:C2", Graph: &GraphOptions{Stages: []string{"A", "B"}, Weight: "C"}},
		{Schema: ChartSchema, ID: "c", Type: "chord", Range: "A1:C2", Graph: &GraphOptions{Source: "A", Target: "B", Weight: "C"}},
	}
	clone := wb.Clone()
	clone.Sheets[0].Charts[2].Graph.Stages[0] = "Z"
	if s.Charts[2].Graph.Stages[0] != "A" {
		t.Fatal("Workbook.Clone leaked Graph.Stages")
	}
	stored, err := Stored(wb)
	if err != nil {
		t.Fatal(err)
	}
	reloaded := FromStored(stored)
	if !reflect.DeepEqual(reloaded.Sheets[0].Charts, s.Charts) {
		t.Fatalf("stored roundtrip mismatch: %+v vs %+v", reloaded.Sheets[0].Charts, s.Charts)
	}
	// Repairable #REF! card validates in wb.Validate().
	broken := wb.Clone()
	broken.Sheets[0].Charts[0].Range = "#REF!"
	broken.Sheets[0].Charts[2].Range = "#REF!"
	if err := broken.Validate(); err != nil {
		t.Fatalf("#REF! graph card failed wb.Validate: %v", err)
	}

	// XLSX export omits all 4 graph charts with machine-readable loss reports.
	var xlsxBuf bytes.Buffer
	report, err := WriteXLSXWithReport(&xlsxBuf, wb)
	if err != nil {
		t.Fatal(err)
	}
	if report.Charts != 0 || len(report.Losses) != 4 {
		t.Fatalf("unexpected XLSX report: %+v", report)
	}
	for _, loss := range report.Losses {
		if loss.Code != "graph_chart" {
			t.Fatalf("unexpected loss code: %+v", loss)
		}
	}
	roundTrip, err := ReadXLSX(xlsxBuf.Bytes())
	if err != nil || roundTrip.Sheets[0].Cells["A2"] != "u" || roundTrip.Sheets[0].Cells["C2"] != "5" {
		t.Fatalf("XLSX did not retain source cells: %v", err)
	}

	// Stale graph options rejected on ChartSVG.
	p, err := PreviewChart(wb, s, s.Charts[0])
	if err != nil {
		t.Fatal(err)
	}
	mutated := s.Charts[0]
	mutated.Graph = mutated.Graph.Clone()
	mutated.Graph.Seed = 42
	if _, err := ChartSVG(mutated, p); err == nil {
		t.Fatal("ChartSVG accepted mutated graph options")
	}
}

func TestGraphSVGHostileEscaping(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("XSS", true)
	s := wb.Sheets[0]
	s.Cells = map[string]string{
		"A1": "ID", "B1": "Label", "D1": "S", "E1": "T", "F1": "W",
		"A2": `n<1>"&`, "B2": `<script>alert(1)</script> ބަނދަރު`,
		"A3": "n2", "B3": "Safe & Sound",
		"D2": `n<1>"&`, "E2": "n2", "F2": "7",
	}
	for _, kind := range []string{"network", "sankey", "chord"} {
		c := Chart{
			Schema: ChartSchema,
			ID:     "xss-" + kind,
			Type:   kind,
			Range:  "D1:F2",
			Title:  `<img src=x onerror=1> & Title`,
			Graph:  &GraphOptions{Source: "D", Target: "E", Weight: "F", NodeRange: "A1:B3", NodeID: "A", NodeLabel: "B"},
		}
		p, err := PreviewChart(wb, s, c)
		if err != nil {
			t.Fatalf("%s preview: %v", kind, err)
		}
		svg, err := ChartSVG(c, p)
		if err != nil {
			t.Fatalf("%s svg: %v", kind, err)
		}
		if err := xml.Unmarshal(svg, new(struct{})); err != nil {
			t.Fatalf("%s invalid xml: %v", kind, err)
		}
		out := string(svg)
		if strings.Contains(out, "<script>") || strings.Contains(out, "<img ") {
			t.Fatalf("%s unescaped HTML in SVG", kind)
		}
		if !strings.Contains(out, "&lt;script&gt;") || !strings.Contains(out, "ބަނދަރު") {
			t.Fatalf("%s missing escaped script or Thaana label", kind)
		}
	}
}

func largeGraphWorkbook() (*Workbook, Chart) {
	wb := NewWorkbook("Large", false)
	s := wb.Sheets[0]
	half := graphlayout.MaxNodes / 2
	s.Cells["A1"] = "ID"
	s.Cells["B1"] = "Label"
	for i := range graphlayout.MaxNodes {
		row := strconv.Itoa(i + 2)
		s.Cells["A"+row] = fmt.Sprintf("n%03d", i)
		s.Cells["B"+row] = fmt.Sprintf("Node %03d · މާލެ", i)
	}
	s.Cells["D1"] = "Source"
	s.Cells["E1"] = "Target"
	s.Cells["F1"] = "Weight"
	for i := range graphlayout.MaxEdges {
		row := strconv.Itoa(i + 2)
		s.Cells["D"+row] = fmt.Sprintf("n%03d", i%half)
		s.Cells["E"+row] = fmt.Sprintf("n%03d", half+(i+i/half)%half)
		s.Cells["F"+row] = strconv.Itoa(i%7 + 1)
	}
	c := Chart{
		Schema: ChartSchema,
		ID:     "large",
		Type:   "network",
		Range:  fmt.Sprintf("D1:F%d", graphlayout.MaxEdges+1),
		Graph: &GraphOptions{
			Source:    "D",
			Target:    "E",
			Weight:    "F",
			NodeRange: fmt.Sprintf("A1:B%d", graphlayout.MaxNodes+1),
			NodeID:    "A",
			NodeLabel: "B",
			Layout:    "radial",
			Seed:      11,
		},
	}
	return wb, c
}

func largeAlluvialWorkbook() (*Workbook, Chart) {
	wb := NewWorkbook("AlluvialLarge", false)
	s := wb.Sheets[0]
	for col, name := range []string{"S1", "S2", "S3", "S4", "S5", "W"} {
		s.Cells[ColumnName(col)+"1"] = name
	}
	for i := range 1024 {
		row := strconv.Itoa(i + 2)
		for st := range 5 {
			s.Cells[ColumnName(st)+row] = fmt.Sprintf("c%02d", (i+st)%96)
		}
		s.Cells["F"+row] = "1"
	}
	c := Chart{
		Schema: ChartSchema,
		ID:     "alluvial-large",
		Type:   "alluvial",
		Range:  "A1:F1025",
		Graph:  &GraphOptions{Stages: []string{"A", "B", "C", "D", "E"}, Weight: "F"},
	}
	return wb, c
}

func TestGraphLargeBytePagedScene(t *testing.T) {
	t.Parallel()
	const bridgeCap = 224 << 10 // app.maxChartResponse
	wb, base := largeGraphWorkbook()
	s := wb.Sheets[0]

	for _, kind := range []string{"network", "sankey", "chord"} {
		t.Run(kind, func(t *testing.T) {
			c := base
			c.Type = kind
			c.Graph = base.Graph.Clone()
			if kind != "network" {
				c.Graph.Layout = ""
				c.Graph.Seed = 0
			}
			p, err := PreviewChart(wb, s, c)
			if err != nil {
				t.Fatal(err)
			}
			if p.CacheBytes() < 500_000 {
				t.Fatalf("CacheBytes underestimated large graph: %d", p.CacheBytes())
			}
			profBytes, err := json.Marshal(p.ProfileOnly())
			if err != nil || len(profBytes) > bridgeCap {
				t.Fatalf("ProfileOnly too large: %d (%v)", len(profBytes), err)
			}

			var (
				gotNetNodes   []graphlayout.Position
				gotNetEdges   []graphlayout.Curve
				gotFlowNodes  []graphlayout.Block
				gotFlowLinks  []graphlayout.Ribbon
				gotChordNodes []graphlayout.Sector
				gotChordLinks []graphlayout.Ribbon
			)
			pages := 0
			offset := 0
			for {
				page, err := p.GraphPage(t.Context(), pages, offset)
				if err != nil {
					t.Fatal(err)
				}
				raw, err := json.Marshal(page)
				if err != nil {
					t.Fatal(err)
				}
				if len(raw) > MaxGraphPageBytes || len(raw) > bridgeCap {
					t.Fatalf("page %d exceeded budget: %d > %d", pages, len(raw), MaxGraphPageBytes)
				}
				if page.Sequence != pages || page.Offset != offset || page.TotalItems != graphlayout.MaxNodes+graphlayout.MaxEdges {
					t.Fatalf("bad page envelope: seq=%d off=%d total=%d", page.Sequence, page.Offset, page.TotalItems)
				}
				gotNetNodes = append(gotNetNodes, page.NetworkNodes...)
				gotNetEdges = append(gotNetEdges, page.NetworkEdges...)
				gotFlowNodes = append(gotFlowNodes, page.FlowNodes...)
				gotFlowLinks = append(gotFlowLinks, page.FlowLinks...)
				gotChordNodes = append(gotChordNodes, page.ChordSectors...)
				gotChordLinks = append(gotChordLinks, page.ChordRibbons...)
				pages++
				if page.NextOffset == nil {
					break
				}
				if *page.NextOffset <= offset {
					t.Fatalf("paging did not advance: %d -> %d", offset, *page.NextOffset)
				}
				offset = *page.NextOffset
			}
			if pages < 2 {
				t.Fatalf("expected multi-page transfer for 512/4096 graph, got %d page", pages)
			}
			switch kind {
			case "network":
				if !reflect.DeepEqual(gotNetNodes, p.graph.network.Nodes) || !reflect.DeepEqual(gotNetEdges, p.graph.network.Edges) {
					t.Fatal("network reassembly mismatch")
				}
				gotNetNodes[0].Label = "mutated"
				if p.graph.network.Nodes[0].Label == "mutated" {
					t.Fatal("GraphPage mutated cached preview")
				}
			case "sankey":
				if !reflect.DeepEqual(gotFlowNodes, p.graph.flow.Nodes) || !reflect.DeepEqual(gotFlowLinks, p.graph.flow.Links) {
					t.Fatal("sankey reassembly mismatch")
				}
			case "chord":
				if !reflect.DeepEqual(gotChordNodes, p.graph.chord.Nodes) || !reflect.DeepEqual(gotChordLinks, p.graph.chord.Links) {
					t.Fatal("chord reassembly mismatch")
				}
			}

			// Invalid paging args & cancellation.
			if _, err := p.GraphPage(t.Context(), -1, 0); err == nil {
				t.Fatal("accepted negative sequence")
			}
			if _, err := p.GraphPage(t.Context(), 0, -1); err == nil {
				t.Fatal("accepted negative offset")
			}
			if _, err := p.GraphPage(t.Context(), 0, graphlayout.MaxNodes+graphlayout.MaxEdges+1); err == nil {
				t.Fatal("accepted out-of-range offset")
			}
			cctx, cancel := context.WithCancel(t.Context())
			cancel()
			if _, err := p.GraphPage(cctx, 0, 0); !errors.Is(err, context.Canceled) {
				t.Fatalf("expected context.Canceled, got %v", err)
			}
		})
	}

	// Alluvial 1,024 5-stage rows (= 4,096 transitions, 480 stage nodes).
	t.Run("alluvial-1024x5", func(t *testing.T) {
		awb, ac := largeAlluvialWorkbook()
		p, err := PreviewChart(awb, awb.Sheets[0], ac)
		if err != nil {
			t.Fatal(err)
		}
		if p.Graph.EdgeCount != 4096 || p.Graph.NodeCount != 480 {
			t.Fatalf("unexpected alluvial large counts: %+v", p.Graph)
		}
		var nodes []graphlayout.Block
		var links []graphlayout.Ribbon
		offset, pages := 0, 0
		for {
			page, err := p.GraphPage(t.Context(), pages, offset)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(page)
			if err != nil || len(raw) > bridgeCap {
				t.Fatalf("alluvial page %d size %d: %v", pages, len(raw), err)
			}
			nodes = append(nodes, page.FlowNodes...)
			links = append(links, page.FlowLinks...)
			pages++
			if page.NextOffset == nil {
				break
			}
			offset = *page.NextOffset
		}
		if pages < 2 || !reflect.DeepEqual(nodes, p.graph.flow.Nodes) || !reflect.DeepEqual(links, p.graph.flow.Links) {
			t.Fatalf("alluvial reassembly mismatch (pages=%d)", pages)
		}
	})
}

func BenchmarkGraphPreviewAndPage(b *testing.B) {
	wb, base := largeGraphWorkbook()
	s := wb.Sheets[0]

	for _, tc := range []struct {
		name   string
		kind   string
		layout string
	}{
		{"network-force-512x4096", "network", "force"},
		{"network-radial-512x4096", "network", "radial"},
		{"sankey-512x4096", "sankey", ""},
		{"chord-512x4096", "chord", ""},
	} {
		c := base
		c.Type = tc.kind
		c.Graph = base.Graph.Clone()
		c.Graph.Layout = tc.layout
		if tc.kind != "network" {
			c.Graph.Seed = 0
		}
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			var maxPage int
			var pageCount int
			for b.Loop() {
				p, err := PreviewChartContext(b.Context(), wb, s, c)
				if err != nil {
					b.Fatal(err)
				}
				offset, seq := 0, 0
				for {
					page, err := p.GraphPage(b.Context(), seq, offset)
					if err != nil {
						b.Fatal(err)
					}
					raw, err := json.Marshal(page)
					if err != nil || len(raw) > MaxGraphPageBytes {
						b.Fatalf("page size %d: %v", len(raw), err)
					}
					if len(raw) > maxPage {
						maxPage = len(raw)
					}
					seq++
					if page.NextOffset == nil {
						break
					}
					offset = *page.NextOffset
				}
				pageCount = seq
			}
			b.ReportMetric(float64(maxPage), "max-page-B")
			b.ReportMetric(float64(pageCount), "pages/op")
		})
	}

	awb, ac := largeAlluvialWorkbook()
	b.Run("alluvial-1024x5", func(b *testing.B) {
		b.ReportAllocs()
		var maxPage int
		var pageCount int
		for b.Loop() {
			p, err := PreviewChartContext(b.Context(), awb, awb.Sheets[0], ac)
			if err != nil {
				b.Fatal(err)
			}
			offset, seq := 0, 0
			for {
				page, err := p.GraphPage(b.Context(), seq, offset)
				if err != nil {
					b.Fatal(err)
				}
				raw, err := json.Marshal(page)
				if err != nil || len(raw) > MaxGraphPageBytes {
					b.Fatalf("page size %d: %v", len(raw), err)
				}
				if len(raw) > maxPage {
					maxPage = len(raw)
				}
				seq++
				if page.NextOffset == nil {
					break
				}
				offset = *page.NextOffset
			}
			pageCount = seq
		}
		b.ReportMetric(float64(maxPage), "max-page-B")
		b.ReportMetric(float64(pageCount), "pages/op")
	})
}
