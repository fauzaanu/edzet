package spreadsheets

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func hierarchySampleWorkbook() (*Workbook, *Sheet) {
	wb := NewWorkbook("Org", true)
	s := wb.Sheets[0]
	s.Cells = map[string]string{
		"A1": "ID", "B1": "Parent", "C1": "Value", "D1": "Label",
		"A2": "co", "B2": "", "C2": "", "D2": "ކުންފުނި",
		"A3": "eng", "B3": "co", "C3": "60", "D3": "Engineering",
		"A4": "eng-fe", "B4": "eng", "C4": "25", "D4": "Core",
		"A5": "eng-be", "B5": "eng", "C5": "35", "D5": "Core", // repeated display name
		"A6": "ops", "B6": "co", "C6": "", "D6": "Operations",
		"A7": "ops-a", "B7": "ops", "C7": "30", "D7": "North",
		"A8": "ops-b", "B8": "ops", "C8": "10", "D8": "South",
		"A9": "ops-z", "B9": "ops", "C9": "0", "D9": "ZeroBranch",
	}
	return wb, s
}

func TestHierarchyTreemapAndSunburstGeometry(t *testing.T) {
	t.Parallel()
	wb, s := hierarchySampleWorkbook()
	tmChart := Chart{
		Schema: ChartSchema,
		ID:     "org-tm",
		Type:   "treemap",
		Range:  "A1:D9",
		Title:  "Budget & <Org>",
		Hierarchy: &HierarchyOptions{
			ID:     "A",
			Parent: "B",
			Value:  "C",
			Label:  "D",
			Sort:   "descending",
		},
	}
	p, err := PreviewChart(wb, s, tmChart)
	if err != nil {
		t.Fatalf("treemap preview failed: %v", err)
	}
	if p.Hierarchy == nil || p.Hierarchy.NodeCount != 8 || p.Hierarchy.LeafCount != 5 || p.Hierarchy.RootCount != 1 || p.Hierarchy.MaxDepth != 2 || p.Hierarchy.ZeroCount != 1 {
		t.Fatalf("unexpected treemap summary: %+v", p.Hierarchy)
	}
	if math.Abs(p.Hierarchy.TotalValue-100) > 1e-12 {
		t.Fatalf("expected reconciled total 100, got %g", p.Hierarchy.TotalValue)
	}

	// Verify exact area proportionality, containment in [0,1]x[0,1], and repeated labels kept distinct.
	nodes := p.hierarchy.nodes
	coreCount := 0
	var leafAreaSum float64
	var leaves []HierarchyNode
	for _, n := range nodes {
		if n.Label == "Core" {
			coreCount++
		}
		if n.X < -1e-12 || n.Y < -1e-12 || n.X+n.W > 1+1e-12 || n.Y+n.H > 1+1e-12 {
			t.Fatalf("node %s out of bounds: %+v", n.ID, n)
		}
		area := n.W * n.H
		wantArea := n.Value / p.Hierarchy.TotalValue
		if math.Abs(area-wantArea) > 1e-12 {
			t.Fatalf("node %s area %.15f != share %.15f", n.ID, area, wantArea)
		}
		if n.Leaf {
			leafAreaSum += area
			if n.Value > 0 {
				leaves = append(leaves, n)
			}
		}
	}
	if coreCount != 2 {
		t.Fatalf("expected 2 distinct nodes with repeated display label 'Core', got %d", coreCount)
	}
	if math.Abs(leafAreaSum-1.0) > 1e-12 {
		t.Fatalf("leaf areas sum to %.15f, want 1.0", leafAreaSum)
	}
	// Verify pairwise non-overlap of positive leaves.
	for i := 0; i < len(leaves); i++ {
		for j := i + 1; j < len(leaves); j++ {
			a, b := leaves[i], leaves[j]
			overlapW := min(a.X+a.W, b.X+b.W) - max(a.X, b.X)
			overlapH := min(a.Y+a.H, b.Y+b.H) - max(a.Y, b.Y)
			if overlapW > 1e-12 && overlapH > 1e-12 {
				t.Fatalf("leaves %s and %s overlap by %.6f x %.6f", a.ID, b.ID, overlapW, overlapH)
			}
		}
	}

	// Verify SVG rendering is well-formed XML, escapes HTML, preserves Thaana.
	svg, err := ChartSVG(tmChart, p)
	if err != nil {
		t.Fatalf("treemap SVG failed: %v", err)
	}
	if err := xml.Unmarshal(svg, new(struct{})); err != nil {
		t.Fatalf("malformed treemap SVG: %v", err)
	}
	text := string(svg)
	for _, want := range []string{"Budget &amp; &lt;Org&gt;", "ކުންފުނި", `unicode-bidi="isolate"`} {
		if !strings.Contains(text, want) {
			t.Fatalf("treemap SVG missing %q", want)
		}
	}
	if strings.Contains(text, "NaN") || strings.Contains(text, "Inf") {
		t.Fatal("treemap SVG has nonfinite coordinates")
	}

	// Sunburst variant.
	sbChart := tmChart
	sbChart.ID = "org-sb"
	sbChart.Type = "sunburst"
	sp, err := PreviewChart(wb, s, sbChart)
	if err != nil {
		t.Fatalf("sunburst preview failed: %v", err)
	}
	var leafAngleSum float64
	for _, n := range sp.hierarchy.nodes {
		span := n.EndAngle - n.StartAngle
		wantSpan := 2 * math.Pi * (n.Value / sp.Hierarchy.TotalValue)
		if math.Abs(span-wantSpan) > 1e-12 {
			t.Fatalf("sunburst node %s span %.15f != %.15f", n.ID, span, wantSpan)
		}
		if n.InnerR < 0 || n.OuterR > 1+1e-12 || n.OuterR <= n.InnerR {
			t.Fatalf("sunburst node %s invalid radii [%.4f, %.4f]", n.ID, n.InnerR, n.OuterR)
		}
		if n.Leaf {
			leafAngleSum += span
		}
	}
	if math.Abs(leafAngleSum-2*math.Pi) > 1e-12 {
		t.Fatalf("sunburst leaf angles sum to %.15f, want 2pi", leafAngleSum)
	}
	sbSVG, err := ChartSVG(sbChart, sp)
	if err != nil {
		t.Fatalf("sunburst SVG failed: %v", err)
	}
	if err := xml.Unmarshal(sbSVG, new(struct{})); err != nil {
		t.Fatalf("malformed sunburst SVG: %v", err)
	}
	if !strings.Contains(string(sbSVG), "Sunburst") || strings.Contains(string(sbSVG), "NaN") {
		t.Fatal("invalid sunburst SVG")
	}
}

