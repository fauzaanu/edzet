package spreadsheets

import (
	"math"
	"math/rand/v2"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Recursion and dynamic array bounds for untrusted workbooks.
const (
	// maxEvalDepth is how many formula cells may be waiting on one another.
	// A reference past it is #REF!.
	maxEvalDepth = 512
	// maxNodeDepth bounds the syntax tree nodes being evaluated at once,
	// across those cells, such as one very long chain of operators.
	maxNodeDepth = 8192
	// maxArrayCells and maxArrayDim bound dynamic array materialization and
	// broadcasting so untrusted workbooks cannot OOM.
	maxArrayCells = 100000
	maxArrayDim   = 10000
	// maxLambdaDepth bounds recursive LAMBDA invocations.
	maxLambdaDepth = 128
)

// EvalOptions configures optional runtime hooks for deterministic evaluation,
// testing, diffs, and exports.
type EvalOptions struct {
	Now          func() time.Time
	Rand         func() float64
	Date1904     *bool
	ScriptCache  map[string]ScriptResult
	ScriptRunner ScriptRunnerFunc
}

// Evaluator computes cell values of a workbook on demand and caches them.
// Cells that depend on each other in a cycle evaluate to #CYCLE!, whichever
// cell is computed first; cells that only read a cycle see that error.
type Evaluator struct {
	wb             *Workbook
	values         map[cellKey]Value
	parsed         map[string]parsedFormula
	active         map[cellKey]int // cells being computed, by stack position
	stack          []cellKey
	cycle          map[cellKey]bool
	indexes        []sheetIndex
	spills         []sheetSpills
	sheetByName    map[string]int
	exactLookups   map[lookupVecKey]*exactLookupIndex
	wildcards      map[string]*regexp.Regexp
	depth          int // syntax tree nodes being evaluated
	lambdaDepth    int // active LAMBDA call nesting depth
	env            *lexicalEnv
	currentCell    Cell
	currentSheet   int
	hasCurrentCell bool
	nowFn          func() time.Time
	nowCached      time.Time
	hasNow         bool
	randFn         func() float64
	date1904       bool
	scriptCache    map[string]ScriptResult
	scriptRunner   ScriptRunnerFunc
}

type arrayVal struct {
	rows  int
	cols  int
	cells []Value // row-major, len == rows * cols
}

type lambdaVal struct {
	params []string
	body   node
	sheet  int
	env    *lexicalEnv
}

type lexicalBinding struct {
	op      operand
	omitted bool
}

type lexicalEnv struct {
	parent   *lexicalEnv
	bindings map[string]lexicalBinding
}

type spillRegion struct {
	anchor Cell
	rng    Range
	arr    *arrayVal
}

type sheetSpills struct {
	claims     map[uint64]Value        // non-anchor spilled target pos -> Value
	owners     map[uint64]Cell         // non-anchor spilled target pos -> anchor Cell
	regions    map[uint64]*spillRegion // anchor pos -> active multi-cell spill region
	regionList []*spillRegion          // active spill regions for cache-friendly bbox checks
	spillErrs  map[uint64]bool         // anchor pos -> true when anchor failed with #SPILL!
	minRow     int                     // inclusive minimum row across active spill regions
	minCol     int                     // inclusive minimum col across active spill regions
	maxRow     int                     // exclusive maximum row across active spill regions
	maxCol     int                     // exclusive maximum col across active spill regions
	allEnsured bool                    // true once every spill candidate on the sheet is evaluated
}

func (sp *sheetSpills) recomputeBounds() {
	if len(sp.regionList) == 0 {
		sp.minRow, sp.minCol, sp.maxRow, sp.maxCol = 0, 0, 0, 0
		return
	}
	sp.minRow = sp.regionList[0].rng.Start.Row
	sp.minCol = sp.regionList[0].rng.Start.Col
	sp.maxRow = sp.regionList[0].rng.End.Row + 1
	sp.maxCol = sp.regionList[0].rng.End.Col + 1
	for _, reg := range sp.regionList[1:] {
		if reg.rng.Start.Row < sp.minRow {
			sp.minRow = reg.rng.Start.Row
		}
		if reg.rng.Start.Col < sp.minCol {
			sp.minCol = reg.rng.Start.Col
		}
		if reg.rng.End.Row+1 > sp.maxRow {
			sp.maxRow = reg.rng.End.Row + 1
		}
		if reg.rng.End.Col+1 > sp.maxCol {
			sp.maxCol = reg.rng.End.Col + 1
		}
	}
}

type clippedSpill struct {
	r0, r1, c0, c1 int
	anchor         Cell
}

type parsedFormula struct {
	root node
	err  error
}

// cellKey packs (sheet, row, col) into a single uint64 for fast64 map lookups
// without allocating A1 strings.
type cellKey uint64

func packCellKey(sheet int, cell Cell) cellKey {
	return cellKey(uint64(sheet)<<40 | uint64(cell.Row)<<16 | uint64(cell.Col))
}

func packCellPos(cell Cell) uint64 {
	return uint64(cell.Row)<<16 | uint64(cell.Col)
}

type lookupVecKey struct {
	sheet    int
	r        Range
	vertical bool
}

type lookupScalarKey struct {
	kind Kind
	num  float64
	text string
	b    bool
}

type exactLookupIndex struct {
	entries   map[lookupScalarKey]int
	positions []int
	posIdx    int
}

// sheetIndex lists a sheet's non-empty cells, sorted in row order, its raw
// text keyed by packed position, and its used extent.
type sheetIndex struct {
	ready                bool
	cells                []Cell
	formulas             []Cell
	spillCandidatesReady bool
	spillCandidates      []Cell
	raw                  map[uint64]string
	rows, cols           int
	lookups              int
}

func NewEvaluator(wb *Workbook) *Evaluator {
	return NewEvaluatorWithOptions(wb, EvalOptions{})
}

func NewEvaluatorWithOptions(wb *Workbook, opts EvalOptions) *Evaluator {
	date1904 := wb != nil && wb.Date1904
	if opts.Date1904 != nil {
		date1904 = *opts.Date1904
	}
	scriptCache := opts.ScriptCache
	if scriptCache == nil && wb != nil && len(wb.ScriptCache) > 0 {
		scriptCache = wb.ScriptCache
	}
	e := &Evaluator{
		wb:           wb,
		values:       map[cellKey]Value{},
		parsed:       map[string]parsedFormula{},
		active:       map[cellKey]int{},
		cycle:        map[cellKey]bool{},
		indexes:      make([]sheetIndex, len(wb.Sheets)),
		spills:       make([]sheetSpills, len(wb.Sheets)),
		nowFn:        opts.Now,
		randFn:       opts.Rand,
		date1904:     date1904,
		scriptCache:  scriptCache,
		scriptRunner: opts.ScriptRunner,
	}
	if len(wb.Sheets) > 4 {
		e.sheetByName = make(map[string]int, len(wb.Sheets))
		for i, s := range wb.Sheets {
			if s != nil {
				low := strings.ToLower(s.Name)
				if _, exists := e.sheetByName[low]; !exists {
					e.sheetByName[low] = i
				}
			}
		}
	}
	return e
}

func (e *Evaluator) evalCell() Cell {
	if e.hasCurrentCell {
		return e.currentCell
	}
	return Cell{Row: 0, Col: 0}
}

func (e *Evaluator) now() time.Time {
	if e.nowFn != nil {
		return e.nowFn()
	}
	if !e.hasNow {
		e.nowCached = time.Now()
		e.hasNow = true
	}
	return e.nowCached
}

func (e *Evaluator) rand() float64 {
	if e.randFn != nil {
		return e.randFn()
	}
	return rand.Float64()
}

func (e *Evaluator) isRowHidden(sheet, row int) bool {
	if sheet < 0 || sheet >= len(e.wb.Sheets) || e.wb.Sheets[sheet] == nil {
		return false
	}
	rows := e.wb.Sheets[sheet].Rows
	if len(rows) == 0 {
		return false
	}
	h, ok := rows[strconv.Itoa(row+1)]
	return ok && h == 0
}

func (e *Evaluator) rawCell(sheet int, cell Cell) string {
	idx := &e.indexes[sheet]
	if idx.ready {
		return idx.raw[packCellPos(cell)]
	}
	idx.lookups++
	if idx.lookups >= 32 {
		return e.index(sheet).raw[packCellPos(cell)]
	}
	return e.wb.Sheets[sheet].Cells[cell.String()]
}

func (e *Evaluator) wildcardRegex(pattern string) *regexp.Regexp {
	if e.wildcards != nil {
		if re, ok := e.wildcards[pattern]; ok {
			return re
		}
	} else {
		e.wildcards = make(map[string]*regexp.Regexp)
	}
	re := wildcard(pattern)
	e.wildcards[pattern] = re
	return re
}

func (e *Evaluator) parseFormulaCached(src string) parsedFormula {
	parsed, ok := e.parsed[src]
	if !ok {
		root, err := ParseFormula(src)
		parsed = parsedFormula{root, err}
		e.parsed[src] = parsed
	}
	return parsed
}

func (e *Evaluator) lookupEnv(name string) (lexicalBinding, bool) {
	if e.env == nil {
		return lexicalBinding{}, false
	}
	key := strings.ToUpper(name)
	for cur := e.env; cur != nil; cur = cur.parent {
		if b, ok := cur.bindings[key]; ok {
			return b, true
		}
	}
	return lexicalBinding{}, false
}

func maySpillFunc(name string) bool {
	switch name {
	case "FILTER", "SORT", "SORTBY", "UNIQUE", "SEQUENCE", "TOCOL", "TOROW",
		"VSTACK", "HSTACK", "TAKE", "DROP", "CHOOSECOLS", "CHOOSEROWS",
		"TRANSPOSE", "FREQUENCY", "SPLIT", "TEXTSPLIT", "XLOOKUP",
		"LET", "LAMBDA", "MAP", "REDUCE", "SCAN", "BYROW", "BYCOL", "MAKEARRAY",
		"GO", "PYTHON", "PY", "R":
		return true
	}
	return false
}

func isArrayExprNode(n node) bool {
	if _, ok := n.(rangeNode); ok {
		return true
	}
	return maySpillNode(n)
}

func maySpillNode(n node) bool {
	switch n := n.(type) {
	case arrayLiteralNode, spillRefNode, invokeNode, identNode:
		return true
	case unaryNode:
		return isArrayExprNode(n.x)
	case percentNode:
		return isArrayExprNode(n.x)
	case binaryNode:
		return isArrayExprNode(n.l) || isArrayExprNode(n.r)
	case callNode:
		if maySpillFunc(n.name) {
			return true
		}
		switch n.name {
		case "IF", "IFERROR", "IFNA", "IFS", "SWITCH", "CHOOSE":
			for _, arg := range n.args {
				if maySpillNode(arg) {
					return true
				}
			}
			return false
		}
		if _, known := functions[n.name]; !known {
			return true
		}
		return false
	}
	return false
}

func (e *Evaluator) spillCandidates(sheet int) []Cell {
	idx := e.index(sheet)
	if idx.spillCandidatesReady {
		return idx.spillCandidates
	}
	idx.spillCandidatesReady = true
	if len(idx.formulas) == 0 {
		return nil
	}
	for _, cell := range idx.formulas {
		raw := idx.raw[packCellPos(cell)]
		if !IsFormula(raw) {
			continue
		}
		parsed := e.parseFormulaCached(raw[1:])
		if parsed.err == nil && maySpillNode(parsed.root) {
			idx.spillCandidates = append(idx.spillCandidates, cell)
		}
	}
	return idx.spillCandidates
}

func (e *Evaluator) ensureSpillsUpTo(sheet, maxRow, maxCol int) {
	sp := &e.spills[sheet]
	if sp.allEnsured {
		return
	}
	cands := e.spillCandidates(sheet)
	if len(cands) == 0 {
		sp.allEnsured = true
		return
	}
	allDone := true
	for _, cand := range cands {
		if cand.Row > maxRow {
			allDone = false
			break
		}
		if cand.Col > maxCol {
			allDone = false
			continue
		}
		key := packCellKey(sheet, cand)
		if _, done := e.values[key]; done {
			continue
		}
		if _, act := e.active[key]; act {
			allDone = false
			continue
		}
		e.Value(sheet, cand)
		if _, done := e.values[key]; !done {
			allDone = false
		}
	}
	if allDone {
		sp.allEnsured = true
	}
}

func finalizeCellValue(v Value) Value {
	if v.Kind == KindEmpty {
		return Number(0)
	}
	return v
}

func (e *Evaluator) commitSpill(sheet int, anchor Cell, arr *arrayVal) Value {
	sp := &e.spills[sheet]
	anchorPos := packCellPos(anchor)
	if arr.rows <= 0 || arr.cols <= 0 {
		return Error(ErrCalc)
	}
	if anchor.Row+arr.rows > MaxRows || anchor.Col+arr.cols > MaxColumns {
		if sp.spillErrs == nil {
			sp.spillErrs = make(map[uint64]bool)
		}
		sp.spillErrs[anchorPos] = true
		return Error(ErrSpill)
	}
	endRow := anchor.Row + arr.rows - 1
	endCol := anchor.Col + arr.cols - 1

	// Evaluate any earlier spill candidates in deterministic row-major order that
	// could claim a cell inside this footprint, so collision resolution never
	// depends on cell query order.
	for _, cand := range e.spillCandidates(sheet) {
		if cand.Row > anchor.Row || (cand.Row == anchor.Row && cand.Col >= anchor.Col) {
			break
		}
		if cand.Row > endRow || cand.Col > endCol {
			continue
		}
		ckey := packCellKey(sheet, cand)
		if _, done := e.values[ckey]; done {
			continue
		}
		if _, act := e.active[ckey]; act {
			continue
		}
		e.Value(sheet, cand)
	}

	// Verify no target cell (excluding anchor) is obstructed by raw input or an
	// existing active spill.
	for dr := 0; dr < arr.rows; dr++ {
		for dc := 0; dc < arr.cols; dc++ {
			if dr == 0 && dc == 0 {
				continue
			}
			target := Cell{Row: anchor.Row + dr, Col: anchor.Col + dc}
			if e.rawCell(sheet, target) != "" {
				if sp.spillErrs == nil {
					sp.spillErrs = make(map[uint64]bool)
				}
				sp.spillErrs[anchorPos] = true
				return Error(ErrSpill)
			}
			if sp.owners != nil {
				if _, taken := sp.owners[packCellPos(target)]; taken {
					if sp.spillErrs == nil {
						sp.spillErrs = make(map[uint64]bool)
					}
					sp.spillErrs[anchorPos] = true
					return Error(ErrSpill)
				}
			}
		}
	}

	if sp.claims == nil {
		sp.claims = make(map[uint64]Value)
		sp.owners = make(map[uint64]Cell)
		sp.regions = make(map[uint64]*spillRegion)
	}
	rng := Range{Start: anchor, End: Cell{Row: endRow, Col: endCol}}
	if prev, exists := sp.regions[anchorPos]; exists {
		*prev = spillRegion{anchor: anchor, rng: rng, arr: arr}
		sp.recomputeBounds()
	} else {
		reg := &spillRegion{anchor: anchor, rng: rng, arr: arr}
		sp.regions[anchorPos] = reg
		if len(sp.regionList) == 0 {
			sp.minRow = anchor.Row
			sp.minCol = anchor.Col
		} else {
			if anchor.Row < sp.minRow {
				sp.minRow = anchor.Row
			}
			if anchor.Col < sp.minCol {
				sp.minCol = anchor.Col
			}
		}
		sp.regionList = append(sp.regionList, reg)
		if endRow+1 > sp.maxRow {
			sp.maxRow = endRow + 1
		}
		if endCol+1 > sp.maxCol {
			sp.maxCol = endCol + 1
		}
	}
	for dr := 0; dr < arr.rows; dr++ {
		for dc := 0; dc < arr.cols; dc++ {
			if dr == 0 && dc == 0 {
				continue
			}
			target := Cell{Row: anchor.Row + dr, Col: anchor.Col + dc}
			pos := packCellPos(target)
			v := finalizeCellValue(arr.cells[dr*arr.cols+dc])
			sp.claims[pos] = v
			sp.owners[pos] = anchor
			e.values[packCellKey(sheet, target)] = v
		}
	}
	return finalizeCellValue(arr.cells[0])
}

// Value returns the evaluated value of a cell.
func (e *Evaluator) Value(sheet int, cell Cell) Value {
	key := packCellKey(sheet, cell)
	if value, ok := e.values[key]; ok {
		return value
	}
	if len(e.active) > 0 {
		if position, ok := e.active[key]; ok {
			for _, member := range e.stack[position:] {
				e.cycle[member] = true
			}
			return Error(ErrCycle)
		}
	}
	raw := e.rawCell(sheet, cell)
	if raw == "" {
		sp := &e.spills[sheet]
		pos := packCellPos(cell)
		if sp.claims != nil {
			if v, ok := sp.claims[pos]; ok {
				return v
			}
		}
		if len(e.spillCandidates(sheet)) > 0 {
			e.ensureSpillsUpTo(sheet, cell.Row, cell.Col)
			if sp.claims != nil {
				if v, ok := sp.claims[pos]; ok {
					return v
				}
			}
		}
		return Value{}
	}
	if !IsFormula(raw) {
		value := ParseInput(raw)
		e.values[key] = value
		return value
	}
	if len(e.stack) >= maxEvalDepth {
		// Not cached: asked for directly, this cell may well evaluate.
		return Error(ErrRef)
	}
	e.active[key] = len(e.stack)
	e.stack = append(e.stack, key)
	prevCell, prevSheet, prevHas := e.currentCell, e.currentSheet, e.hasCurrentCell
	prevEnv := e.env
	e.currentCell = cell
	e.currentSheet = sheet
	e.hasCurrentCell = true
	e.env = nil
	value := e.formulaForCell(sheet, cell, raw[1:])
	e.env = prevEnv
	e.currentCell, e.currentSheet, e.hasCurrentCell = prevCell, prevSheet, prevHas
	e.stack = e.stack[:len(e.stack)-1]
	delete(e.active, key)
	if len(e.cycle) > 0 && e.cycle[key] {
		value = Error(ErrCycle)
	}
	e.values[key] = value
	return value
}

func (e *Evaluator) formulaForCell(sheet int, cell Cell, src string) Value {
	parsed := e.parseFormulaCached(src)
	if parsed.err != nil {
		return Error(ErrParse)
	}
	op := e.eval(sheet, parsed.root)
	key := packCellKey(sheet, cell)
	if len(e.cycle) > 0 && e.cycle[key] {
		return Error(ErrCycle)
	}
	if op.lambda != nil {
		return Error(ErrCalc)
	}
	if op.arr != nil {
		if op.arr.rows == 0 || op.arr.cols == 0 {
			return Error(ErrCalc)
		}
		if op.arr.rows == 1 && op.arr.cols == 1 {
			return finalizeCellValue(op.arr.cells[0])
		}
		return e.commitSpill(sheet, cell, op.arr)
	}
	if op.isRange {
		if op.rng.spill && (op.rng.rows() > 1 || op.rng.cols() > 1) {
			arr, errVal := rangeToArray(e, op.rng)
			if errVal != nil {
				return *errVal
			}
			return e.commitSpill(sheet, cell, arr)
		}
		return finalizeCellValue(op.rng.scalar(e))
	}
	return finalizeCellValue(op.value)
}

// Formula evaluates formula text (without "=") in the context of a sheet.
func (e *Evaluator) formula(sheet int, src string) Value {
	parsed := e.parseFormulaCached(src)
	if parsed.err != nil {
		return Error(ErrParse)
	}
	op := e.eval(sheet, parsed.root)
	if op.lambda != nil {
		return Error(ErrCalc)
	}
	if op.arr != nil {
		if len(op.arr.cells) == 0 {
			return Error(ErrCalc)
		}
		return finalizeCellValue(op.arr.cells[0])
	}
	if op.isRange {
		return finalizeCellValue(op.rng.scalar(e))
	}
	return finalizeCellValue(op.value)
}

// Evaluate computes a formula (without "=") against the workbook from a sheet.
func (e *Evaluator) Evaluate(sheet int, src string) Value { return e.formula(sheet, src) }

func (e *Evaluator) index(sheet int) *sheetIndex {
	index := &e.indexes[sheet]
	if !index.ready {
		index.ready = true
		cells := e.wb.Sheets[sheet].Cells
		index.cells = make([]Cell, 0, len(cells))
		index.raw = make(map[uint64]string, len(cells))
		for ref, raw := range cells {
			if raw == "" {
				continue
			}
			if cell, err := ParseCell(ref); err == nil {
				index.cells = append(index.cells, cell)
				index.raw[packCellPos(cell)] = raw
				index.rows = max(index.rows, cell.Row+1)
				index.cols = max(index.cols, cell.Col+1)
			}
		}
		sort.Slice(index.cells, func(i, j int) bool {
			a, b := index.cells[i], index.cells[j]
			return a.Row < b.Row || a.Row == b.Row && a.Col < b.Col
		})
		for _, cell := range index.cells {
			if IsFormula(index.raw[packCellPos(cell)]) {
				index.formulas = append(index.formulas, cell)
			}
		}
	}
	return index
}

func (idx *sheetIndex) rowSlice(startRow, endRow int) []Cell {
	cells := idx.cells
	if len(cells) == 0 || startRow > endRow {
		return nil
	}
	lo := sort.Search(len(cells), func(i int) bool {
		return cells[i].Row >= startRow
	})
	if lo >= len(cells) || cells[lo].Row > endRow {
		return nil
	}
	hi := lo + sort.Search(len(cells)-lo, func(i int) bool {
		return cells[lo+i].Row > endRow
	})
	return cells[lo:hi]
}

// operand is an evaluated argument: a scalar value, range, 2D array, or LAMBDA.
type operand struct {
	value   Value
	isRange bool
	rng     rangeRef
	arr     *arrayVal
	lambda  *lambdaVal
	omitted bool
}

type rangeRef struct {
	sheet int
	r     Range
	empty bool // a whole row or column range over an empty sheet
	spill bool // originated from a # spill-range reference
}

func checkArrayBounds(rows, cols int) *Value {
	if rows < 0 || cols < 0 {
		err := Error(ErrCalc)
		return &err
	}
	if rows > maxArrayDim || cols > maxArrayDim || int64(rows)*int64(cols) > maxArrayCells {
		err := Error(ErrNum)
		return &err
	}
	return nil
}

func arrayOperand(rows, cols int, cells []Value) operand {
	return operand{arr: &arrayVal{rows: rows, cols: cols, cells: cells}}
}

func rangeToArray(e *Evaluator, r rangeRef) (*arrayVal, *Value) {
	if r.empty {
		return &arrayVal{rows: 0, cols: 0}, nil
	}
	rows, cols := r.rows(), r.cols()
	if err := checkArrayBounds(rows, cols); err != nil {
		return nil, err
	}
	cells := make([]Value, rows*cols)
	r.eachCell(e, func(cell Cell, v Value) bool {
		dr := cell.Row - r.r.Start.Row
		dc := cell.Col - r.r.Start.Col
		cells[dr*cols+dc] = v
		return true
	})
	return &arrayVal{rows: rows, cols: cols, cells: cells}, nil
}

func operandToArray(e *Evaluator, op operand) (*arrayVal, *Value) {
	if op.lambda != nil {
		err := Error(ErrValue)
		return nil, &err
	}
	if op.arr != nil {
		return op.arr, nil
	}
	if op.isRange {
		return rangeToArray(e, op.rng)
	}
	return &arrayVal{rows: 1, cols: 1, cells: []Value{op.value}}, nil
}

func operandToScalarCell(e *Evaluator, op operand) Value {
	if op.lambda != nil {
		return Error(ErrCalc)
	}
	if op.arr != nil {
		if op.arr.rows == 1 && op.arr.cols == 1 {
			return op.arr.cells[0]
		}
		return Error(ErrCalc)
	}
	if op.isRange {
		if op.rng.rows() == 1 && op.rng.cols() == 1 {
			return op.rng.at(e, 0, 0)
		}
		return Error(ErrCalc)
	}
	return op.value
}

func (r rangeRef) rows() int {
	if r.empty {
		return 0
	}
	return r.r.Rows()
}

func (r rangeRef) cols() int {
	if r.empty {
		return 0
	}
	return r.r.Cols()
}

// at returns the value at a zero-based offset inside the range.
func (r rangeRef) at(e *Evaluator, row, col int) Value {
	return e.Value(r.sheet, Cell{r.r.Start.Row + row, r.r.Start.Col + col})
}

// scalar is a range used where one value is expected: a single cell gives
// its value, anything larger is #VALUE!.
func (r rangeRef) scalar(e *Evaluator) Value {
	if r.rows() == 1 && r.cols() == 1 {
		return r.at(e, 0, 0)
	}
	return Error(ErrValue)
}

// eachCell visits the non-empty cells of the range in ascending (Row, Col) order.
func (r rangeRef) eachCell(e *Evaluator, fn func(Cell, Value) bool) {
	if r.empty {
		return
	}
	if r.r.Start == r.r.End {
		if e.rawCell(r.sheet, r.r.Start) != "" {
			fn(r.r.Start, e.Value(r.sheet, r.r.Start))
			return
		}
		if len(e.spillCandidates(r.sheet)) > 0 {
			if v := e.Value(r.sheet, r.r.Start); v.Kind != KindEmpty {
				fn(r.r.Start, v)
			}
		}
		return
	}
	if len(e.spillCandidates(r.sheet)) > 0 {
		e.ensureSpillsUpTo(r.sheet, r.r.End.Row, r.r.End.Col)
	}
	index := e.index(r.sheet)
	sp := &e.spills[r.sheet]
	startRow, startCol := r.r.Start.Row, r.r.Start.Col
	maxRows := max(index.rows, sp.maxRow)
	maxCols := max(index.cols, sp.maxCol)
	endRow := min(r.r.End.Row, maxRows-1)
	endCol := min(r.r.End.Col, maxCols-1)
	if endRow < startRow || endCol < startCol {
		return
	}
	if len(sp.regionList) > 0 &&
		endRow >= sp.minRow && startRow < sp.maxRow &&
		endCol >= sp.minCol && startCol < sp.maxCol {
		var hitBuf [4]clippedSpill
		hits := hitBuf[:0]
		for _, reg := range sp.regionList {
			r0 := max(startRow, reg.rng.Start.Row)
			r1 := min(endRow, reg.rng.End.Row)
			if r0 > r1 {
				continue
			}
			c0 := max(startCol, reg.rng.Start.Col)
			c1 := min(endCol, reg.rng.End.Col)
			if c0 > c1 {
				continue
			}
			if r0 == r1 && c0 == c1 && r0 == reg.anchor.Row && c0 == reg.anchor.Col {
				continue
			}
			hits = append(hits, clippedSpill{
				r0: r0, r1: r1, c0: c0, c1: c1,
				anchor: reg.anchor,
			})
		}
		if len(hits) > 0 {
			e.eachCellWithSpills(r.sheet, index, startRow, endRow, startCol, endCol, hits, fn)
			return
		}
	}
	endRow = min(endRow, index.rows-1)
	endCol = min(endCol, index.cols-1)
	if endRow < startRow || endCol < startCol {
		return
	}
	span := index.rowSlice(startRow, endRow)
	if len(span) == 0 {
		return
	}
	area := int64(endRow-startRow+1) * int64(endCol-startCol+1)
	if area*2 < int64(len(span)) {
		raw := index.raw
		for row := startRow; row <= endRow; row++ {
			rowBase := uint64(row) << 16
			for col := startCol; col <= endCol; col++ {
				if raw[rowBase|uint64(col)] == "" {
					continue
				}
				cell := Cell{row, col}
				if !fn(cell, e.Value(r.sheet, cell)) {
					return
				}
			}
		}
		return
	}
	for _, cell := range span {
		if cell.Col >= startCol && cell.Col <= endCol {
			if !fn(cell, e.Value(r.sheet, cell)) {
				return
			}
		}
	}
}

// eachCellWithSpills streams the union of base cells in [startRow..endRow, startCol..endCol]
// and the clipped spill rectangles in strict ascending (Row, Col) order without scanning
// unrelated spill claims.
func (e *Evaluator) eachCellWithSpills(
	sheet int,
	index *sheetIndex,
	startRow, endRow, startCol, endCol int,
	hits []clippedSpill,
	fn func(Cell, Value) bool,
) {
	span := index.rowSlice(startRow, endRow)
	bi := 0
	nextBase := func() (Cell, bool) {
		for bi < len(span) {
			c := span[bi]
			if c.Col >= startCol && c.Col <= endCol {
				return c, true
			}
			bi++
		}
		return Cell{}, false
	}

	// Fast path for a single intersecting spill region (zero heap allocations).
	if len(hits) == 1 {
		h := hits[0]
		sr, sc := h.r0, h.c0
		hasSpill := true
		if sr == h.anchor.Row && sc == h.anchor.Col {
			if sc < h.c1 {
				sc++
			} else if sr < h.r1 {
				sr++
				sc = h.c0
			} else {
				hasSpill = false
			}
		}
		advanceSpill := func() {
			for {
				if sc < h.c1 {
					sc++
				} else if sr < h.r1 {
					sr++
					sc = h.c0
				} else {
					hasSpill = false
					return
				}
				if sr != h.anchor.Row || sc != h.anchor.Col {
					return
				}
			}
		}
		for {
			bc, hasBase := nextBase()
			if !hasBase && !hasSpill {
				return
			}
			if !hasSpill || (hasBase && (bc.Row < sr || (bc.Row == sr && bc.Col < sc))) {
				bi++
				if !fn(bc, e.Value(sheet, bc)) {
					return
				}
				continue
			}
			if hasBase && bc.Row == sr && bc.Col == sc {
				bi++
			}
			cell := Cell{Row: sr, Col: sc}
			advanceSpill()
			if !fn(cell, e.Value(sheet, cell)) {
				return
			}
		}
	}

	// General path for multiple intersecting spill regions: row sweep-line.
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].r0 != hits[j].r0 {
			return hits[i].r0 < hits[j].r0
		}
		return hits[i].c0 < hits[j].c0
	})

	var activeBuf [8]clippedSpill
	active := activeBuf[:0] // maintained sorted by c0 ascending
	nextHit := 0
	curRow := startRow

	for {
		n := 0
		for _, h := range active {
			if h.r1 >= curRow {
				active[n] = h
				n++
			}
		}
		active = active[:n]

		bc, hasBase := nextBase()
		var row int
		if len(active) > 0 {
			row = curRow
		} else if hasBase && nextHit < len(hits) {
			row = min(bc.Row, hits[nextHit].r0)
		} else if hasBase {
			row = bc.Row
		} else if nextHit < len(hits) {
			row = hits[nextHit].r0
		} else {
			return
		}

		for nextHit < len(hits) && hits[nextHit].r0 <= row {
			h := hits[nextHit]
			nextHit++
			if h.r1 < row {
				continue
			}
			pos := len(active)
			active = append(active, h)
			for pos > 0 && active[pos-1].c0 > h.c0 {
				active[pos] = active[pos-1]
				pos--
			}
			active[pos] = h
		}

		lastCol := -1
		ai := 0
		sc := 0
		hasSpillCol := false
		nextSpillCol := func() {
			for ai < len(active) {
				h := active[ai]
				if !hasSpillCol {
					sc = h.c0
					if sc <= lastCol {
						sc = lastCol + 1
					}
					hasSpillCol = true
				} else {
					sc++
				}
				if row == h.anchor.Row && sc == h.anchor.Col {
					sc++
				}
				if sc <= h.c1 {
					return
				}
				ai++
				hasSpillCol = false
			}
			hasSpillCol = false
		}
		nextSpillCol()

		for {
			bc, hasBase = nextBase()
			baseOnRow := hasBase && bc.Row == row
			if !baseOnRow && !hasSpillCol {
				break
			}
			if !hasSpillCol || (baseOnRow && bc.Col < sc) {
				bi++
				if bc.Col > lastCol {
					lastCol = bc.Col
					if !fn(bc, e.Value(sheet, bc)) {
						return
					}
				}
				continue
			}
			if baseOnRow && bc.Col == sc {
				bi++
			}
			col := sc
			lastCol = col
			nextSpillCol()
			if !fn(Cell{Row: row, Col: col}, e.Value(sheet, Cell{Row: row, Col: col})) {
				return
			}
		}

		curRow = row + 1
	}
}

