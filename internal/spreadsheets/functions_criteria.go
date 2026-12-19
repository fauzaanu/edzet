package spreadsheets

import (
	"math"
	"strings"
)

type condAggKind int

const (
	condAggAvg condAggKind = iota
	condAggMin
	condAggMax
)

func rangeEstimate(e *Evaluator, r rangeRef) int {
	if r.empty {
		return 0
	}
	if len(e.spillCandidates(r.sheet)) > 0 {
		e.ensureSpillsUpTo(r.sheet, r.r.End.Row, r.r.End.Col)
	}
	idx := e.index(r.sheet)
	sp := &e.spills[r.sheet]
	endRow := min(r.r.End.Row, max(idx.rows, sp.maxRow)-1)
	endCol := min(r.r.End.Col, max(idx.cols, sp.maxCol)-1)
	if endRow < r.r.Start.Row || endCol < r.r.Start.Col {
		return 0
	}
	span := len(idx.rowSlice(r.r.Start.Row, endRow)) + len(sp.claims)
	area := int64(endRow-r.r.Start.Row+1) * int64(endCol-r.r.Start.Col+1)
	if area < int64(span) {
		return int(area)
	}
	return span
}

func clipRange(r rangeRef, rows, cols int) rangeRef {
	return rangeRef{
		sheet: r.sheet,
		r:     Range{Start: r.r.Start, End: Cell{r.r.Start.Row + rows - 1, r.r.Start.Col + cols - 1}},
	}
}

func conditionalAggregate(e *Evaluator, target rangeRef, tests []rangeRef, conditions []criteria, kind condAggKind) Value {
	rows, cols := target.rows(), target.cols()
	for _, test := range tests {
		rows = min(rows, test.rows())
		cols = min(cols, test.cols())
	}
	if rows <= 0 || cols <= 0 {
		if kind == condAggAvg {
			return Error(ErrDiv0)
		}
		return Number(0)
	}

	driver := clipRange(target, rows, cols)
	driverIdx := -1
	bestCount := rangeEstimate(e, driver)
	for i, test := range tests {
		if conditions[i].matches(Value{}) {
			continue
		}
		cand := clipRange(test, rows, cols)
		if n := rangeEstimate(e, cand); n < bestCount {
			bestCount = n
			driver = cand
			driverIdx = i
		}
	}
	if bestCount == 0 {
		if kind == condAggAvg {
			return Error(ErrDiv0)
		}
		return Number(0)
	}

	total := 0.0
	count := 0
	best := 0.0
	var failure *Value
	driver.eachCell(e, func(cell Cell, dv Value) bool {
		row := cell.Row - driver.r.Start.Row
		col := cell.Col - driver.r.Start.Col
		for i, test := range tests {
			var tv Value
			if i == driverIdx {
				tv = dv
			} else {
				tv = test.at(e, row, col)
			}
			if !conditions[i].matches(tv) {
				return true
			}
		}
		var v Value
		if driverIdx < 0 {
			v = dv
		} else {
			v = target.at(e, row, col)
		}
		if v.Kind == KindError {
			failure = &v
			return false
		}
		if v.Kind == KindNumber {
			switch kind {
			case condAggAvg:
				total += v.Num
			case condAggMin:
				if count == 0 || v.Num < best {
					best = v.Num
				}
			case condAggMax:
				if count == 0 || v.Num > best {
					best = v.Num
				}
			}
			count++
		}
		return true
	})
	if failure != nil {
		return *failure
	}
	if count == 0 {
		if kind == condAggAvg {
			return Error(ErrDiv0)
		}
		return Number(0)
	}
	switch kind {
	case condAggAvg:
		return numberResult(round15(total / float64(count)))
	default:
		return Number(best)
	}
}

