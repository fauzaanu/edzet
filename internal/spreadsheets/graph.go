package spreadsheets

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"edzet/internal/spreadsheets/graphlayout"
)

// MaxGraphPageBytes keeps every encoded graph scene page strictly below
// MaxChartPageBytes (248 KiB) and app.maxChartResponse (224 KiB).
const MaxGraphPageBytes = 220 << 10

// GraphOptions binds workbook columns and layout settings for network, sankey,
// alluvial and chord charts.
type GraphOptions struct {
	Source     string   `json:"source,omitempty" yaml:"source,omitempty"`
	Target     string   `json:"target,omitempty" yaml:"target,omitempty"`
	Weight     string   `json:"weight,omitempty" yaml:"weight,omitempty"`
	Stages     []string `json:"stages,omitempty" yaml:"stages,omitempty"`
	NodeRange  string   `json:"nodeRange,omitempty" yaml:"nodeRange,omitempty"`
	NodeSheet  string   `json:"nodeSheet,omitempty" yaml:"nodeSheet,omitempty"`
	NodeID     string   `json:"nodeId,omitempty" yaml:"nodeId,omitempty"`
	NodeLabel  string   `json:"nodeLabel,omitempty" yaml:"nodeLabel,omitempty"`
	Layout     string   `json:"layout,omitempty" yaml:"layout,omitempty"`
	Seed       uint64   `json:"seed,omitempty" yaml:"seed,omitempty"`
	Iterations int      `json:"iterations,omitempty" yaml:"iterations,omitempty"`
	Directed   bool     `json:"directed,omitempty" yaml:"directed,omitempty"`
}

func (g *GraphOptions) Clone() *GraphOptions {
	if g == nil {
		return nil
	}
	out := *g
	out.Stages = slices.Clone(g.Stages)
	return &out
}

// GraphSummary is the bounded, label-free summary returned in ChartPreview.
type GraphSummary struct {
	Kind            string  `json:"kind"`
	NodeCount       int     `json:"nodeCount"`
	EdgeCount       int     `json:"edgeCount"`
	TotalWeight     float64 `json:"totalWeight"`
	IsolatedCount   int     `json:"isolatedCount"`
	ImbalancedCount int     `json:"imbalancedCount,omitempty"`
	StageCount      int     `json:"stageCount,omitempty"`
	Layout          string  `json:"layout,omitempty"`
	Seed            uint64  `json:"seed,omitempty"`
	Iterations      int     `json:"iterations,omitempty"`
	Directed        bool    `json:"directed,omitempty"`
	NodeRange       string  `json:"nodeRange,omitempty"`
	NodeSheet       string  `json:"nodeSheet,omitempty"`
}

// GraphScenePage transfers one byte-bounded slice of a computed graph scene.
// Nodes are indexed first [0, NodeCount), followed by edges/links [NodeCount, TotalItems).
type GraphScenePage struct {
	Sequence     int                    `json:"sequence"`
	Offset       int                    `json:"offset"`
	NextOffset   *int                   `json:"nextOffset,omitempty"`
	TotalItems   int                    `json:"totalItems"`
	Summary      GraphSummary           `json:"summary"`
	StageNames   []string               `json:"stageNames,omitempty"`
	NetworkNodes []graphlayout.Position `json:"networkNodes,omitempty"`
	NetworkEdges []graphlayout.Curve    `json:"networkEdges,omitempty"`
	FlowNodes    []graphlayout.Block    `json:"flowNodes,omitempty"`
	FlowLinks    []graphlayout.Ribbon   `json:"flowLinks,omitempty"`
	ChordSectors []graphlayout.Sector   `json:"chordSectors,omitempty"`
	ChordRibbons []graphlayout.Ribbon   `json:"chordRibbons,omitempty"`
}

type graphSceneData struct {
	kind       string
	options    *GraphOptions
	directed   bool
	network    *graphlayout.NetworkScene
	flow       *graphlayout.FlowScene
	chord      *graphlayout.ChordScene
	stageNames []string
}