// each visits the non-empty cells of the range in row order.
func (r rangeRef) each(e *Evaluator, fn func(Value) bool) {
	r.eachCell(e, func(_ Cell, v Value) bool { return fn(v) })
}

func scalar(v Value) operand { return operand{value: v} }

func (e *Evaluator) resolveSheet(current int, name string, has bool) int {
	if !has {
		return current
	}
	if e.sheetByName != nil {
		if idx, ok := e.sheetByName[strings.ToLower(name)]; ok {
			return idx
		}
		return -1
	}
	_, index := e.wb.Sheet(name)
	return index
}

func (e *Evaluator) eval(sheet int, n node) operand {
	if e.depth >= maxNodeDepth {
		return scalar(Error(ErrRef))
	}
	e.depth++
	defer func() { e.depth-- }()
	switch n := n.(type) {
	case numNode:
		return scalar(Number(n.value))
	case textNode:
		return scalar(Text(n.value))
	case boolNode:
		return scalar(Bool(n.value))
	case errNode:
		return scalar(Error(n.value))
	case emptyNode:
		return scalar(Value{})
	case identNode:
		if b, ok := e.lookupEnv(n.name); ok {
			res := b.op
			res.omitted = b.omitted
			return res
		}
		return scalar(Error(ErrName))
	case refNode:
		target := e.resolveSheet(sheet, n.sheet, n.hasSheet)
		if target < 0 {
			return scalar(Error(ErrRef))
		}
		return operand{isRange: true, rng: rangeRef{sheet: target, r: Range{n.cell, n.cell}}}
	case spillRefNode:
		target := e.resolveSheet(sheet, n.sheet, n.hasSheet)
		if target < 0 {
			return scalar(Error(ErrRef))
		}
		if e.rawCell(target, n.cell) == "" {
			return scalar(Error(ErrRef))
		}
		anchorVal := e.Value(target, n.cell)
		if anchorVal.Kind == KindError && (anchorVal.Text == ErrSpill || anchorVal.Text == ErrCycle) {
			return scalar(anchorVal)
		}
		sp := &e.spills[target]
		if sp.regions != nil {
			if reg, ok := sp.regions[packCellPos(n.cell)]; ok {
				return operand{isRange: true, rng: rangeRef{sheet: target, r: reg.rng, spill: true}}
			}
		}
		return operand{isRange: true, rng: rangeRef{sheet: target, r: Range{n.cell, n.cell}, spill: true}}
	case rangeNode:
		target := e.resolveSheet(sheet, n.sheet, n.hasSheet)
		if target < 0 {
			return scalar(Error(ErrRef))
		}
		r := n.rng
		if n.whole {
			if len(e.spillCandidates(target)) > 0 {
				e.ensureSpillsUpTo(target, r.End.Row, r.End.Col)
			}
			index := e.index(target)
			sp := &e.spills[target]
			maxR := max(index.rows, sp.maxRow)
			maxC := max(index.cols, sp.maxCol)
			r.End.Row = min(r.End.Row, maxR-1)
			r.End.Col = min(r.End.Col, maxC-1)
			if r.End.Row < r.Start.Row || r.End.Col < r.Start.Col {
				return operand{isRange: true, rng: rangeRef{sheet: target, r: n.rng, empty: true}}
			}
		}
		return operand{isRange: true, rng: rangeRef{sheet: target, r: r}}
	case arrayLiteralNode:
		if err := checkArrayBounds(n.rows, n.cols); err != nil {
			return scalar(*err)
		}
		cells := make([]Value, len(n.items))
		for i, item := range n.items {
			op := e.eval(sheet, item)
			if op.lambda != nil {
				return scalar(Error(ErrCalc))
			}
			if op.arr != nil {
				if op.arr.rows == 1 && op.arr.cols == 1 {
					cells[i] = op.arr.cells[0]
				} else {
					return scalar(Error(ErrValue))
				}
			} else if op.isRange {
				cells[i] = op.rng.scalar(e)
			} else {
				cells[i] = op.value
			}
		}
		return arrayOperand(n.rows, n.cols, cells)
	case unaryNode:
		op := e.eval(sheet, n.x)
		if op.lambda != nil {
			return scalar(Error(ErrValue))
		}
		if isMultiElement(op) {
			arr, errVal := operandToArray(e, op)
			if errVal != nil {
				return scalar(*errVal)
			}
			if arr.rows == 0 || arr.cols == 0 {
				return scalar(Error(ErrValue))
			}
			cells := make([]Value, len(arr.cells))
			for i, v := range arr.cells {
				cells[i] = evalUnaryScalar(n.op, v)
			}
			return arrayOperand(arr.rows, arr.cols, cells)
		}
		return scalar(evalUnaryScalar(n.op, e.extractScalar(op)))
	case percentNode:
		op := e.eval(sheet, n.x)
		if op.lambda != nil {
			return scalar(Error(ErrValue))
		}
		if isMultiElement(op) {
			arr, errVal := operandToArray(e, op)
			if errVal != nil {
				return scalar(*errVal)
			}
			if arr.rows == 0 || arr.cols == 0 {
				return scalar(Error(ErrValue))
			}
			cells := make([]Value, len(arr.cells))
			for i, v := range arr.cells {
				cells[i] = evalPercentScalar(v)
			}
			return arrayOperand(arr.rows, arr.cols, cells)
		}
		return scalar(evalPercentScalar(e.extractScalar(op)))
	case binaryNode:
		return e.evalBinary(sheet, n)
	case callNode:
		if b, ok := e.lookupEnv(n.name); ok && b.op.lambda != nil {
			return e.invokeLambda(sheet, b.op.lambda, n.args)
		}
		if fn, ok := functions[normalizeFunctionName(n.name)]; ok {
			return fn(e, sheet, n.args)
		}
		if b, ok := e.lookupEnv(n.name); ok {
			if !b.op.isRange && b.op.arr == nil && b.op.value.Kind == KindError {
				return b.op
			}
			return scalar(Error(ErrValue))
		}
		return scalar(Error(ErrName))
	case invokeNode:
		callee := e.eval(sheet, n.callee)
		if callee.lambda != nil {
			return e.invokeLambda(sheet, callee.lambda, n.args)
		}
		if !callee.isRange && callee.arr == nil && callee.value.Kind == KindError {
			return callee
		}
		return scalar(Error(ErrValue))
	}
	return scalar(Error(ErrValue))
}