func fnCountIfs(e *Evaluator, sheet int, args []node) operand {
	if len(args) < 2 || len(args)%2 != 0 {
		return fail(ErrValue)
	}
	var tests []rangeRef
	var conditions []criteria
	rows, cols := 0, 0
	for i := 0; i < len(args); i += 2 {
		test, failure := rangeArg(e, sheet, args[i])
		if failure != nil {
			return scalar(*failure)
		}
		if i == 0 {
			rows, cols = test.rows(), test.cols()
		} else if test.rows() != rows || test.cols() != cols {
			return fail(ErrValue)
		}
		condVal := e.scalarOf(sheet, args[i+1])
		if condVal.Kind == KindError {
			return scalar(condVal)
		}
		tests = append(tests, test)
		conditions = append(conditions, parseCriteria(e, condVal))
	}
	if rows <= 0 || cols <= 0 {
		return scalar(Number(0))
	}

	// Pick the sparsest range whose criterion rejects empty cells as driver.
	driverIdx := -1
	bestCount := math.MaxInt
	var driver rangeRef
	for i, test := range tests {
		if conditions[i].matches(Value{}) {
			continue
		}
		cand := clipRange(test, rows, cols)
		if n := rangeEstimate(e, cand); n < bestCount {
			bestCount = n
			driver = cand
			driverIdx = i
		}
	}

	if driverIdx >= 0 {
		if bestCount == 0 {
			return scalar(Number(0))
		}
		count := 0
		driver.eachCell(e, func(cell Cell, dv Value) bool {
			row := cell.Row - driver.r.Start.Row
			col := cell.Col - driver.r.Start.Col
			for i, test := range tests {
				var tv Value
				if i == driverIdx {
					tv = dv
				} else {
					tv = test.at(e, row, col)
				}
				if !conditions[i].matches(tv) {
					return true
				}
			}
			count++
			return true
		})
		return scalar(Number(float64(count)))
	}

	// Every criterion matches empty cells: start from full area and subtract
	// any relative position populated in at least one range that fails.
	total := int64(rows) * int64(cols)
	seen := make(map[uint64]struct{})
	for _, test := range tests {
		clipped := clipRange(test, rows, cols)
		clipped.eachCell(e, func(cell Cell, _ Value) bool {
			r := cell.Row - clipped.r.Start.Row
			c := cell.Col - clipped.r.Start.Col
			k := uint64(r)<<32 | uint64(c)
			if _, ok := seen[k]; ok {
				return true
			}
			seen[k] = struct{}{}
			for i, t := range tests {
				if !conditions[i].matches(t.at(e, r, c)) {
					total--
					break
				}
			}
			return true
		})
	}
	return scalar(Number(float64(total)))
}

func fnAverageIf(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 3) {
		return fail(ErrValue)
	}
	test, failure := rangeArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	condition := e.scalarOf(sheet, args[1])
	if condition.Kind == KindError {
		return scalar(condition)
	}
	target := test
	if len(args) == 3 {
		if target, failure = rangeArg(e, sheet, args[2]); failure != nil {
			return scalar(*failure)
		}
		target.r.End = Cell{target.r.Start.Row + test.rows() - 1, target.r.Start.Col + test.cols() - 1}
		target.empty = test.empty
	}
	test, target = sparseRows(e, test), sparseRows(e, target)
	return scalar(conditionalAggregate(e, target, []rangeRef{test}, []criteria{parseCriteria(e, condition)}, condAggAvg))
}

func fnConditionalAggIfs(kind condAggKind) function {
	return func(e *Evaluator, sheet int, args []node) operand {
		if len(args) < 3 || len(args)%2 == 0 {
			return fail(ErrValue)
		}
		target, failure := rangeArg(e, sheet, args[0])
		if failure != nil {
			return scalar(*failure)
		}
		var tests []rangeRef
		var conditions []criteria
		for i := 1; i < len(args); i += 2 {
			test, failure := rangeArg(e, sheet, args[i])
			if failure != nil {
				return scalar(*failure)
			}
			if test.rows() != target.rows() || test.cols() != target.cols() {
				return fail(ErrValue)
			}
			condition := e.scalarOf(sheet, args[i+1])
			if condition.Kind == KindError {
				return scalar(condition)
			}
			tests = append(tests, sparseRows(e, test))
			conditions = append(conditions, parseCriteria(e, condition))
		}
		return scalar(conditionalAggregate(e, sparseRows(e, target), tests, conditions, kind))
	}
}

func fnCountBlank(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	rng, failure := rangeArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	count := int64(rng.rows()) * int64(rng.cols())
	rng.each(e, func(v Value) bool {
		if v.Kind != KindEmpty && !(v.Kind == KindText && v.Text == "") {
			count--
		}
		return true
	})
	return scalar(Number(float64(count)))
}

