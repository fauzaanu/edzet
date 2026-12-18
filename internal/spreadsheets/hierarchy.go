package spreadsheets

import (
	stdcmp "cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Limits bound hierarchy extraction, layout, and desktop IPC pages strictly
// below MaxChartPageBytes (248 KiB) and app.maxChartResponse (224 KiB).
const (
	MaxHierarchyPageBytes  = 220 << 10
	MaxHierarchyNodes      = 2048
	MaxHierarchyDepth      = 16
	MaxHierarchyIDBytes    = 256
	MaxHierarchyLabelBytes = 1024
)

// HierarchyOptions binds workbook columns and layout settings for treemap and
// sunburst hierarchy charts.
type HierarchyOptions struct {
	ID      string `json:"id,omitempty" yaml:"id,omitempty"`
	Parent  string `json:"parent,omitempty" yaml:"parent,omitempty"`
	Value   string `json:"value,omitempty" yaml:"value,omitempty"`
	Label   string `json:"label,omitempty" yaml:"label,omitempty"`
	Sort    string `json:"sort,omitempty" yaml:"sort,omitempty"`
	RootID  string `json:"rootId,omitempty" yaml:"rootId,omitempty"`
	PathSep string `json:"pathSep,omitempty" yaml:"pathSep,omitempty"`
}

func (h *HierarchyOptions) Clone() *HierarchyOptions {
	if h == nil {
		return nil
	}
	out := *h
	return &out
}

// HierarchySummary is the bounded, label-free summary returned in ChartPreview.
type HierarchySummary struct {
	Kind       string   `json:"kind"`
	NodeCount  int      `json:"nodeCount"`
	LeafCount  int      `json:"leafCount"`
	RootCount  int      `json:"rootCount"`
	MaxDepth   int      `json:"maxDepth"`
	TotalValue float64  `json:"totalValue"`
	ZeroCount  int      `json:"zeroCount,omitempty"`
	Sort       string   `json:"sort"`
	RootID     string   `json:"rootId,omitempty"`
	DrillPath  []string `json:"drillPath,omitempty"`
	PathMode   bool     `json:"pathMode,omitempty"`
}

// HierarchyNode holds one reconciled node with stable drill path and layout
// geometry for either treemap ([0,1]x[0,1]) or sunburst (clockwise radians from top).
type HierarchyNode struct {
	ID         string   `json:"id"`
	ParentID   string   `json:"parentId,omitempty"`
	Label      string   `json:"label"`
	Ref        string   `json:"ref"`
	Depth      int      `json:"depth"`
	Value      float64  `json:"value"`
	Share      float64  `json:"share"`
	Leaf       bool     `json:"leaf"`
	Synthetic  bool     `json:"synthetic,omitempty"`
	Path       []string `json:"path"`
	X          float64  `json:"x,omitempty"`
	Y          float64  `json:"y,omitempty"`
	W          float64  `json:"w,omitempty"`
	H          float64  `json:"h,omitempty"`
	StartAngle float64  `json:"startAngle,omitempty"`
	EndAngle   float64  `json:"endAngle,omitempty"`
	InnerR     float64  `json:"innerR,omitempty"`
	OuterR     float64  `json:"outerR,omitempty"`
}

// HierarchyScenePage transfers one byte-bounded slice of a computed hierarchy scene.
type HierarchyScenePage struct {
	Sequence   int              `json:"sequence"`
	Offset     int              `json:"offset"`
	NextOffset *int             `json:"nextOffset,omitempty"`
	TotalItems int              `json:"totalItems"`
	Summary    HierarchySummary `json:"summary"`
	Nodes      []HierarchyNode  `json:"nodes,omitempty"`
}

type hierarchySceneData struct {
	kind    string
	options *HierarchyOptions
	nodes   []HierarchyNode
}

func (c Chart) validateHierarchy() error {
	if !HierarchyChart(c.Type) {
		if c.Hierarchy != nil {
			return fmt.Errorf("hierarchy options require a treemap or sunburst chart")
		}
		return nil
	}
	if c.Orientation == "rows" {
		return fmt.Errorf("hierarchy roles require columns")
	}
	h := c.Hierarchy
	if h == nil {
		return fmt.Errorf("hierarchy charts require explicit hierarchy role bindings")
	}
	_, cols, _, err := c.chartLayout()
	if err != nil {
		return err
	}
	used := map[int]string{}
	claim := func(col, role string) error {
		if col == "" {
			return fmt.Errorf("hierarchy.%s is required", role)
		}
		idx := ColumnIndex(col)
		if idx < 0 || ColumnName(idx) != col || !slices.Contains(cols, idx) {
			return fmt.Errorf("hierarchy.%s column %q must be an uppercase column inside %s", role, col, c.Range)
		}
		if prev, exists := used[idx]; exists {
			return fmt.Errorf("hierarchy.%s column %q overlaps with %s", role, col, prev)
		}
		used[idx] = role
		return nil
	}
	if err := claim(h.ID, "id"); err != nil {
		return err
	}
	if h.Parent != "" && h.PathSep != "" {
		return fmt.Errorf("hierarchy.pathSep requires parent column to be empty")
	}
	if h.Parent != "" {
		if err := claim(h.Parent, "parent"); err != nil {
			return err
		}
	}
	if h.PathSep != "" {
		if !utf8.ValidString(h.PathSep) || len(h.PathSep) > 16 {
			return fmt.Errorf("hierarchy.pathSep must be valid UTF-8 up to 16 bytes")
		}
	}
	if err := claim(h.Value, "value"); err != nil {
		return err
	}
	if h.Label != "" {
		if err := claim(h.Label, "label"); err != nil {
			return err
		}
	}
	switch h.Sort {
	case "", "source", "descending", "ascending":
	default:
		return fmt.Errorf("hierarchy.sort must be source, descending or ascending")
	}
	if h.RootID != "" {
		if !utf8.ValidString(h.RootID) || len(h.RootID) > MaxHierarchyIDBytes {
			return fmt.Errorf("hierarchy.rootId must be valid UTF-8 up to %d bytes", MaxHierarchyIDBytes)
		}
	}
	return nil
}

type rawHierarchyNode struct {
	id             string
	parentID       string
	label          string
	ref            string
	parentRef      string
	valRef         string
	valBlankReason string
	hasExplicitVal bool
	explicitVal    float64
	explicitRow    bool
	synthetic      bool
	sourceOrder    int
	depth          int
	value          float64
	path           []string
	children       []*rawHierarchyNode
	pruned         bool
}

func previewHierarchyChart(ctx context.Context, wb *Workbook, sheet *Sheet, index int, chart Chart, r Range, columns []int, ref, seed string) (*ChartPreview, error) {
	hOpts := chart.Hierarchy
	sortMode := hOpts.Sort
	if sortMode == "" {
		sortMode = "source"
	}
	roleMap := map[int]string{}
	var roleCols []int
	idCol := ColumnIndex(hOpts.ID)
	roleMap[idCol] = "id"
	roleCols = append(roleCols, idCol)
	parentCol := -1
	if hOpts.Parent != "" {
		parentCol = ColumnIndex(hOpts.Parent)
		roleMap[parentCol] = "parent"
		roleCols = append(roleCols, parentCol)
	}
	valCol := ColumnIndex(hOpts.Value)
	roleMap[valCol] = "value"
	roleCols = append(roleCols, valCol)
	lblCol := -1
	if hOpts.Label != "" {
		lblCol = ColumnIndex(hOpts.Label)
		roleMap[lblCol] = "label"
		roleCols = append(roleCols, lblCol)
	}

	p := &ChartPreview{
		SeedRange: seed,
		Range:     ref,
		Series:    len(roleCols),
		Cells:     r.Rows() * len(columns),
		kind:      chart.Type,
		headers:   chart.Headers,
		Excluded:  map[string]int{},
	}
	if chart.SourceSheet != "" {
		p.SourceSheet = sheet.Name
	}

	eval := NewEvaluator(wb)
	read := func(cell Cell) (string, Value) {
		raw := sheet.Cells[cell.String()]
		if IsFormula(raw) {
			return raw, eval.Value(index, cell)
		}
		return raw, ParseInput(raw)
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

	hasher := sha256.New()
	chartHashText(hasher, sheet.Name)
	chartHashText(hasher, p.Range)
	chartHashText(hasher, chart.Type)
	chartHashText(hasher, chart.Headers)
	chartHashText(hasher, hOpts.ID)
	chartHashText(hasher, hOpts.Parent)
	chartHashText(hasher, hOpts.Value)
	chartHashText(hasher, hOpts.Label)
	chartHashText(hasher, sortMode)
	chartHashText(hasher, hOpts.RootID)
	chartHashText(hasher, hOpts.PathSep)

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
			hashCellValue(hasher, raw, v)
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
	p.Fingerprint = hex.EncodeToString(hasher.Sum(nil))

	recordExclusion := func(cellRef, reason, errText string) {
		p.Excluded[reason]++
		if len(p.Diagnostics) < maxChartDiagnostics {
			d := ChartDiagnostic{Ref: cellRef, Reason: reason}
			if reason == "error" {
				d.Error = errText
			}
			p.Diagnostics = append(p.Diagnostics, d)
		}
	}

	nodes := make([]*rawHierarchyNode, 0, min(max(0, p.Rows), MaxHierarchyNodes))
	nodeByID := make(map[string]*rawHierarchyNode)
	orderSeq := 0
	pathMode := hOpts.Parent == "" && hOpts.PathSep != ""

	addNode := func(n *rawHierarchyNode) error {
		if len(nodes) >= MaxHierarchyNodes {
			return fmt.Errorf("%s: hierarchy exceeds maximum of %d nodes", n.ref, MaxHierarchyNodes)
		}
		n.sourceOrder = orderSeq
		orderSeq++
		nodes = append(nodes, n)
		nodeByID[n.id] = n
		return nil
	}

	for row := first; row <= r.End.Row; row++ {
		if (row-first)%256 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		idCell := Cell{row, idCol}
		rawID, vID := read(idCell)
		idKind := chartValueType(rawID, vID)
		idText := vID.String()
		if idKind == "blank" || idKind == "formulaEmpty" || idKind == "error" || strings.TrimSpace(idText) == "" {
			reason := idKind
			if reason == "text" {
				reason = "blank"
			}
			recordExclusion(idCell.String(), reason, vID.Text)
			continue
		}
		if !utf8.ValidString(idText) || len(idText) > MaxHierarchyIDBytes {
			return nil, fmt.Errorf("%s: hierarchy node ID exceeds %d UTF-8 bytes", idCell, MaxHierarchyIDBytes)
		}

		valCell := Cell{row, valCol}
		rawVal, vVal := read(valCell)
		valKind := chartValueType(rawVal, vVal)
		var hasExplicitVal bool
		var explicitVal float64
		var valBlankReason string
		switch valKind {
		case "number":
			if math.IsNaN(vVal.Num) || math.IsInf(vVal.Num, 0) || vVal.Num < 0 {
				return nil, fmt.Errorf("%s: hierarchy value must be finite and nonnegative", valCell)
			}
			hasExplicitVal = true
			explicitVal = vVal.Num
		case "blank", "formulaEmpty":
			valBlankReason = valKind
		default:
			recordExclusion(valCell.String(), valKind, vVal.Text)
			continue
		}

		var labelText string
		if lblCol >= 0 {
			lblCell := Cell{row, lblCol}
			rawLbl, vLbl := read(lblCell)
			lblKind := chartValueType(rawLbl, vLbl)
			if lblKind == "error" {
				return nil, fmt.Errorf("%s: hierarchy label error %s", lblCell, vLbl.Text)
			}
			if lblKind != "blank" && lblKind != "formulaEmpty" {
				labelText = vLbl.String()
				if !utf8.ValidString(labelText) || len(labelText) > MaxHierarchyLabelBytes {
					return nil, fmt.Errorf("%s: hierarchy label exceeds %d UTF-8 bytes", lblCell, MaxHierarchyLabelBytes)
				}
			}
		}

		if pathMode {
			trimmed := strings.TrimPrefix(idText, hOpts.PathSep)
			segs := strings.Split(trimmed, hOpts.PathSep)
			if len(segs) == 0 {
				return nil, fmt.Errorf("%s: hierarchy path %q is empty", idCell, idText)
			}
			for _, seg := range segs {
				if strings.TrimSpace(seg) == "" {
					return nil, fmt.Errorf("%s: hierarchy path %q contains an empty segment", idCell, idText)
				}
			}
			if len(segs)-1 > MaxHierarchyDepth {
				return nil, fmt.Errorf("%s: hierarchy path %q exceeds maximum depth of %d", idCell, idText, MaxHierarchyDepth)
			}
			var ancestorID string
			for segIdx, seg := range segs {
				prevAncestor := ancestorID
				if segIdx == 0 {
					ancestorID = seg
				} else {
					ancestorID = prevAncestor + hOpts.PathSep + seg
				}
				if len(ancestorID) > MaxHierarchyIDBytes {
					return nil, fmt.Errorf("%s: hierarchy path ID %q exceeds %d UTF-8 bytes", idCell, ancestorID, MaxHierarchyIDBytes)
				}
				isTarget := segIdx == len(segs)-1
				existing := nodeByID[ancestorID]
				if !isTarget {
					if existing == nil {
						if err := addNode(&rawHierarchyNode{
							id:        ancestorID,
							parentID:  prevAncestor,
							label:     seg,
							ref:       idCell.String(),
							parentRef: idCell.String(),
							synthetic: true,
						}); err != nil {
							return nil, err
						}
					}
					continue
				}
				display := labelText
				if display == "" {
					display = seg
				}
				if existing != nil {
					if existing.explicitRow {
						return nil, fmt.Errorf("duplicate hierarchy node ID %q at %s and %s", ancestorID, existing.ref, idCell)
					}
					// Upgrade synthetic ancestor to explicit row.
					existing.explicitRow = true
					existing.synthetic = false
					existing.ref = idCell.String()
					existing.parentRef = idCell.String()
					existing.valRef = valCell.String()
					existing.valBlankReason = valBlankReason
					existing.hasExplicitVal = hasExplicitVal
					existing.explicitVal = explicitVal
					existing.label = display
				} else {
					if err := addNode(&rawHierarchyNode{
						id:             ancestorID,
						parentID:       prevAncestor,
						label:          display,
						ref:            idCell.String(),
						parentRef:      idCell.String(),
						valRef:         valCell.String(),
						valBlankReason: valBlankReason,
						hasExplicitVal: hasExplicitVal,
						explicitVal:    explicitVal,
						explicitRow:    true,
					}); err != nil {
						return nil, err
					}
				}
			}
			continue
		}

		// Parent ID mode (or flat roots when Parent == "").
		var parentID, parentRef string
		if parentCol >= 0 {
			pCell := Cell{row, parentCol}
			rawP, vP := read(pCell)
			pKind := chartValueType(rawP, vP)
			if pKind == "error" {
				return nil, fmt.Errorf("%s: hierarchy parent error %s", pCell, vP.Text)
			}
			if pKind != "blank" && pKind != "formulaEmpty" {
				pText := vP.String()
				if strings.TrimSpace(pText) != "" {
					if !utf8.ValidString(pText) || len(pText) > MaxHierarchyIDBytes {
						return nil, fmt.Errorf("%s: hierarchy parent ID exceeds %d UTF-8 bytes", pCell, MaxHierarchyIDBytes)
					}
					parentID = pText
					parentRef = pCell.String()
				}
			}
		}
		if prev, dup := nodeByID[idText]; dup {
			return nil, fmt.Errorf("duplicate hierarchy node ID %q at %s and %s", idText, prev.ref, idCell)
		}
		display := labelText
		if display == "" {
			display = idText
		}
		if err := addNode(&rawHierarchyNode{
			id:             idText,
			parentID:       parentID,
			label:          display,
			ref:            idCell.String(),
			parentRef:      parentRef,
			valRef:         valCell.String(),
			valBlankReason: valBlankReason,
			hasExplicitVal: hasExplicitVal,
			explicitVal:    explicitVal,
			explicitRow:    true,
		}); err != nil {
			return nil, err
		}
	}

	// Validate missing parents and self-loops before cycle DFS.
	for _, n := range nodes {
		if n.parentID == "" {
			continue
		}
		if n.parentID == n.id {
			return nil, fmt.Errorf("%s: hierarchy cycle detected at node %q (self-parent)", n.parentRef, n.id)
		}
		if _, exists := nodeByID[n.parentID]; !exists {
			return nil, fmt.Errorf("%s: missing parent %q for node %q", n.parentRef, n.parentID, n.id)
		}
	}

	// Detect cycles via 3-color traversal along parent pointers and compute depths.
	state := make(map[string]uint8, len(nodes)) // 0=unvisited, 1=visiting, 2=visited
	for _, start := range nodes {
		if state[start.id] == 2 {
			continue
		}
		var chain []*rawHierarchyNode
		cur := start
		for cur != nil && state[cur.id] != 2 {
			if state[cur.id] == 1 {
				// Cycle found: extract exact loop starting at cur.
				loopStart := 0
				for i, item := range chain {
					if item == cur {
						loopStart = i
						break
					}
				}
				cycleIDs := make([]string, 0, len(chain)-loopStart+1)
				for _, item := range chain[loopStart:] {
					cycleIDs = append(cycleIDs, item.id)
				}
				cycleIDs = append(cycleIDs, cur.id)
				offender := chain[loopStart]
				return nil, fmt.Errorf("%s: hierarchy cycle detected at node %q (%s)", offender.parentRef, offender.id, strings.Join(cycleIDs, " -> "))
			}
			state[cur.id] = 1
			chain = append(chain, cur)
			if cur.parentID == "" {
				cur = nil
			} else {
				cur = nodeByID[cur.parentID]
			}
		}
		baseDepth := -1
		if cur != nil {
			baseDepth = cur.depth
		}
		for i := len(chain) - 1; i >= 0; i-- {
			baseDepth++
			item := chain[i]
			item.depth = baseDepth
			state[item.id] = 2
			if item.depth > MaxHierarchyDepth {
				return nil, fmt.Errorf("%s: hierarchy node %q exceeds maximum depth of %d", item.ref, item.id, MaxHierarchyDepth)
			}
		}
	}

	// Attach children in source order and compute stable root-to-node drill paths.
	var topRoots []*rawHierarchyNode
	for _, n := range nodes {
		if n.parentID == "" {
			topRoots = append(topRoots, n)
		} else {
			parent := nodeByID[n.parentID]
			parent.children = append(parent.children, n)
		}
	}
	var buildPaths func(n *rawHierarchyNode, prefix []string)
	buildPaths = func(n *rawHierarchyNode, prefix []string) {
		path := make([]string, len(prefix)+1)
		copy(path, prefix)
		path[len(prefix)] = n.id
		n.path = path
		for _, child := range n.children {
			buildPaths(child, path)
		}
	}
	for _, root := range topRoots {
		buildPaths(root, nil)
	}

	// Prune blank leaves and reconcile internal node totals bottom-up.
	var reconcile func(n *rawHierarchyNode) (bool, error)
	reconcile = func(n *rawHierarchyNode) (bool, error) {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		if len(n.children) > 0 {
			kept := make([]*rawHierarchyNode, 0, len(n.children))
			var sum graphSum
			for _, child := range n.children {
				ok, err := reconcile(child)
				if err != nil {
					return false, err
				}
				if ok {
					kept = append(kept, child)
					sum.add(child.value)
				}
			}
			n.children = kept
			if len(kept) > 0 {
				childTotal := sum.total()
				if math.IsNaN(childTotal) || math.IsInf(childTotal, 0) {
					return false, fmt.Errorf("%s: reconciled total for node %q overflows finite numbers", n.ref, n.id)
				}
				if n.hasExplicitVal {
					tol := 1e-9 * math.Max(1, math.Max(math.Abs(n.explicitVal), math.Abs(childTotal)))
					if math.Abs(n.explicitVal-childTotal) > tol {
						return false, fmt.Errorf("%s: parent node %q value %s does not match sum of children %s",
							n.valRef, n.id,
							strconv.FormatFloat(n.explicitVal, 'g', -1, 64),
							strconv.FormatFloat(childTotal, 'g', -1, 64))
					}
				}
				n.value = childTotal
				return true, nil
			}
		}
		// Leaf node (either originally or after all blank children were pruned).
		if !n.hasExplicitVal {
			n.pruned = true
			if n.explicitRow {
				reason := n.valBlankReason
				if reason == "" {
					reason = "blank"
				}
				recordExclusion(n.valRef, reason, "")
			}
			return false, nil
		}
		n.value = n.explicitVal
		return true, nil
	}

	activeTopRoots := make([]*rawHierarchyNode, 0, len(topRoots))
	for _, root := range topRoots {
		ok, err := reconcile(root)
		if err != nil {
			return nil, err
		}
		if ok {
			activeTopRoots = append(activeTopRoots, root)
		}
	}

	// Resolve optional drill-down RootID against the reconciled active tree.
	activeRoots := activeTopRoots
	var drillPath []string
	if hOpts.RootID != "" {
		target, ok := nodeByID[hOpts.RootID]
		if !ok || target.pruned {
			return nil, fmt.Errorf("hierarchy.rootId %q was not found in the hierarchy", hOpts.RootID)
		}
		activeRoots = []*rawHierarchyNode{target}
		drillPath = slices.Clone(target.path)
	}

	// Sort siblings deterministically according to sortMode; drill paths stay invariant.
	sortSiblings := func(list []*rawHierarchyNode) {
		switch sortMode {
		case "descending":
			slices.SortStableFunc(list, func(a, b *rawHierarchyNode) int {
				if c := stdcmp.Compare(b.value, a.value); c != 0 {
					return c
				}
				return stdcmp.Compare(a.sourceOrder, b.sourceOrder)
			})
		case "ascending":
			slices.SortStableFunc(list, func(a, b *rawHierarchyNode) int {
				if c := stdcmp.Compare(a.value, b.value); c != 0 {
					return c
				}
				return stdcmp.Compare(a.sourceOrder, b.sourceOrder)
			})
		default:
			slices.SortStableFunc(list, func(a, b *rawHierarchyNode) int {
				return stdcmp.Compare(a.sourceOrder, b.sourceOrder)
			})
		}
	}
	var sortSubtree func(list []*rawHierarchyNode)
	sortSubtree = func(list []*rawHierarchyNode) {
		sortSiblings(list)
		for _, item := range list {
			if len(item.children) > 0 {
				sortSubtree(item.children)
			}
		}
	}
	sortSubtree(activeRoots)

	// Measure total value and relative depth of the active view.
	var totalSum graphSum
	for _, root := range activeRoots {
		totalSum.add(root.value)
	}
	totalValue := totalSum.total()
	if math.IsNaN(totalValue) || math.IsInf(totalValue, 0) {
		return nil, fmt.Errorf("hierarchy total overflows finite numbers")
	}

	maxRelDepth := 0
	var countNodes int
	var measure func(n *rawHierarchyNode, relDepth int)
	measure = func(n *rawHierarchyNode, relDepth int) {
		countNodes++
		if relDepth > maxRelDepth {
			maxRelDepth = relDepth
		}
		for _, child := range n.children {
			measure(child, relDepth+1)
		}
	}
	for _, root := range activeRoots {
		measure(root, 0)
	}

	// Compute deterministic geometry and flatten into pre-order scene nodes.
	sceneNodes := make([]HierarchyNode, 0, countNodes)
	summary := HierarchySummary{
		Kind:       chart.Type,
		RootCount:  len(activeRoots),
		MaxDepth:   maxRelDepth,
		TotalValue: totalValue,
		Sort:       sortMode,
		RootID:     hOpts.RootID,
		DrillPath:  drillPath,
		PathMode:   pathMode,
	}

	if chart.Type == "treemap" {
		layoutTreemapNodes(activeRoots, totalValue, 0, 0, 1, 1, 0, &sceneNodes)
	} else {
		const sunburstInnerStart = 0.18
		rings := float64(maxRelDepth + 1)
		ringWidth := (1.0 - sunburstInnerStart) / rings
		layoutSunburstNodes(activeRoots, totalValue, 0, 2*math.Pi, sunburstInnerStart, ringWidth, 0, &sceneNodes)
	}

	summary.NodeCount = len(sceneNodes)
	for _, node := range sceneNodes {
		if node.Leaf {
			summary.LeafCount++
			p.include(node.Value)
		}
		if node.Value == 0 {
			summary.ZeroCount++
		}
	}

	p.Hierarchy = &summary
	p.hierarchy = &hierarchySceneData{
		kind:    chart.Type,
		options: hOpts.Clone(),
		nodes:   sceneNodes,
	}
	finishHierarchyPreview(p, len(columns))
	return p, ctx.Err()
}

type rectBox struct{ x, y, w, h float64 }

// squarifyPartition partitions (rx, ry, rw, rh) among positive-valued items using
// Bruls-Huizing-van Wijk squarification with exact area conservation: each
// positive node's area equals (rw*rh) * (node.value / totalVal). Zero-valued
// items receive zero-area degenerate boxes at (rx, ry).
func squarifyPartition(items []*rawHierarchyNode, totalVal, rx, ry, rw, rh float64) []rectBox {
	out := make([]rectBox, len(items))
	if totalVal <= 0 || rw <= 0 || rh <= 0 {
		for i := range out {
			out[i] = rectBox{x: rx, y: ry}
		}
		return out
	}
	posIdx := make([]int, 0, len(items))
	for i, it := range items {
		if it.value > 0 {
			posIdx = append(posIdx, i)
		} else {
			out[i] = rectBox{x: rx, y: ry}
		}
	}
	if len(posIdx) == 0 {
		return out
	}

	// Evaluate worst aspect ratio of a strip of values occupying fraction
	// stripVal/remVal of a rectangle (remW x remH) along its shorter side.
	worstAspect := func(strip []int, stripVal, remVal, remW, remH float64) float64 {
		if stripVal <= 0 || remVal <= 0 || remW <= 0 || remH <= 0 {
			return math.Inf(1)
		}
		frac := stripVal / remVal
		var thick, span float64
		if remW >= remH {
			thick = remW * frac
			span = remH
		} else {
			thick = remH * frac
			span = remW
		}
		if thick <= 0 || span <= 0 {
			return math.Inf(1)
		}
		worst := 0.0
		for _, idx := range strip {
			length := span * (items[idx].value / stripVal)
			if length <= 0 {
				continue
			}
			ratio := math.Max(thick/length, length/thick)
			if ratio > worst {
				worst = ratio
			}
		}
		return worst
	}

	remX, remY, remW, remH := rx, ry, rw, rh
	remVal := totalVal
	k := 0
	for k < len(posIdx) {
		strip := []int{posIdx[k]}
		stripVal := items[posIdx[k]].value
		best := worstAspect(strip, stripVal, remVal, remW, remH)
		k++
		for k < len(posIdx) {
			nextIdx := posIdx[k]
			candVal := stripVal + items[nextIdx].value
			strip = append(strip, nextIdx)
			cand := worstAspect(strip, candVal, remVal, remW, remH)
			if cand <= best+1e-12 {
				stripVal = candVal
				best = cand
				k++
			} else {
				strip = strip[:len(strip)-1]
				break
			}
		}
		isLastStrip := k == len(posIdx)
		frac := stripVal / remVal
		if isLastStrip || frac > 1 {
			frac = 1
		}
		if remW >= remH {
			stripW := remW * frac
			if isLastStrip {
				stripW = remW
			}
			curY := remY
			for j, idx := range strip {
				var itemH float64
				if j == len(strip)-1 {
					itemH = (remY + remH) - curY
				} else {
					itemH = remH * (items[idx].value / stripVal)
				}
				if itemH < 0 {
					itemH = 0
				}
				out[idx] = rectBox{x: remX, y: curY, w: stripW, h: itemH}
				curY += itemH
			}
			remX += stripW
			remW -= stripW
		} else {
			stripH := remH * frac
			if isLastStrip {
				stripH = remH
			}
			curX := remX
			for j, idx := range strip {
				var itemW float64
				if j == len(strip)-1 {
					itemW = (remX + remW) - curX
				} else {
					itemW = remW * (items[idx].value / stripVal)
				}
				if itemW < 0 {
					itemW = 0
				}
				out[idx] = rectBox{x: curX, y: remY, w: itemW, h: stripH}
				curX += itemW
			}
			remY += stripH
			remH -= stripH
		}
		remVal -= stripVal
		if remVal < 0 {
			remVal = 0
		}
	}
	return out
}

func layoutTreemapNodes(siblings []*rawHierarchyNode, viewTotal, rx, ry, rw, rh float64, depth int, out *[]HierarchyNode) {
	var sibSum graphSum
	for _, n := range siblings {
		sibSum.add(n.value)
	}
	boxes := squarifyPartition(siblings, sibSum.total(), rx, ry, rw, rh)
	for i, n := range siblings {
		box := boxes[i]
		share := 0.0
		if viewTotal > 0 {
			share = n.value / viewTotal
		}
		*out = append(*out, HierarchyNode{
			ID:        n.id,
			ParentID:  n.parentID,
			Label:     n.label,
			Ref:       n.ref,
			Depth:     depth,
			Value:     n.value,
			Share:     share,
			Leaf:      len(n.children) == 0,
			Synthetic: n.synthetic,
			Path:      slices.Clone(n.path),
			X:         box.x,
			Y:         box.y,
			W:         box.w,
			H:         box.h,
		})
		if len(n.children) > 0 {
			layoutTreemapNodes(n.children, viewTotal, box.x, box.y, box.w, box.h, depth+1, out)
		}
	}
}

func layoutSunburstNodes(siblings []*rawHierarchyNode, viewTotal, startAngle, endAngle, innerStart, ringWidth float64, depth int, out *[]HierarchyNode) {
	var sibSum graphSum
	for _, n := range siblings {
		sibSum.add(n.value)
	}
	parentTotal := sibSum.total()
	innerR := innerStart + float64(depth)*ringWidth
	outerR := innerStart + float64(depth+1)*ringWidth
	totalSpan := endAngle - startAngle
	cur := startAngle
	lastPos := -1
	for i, n := range siblings {
		if n.value > 0 {
			lastPos = i
		}
	}
	for i, n := range siblings {
		a0 := cur
		a1 := cur
		if parentTotal > 0 && n.value > 0 {
			if i == lastPos {
				a1 = endAngle
			} else {
				a1 = cur + totalSpan*(n.value/parentTotal)
			}
			cur = a1
		}
		share := 0.0
		if viewTotal > 0 {
			share = n.value / viewTotal
		}
		*out = append(*out, HierarchyNode{
			ID:         n.id,
			ParentID:   n.parentID,
			Label:      n.label,
			Ref:        n.ref,
			Depth:      depth,
			Value:      n.value,
			Share:      share,
			Leaf:       len(n.children) == 0,
			Synthetic:  n.synthetic,
			Path:       slices.Clone(n.path),
			StartAngle: a0,
			EndAngle:   a1,
			InnerR:     innerR,
			OuterR:     outerR,
		})
		if len(n.children) > 0 {
			layoutSunburstNodes(n.children, viewTotal, a0, a1, innerStart, ringWidth, depth+1, out)
		}
	}
}

func finishHierarchyPreview(p *ChartPreview, colCount int) {
	scope := p.Range
	if len(scope) > 32 {
		scope = fmt.Sprintf("%d selected columns", colCount)
	}
	h := p.Hierarchy
	nodeWord, leafWord := "nodes", "leaves"
	if h.NodeCount == 1 {
		nodeWord = "node"
	}
	if h.LeafCount == 1 {
		leafWord = "leaf"
	}
	p.Summary = fmt.Sprintf("%s · %d %s · %d %s · total %s",
		scope, h.NodeCount, nodeWord, h.LeafCount, leafWord,
		strconv.FormatFloat(h.TotalValue, 'g', -1, 64))
	if p.Header {
		p.Summary += " · first row is a header"
	}
	if h.TotalValue == 0 && h.NodeCount > 0 {
		p.Warnings = append(p.Warnings, "Hierarchy total is zero. All nodes have zero value.")
	}
	totalExcluded := 0
	for _, count := range p.Excluded {
		totalExcluded += count
	}
	if totalExcluded > len(p.Diagnostics) {
		p.Warnings = append(p.Warnings, fmt.Sprintf("First %d exclusions shown. Counts cover the full range.", maxChartDiagnostics))
	}
}

func (h *hierarchySceneData) cacheBytes() int64 {
	if h == nil {
		return 0
	}
	n := int64(4096)
	for _, node := range h.nodes {
		n += int64(220 + len(node.ID) + len(node.ParentID) + len(node.Label) + len(node.Ref))
		for _, seg := range node.Path {
			n += int64(16 + len(seg))
		}
	}
	return n
}

func (p *ChartPreview) matchesHierarchyOptions(c Chart) bool {
	if p == nil || p.hierarchy == nil || p.Hierarchy == nil {
		return false
	}
	if p.hierarchy.kind != c.Type {
		return false
	}
	return reflect.DeepEqual(p.hierarchy.options, c.Hierarchy)
}

func cloneHierarchyNodes(src []HierarchyNode) []HierarchyNode {
	out := make([]HierarchyNode, len(src))
	for i, n := range src {
		n.Path = slices.Clone(n.Path)
		out[i] = n
	}
	return out
}

// HierarchyPage returns a byte-bounded, independent copy of the computed
// hierarchy scene starting at offset in [0, NodeCount]. Every returned page
// marshals strictly within MaxHierarchyPageBytes (220 KiB < 224 KiB bridge cap).
func (p *ChartPreview) HierarchyPage(ctx context.Context, sequence, offset int) (HierarchyScenePage, error) {
	if err := ctx.Err(); err != nil {
		return HierarchyScenePage{}, err
	}
	if p == nil || p.hierarchy == nil || p.Hierarchy == nil {
		return HierarchyScenePage{}, fmt.Errorf("chart preview does not contain a hierarchy scene")
	}
	totalItems := len(p.hierarchy.nodes)
	if sequence < 0 || offset < 0 || offset > totalItems {
		return HierarchyScenePage{}, fmt.Errorf("expected a nonnegative sequence and valid hierarchy offset")
	}
	summary := *p.Hierarchy
	summary.DrillPath = slices.Clone(p.Hierarchy.DrillPath)
	base := HierarchyScenePage{
		Sequence:   sequence,
		Offset:     offset,
		TotalItems: totalItems,
		Summary:    summary,
	}
	if offset == totalItems {
		return base, nil
	}

	budget := MaxHierarchyPageBytes - 1024
	for _, seg := range summary.DrillPath {
		budget -= len(seg) + 8
	}
	end := offset
	for end < totalItems {
		node := p.hierarchy.nodes[end]
		est := 260 + len(node.ID) + len(node.ParentID) + len(node.Label) + len(node.Ref)
		for _, seg := range node.Path {
			est += len(seg) + 6
		}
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
			return HierarchyScenePage{}, err
		}
		page := base
		if end < totalItems {
			next := end
			page.NextOffset = &next
		}
		page.Nodes = cloneHierarchyNodes(p.hierarchy.nodes[offset:end])
		raw, err := json.Marshal(page)
		if err != nil {
			return HierarchyScenePage{}, err
		}
		if err := ctx.Err(); err != nil {
			return HierarchyScenePage{}, err
		}
		if len(raw) <= MaxHierarchyPageBytes {
			return page, nil
		}
		if end-offset <= 1 {
			return HierarchyScenePage{}, fmt.Errorf("hierarchy item %d exceeds the page byte limit", offset)
		}
		end = offset + (end-offset)/2
	}
}