func (c Chart) validateGraph() error {
	if !GraphChart(c.Type) {
		if c.Graph != nil {
			return fmt.Errorf("graph options require a network, sankey, alluvial or chord chart")
		}
		return nil
	}
	if c.Orientation == "rows" {
		return fmt.Errorf("graph roles require columns")
	}
	g := c.Graph
	if g == nil {
		return fmt.Errorf("graph charts require explicit graph role bindings")
	}
	_, cols, _, err := c.chartLayout()
	if err != nil {
		return err
	}
	used := map[int]string{}
	claim := func(col, role string) error {
		if col == "" {
			return fmt.Errorf("graph.%s is required", role)
		}
		idx := ColumnIndex(col)
		if idx < 0 || ColumnName(idx) != col || !slices.Contains(cols, idx) {
			return fmt.Errorf("graph.%s column %q must be an uppercase column inside %s", role, col, c.Range)
		}
		if prev, exists := used[idx]; exists {
			return fmt.Errorf("graph.%s column %q overlaps with %s", role, col, prev)
		}
		used[idx] = role
		return nil
	}
	if c.Type == "alluvial" {
		if g.Source != "" || g.Target != "" {
			return fmt.Errorf("alluvial charts use stages and weight, not source or target")
		}
		if g.NodeRange != "" || g.NodeSheet != "" || g.NodeID != "" || g.NodeLabel != "" {
			return fmt.Errorf("nodeRange is not supported for alluvial charts")
		}
		if g.Layout != "" || g.Seed != 0 || g.Iterations != 0 || g.Directed {
			return fmt.Errorf("layout, seed, iterations and directed are not supported for alluvial charts")
		}
		if len(g.Stages) < 2 || len(g.Stages) > graphlayout.MaxStages {
			return fmt.Errorf("alluvial charts require 2 to %d stage columns", graphlayout.MaxStages)
		}
		for i, col := range g.Stages {
			if err := claim(col, fmt.Sprintf("stages[%d]", i)); err != nil {
				return err
			}
		}
		if err := claim(g.Weight, "weight"); err != nil {
			return err
		}
		return nil
	}
	if len(g.Stages) != 0 {
		return fmt.Errorf("stages require an alluvial chart")
	}
	if err := claim(g.Source, "source"); err != nil {
		return err
	}
	if err := claim(g.Target, "target"); err != nil {
		return err
	}
	if c.Type == "network" {
		if g.Weight != "" {
			if err := claim(g.Weight, "weight"); err != nil {
				return err
			}
		}
		switch g.Layout {
		case "", "force":
			if g.Iterations < 0 || g.Iterations > graphlayout.MaxIterations {
				return fmt.Errorf("graph.iterations must be 0 or 1 to %d", graphlayout.MaxIterations)
			}
		case "radial", "packed":
			if g.Iterations != 0 {
				return fmt.Errorf("graph.iterations requires force layout")
			}
		default:
			return fmt.Errorf("graph.layout must be force, radial or packed")
		}
		if g.Seed > math.MaxUint32 {
			return fmt.Errorf("graph.seed must be at most %d", uint64(math.MaxUint32))
		}
	} else {
		if g.Weight == "" {
			return fmt.Errorf("%s charts require a weight column", c.Type)
		}
		if err := claim(g.Weight, "weight"); err != nil {
			return err
		}
		if g.Layout != "" || g.Seed != 0 || g.Iterations != 0 {
			return fmt.Errorf("layout, seed and iterations require a network chart")
		}
		if c.Type == "sankey" && g.Directed {
			return fmt.Errorf("directed is only supported for network and chord charts")
		}
	}
	if g.NodeRange == "" {
		if g.NodeSheet != "" || g.NodeID != "" || g.NodeLabel != "" {
			return fmt.Errorf("nodeSheet, nodeId and nodeLabel require nodeRange")
		}
		return nil
	}
	if strings.Contains(g.NodeRange, ",") {
		return fmt.Errorf("graph.nodeRange must be one contiguous A1 rectangle")
	}
	nr, err := ParseRange(g.NodeRange)
	if err != nil {
		return fmt.Errorf("graph.nodeRange: %w", err)
	}
	if g.NodeSheet != "" {
		if err := (&Workbook{}).ValidateSheetName(g.NodeSheet, -1); err != nil {
			return fmt.Errorf("graph.nodeSheet: %w", err)
		}
	}
	idCol := nr.Start.Col
	if g.NodeID != "" {
		idx := ColumnIndex(g.NodeID)
		if idx < nr.Start.Col || idx > nr.End.Col || ColumnName(idx) != g.NodeID {
			return fmt.Errorf("graph.nodeId column %q must be an uppercase column inside %s", g.NodeID, g.NodeRange)
		}
		idCol = idx
	}
	if g.NodeLabel != "" {
		idx := ColumnIndex(g.NodeLabel)
		if idx < nr.Start.Col || idx > nr.End.Col || ColumnName(idx) != g.NodeLabel {
			return fmt.Errorf("graph.nodeLabel column %q must be an uppercase column inside %s", g.NodeLabel, g.NodeRange)
		}
		if idx == idCol {
			return fmt.Errorf("graph.nodeLabel column %q must be distinct from nodeId", g.NodeLabel)
		}
	}
	return nil
}

type graphSum struct{ value, correction float64 }