func fnSumProduct(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, -1) {
		return fail(ErrValue)
	}
	ops := make([]operand, len(args))
	rows, cols := 0, 0
	for i, arg := range args {
		op := e.eval(sheet, arg)
		if op.lambda != nil {
			return fail(ErrValue)
		}
		ops[i] = op
		var r, c int
		if op.isRange {
			r, c = op.rng.rows(), op.rng.cols()
		} else if op.arr != nil {
			r, c = op.arr.rows, op.arr.cols
		} else {
			r, c = 1, 1
		}
		if i == 0 {
			rows, cols = r, c
		} else if r != rows || c != cols {
			return fail(ErrValue)
		}
	}
	if rows <= 0 || cols <= 0 {
		return scalar(Number(0))
	}

	atOp := func(op operand, r, c int) Value {
		if op.isRange {
			return op.rng.at(e, r, c)
		}
		if op.arr != nil {
			return op.arr.cells[r*op.arr.cols+c]
		}
		return op.value
	}

	area := int64(rows) * int64(cols)
	if area <= 4096 {
		total := 0.0
		for r := 0; r < rows; r++ {
			for c := 0; c < cols; c++ {
				prod := 1.0
				zero := false
				for _, op := range ops {
					v := atOp(op, r, c)
					if v.Kind == KindError {
						return scalar(v)
					}
					if v.Kind == KindNumber {
						prod *= v.Num
					} else {
						zero = true
					}
				}
				if !zero {
					total += prod
				}
			}
		}
		return scalar(numberResult(round15(total)))
	}

	// Sparse path for large ranges: first check populated cells for errors in
	// deterministic (row, col, argIdx) order, then iterate the sparsest driver.
	var firstErr *Value
	errRow, errCol, errArg := math.MaxInt, math.MaxInt, math.MaxInt
	driverIdx := -1
	bestEst := math.MaxInt
	for i, op := range ops {
		if !op.isRange {
			if op.value.Kind == KindError && (0 < errRow || (0 == errRow && (0 < errCol || (0 == errCol && i < errArg)))) {
				v := op.value
				firstErr = &v
				errRow, errCol, errArg = 0, 0, i
			}
			continue
		}
		if est := rangeEstimate(e, op.rng); est < bestEst {
			bestEst = est
			driverIdx = i
		}
		op.rng.eachCell(e, func(cell Cell, v Value) bool {
			if v.Kind != KindError {
				return true
			}
			r := cell.Row - op.rng.r.Start.Row
			c := cell.Col - op.rng.r.Start.Col
			if r < errRow || (r == errRow && (c < errCol || (c == errCol && i < errArg))) {
				cp := v
				firstErr = &cp
				errRow, errCol, errArg = r, c, i
			}
			return true
		})
	}
	if firstErr != nil {
		return scalar(*firstErr)
	}
	if driverIdx < 0 || bestEst == 0 {
		return scalar(Number(0))
	}

	driver := ops[driverIdx].rng
	total := 0.0
	driver.eachCell(e, func(cell Cell, dv Value) bool {
		if dv.Kind != KindNumber {
			return true
		}
		r := cell.Row - driver.r.Start.Row
		c := cell.Col - driver.r.Start.Col
		prod := dv.Num
		for i, op := range ops {
			if i == driverIdx {
				continue
			}
			v := atOp(op, r, c)
			if v.Kind != KindNumber {
				return true
			}
			prod *= v.Num
		}
		total += prod
		return true
	})
	return scalar(numberResult(round15(total)))
}

func rawHasSubtotal(raw string) bool {
	if !IsFormula(raw) {
		return false
	}
	if !strings.Contains(strings.ToUpper(raw), "SUBTOTAL") {
		return false
	}
	tokens, err := tokenize(raw[1:])
	if err != nil {
		return false
	}
	for i := 0; i < len(tokens)-1; i++ {
		if tokens[i].kind == tokIdent && tokens[i+1].kind == tokLParen && normalizeFunctionName(tokens[i].text) == "SUBTOTAL" {
			return true
		}
	}
	return false
}