func TestHierarchyDrillPathStabilityAcrossSorting(t *testing.T) {
	t.Parallel()
	wb, s := hierarchySampleWorkbook()
	pathsBySort := map[string]map[string][]string{}
	for _, sortOrder := range []string{"source", "descending", "ascending"} {
		c := Chart{
			Schema: ChartSchema,
			ID:     "drill-" + sortOrder,
			Type:   "treemap",
			Range:  "A1:D9",
			Hierarchy: &HierarchyOptions{
				ID:     "A",
				Parent: "B",
				Value:  "C",
				Label:  "D",
				Sort:   sortOrder,
				RootID: "eng",
			},
		}
		p, err := PreviewChart(wb, s, c)
		if err != nil {
			t.Fatalf("sort=%s failed: %v", sortOrder, err)
		}
		wantDrill := []string{"co", "eng"}
		if !slices.Equal(p.Hierarchy.DrillPath, wantDrill) {
			t.Fatalf("sort=%s drillPath=%v, want %v", sortOrder, p.Hierarchy.DrillPath, wantDrill)
		}
		if math.Abs(p.Hierarchy.TotalValue-60) > 1e-12 {
			t.Fatalf("sort=%s drilled total=%g, want 60", sortOrder, p.Hierarchy.TotalValue)
		}
		m := map[string][]string{}
		for _, n := range p.hierarchy.nodes {
			m[n.ID] = n.Path
		}
		pathsBySort[sortOrder] = m
	}
	if !reflect.DeepEqual(pathsBySort["source"], pathsBySort["descending"]) ||
		!reflect.DeepEqual(pathsBySort["source"], pathsBySort["ascending"]) {
		t.Fatalf("drill paths mutated across sorts: %+v", pathsBySort)
	}
	// Verify child ordering changed between ascending and descending.
	ascChart := Chart{
		Schema: ChartSchema, ID: "asc", Type: "treemap", Range: "A1:D9",
		Hierarchy: &HierarchyOptions{ID: "A", Parent: "B", Value: "C", Sort: "ascending", RootID: "eng"},
	}
	descChart := ascChart
	descChart.Hierarchy = ascChart.Hierarchy.Clone()
	descChart.Hierarchy.Sort = "descending"
	pa, _ := PreviewChart(wb, s, ascChart)
	pd, _ := PreviewChart(wb, s, descChart)
	if pa.hierarchy.nodes[1].ID != "eng-fe" || pd.hierarchy.nodes[1].ID != "eng-be" {
		t.Fatalf("sort order did not reorder siblings: asc=%s desc=%s", pa.hierarchy.nodes[1].ID, pd.hierarchy.nodes[1].ID)
	}
}

