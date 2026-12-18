package spreadsheets

import (
	"math"
	"regexp"
	"sort"
	"strings"
)

// Recursion bounds for untrusted workbooks.
const (
	// maxEvalDepth is how many formula cells may be waiting on one another.
	// A reference past it is #REF!.
	maxEvalDepth = 512
	// maxNodeDepth bounds the syntax tree nodes being evaluated at once,
	// across those cells, such as one very long chain of operators.
	maxNodeDepth = 8192
)

// Evaluator computes cell values of a workbook on demand and caches them.
// Cells that depend on each other in a cycle evaluate to #CYCLE!, whichever
// cell is computed first; cells that only read a cycle see that error.
type Evaluator struct {
	wb           *Workbook
	values       map[cellKey]Value
	parsed       map[string]parsedFormula
	active       map[cellKey]int // cells being computed, by stack position
	stack        []cellKey
	cycle        map[cellKey]bool
	indexes      []sheetIndex
	sheetByName  map[string]int
	exactLookups map[lookupVecKey]*exactLookupIndex
	wildcards    map[string]*regexp.Regexp
	depth        int // syntax tree nodes being evaluated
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
	ready      bool
	cells      []Cell
	raw        map[uint64]string
	rows, cols int
	lookups    int
}

func NewEvaluator(wb *Workbook) *Evaluator {
	e := &Evaluator{
		wb:      wb,
		values:  map[cellKey]Value{},
		parsed:  map[string]parsedFormula{},
		active:  map[cellKey]int{},
		cycle:   map[cellKey]bool{},
		indexes: make([]sheetIndex, len(wb.Sheets)),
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
	value := e.formula(sheet, raw[1:])
	e.stack = e.stack[:len(e.stack)-1]
	delete(e.active, key)
	if len(e.cycle) > 0 && e.cycle[key] {
		value = Error(ErrCycle)
	}
	e.values[key] = value
	return value
}

// Formula evaluates formula text (without "=") in the context of a sheet.
func (e *Evaluator) formula(sheet int, src string) Value {
	parsed, ok := e.parsed[src]
	if !ok {
		root, err := ParseFormula(src)
		parsed = parsedFormula{root, err}
		e.parsed[src] = parsed
	}
	if parsed.err != nil {
		return Error(ErrParse)
	}
	value := e.scalarOf(sheet, parsed.root)
	if value.Kind == KindEmpty {
		// A formula that reads an empty cell shows zero.
		return Number(0)
	}
	return value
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

// operand is an evaluated argument: a scalar value or a range.
type operand struct {
	value   Value
	isRange bool
	rng     rangeRef
}

type rangeRef struct {
	sheet int
	r     Range
	empty bool // a whole row or column range over an empty sheet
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
		}
		return
	}
	index := e.index(r.sheet)
	endRow := min(r.r.End.Row, index.rows-1)
	endCol := min(r.r.End.Col, index.cols-1)
	if endRow < r.r.Start.Row || endCol < r.r.Start.Col {
		return
	}
	span := index.rowSlice(r.r.Start.Row, endRow)
	if len(span) == 0 {
		return
	}
	area := int64(endRow-r.r.Start.Row+1) * int64(endCol-r.r.Start.Col+1)
	if area*2 < int64(len(span)) {
		raw := index.raw
		for row := r.r.Start.Row; row <= endRow; row++ {
			rowBase := uint64(row) << 16
			for col := r.r.Start.Col; col <= endCol; col++ {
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
	startCol := r.r.Start.Col
	for _, cell := range span {
		if cell.Col >= startCol && cell.Col <= endCol {
			if !fn(cell, e.Value(r.sheet, cell)) {
				return
			}
		}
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
	case refNode:
		target := e.resolveSheet(sheet, n.sheet, n.hasSheet)
		if target < 0 {
			return scalar(Error(ErrRef))
		}
		return operand{isRange: true, rng: rangeRef{sheet: target, r: Range{n.cell, n.cell}}}
	case rangeNode:
		target := e.resolveSheet(sheet, n.sheet, n.hasSheet)
		if target < 0 {
			return scalar(Error(ErrRef))
		}
		r := n.rng
		if n.whole {
			index := e.index(target)
			r.End.Row = min(r.End.Row, index.rows-1)
			r.End.Col = min(r.End.Col, index.cols-1)
			if r.End.Row < r.Start.Row || r.End.Col < r.Start.Col {
				return operand{isRange: true, rng: rangeRef{sheet: target, r: n.rng, empty: true}}
			}
		}
		return operand{isRange: true, rng: rangeRef{sheet: target, r: r}}
	case unaryNode:
		v := e.scalarOf(sheet, n.x)
		if v.Kind == KindError {
			return scalar(v)
		}
		num, failure := toNumber(v)
		if failure != nil {
			return scalar(*failure)
		}
		if n.op == "-" {
			num = -num
		}
		return scalar(Number(num))
	case percentNode:
		v := e.scalarOf(sheet, n.x)
		num, failure := toNumber(v)
		if v.Kind == KindError {
			return scalar(v)
		}
		if failure != nil {
			return scalar(*failure)
		}
		return scalar(Number(round15(num / 100)))
	case binaryNode:
		return scalar(e.binary(sheet, n))
	case callNode:
		fn, ok := functions[n.name]
		if !ok {
			return scalar(Error(ErrName))
		}
		return fn(e, sheet, n.args)
	}
	return scalar(Error(ErrValue))
}

// scalarOf evaluates a node to one value.
func (e *Evaluator) scalarOf(sheet int, n node) Value {
	result := e.eval(sheet, n)
	if result.isRange {
		return result.rng.scalar(e)
	}
	return result.value
}

func (e *Evaluator) binary(sheet int, n binaryNode) Value {
	a := e.scalarOf(sheet, n.l)
	b := e.scalarOf(sheet, n.r)
	if a.Kind == KindError {
		return a
	}
	if b.Kind == KindError {
		return b
	}
	switch n.op {
	case "&":
		return Text(a.String() + b.String())
	case "=", "<>", "<", ">", "<=", ">=":
		c := compareValues(a, b)
		switch n.op {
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
	switch n.op {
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

// EvaluateSheet returns the evaluated values of every non-empty cell of a
// sheet, keyed by A1 reference.
func (e *Evaluator) EvaluateSheet(sheet int) map[string]Value {
	result := map[string]Value{}
	for _, cell := range e.index(sheet).cells {
		result[cell.String()] = e.Value(sheet, cell)
	}
	return result
}

// lower is shared by the text functions.
var lower = strings.ToLower