func (s *graphSum) add(v float64) {
	t := s.value + v
	if s.value >= v {
		s.correction += (s.value - t) + v
	} else {
		s.correction += (v - t) + s.value
	}
	s.value = t
}

func (s graphSum) total() float64 { return s.value + s.correction }

func hashCellValue(h interface{ Write([]byte) (int, error) }, raw string, v Value) {
	var size [8]byte
	binary.LittleEndian.PutUint64(size[:], uint64(len(raw)))
	_, _ = h.Write(size[:])
	if raw != "" {
		_, _ = h.Write([]byte(raw))
	}
	if IsFormula(raw) {
		_, _ = h.Write([]byte{byte(v.Kind)})
		if v.Kind == KindNumber {
			var b [8]byte
			binary.LittleEndian.PutUint64(b[:], math.Float64bits(v.Num))
			_, _ = h.Write(b[:])
		} else {
			s := v.String()
			binary.LittleEndian.PutUint64(size[:], uint64(len(s)))
			_, _ = h.Write(size[:])
			if s != "" {
				_, _ = h.Write([]byte(s))
			}
		}
	}
}

func previewGraphChart(ctx context.Context, wb *Workbook, sheet *Sheet, index int, chart Chart, r Range, columns []int, ref, seed string) (*ChartPreview, error) {
	g := chart.Graph
	seriesCount := 2
	if chart.Type == "alluvial" {
		seriesCount = len(g.Stages) + 1
	} else if g.Weight != "" {
		seriesCount = 3
	}
	p := &ChartPreview{
		SeedRange: seed,
		Range:     ref,
		Series:    seriesCount,
		Cells:     r.Rows() * len(columns),
		kind:      chart.Type,
		headers:   chart.Headers,
		Excluded:  map[string]int{},
	}
	if chart.SourceSheet != "" {
		p.SourceSheet = sheet.Name
	}

	eval := NewEvaluator(wb)
	readOn := func(s *Sheet, idx int, cell Cell) (string, Value) {
		raw := s.Cells[cell.String()]
		if IsFormula(raw) {
			return raw, eval.Value(idx, cell)
		}
		return raw, ParseInput(raw)
	}
	read := func(cell Cell) (string, Value) {
		return readOn(sheet, index, cell)
	}

	// Build role column list and map for header detection and ChartField reporting.
	roleMap := map[int]string{}
	var roleCols []int
	if chart.Type == "alluvial" {
		for _, col := range g.Stages {
			idx := ColumnIndex(col)
			roleMap[idx] = "stage"
			roleCols = append(roleCols, idx)
		}
		wIdx := ColumnIndex(g.Weight)
		roleMap[wIdx] = "weight"
		roleCols = append(roleCols, wIdx)
	} else {
		sIdx, tIdx := ColumnIndex(g.Source), ColumnIndex(g.Target)
		roleMap[sIdx] = "source"
		roleMap[tIdx] = "target"
		roleCols = append(roleCols, sIdx, tIdx)
		if g.Weight != "" {
			wIdx := ColumnIndex(g.Weight)
			roleMap[wIdx] = "weight"
			roleCols = append(roleCols, wIdx)
		}
	}

	first := r.Start.Row
	header := chart.Headers == "first"
	if (chart.Headers == "" || chart.Headers == "auto") && r.Rows() > 1 {
		header = true
		for _, col := range roleCols {
			_, v := read(Cell{first, col})
			if v.Kind != KindText || strings.TrimSpace(v.Text) == "" {
				header = false
				break
			}
		}
	}
	if header {
		first++
	}
	p.Header, p.firstRow, p.Rows = header, first, r.End.Row-first+1

	h := sha256.New()
	chartHashText(h, sheet.Name)
	chartHashText(h, p.Range)
	chartHashText(h, chart.Type)
	chartHashText(h, chart.Headers)
	chartHashText(h, g.Source)
	chartHashText(h, g.Target)
	chartHashText(h, g.Weight)
	chartHashText(h, g.Layout)
	chartHashText(h, g.NodeRange)
	chartHashText(h, g.NodeSheet)
	chartHashText(h, g.NodeID)
	chartHashText(h, g.NodeLabel)
	for _, st := range g.Stages {
		chartHashText(h, st)
	}
	var optBuf [17]byte
	binary.LittleEndian.PutUint64(optBuf[0:8], g.Seed)
	binary.LittleEndian.PutUint64(optBuf[8:16], uint64(g.Iterations))
	if g.Directed {
		optBuf[16] = 1
	}
	h.Write(optBuf[:])

	// Hash all cells in the edge/path range and compute ChartField profiles.
	for _, col := range columns {
		role := roleMap[col]
		if role == "" {
			role = "unused"
		}
		field := ChartField{Column: ColumnName(col), Role: role, Types: map[string]int{}}
		distinct := make(map[Value]struct{})
		for row := r.Start.Row; row <= r.End.Row; row++ {
			if (row-r.Start.Row)%256 == 0 {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
			}
			cell := Cell{row, col}
			raw, v := read(cell)
			hashCellValue(h, raw, v)
			if row < first {
				continue
			}
			kind := chartValueType(raw, v)
			field.Types[kind]++
			if kind != "error" && kind != "blank" && kind != "formulaEmpty" {
				distinct[v] = struct{}{}
			}
		}
		field.Distinct = len(distinct)
		p.Fields = append(p.Fields, field)
	}

	recordExclusion := func(ref, reason, errText string) {
		p.Excluded[reason]++
		if len(p.Diagnostics) < maxChartDiagnostics {
			d := ChartDiagnostic{Ref: ref, Reason: reason}
			if reason == "error" {
				d.Error = errText
			}
			p.Diagnostics = append(p.Diagnostics, d)
		}
	}

	if chart.Type == "alluvial" {
		stageCols := make([]int, len(g.Stages))
		stageNames := make([]string, len(g.Stages))
		for s, colName := range g.Stages {
			col := ColumnIndex(colName)
			stageCols[s] = col
			stageNames[s] = colName
			if header {
				_, v := read(Cell{r.Start.Row, col})
				if text := strings.TrimSpace(v.String()); text != "" {
					stageNames[s] = truncateUTF8Bytes(text, graphlayout.MaxLabelBytes)
				}
			}
		}
		wCol := ColumnIndex(g.Weight)
		maxPaths := graphlayout.MaxEdges / max(1, len(stageCols)-1)
		paths := make([]graphlayout.Path, 0, min(max(0, p.Rows), maxPaths))
		seenStageNodes := map[string]struct{}{}
		var pathTotal graphSum
		for row := first; row <= r.End.Row; row++ {
			if (row-first)%256 == 0 {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
			}
			wCell := Cell{row, wCol}
			rawW, vW := read(wCell)
			wKind := chartValueType(rawW, vW)
			if wKind == "number" {
				if math.IsNaN(vW.Num) || math.IsInf(vW.Num, 0) || vW.Num < 0 {
					return nil, fmt.Errorf("%s: graph weight must be finite and nonnegative", wCell)
				}
			}
			skip := false
			if wKind != "number" {
				recordExclusion(wCell.String(), wKind, vW.Text)
				skip = true
			}
			stages := make([]graphlayout.Node, len(stageCols))
			for s, col := range stageCols {
				cell := Cell{row, col}
				raw, v := read(cell)
				kind := chartValueType(raw, v)
				text := v.String()
				if kind == "blank" || kind == "formulaEmpty" || kind == "error" || strings.TrimSpace(text) == "" {
					reason := kind
					if reason == "text" {
						reason = "blank"
					}
					recordExclusion(cell.String(), reason, v.Text)
					skip = true
					continue
				}
				stages[s] = graphlayout.Node{ID: text, Label: text, Ref: cell.String()}
			}
			if skip {
				continue
			}
			if len(paths) >= maxPaths {
				return nil, fmt.Errorf("select 2–%d stages and at most %d transitions", graphlayout.MaxStages, graphlayout.MaxEdges)
			}
			for s, st := range stages {
				key := fmt.Sprintf("%d:%s", s, st.ID)
				if _, ok := seenStageNodes[key]; !ok {
					if len(seenStageNodes) >= graphlayout.MaxNodes {
						return nil, fmt.Errorf("select at most %d stage categories", graphlayout.MaxNodes)
					}
					seenStageNodes[key] = struct{}{}
				}
			}
			paths = append(paths, graphlayout.Path{
				ID:     fmt.Sprintf("r%d", row+1),
				Ref:    Cell{row, stageCols[0]}.String(),
				Stages: stages,
				Weight: vW.Num,
			})
			p.include(vW.Num)
			pathTotal.add(vW.Num)
		}
		p.Fingerprint = hex.EncodeToString(h.Sum(nil))
		scene, err := graphlayout.Alluvial(ctx, paths)
		if err != nil {
			return nil, err
		}
		summary := GraphSummary{
			Kind:       "alluvial",
			NodeCount:  len(scene.Nodes),
			EdgeCount:  len(scene.Links),
			TotalWeight: pathTotal.total(),
			StageCount: len(stageCols),
		}
		for _, b := range scene.Nodes {
			if b.Degree == 0 {
				summary.IsolatedCount++
			}
			if b.Imbalanced {
				summary.ImbalancedCount++
			}
		}
		p.Graph = &summary
		p.graph = &graphSceneData{
			kind:       "alluvial",
			options:    g.Clone(),
			flow:       &scene,
			stageNames: stageNames,
		}
		finishGraphPreview(p, chart, len(columns))
		return p, nil
	}

	// Network, Sankey, or Chord.
	var nodes []graphlayout.Node
	var canonicalNodeRange, resolvedNodeSheet string
	if g.NodeRange != "" {
		nodeSheet, nodeIdx := sheet, index
		if g.NodeSheet != "" {
			nodeSheet, nodeIdx = wb.Sheet(g.NodeSheet)
			if nodeSheet == nil {
				return nil, fmt.Errorf("chart.graph.nodeSheet: no sheet named %q, reconnect this chart", g.NodeSheet)
			}
			resolvedNodeSheet = nodeSheet.Name
		}
		nr, err := ParseRange(g.NodeRange)
		if err != nil {
			return nil, fmt.Errorf("chart.graph.nodeRange: %w", err)
		}
		if nr.Rows() > MaxChartCells/nr.Cols() {
			return nil, fmt.Errorf("chart.graph.nodeRange: select a smaller rectangle with at most %d cells", MaxChartCells)
		}
		canonicalNodeRange = nr.String()
		p.Cells += nr.Rows() * nr.Cols()
		chartHashText(h, nodeSheet.Name)
		chartHashText(h, canonicalNodeRange)
		nodeHeader := chart.Headers == "first"
		if (chart.Headers == "" || chart.Headers == "auto") && header && nr.Rows() > 1 {
			if nr.Start.Row == r.Start.Row || nr.Start.Row == 0 {
				nodeHeader = true
			}
		}
		nodeFirst := nr.Start.Row
		if nodeHeader {
			nodeFirst++
		}
		idCol := nr.Start.Col
		if g.NodeID != "" {
			idCol = ColumnIndex(g.NodeID)
		}
		labelCol := -1
		if g.NodeLabel != "" {
			labelCol = ColumnIndex(g.NodeLabel)
		}
		for row := nr.Start.Row; row <= nr.End.Row; row++ {
			if (row-nr.Start.Row)%256 == 0 {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
			}
			for col := nr.Start.Col; col <= nr.End.Col; col++ {
				cell := Cell{row, col}
				raw, v := readOn(nodeSheet, nodeIdx, cell)
				hashCellValue(h, raw, v)
			}
			if row < nodeFirst {
				continue
			}
			idCell := Cell{row, idCol}
			rawID, vID := readOn(nodeSheet, nodeIdx, idCell)
			idKind := chartValueType(rawID, vID)
			idText := vID.String()
			if idKind == "blank" || idKind == "formulaEmpty" || idKind == "error" || strings.TrimSpace(idText) == "" {
				reason := idKind
				if reason == "text" {
					reason = "blank"
				}
				diagRef := idCell.String()
				if nodeSheet != sheet {
					diagRef = nodeSheet.Name + "!" + diagRef
				}
				recordExclusion(diagRef, reason, vID.Text)
				continue
			}
			label := ""
			if labelCol >= 0 {
				lblCell := Cell{row, labelCol}
				rawLbl, vLbl := readOn(nodeSheet, nodeIdx, lblCell)
				lblKind := chartValueType(rawLbl, vLbl)
				if lblKind == "error" {
					return nil, fmt.Errorf("%s: node label error %s", lblCell, vLbl.Text)
				}
				if lblKind != "blank" && lblKind != "formulaEmpty" {
					label = vLbl.String()
				}
			}
			if len(nodes) >= graphlayout.MaxNodes {
				return nil, fmt.Errorf("select 1–%d nodes and at most %d edges", graphlayout.MaxNodes, graphlayout.MaxEdges)
			}
			nodeRef := idCell.String()
			if nodeSheet != sheet {
				nodeRef = nodeSheet.Name + "!" + nodeRef
			}
			nodes = append(nodes, graphlayout.Node{ID: idText, Label: label, Ref: nodeRef})
		}
	}

	srcCol := ColumnIndex(g.Source)
	dstCol := ColumnIndex(g.Target)
	wCol := -1
	if g.Weight != "" {
		wCol = ColumnIndex(g.Weight)
	}
	derived := map[string]string{}
	edges := make([]graphlayout.Edge, 0, min(max(0, p.Rows), graphlayout.MaxEdges))
	var edgeTotal graphSum
	for row := first; row <= r.End.Row; row++ {
		if (row-first)%256 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		var weight float64 = 1
		skip := false
		if wCol >= 0 {
			wCell := Cell{row, wCol}
			rawW, vW := read(wCell)
			wKind := chartValueType(rawW, vW)
			if wKind == "number" {
				if math.IsNaN(vW.Num) || math.IsInf(vW.Num, 0) || vW.Num < 0 {
					return nil, fmt.Errorf("%s: graph weight must be finite and nonnegative", wCell)
				}
				weight = vW.Num
			} else {
				recordExclusion(wCell.String(), wKind, vW.Text)
				skip = true
			}
		}
		srcCell := Cell{row, srcCol}
		rawSrc, vSrc := read(srcCell)
		srcKind := chartValueType(rawSrc, vSrc)
		srcText := vSrc.String()
		if srcKind == "blank" || srcKind == "formulaEmpty" || srcKind == "error" || strings.TrimSpace(srcText) == "" {
			reason := srcKind
			if reason == "text" {
				reason = "blank"
			}
			recordExclusion(srcCell.String(), reason, vSrc.Text)
			skip = true
		}
		dstCell := Cell{row, dstCol}
		rawDst, vDst := read(dstCell)
		dstKind := chartValueType(rawDst, vDst)
		dstText := vDst.String()
		if dstKind == "blank" || dstKind == "formulaEmpty" || dstKind == "error" || strings.TrimSpace(dstText) == "" {
			reason := dstKind
			if reason == "text" {
				reason = "blank"
			}
			recordExclusion(dstCell.String(), reason, vDst.Text)
			skip = true
		}
		if skip {
			continue
		}
		if g.NodeRange == "" {
			if _, ok := derived[srcText]; !ok {
				if len(derived) >= graphlayout.MaxNodes {
					return nil, fmt.Errorf("select 1–%d nodes and at most %d edges", graphlayout.MaxNodes, graphlayout.MaxEdges)
				}
				derived[srcText] = srcCell.String()
			}
			if _, ok := derived[dstText]; !ok {
				if len(derived) >= graphlayout.MaxNodes {
					return nil, fmt.Errorf("select 1–%d nodes and at most %d edges", graphlayout.MaxNodes, graphlayout.MaxEdges)
				}
				derived[dstText] = dstCell.String()
			}
		}
		if len(edges) >= graphlayout.MaxEdges {
			return nil, fmt.Errorf("select 1–%d nodes and at most %d edges", graphlayout.MaxNodes, graphlayout.MaxEdges)
		}
		edges = append(edges, graphlayout.Edge{
			ID:     fmt.Sprintf("row:%d", row+1),
			Source: srcText,
			Target: dstText,
			Weight: weight,
			Ref:    srcCell.String(),
		})
		p.include(weight)
		edgeTotal.add(weight)
	}
	if g.NodeRange == "" {
		nodes = make([]graphlayout.Node, 0, len(derived))
		for id, cellRef := range derived {
			nodes = append(nodes, graphlayout.Node{ID: id, Ref: cellRef})
		}
		slices.SortFunc(nodes, func(a, b graphlayout.Node) int { return strings.Compare(a.ID, b.ID) })
	}

	p.Fingerprint = hex.EncodeToString(h.Sum(nil))
	input := graphlayout.Graph{Nodes: nodes, Edges: edges}
	summary := GraphSummary{
		Kind:        chart.Type,
		TotalWeight: edgeTotal.total(),
		NodeRange:   canonicalNodeRange,
		NodeSheet:   resolvedNodeSheet,
	}
	sceneData := &graphSceneData{
		kind:     chart.Type,
		options:  g.Clone(),
		directed: g.Directed,
	}
	switch chart.Type {
	case "network":
		opts := graphlayout.Options{
			Mode:       graphlayout.Mode(g.Layout),
			Seed:       uint32(g.Seed),
			Iterations: g.Iterations,
		}
		scene, err := graphlayout.Network(ctx, input, opts)
		if err != nil {
			return nil, err
		}
		summary.NodeCount = len(scene.Nodes)
		summary.EdgeCount = len(scene.Edges)
		summary.Layout = string(scene.Options.Mode)
		summary.Seed = uint64(scene.Options.Seed)
		summary.Iterations = scene.Options.Iterations
		summary.Directed = g.Directed
		for _, n := range scene.Nodes {
			if n.Degree == 0 {
				summary.IsolatedCount++
			}
		}
		sceneData.network = &scene
	case "sankey":
		scene, err := graphlayout.Sankey(ctx, input)
		if err != nil {
			return nil, err
		}
		summary.NodeCount = len(scene.Nodes)
		summary.EdgeCount = len(scene.Links)
		maxStage := 0
		for _, b := range scene.Nodes {
			if b.Stage > maxStage {
				maxStage = b.Stage
			}
			if b.Degree == 0 {
				summary.IsolatedCount++
			}
			if b.Imbalanced {
				summary.ImbalancedCount++
			}
		}
		if len(scene.Nodes) > 0 {
			summary.StageCount = maxStage + 1
		}
		sceneData.flow = &scene
	case "chord":
		scene, err := graphlayout.Chord(ctx, input, g.Directed)
		if err != nil {
			return nil, err
		}
		summary.NodeCount = len(scene.Nodes)
		summary.EdgeCount = len(scene.Links)
		summary.Directed = scene.Directed
		for _, s := range scene.Nodes {
			if s.Degree == 0 {
				summary.IsolatedCount++
			}
		}
		sceneData.chord = &scene
	}
	p.Graph = &summary
	p.graph = sceneData
	finishGraphPreview(p, chart, len(columns))
	return p, ctx.Err()
}