func TestHierarchyPathModeAndParentReconciliation(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("Paths", false)
	s := wb.Sheets[0]
	s.Cells = map[string]string{
		"A1": "Path", "B1": "Sales", "C1": "Label",
		"A2": "World/Asia/Maldives", "B2": "40", "C2": "ދިވެހިރާއްޖެ",
		"A3": "World/Asia/Japan", "B3": "60", "C3": "Japan",
		"A4": "World/Europe/France", "B4": "50", "C4": "France",
		"A5": "World/Asia", "B5": "100", "C5": "Asia Region",
		"A6": "World/BlankLeaf", "B6": "", "C6": "Skipped",
		"A7": "World/ErrLeaf", "B7": "=1/0", "C7": "Error",
		"A8": "World/TextLeaf", "B8": "n/a", "C8": "Text",
	}
	c := Chart{
		Schema: ChartSchema,
		ID:     "path-tm",
		Type:   "treemap",
		Range:  "A1:C8",
		Hierarchy: &HierarchyOptions{
			ID:      "A",
			Value:   "B",
			Label:   "C",
			PathSep: "/",
		},
	}
	p, err := PreviewChart(wb, s, c)
	if err != nil {
		t.Fatalf("path mode failed: %v", err)
	}
	if !p.Hierarchy.PathMode || math.Abs(p.Hierarchy.TotalValue-150) > 1e-12 {
		t.Fatalf("unexpected path summary: %+v", p.Hierarchy)
	}
	if p.Excluded["blank"] != 1 || p.Excluded["error"] != 1 || p.Excluded["text"] != 1 {
		t.Fatalf("unexpected exclusions: %+v", p.Excluded)
	}
	// Check synthetic ancestor World and upgraded explicit ancestor World/Asia.
	byID := map[string]HierarchyNode{}
	for _, n := range p.hierarchy.nodes {
		byID[n.ID] = n
	}
	if !byID["World"].Synthetic || math.Abs(byID["World"].Value-150) > 1e-12 {
		t.Fatalf("unexpected World ancestor: %+v", byID["World"])
	}
	if byID["World/Asia"].Synthetic || byID["World/Asia"].Label != "Asia Region" || math.Abs(byID["World/Asia"].Value-100) > 1e-12 {
		t.Fatalf("unexpected Asia ancestor: %+v", byID["World/Asia"])
	}
	if !slices.Equal(byID["World/Asia/Maldives"].Path, []string{"World", "World/Asia", "World/Asia/Maldives"}) {
		t.Fatalf("unexpected path: %v", byID["World/Asia/Maldives"].Path)
	}
}