func isMultiElement(op operand) bool {
	if op.arr != nil {
		return true
	}
	if op.isRange {
		return op.rng.empty || op.rng.rows() > 1 || op.rng.cols() > 1
	}
	return false
}

func (e *Evaluator) extractScalar(op operand) Value {
	if op.lambda != nil {
		return Error(ErrCalc)
	}
	if op.arr != nil {
		if op.arr.rows == 1 && op.arr.cols == 1 {
			return op.arr.cells[0]
		}
		return Error(ErrValue)
	}
	if op.isRange {
		return op.rng.scalar(e)
	}
	return op.value
}

// scalarOf evaluates a node to one value.
func (e *Evaluator) scalarOf(sheet int, n node) Value {
	return e.extractScalar(e.eval(sheet, n))
}

func evalUnaryScalar(op string, v Value) Value {
	if v.Kind == KindError {
		return v
	}
	num, failure := toNumber(v)
	if failure != nil {
		return *failure
	}
	if op == "-" {
		num = -num
	}
	return Number(num)
}

func evalPercentScalar(v Value) Value {
	if v.Kind == KindError {
		return v
	}
	num, failure := toNumber(v)
	if failure != nil {
		return *failure
	}
	return Number(round15(num / 100))
}

func (e *Evaluator) evalBinary(sheet int, n binaryNode) operand {
	left := e.eval(sheet, n.l)
	right := e.eval(sheet, n.r)
	if left.lambda != nil || right.lambda != nil {
		return scalar(Error(ErrValue))
	}
	if !isMultiElement(left) && !isMultiElement(right) {
		return scalar(evalBinaryScalar(n.op, e.extractScalar(left), e.extractScalar(right)))
	}
	la, errVal := operandToArray(e, left)
	if errVal != nil {
		return scalar(*errVal)
	}
	ra, errVal := operandToArray(e, right)
	if errVal != nil {
		return scalar(*errVal)
	}
	if la.rows == 0 || la.cols == 0 || ra.rows == 0 || ra.cols == 0 {
		return scalar(Error(ErrValue))
	}
	outRows := max(la.rows, ra.rows)
	outCols := max(la.cols, ra.cols)
	if err := checkArrayBounds(outRows, outCols); err != nil {
		return scalar(*err)
	}
	cells := make([]Value, outRows*outCols)
	for r := 0; r < outRows; r++ {
		lr, lRowOk := broadcastIdx(r, la.rows)
		rr, rRowOk := broadcastIdx(r, ra.rows)
		for c := 0; c < outCols; c++ {
			lc, lColOk := broadcastIdx(c, la.cols)
			rc, rColOk := broadcastIdx(c, ra.cols)
			if !lRowOk || !lColOk || !rRowOk || !rColOk {
				cells[r*outCols+c] = Error(ErrNA)
				continue
			}
			cells[r*outCols+c] = evalBinaryScalar(n.op, la.cells[lr*la.cols+lc], ra.cells[rr*ra.cols+rc])
		}
	}
	return arrayOperand(outRows, outCols, cells)
}