func finishGraphPreview(p *ChartPreview, chart Chart, colCount int) {
	scope := p.Range
	if len(scope) > 32 {
		scope = fmt.Sprintf("%d selected columns", colCount)
	}
	g := p.Graph
	nodeWord, edgeWord := "nodes", "edges"
	if g.NodeCount == 1 {
		nodeWord = "node"
	}
	if g.EdgeCount == 1 {
		edgeWord = "edge"
	}
	p.Summary = fmt.Sprintf("%s · %d %s · %d %s · total %s", scope, g.NodeCount, nodeWord, g.EdgeCount, edgeWord, strconv.FormatFloat(g.TotalWeight, 'g', -1, 64))
	if p.Header {
		p.Summary += " · first row is a header"
	}
	if g.ImbalancedCount > 0 {
		noun := "nodes have"
		if g.ImbalancedCount == 1 {
			noun = "node has"
		}
		p.Warnings = append(p.Warnings, fmt.Sprintf("%d internal %s unbalanced incoming and outgoing totals.", g.ImbalancedCount, noun))
	}
	if g.IsolatedCount > 0 {
		noun := "nodes have"
		if g.IsolatedCount == 1 {
			noun = "node has"
		}
		p.Warnings = append(p.Warnings, fmt.Sprintf("%d isolated %s no incident edges.", g.IsolatedCount, noun))
	}
	totalExcluded := 0
	for _, count := range p.Excluded {
		totalExcluded += count
	}
	if totalExcluded > len(p.Diagnostics) {
		p.Warnings = append(p.Warnings, fmt.Sprintf("First %d exclusions shown. Counts cover the full range.", maxChartDiagnostics))
	}
}