func TestHierarchyErrorsCyclesMissingParentsAndLimits(t *testing.T) {
	t.Parallel()
	t.Run("parent total mismatch", func(t *testing.T) {
		wb, s := hierarchySampleWorkbook()
		s.Cells["C3"] = "999" // eng children sum to 60
		c := Chart{Schema: ChartSchema, ID: "bad", Type: "treemap", Range: "A1:D9", Hierarchy: &HierarchyOptions{ID: "A", Parent: "B", Value: "C"}}
		_, err := PreviewChart(wb, s, c)
		if err == nil || !strings.Contains(err.Error(), "C3") || !strings.Contains(err.Error(), "eng") {
			t.Fatalf("expected parent mismatch error at C3, got %v", err)
		}
	})

	t.Run("self cycle", func(t *testing.T) {
		wb := NewWorkbook("C", false)
		wb.Sheets[0].Cells = map[string]string{
			"A1": "ID", "B1": "P", "C1": "V",
			"A2": "loop", "B2": "loop", "C2": "10",
		}
		c := Chart{Schema: ChartSchema, ID: "c", Type: "treemap", Range: "A1:C2", Hierarchy: &HierarchyOptions{ID: "A", Parent: "B", Value: "C"}}
		_, err := PreviewChart(wb, wb.Sheets[0], c)
		if err == nil || !strings.Contains(err.Error(), "B2") || !strings.Contains(err.Error(), "cycle") || !strings.Contains(err.Error(), "loop") {
			t.Fatalf("expected self-cycle error with ref B2 and ID loop, got %v", err)
		}
	})

	t.Run("3-node cycle", func(t *testing.T) {
		wb := NewWorkbook("C", false)
		wb.Sheets[0].Cells = map[string]string{
			"A1": "ID", "B1": "P", "C1": "V",
			"A2": "n1", "B2": "n3", "C2": "10",
			"A3": "n2", "B3": "n1", "C3": "10",
			"A4": "n3", "B4": "n2", "C4": "10",
		}
		c := Chart{Schema: ChartSchema, ID: "c", Type: "sunburst", Range: "A1:C4", Hierarchy: &HierarchyOptions{ID: "A", Parent: "B", Value: "C"}}
		_, err := PreviewChart(wb, wb.Sheets[0], c)
		if err == nil || !strings.Contains(err.Error(), "cycle") || !strings.Contains(err.Error(), "B2") {
			t.Fatalf("expected 3-node cycle error with cell ref, got %v", err)
		}
	})

	t.Run("missing parent", func(t *testing.T) {
		wb := NewWorkbook("M", false)
		wb.Sheets[0].Cells = map[string]string{
			"A1": "ID", "B1": "P", "C1": "V",
			"A2": "child", "B2": "ghost", "C2": "5",
		}
		c := Chart{Schema: ChartSchema, ID: "m", Type: "treemap", Range: "A1:C2", Hierarchy: &HierarchyOptions{ID: "A", Parent: "B", Value: "C"}}
		_, err := PreviewChart(wb, wb.Sheets[0], c)
		if err == nil || !strings.Contains(err.Error(), "B2") || !strings.Contains(err.Error(), "ghost") {
			t.Fatalf("expected missing parent error with B2 and ghost, got %v", err)
		}
	})

	t.Run("duplicate ID with both refs", func(t *testing.T) {
		wb := NewWorkbook("D", false)
		wb.Sheets[0].Cells = map[string]string{
			"A1": "ID", "B1": "P", "C1": "V",
			"A2": "dup", "B2": "", "C2": "5",
			"A3": "dup", "B3": "", "C3": "7",
		}
		c := Chart{Schema: ChartSchema, ID: "d", Type: "treemap", Range: "A1:C3", Hierarchy: &HierarchyOptions{ID: "A", Parent: "B", Value: "C"}}
		_, err := PreviewChart(wb, wb.Sheets[0], c)
		if err == nil || !strings.Contains(err.Error(), "A2") || !strings.Contains(err.Error(), "A3") {
			t.Fatalf("expected duplicate ID error citing A2 and A3, got %v", err)
		}
	})

	t.Run("negative value", func(t *testing.T) {
		wb := NewWorkbook("N", false)
		wb.Sheets[0].Cells = map[string]string{
			"A1": "ID", "B1": "V",
			"A2": "x", "B2": "-3",
		}
		c := Chart{Schema: ChartSchema, ID: "n", Type: "treemap", Range: "A1:B2", Hierarchy: &HierarchyOptions{ID: "A", Value: "B"}}
		_, err := PreviewChart(wb, wb.Sheets[0], c)
		if err == nil || !strings.Contains(err.Error(), "B2") || !strings.Contains(err.Error(), "nonnegative") {
			t.Fatalf("expected negative value error at B2, got %v", err)
		}
	})

	t.Run("max depth 16 exceeded", func(t *testing.T) {
		wb := NewWorkbook("Depth", false)
		s := wb.Sheets[0]
		s.Cells["A1"], s.Cells["B1"], s.Cells["C1"] = "ID", "P", "V"
		for i := 0; i <= MaxHierarchyDepth+1; i++ {
			row := i + 2
			s.Cells[fmt.Sprintf("A%d", row)] = fmt.Sprintf("n%d", i)
			if i > 0 {
				s.Cells[fmt.Sprintf("B%d", row)] = fmt.Sprintf("n%d", i-1)
			}
			if i == MaxHierarchyDepth+1 {
				s.Cells[fmt.Sprintf("C%d", row)] = "1"
			}
		}
		c := Chart{Schema: ChartSchema, ID: "depth", Type: "sunburst", Range: fmt.Sprintf("A1:C%d", MaxHierarchyDepth+3), Hierarchy: &HierarchyOptions{ID: "A", Parent: "B", Value: "C"}}
		_, err := PreviewChart(wb, s, c)
		if err == nil || !strings.Contains(err.Error(), "maximum depth") {
			t.Fatalf("expected max depth error, got %v", err)
		}
	})

	t.Run("max nodes 2048 exceeded", func(t *testing.T) {
		wb := NewWorkbook("Big", false)
		s := wb.Sheets[0]
		s.Cells["A1"], s.Cells["B1"] = "ID", "V"
		for i := 0; i <= MaxHierarchyNodes; i++ {
			row := i + 2
			s.Cells[fmt.Sprintf("A%d", row)] = fmt.Sprintf("n%d", i)
			s.Cells[fmt.Sprintf("B%d", row)] = "1"
		}
		c := Chart{Schema: ChartSchema, ID: "big", Type: "treemap", Range: fmt.Sprintf("A1:B%d", MaxHierarchyNodes+2), Hierarchy: &HierarchyOptions{ID: "A", Value: "B"}}
		_, err := PreviewChart(wb, s, c)
		if err == nil || !strings.Contains(err.Error(), "2048") {
			t.Fatalf("expected node limit error, got %v", err)
		}
	})

	t.Run("ID and label byte caps", func(t *testing.T) {
		wb := NewWorkbook("Bytes", false)
		s := wb.Sheets[0]
		s.Cells = map[string]string{
			"A1": "ID", "B1": "V", "C1": "L",
			"A2": strings.Repeat("x", MaxHierarchyIDBytes+1), "B2": "1", "C2": "ok",
		}
		c := Chart{Schema: ChartSchema, ID: "b", Type: "treemap", Range: "A1:C2", Hierarchy: &HierarchyOptions{ID: "A", Value: "B", Label: "C"}}
		if _, err := PreviewChart(wb, s, c); err == nil || !strings.Contains(err.Error(), "256") {
			t.Fatalf("expected 256-byte ID error, got %v", err)
		}
		s.Cells["A2"] = "ok"
		s.Cells["C2"] = strings.Repeat("y", MaxHierarchyLabelBytes+1)
		if _, err := PreviewChart(wb, s, c); err == nil || !strings.Contains(err.Error(), "1024") {
			t.Fatalf("expected 1024-byte label error, got %v", err)
		}
	})
}