func broadcastIdx(idx, dim int) (int, bool) {
	if dim == 1 {
		return 0, true
	}
	if idx < dim {
		return idx, true
	}
	return 0, false
}

func evalBinaryScalar(op string, a, b Value) Value {
	if a.Kind == KindError {
		return a
	}
	if b.Kind == KindError {
		return b
	}
	switch op {
	case "&":
		return Text(a.String() + b.String())
	case "=", "<>", "<", ">", "<=", ">=":
		c := compareValues(a, b)
		switch op {
		case "=":
			return Bool(c == 0)
		case "<>":
			return Bool(c != 0)
		case "<":
			return Bool(c < 0)
		case ">":
			return Bool(c > 0)
		case "<=":
			return Bool(c <= 0)
		default:
			return Bool(c >= 0)
		}
	}
	x, failure := toNumber(a)
	if failure != nil {
		return *failure
	}
	y, failure := toNumber(b)
	if failure != nil {
		return *failure
	}
	switch op {
	case "+":
		return numberResult(x + y)
	case "-":
		return numberResult(x - y)
	case "*":
		return numberResult(x * y)
	case "/":
		if y == 0 {
			return Error(ErrDiv0)
		}
		return numberResult(x / y)
	case "^":
		if x == 0 && y < 0 {
			return Error(ErrDiv0)
		}
		return numberResult(math.Pow(x, y))
	}
	return Error(ErrValue)
}

// EvaluateSheet returns the evaluated values of every non-empty and spilled
// cell of a sheet, keyed by A1 reference.
func (e *Evaluator) EvaluateSheet(sheet int) map[string]Value {
	result := map[string]Value{}
	for _, cell := range e.index(sheet).cells {
		result[cell.String()] = e.Value(sheet, cell)
	}
	sp := &e.spills[sheet]
	for pos, v := range sp.claims {
		cell := Cell{Row: int(pos >> 16), Col: int(pos & 0xffff)}
		result[cell.String()] = v
	}
	return result
}

// lower is shared by the text functions.
var lower = strings.ToLower