func (g *graphSceneData) cacheBytes() int64 {
	if g == nil {
		return 0
	}
	n := int64(4096)
	for _, name := range g.stageNames {
		n += int64(32 + len(name))
	}
	if g.network != nil {
		for _, node := range g.network.Nodes {
			n += int64(160 + len(node.ID) + len(node.Label) + len(node.Ref))
		}
		for _, edge := range g.network.Edges {
			n += int64(160 + len(edge.ID) + len(edge.Source) + len(edge.Target) + len(edge.Ref))
		}
	}
	if g.flow != nil {
		for _, node := range g.flow.Nodes {
			n += int64(180 + len(node.ID) + len(node.Label) + len(node.Ref))
		}
		for _, link := range g.flow.Links {
			n += int64(160 + len(link.ID) + len(link.Source) + len(link.Target) + len(link.Ref))
		}
	}
	if g.chord != nil {
		for _, node := range g.chord.Nodes {
			n += int64(160 + len(node.ID) + len(node.Label) + len(node.Ref))
		}
		for _, link := range g.chord.Links {
			n += int64(160 + len(link.ID) + len(link.Source) + len(link.Target) + len(link.Ref))
		}
	}
	return n
}

func (g *graphSceneData) counts() (nodes, edges int) {
	switch {
	case g.network != nil:
		return len(g.network.Nodes), len(g.network.Edges)
	case g.flow != nil:
		return len(g.flow.Nodes), len(g.flow.Links)
	case g.chord != nil:
		return len(g.chord.Nodes), len(g.chord.Links)
	default:
		return 0, 0
	}
}