func TestHierarchyPagingAndXLSXLossReport(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("Paged", false)
	s := wb.Sheets[0]
	s.Cells["A1"], s.Cells["B1"], s.Cells["C1"], s.Cells["D1"] = "ID", "Parent", "Value", "Label"
	s.Cells["A2"], s.Cells["B2"], s.Cells["C2"], s.Cells["D2"] = "root", "", "", "Root"
	for i := 0; i < 600; i++ {
		row := i + 3
		s.Cells[fmt.Sprintf("A%d", row)] = fmt.Sprintf("node-%04d", i)
		s.Cells[fmt.Sprintf("B%d", row)] = "root"
		s.Cells[fmt.Sprintf("C%d", row)] = fmt.Sprintf("%d", i+1)
		s.Cells[fmt.Sprintf("D%d", row)] = strings.Repeat("L", 400) + fmt.Sprintf("-%d", i)
	}
	c := Chart{
		Schema:    ChartSchema,
		ID:        "tm-big",
		Type:      "treemap",
		Range:     "A1:D602",
		Hierarchy: &HierarchyOptions{ID: "A", Parent: "B", Value: "C", Label: "D"},
	}
	p, err := PreviewChart(wb, s, c)
	if err != nil {
		t.Fatalf("preview failed: %v", err)
	}

	var reassembled []HierarchyNode
	offset := 0
	pages := 0
	for {
		page, err := p.HierarchyPage(context.Background(), 1, offset)
		if err != nil {
			t.Fatalf("page at %d failed: %v", offset, err)
		}
		raw, err := json.Marshal(page)
		if err != nil {
			t.Fatalf("marshal failed: %v", err)
		}
		if len(raw) > MaxHierarchyPageBytes {
			t.Fatalf("page %d exceeded byte cap: %d > %d", pages, len(raw), MaxHierarchyPageBytes)
		}
		reassembled = append(reassembled, page.Nodes...)
		pages++
		if page.NextOffset == nil {
			break
		}
		offset = *page.NextOffset
	}
	if pages < 2 {
		t.Fatalf("expected multiple pages for large labels, got %d", pages)
	}
	if !reflect.DeepEqual(reassembled, p.hierarchy.nodes) {
		t.Fatal("reassembled hierarchy nodes differ from source scene")
	}

	// Cancellation check.
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := p.HierarchyPage(canceled, 1, 0); err == nil {
		t.Fatal("expected cancellation error")
	}

	// Persistence round-trip + XLSX omission loss report.
	s.Charts = []Chart{c}
	saved, err := Stored(wb)
	if err != nil {
		t.Fatalf("Stored failed: %v", err)
	}
	reloaded := FromStored(saved)
	if err := reloaded.Validate(); err != nil {
		t.Fatalf("reloaded validate failed: %v", err)
	}
	if !reflect.DeepEqual(reloaded.Sheets[0].Charts[0].Hierarchy, c.Hierarchy) {
		t.Fatalf("hierarchy options lost on round-trip: %+v", reloaded.Sheets[0].Charts[0].Hierarchy)
	}
	cloned := wb.Clone()
	cloned.Sheets[0].Charts[0].Hierarchy.Sort = "ascending"
	if wb.Sheets[0].Charts[0].Hierarchy.Sort == "ascending" {
		t.Fatal("Workbook.Clone aliased HierarchyOptions")
	}

	var buf bytes.Buffer
	report, err := WriteXLSXWithReport(&buf, wb)
	if err != nil {
		t.Fatalf("WriteXLSXWithReport failed: %v", err)
	}
	foundLoss := false
	for _, loss := range report.Losses {
		if loss.ChartID == "tm-big" && loss.Code == "hierarchy_chart" {
			foundLoss = true
		}
	}
	if !foundLoss {
		t.Fatalf("missing hierarchy_chart loss report: %+v", report.Losses)
	}
}