// eachSubtotalCell visits populated cells in rng, skipping nested SUBTOTAL
// formulas and (when ignoreHidden is true) hidden rows BEFORE evaluating them.
func eachSubtotalCell(e *Evaluator, rng rangeRef, ignoreHidden bool, fn func(Value) bool) {
	if rng.empty {
		return
	}
	if rng.r.Start == rng.r.End {
		cell := rng.r.Start
		if ignoreHidden && e.isRowHidden(rng.sheet, cell.Row) {
			return
		}
		raw := e.rawCell(rng.sheet, cell)
		if raw == "" || rawHasSubtotal(raw) {
			return
		}
		fn(e.Value(rng.sheet, cell))
		return
	}
	idx := e.index(rng.sheet)
	endRow := min(rng.r.End.Row, idx.rows-1)
	endCol := min(rng.r.End.Col, idx.cols-1)
	if endRow < rng.r.Start.Row || endCol < rng.r.Start.Col {
		return
	}
	span := idx.rowSlice(rng.r.Start.Row, endRow)
	startCol := rng.r.Start.Col
	for _, cell := range span {
		if cell.Col < startCol || cell.Col > endCol {
			continue
		}
		if ignoreHidden && e.isRowHidden(rng.sheet, cell.Row) {
			continue
		}
		raw := idx.raw[packCellPos(cell)]
		if raw == "" || rawHasSubtotal(raw) {
			continue
		}
		if !fn(e.Value(rng.sheet, cell)) {
			return
		}
	}
}

func fnSubtotal(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, -1) {
		return fail(ErrValue)
	}
	codeF, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	code := int(math.Trunc(codeF))
	ignoreHidden := false
	op := code
	if code >= 101 && code <= 111 {
		ignoreHidden = true
		op = code - 100
	} else if code < 1 || code > 11 {
		return fail(ErrValue)
	}

	refs := make([]rangeRef, 0, len(args)-1)
	for _, arg := range args[1:] {
		rng, bad := rangeArg(e, sheet, arg)
		if bad != nil {
			return scalar(*bad)
		}
		refs = append(refs, rng)
	}

	// Codes 2 (COUNT) and 3 (COUNTA) do not propagate errors from cells.
	if op == 2 || op == 3 {
		count := 0
		for _, rng := range refs {
			eachSubtotalCell(e, rng, ignoreHidden, func(v Value) bool {
				if op == 2 {
					if v.Kind == KindNumber {
						count++
					}
				} else if v.Kind != KindEmpty {
					count++
				}
				return true
			})
		}
		return scalar(Number(float64(count)))
	}

	var nums []float64
	var cellErr *Value
	for _, rng := range refs {
		eachSubtotalCell(e, rng, ignoreHidden, func(v Value) bool {
			switch v.Kind {
			case KindError:
				cp := v
				cellErr = &cp
				return false
			case KindNumber:
				nums = append(nums, v.Num)
			}
			return true
		})
		if cellErr != nil {
			return scalar(*cellErr)
		}
	}

	n := len(nums)
	switch op {
	case 1: // AVERAGE
		if n == 0 {
			return fail(ErrDiv0)
		}
		sum := 0.0
		for _, x := range nums {
			sum += x
		}
		return scalar(numberResult(round15(sum / float64(n))))
	case 4: // MAX
		if n == 0 {
			return scalar(Number(0))
		}
		best := nums[0]
		for _, x := range nums[1:] {
			if x > best {
				best = x
			}
		}
		return scalar(Number(best))
	case 5: // MIN
		if n == 0 {
			return scalar(Number(0))
		}
		best := nums[0]
		for _, x := range nums[1:] {
			if x < best {
				best = x
			}
		}
		return scalar(Number(best))
	case 6: // PRODUCT
		if n == 0 {
			return scalar(Number(0))
		}
		prod := 1.0
		for _, x := range nums {
			prod *= x
		}
		return scalar(numberResult(round15(prod)))
	case 9: // SUM
		sum := 0.0
		for _, x := range nums {
			sum += x
		}
		return scalar(numberResult(round15(sum)))
	case 7, 8, 10, 11: // STDEV.S, STDEV.P, VAR.S, VAR.P
		isSample := op == 7 || op == 10
		if isSample && n < 2 || !isSample && n < 1 {
			return fail(ErrDiv0)
		}
		sum := 0.0
		for _, x := range nums {
			sum += x
		}
		mean := sum / float64(n)
		ss := 0.0
		for _, x := range nums {
			d := x - mean
			ss += d * d
		}
		denom := float64(n)
		if isSample {
			denom = float64(n - 1)
		}
		variance := ss / denom
		if op == 7 || op == 8 {
			return scalar(numberResult(round15(math.Sqrt(variance))))
		}
		return scalar(numberResult(round15(variance)))
	}
	return fail(ErrValue)
}