func (g *graphSceneData) itemByteEstimate(idx, nodeCount int) int {
	if idx < nodeCount {
		switch {
		case g.network != nil:
			n := g.network.Nodes[idx]
			return 180 + len(n.ID) + len(n.Label) + len(n.Ref)
		case g.flow != nil:
			n := g.flow.Nodes[idx]
			return 220 + len(n.ID) + len(n.Label) + len(n.Ref)
		case g.chord != nil:
			n := g.chord.Nodes[idx]
			return 180 + len(n.ID) + len(n.Label) + len(n.Ref)
		}
		return 200
	}
	eIdx := idx - nodeCount
	switch {
	case g.network != nil:
		e := g.network.Edges[eIdx]
		return 230 + len(e.ID) + len(e.Source) + len(e.Target) + len(e.Ref)
	case g.flow != nil:
		e := g.flow.Links[eIdx]
		return 220 + len(e.ID) + len(e.Source) + len(e.Target) + len(e.Ref)
	case g.chord != nil:
		e := g.chord.Links[eIdx]
		return 220 + len(e.ID) + len(e.Source) + len(e.Target) + len(e.Ref)
	}
	return 220
}

func (p *ChartPreview) matchesGraphOptions(c Chart) bool {
	if p == nil || p.graph == nil || p.Graph == nil {
		return false
	}
	if p.graph.kind != c.Type {
		return false
	}
	return reflect.DeepEqual(p.graph.options, c.Graph)
}