func BenchmarkHierarchyTreemap2048(b *testing.B) {
	wb := NewWorkbook("Bench", false)
	s := wb.Sheets[0]
	s.Cells["A1"], s.Cells["B1"], s.Cells["C1"] = "ID", "Parent", "Value"
	s.Cells["A2"], s.Cells["B2"], s.Cells["C2"] = "root", "", ""
	for g := 0; g < 16; g++ {
		row := g + 3
		s.Cells[fmt.Sprintf("A%d", row)] = fmt.Sprintf("g%d", g)
		s.Cells[fmt.Sprintf("B%d", row)] = "root"
	}
	for i := 0; i < 2031; i++ {
		row := i + 19
		s.Cells[fmt.Sprintf("A%d", row)] = fmt.Sprintf("leaf%d", i)
		s.Cells[fmt.Sprintf("B%d", row)] = fmt.Sprintf("g%d", i%16)
		s.Cells[fmt.Sprintf("C%d", row)] = fmt.Sprintf("%d", (i%97)+1)
	}
	c := Chart{
		Schema:    ChartSchema,
		ID:        "bench-tm",
		Type:      "treemap",
		Range:     "A1:C2049",
		Hierarchy: &HierarchyOptions{ID: "A", Parent: "B", Value: "C", Sort: "descending"},
	}
	b.ResetTimer()
	for b.Loop() {
		if _, err := PreviewChart(wb, s, c); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkHierarchySunburst2048(b *testing.B) {
	wb := NewWorkbook("Bench", false)
	s := wb.Sheets[0]
	s.Cells["A1"], s.Cells["B1"], s.Cells["C1"] = "ID", "Parent", "Value"
	s.Cells["A2"], s.Cells["B2"], s.Cells["C2"] = "root", "", ""
	for g := 0; g < 16; g++ {
		row := g + 3
		s.Cells[fmt.Sprintf("A%d", row)] = fmt.Sprintf("g%d", g)
		s.Cells[fmt.Sprintf("B%d", row)] = "root"
	}
	for i := 0; i < 2031; i++ {
		row := i + 19
		s.Cells[fmt.Sprintf("A%d", row)] = fmt.Sprintf("leaf%d", i)
		s.Cells[fmt.Sprintf("B%d", row)] = fmt.Sprintf("g%d", i%16)
		s.Cells[fmt.Sprintf("C%d", row)] = fmt.Sprintf("%d", (i%97)+1)
	}
	c := Chart{
		Schema:    ChartSchema,
		ID:        "bench-sb",
		Type:      "sunburst",
		Range:     "A1:C2049",
		Hierarchy: &HierarchyOptions{ID: "A", Parent: "B", Value: "C", Sort: "descending"},
	}
	b.ResetTimer()
	for b.Loop() {
		if _, err := PreviewChart(wb, s, c); err != nil {
			b.Fatal(err)
		}
	}
}