// GraphPage returns a byte-bounded, independent copy of the computed graph
// scene starting at offset in [0, NodeCount+EdgeCount]. Every returned page
// marshals strictly within MaxGraphPageBytes (220 KiB < 224 KiB bridge cap).
func (p *ChartPreview) GraphPage(ctx context.Context, sequence, offset int) (GraphScenePage, error) {
	if err := ctx.Err(); err != nil {
		return GraphScenePage{}, err
	}
	if p == nil || p.graph == nil || p.Graph == nil {
		return GraphScenePage{}, fmt.Errorf("chart preview does not contain a graph scene")
	}
	nodeCount, edgeCount := p.graph.counts()
	totalItems := nodeCount + edgeCount
	if sequence < 0 || offset < 0 || offset > totalItems {
		return GraphScenePage{}, fmt.Errorf("expected a nonnegative sequence and valid graph offset")
	}
	base := GraphScenePage{
		Sequence:   sequence,
		Offset:     offset,
		TotalItems: totalItems,
		Summary:    *p.Graph,
	}
	if len(p.graph.stageNames) > 0 {
		base.StageNames = slices.Clone(p.graph.stageNames)
	}
	if offset == totalItems {
		return base, nil
	}

	// Estimate a tight upper bound so the first marshal usually fits cleanly.
	budget := MaxGraphPageBytes - 1024
	for _, name := range base.StageNames {
		budget -= len(name) + 8
	}
	end := offset
	for end < totalItems {
		est := p.graph.itemByteEstimate(end, nodeCount)
		if end > offset && budget-est < 0 {
			break
		}
		budget -= est
		end++
		if end-offset >= 1024 {
			break
		}
	}

	for {
		if err := ctx.Err(); err != nil {
			return GraphScenePage{}, err
		}
		page := base
		if end < totalItems {
			next := end
			page.NextOffset = &next
		}
		nodeStart := min(offset, nodeCount)
		nodeEnd := min(end, nodeCount)
		edgeStart := max(0, offset-nodeCount)
		edgeEnd := max(0, end-nodeCount)
		switch {
		case p.graph.network != nil:
			if nodeStart < nodeEnd {
				page.NetworkNodes = slices.Clone(p.graph.network.Nodes[nodeStart:nodeEnd])
			}
			if edgeStart < edgeEnd {
				page.NetworkEdges = slices.Clone(p.graph.network.Edges[edgeStart:edgeEnd])
			}
		case p.graph.flow != nil:
			if nodeStart < nodeEnd {
				page.FlowNodes = slices.Clone(p.graph.flow.Nodes[nodeStart:nodeEnd])
			}
			if edgeStart < edgeEnd {
				page.FlowLinks = slices.Clone(p.graph.flow.Links[edgeStart:edgeEnd])
			}
		case p.graph.chord != nil:
			if nodeStart < nodeEnd {
				page.ChordSectors = slices.Clone(p.graph.chord.Nodes[nodeStart:nodeEnd])
			}
			if edgeStart < edgeEnd {
				page.ChordRibbons = slices.Clone(p.graph.chord.Links[edgeStart:edgeEnd])
			}
		}
		raw, err := json.Marshal(page)
		if err != nil {
			return GraphScenePage{}, err
		}
		if err := ctx.Err(); err != nil {
			return GraphScenePage{}, err
		}
		if len(raw) <= MaxGraphPageBytes {
			return page, nil
		}
		if end-offset <= 1 {
			return GraphScenePage{}, fmt.Errorf("graph item %d exceeds the page byte limit", offset)
		}
		end = offset + (end-offset)/2
	}
}

func truncateUTF8Bytes(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	end := maxBytes
	for end > 0 && !utf8.RuneStart(s[end]) {
		end--
	}
	return s[:end]
}
