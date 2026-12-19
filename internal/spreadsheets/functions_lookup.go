package spreadsheets

import (
	"math"
	"strconv"
	"strings"
)

func isEmptyNode(n node) bool {
	_, ok := n.(emptyNode)
	return ok
}

func literalLookupEqual(target, v Value) bool {
	if target.Kind == KindEmpty {
		return v.Kind == KindEmpty
	}
	if v.Kind == KindEmpty || v.Kind == KindError || typeRank(target) != typeRank(v) {
		return false
	}
	return compareValues(target, v) == 0
}

// binarySearchXMatch performs binary search for XLOOKUP/XMATCH with
// searchMode in {2 (ascending), -2 (descending)} and matchMode in {0, -1, 1}.
func binarySearchXMatch(count int, at func(int) Value, target Value, matchMode, searchMode int) int {
	if count <= 0 || target.Kind == KindEmpty || target.Kind == KindError {
		return -1
	}
	descending := searchMode == -2
	if matchMode == -1 && !descending {
		return approximate(count, at, target, false)
	}
	if matchMode == 1 && descending {
		return approximate(count, at, target, true)
	}
	targetRank := typeRank(target)
	comparable := func(v Value) bool {
		return v.Kind != KindEmpty && v.Kind != KindError && typeRank(v) == targetRank
	}
	lo, hi := 0, count
	found := -1
	for lo < hi {
		mid := lo + (hi-lo)/2
		probe := mid
		v := at(probe)
		if !comparable(v) {
			probe = -1
			for step := 1; mid+step < hi || mid-step >= lo; step++ {
				if r := mid + step; r < hi {
					if rv := at(r); comparable(rv) {
						probe, v = r, rv
						break
					}
				}
				if l := mid - step; l >= lo {
					if lv := at(l); comparable(lv) {
						probe, v = l, lv
						break
					}
				}
			}
			if probe < 0 {
				break
			}
		}
		ord := compareValues(v, target)
		if matchMode == 0 {
			if ord == 0 {
				return probe
			}
			dir := ord
			if descending {
				dir = -dir
			}
			if dir < 0 {
				if probe < mid {
					lo = mid + 1
				} else {
					lo = probe + 1
				}
			} else {
				if probe > mid {
					hi = mid
				} else {
					hi = probe
				}
			}
			continue
		}
		// Remaining cases are leftmost match:
		//   (matchMode == 1 && !descending): first index with v >= target (ord >= 0)
		//   (matchMode == -1 && descending): first index with v <= target (ord <= 0)
		qualifies := (matchMode == 1 && ord >= 0) || (matchMode == -1 && ord <= 0)
		if qualifies {
			if found < 0 || probe < found {
				found = probe
			}
			if probe > mid {
				hi = mid
			} else {
				hi = probe
			}
		} else {
			if probe < mid {
				lo = mid + 1
			} else {
				lo = probe + 1
			}
		}
	}
	return found
}

// xmatchSearch returns the zero-based offset in a 1D vector matching target, or -1.
func xmatchSearch(e *Evaluator, vec rangeRef, vertical bool, target Value, matchMode, searchMode int) int {
	if vec.empty {
		return -1
	}
	count := vec.cols()
	if vertical {
		count = vec.rows()
	}
	if count <= 0 {
		return -1
	}
	at := func(i int) Value {
		if vertical {
			return vec.at(e, i, 0)
		}
		return vec.at(e, 0, i)
	}

	if searchMode == 2 || searchMode == -2 {
		if vertical {
			vec = sparseRows(e, vec)
			count = vec.rows()
		}
		return binarySearchXMatch(count, at, target, matchMode, searchMode)
	}

	// Empty target only matches empty cells in exact/wildcard linear search.
	if target.Kind == KindEmpty {
		if matchMode != 0 && matchMode != 2 {
			return -1
		}
		if searchMode == 1 {
			for i := 0; i < count; i++ {
				if at(i).Kind == KindEmpty {
					return i
				}
			}
		} else {
			for i := count - 1; i >= 0; i-- {
				if at(i).Kind == KindEmpty {
					return i
				}
			}
		}
		return -1
	}

	// Fast indexed exact match when forward literal match has no wildcard chars.
	if matchMode == 0 && searchMode == 1 && (target.Kind != KindText || !strings.ContainsAny(target.Text, "*?~")) {
		return exactLookup(e, vec, vertical, target)
	}

	positions := vectorPositions(e, vec, vertical)
	if len(positions) == 0 {
		return -1
	}

	start, stop, step := 0, len(positions), 1
	if searchMode == -1 {
		start, stop, step = len(positions)-1, -1, -1
	}

	switch matchMode {
	case 0:
		for i := start; i != stop; i += step {
			pos := positions[i]
			if literalLookupEqual(target, at(pos)) {
				return pos
			}
		}
		return -1
	case 2:
		if target.Kind == KindText {
			re := e.wildcardRegex(target.Text)
			for i := start; i != stop; i += step {
				pos := positions[i]
				v := at(pos)
				if v.Kind == KindText && re.MatchString(v.Text) {
					return pos
				}
			}
			return -1
		}
		for i := start; i != stop; i += step {
			pos := positions[i]
			if literalLookupEqual(target, at(pos)) {
				return pos
			}
		}
		return -1
	case -1, 1:
		targetRank := typeRank(target)
		bestIdx := -1
		var bestVal Value
		for i := start; i != stop; i += step {
			pos := positions[i]
			v := at(pos)
			if v.Kind == KindEmpty || v.Kind == KindError || typeRank(v) != targetRank {
				continue
			}
			ord := compareValues(v, target)
			if ord == 0 {
				return pos
			}
			if matchMode == -1 && ord < 0 {
				if bestIdx < 0 || compareValues(v, bestVal) > 0 {
					bestIdx = pos
					bestVal = v
				}
			} else if matchMode == 1 && ord > 0 {
				if bestIdx < 0 || compareValues(v, bestVal) < 0 {
					bestIdx = pos
					bestVal = v
				}
			}
		}
		return bestIdx
	}
	return -1
}

func parseXMatchModes(e *Evaluator, sheet int, matchNode, searchNode node) (int, int, *Value) {
	matchMode := 0
	if matchNode != nil && !isEmptyNode(matchNode) {
		m, failure := numberArg(e, sheet, matchNode)
		if failure != nil {
			return 0, 0, failure
		}
		matchMode = int(math.Trunc(m))
		if matchMode != 0 && matchMode != -1 && matchMode != 1 && matchMode != 2 {
			err := Error(ErrValue)
			return 0, 0, &err
		}
	}
	searchMode := 1
	if searchNode != nil && !isEmptyNode(searchNode) {
		s, failure := numberArg(e, sheet, searchNode)
		if failure != nil {
			return 0, 0, failure
		}
		searchMode = int(math.Trunc(s))
		if searchMode != 1 && searchMode != -1 && searchMode != 2 && searchMode != -2 {
			err := Error(ErrValue)
			return 0, 0, &err
		}
	}
	if matchMode == 2 && (searchMode == 2 || searchMode == -2) {
		err := Error(ErrValue)
		return 0, 0, &err
	}
	return matchMode, searchMode, nil
}

func xmatchSearchArray(e *Evaluator, vals []Value, target Value, matchMode, searchMode int) int {
	count := len(vals)
	if count <= 0 {
		return -1
	}
	at := func(i int) Value { return vals[i] }
	if searchMode == 2 || searchMode == -2 {
		return binarySearchXMatch(count, at, target, matchMode, searchMode)
	}
	start, stop, step := 0, count, 1
	if searchMode == -1 {
		start, stop, step = count-1, -1, -1
	}
	switch matchMode {
	case 0:
		for i := start; i != stop; i += step {
			if literalLookupEqual(target, vals[i]) {
				return i
			}
		}
		return -1
	case 2:
		if target.Kind == KindText {
			re := e.wildcardRegex(target.Text)
			for i := start; i != stop; i += step {
				v := vals[i]
				if v.Kind == KindText && re.MatchString(v.Text) {
					return i
				}
			}
			return -1
		}
		for i := start; i != stop; i += step {
			if literalLookupEqual(target, vals[i]) {
				return i
			}
		}
		return -1
	case -1, 1:
		targetRank := typeRank(target)
		bestIdx := -1
		var bestVal Value
		for i := start; i != stop; i += step {
			v := vals[i]
			if v.Kind == KindEmpty || v.Kind == KindError || typeRank(v) != targetRank {
				continue
			}
			ord := compareValues(v, target)
			if ord == 0 {
				return i
			}
			if matchMode == -1 && ord < 0 {
				if bestIdx < 0 || compareValues(v, bestVal) > 0 {
					bestIdx = i
					bestVal = v
				}
			} else if matchMode == 1 && ord > 0 {
				if bestIdx < 0 || compareValues(v, bestVal) < 0 {
					bestIdx = i
					bestVal = v
				}
			}
		}
		return bestIdx
	}
	return -1
}

func fnXLookup(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 3, 6) {
		return fail(ErrValue)
	}
	target := e.scalarOf(sheet, args[0])
	if target.Kind == KindError {
		return scalar(target)
	}
	lookupOp := e.eval(sheet, args[1])
	if lookupOp.lambda != nil {
		return fail(ErrValue)
	}
	if !lookupOp.isRange && lookupOp.arr == nil {
		if lookupOp.value.Kind == KindError {
			return lookupOp
		}
		return fail(ErrValue)
	}
	returnOp := e.eval(sheet, args[2])
	if returnOp.lambda != nil {
		return fail(ErrValue)
	}
	if !returnOp.isRange && returnOp.arr == nil {
		if returnOp.value.Kind == KindError {
			return returnOp
		}
		return fail(ErrValue)
	}

	var lRows, lCols, rRows, rCols int
	if lookupOp.isRange {
		lRows, lCols = lookupOp.rng.rows(), lookupOp.rng.cols()
	} else {
		lRows, lCols = lookupOp.arr.rows, lookupOp.arr.cols
	}
	if returnOp.isRange {
		rRows, rCols = returnOp.rng.rows(), returnOp.rng.cols()
	} else {
		rRows, rCols = returnOp.arr.rows, returnOp.arr.cols
	}

	if lRows > 1 && lCols > 1 {
		return fail(ErrValue)
	}

	vertical := lCols == 1
	if lRows == 1 && lCols == 1 {
		// A 1x1 lookup array matches either a single row or a single column return array.
		if rRows == 1 {
			vertical = true
		} else if rCols == 1 {
			vertical = false
		} else {
			return fail(ErrValue)
		}
	} else if vertical {
		if rRows != lRows {
			return fail(ErrValue)
		}
	} else {
		if rCols != lCols {
			return fail(ErrValue)
		}
	}

	var matchNode, searchNode node
	if len(args) >= 5 {
		matchNode = args[4]
	}
	if len(args) >= 6 {
		searchNode = args[5]
	}
	matchMode, searchMode, modeErr := parseXMatchModes(e, sheet, matchNode, searchNode)
	if modeErr != nil {
		return scalar(*modeErr)
	}

	var found int
	if lookupOp.isRange {
		found = xmatchSearch(e, lookupOp.rng, vertical, target, matchMode, searchMode)
	} else {
		found = xmatchSearchArray(e, lookupOp.arr.cells, target, matchMode, searchMode)
	}
	if found < 0 {
		if len(args) >= 4 && !isEmptyNode(args[3]) {
			return e.eval(sheet, args[3])
		}
		return fail(ErrNA)
	}

	if vertical {
		if returnOp.isRange {
			if rCols == 1 {
				c := Cell{returnOp.rng.r.Start.Row + found, returnOp.rng.r.Start.Col}
				return operand{isRange: true, rng: rangeRef{sheet: returnOp.rng.sheet, r: Range{Start: c, End: c}}}
			}
			if err := checkArrayBounds(1, rCols); err != nil {
				return scalar(*err)
			}
			cells := make([]Value, rCols)
			for c := 0; c < rCols; c++ {
				cells[c] = returnOp.rng.at(e, found, c)
			}
			return arrayOperand(1, rCols, cells)
		}
		if rCols == 1 {
			return scalar(returnOp.arr.cells[found])
		}
		cells := make([]Value, rCols)
		copy(cells, returnOp.arr.cells[found*rCols:(found+1)*rCols])
		return arrayOperand(1, rCols, cells)
	}

	if returnOp.isRange {
		if rRows == 1 {
			c := Cell{returnOp.rng.r.Start.Row, returnOp.rng.r.Start.Col + found}
			return operand{isRange: true, rng: rangeRef{sheet: returnOp.rng.sheet, r: Range{Start: c, End: c}}}
		}
		if err := checkArrayBounds(rRows, 1); err != nil {
			return scalar(*err)
		}
		cells := make([]Value, rRows)
		for r := 0; r < rRows; r++ {
			cells[r] = returnOp.rng.at(e, r, found)
		}
		return arrayOperand(rRows, 1, cells)
	}
	if rRows == 1 {
		return scalar(returnOp.arr.cells[found])
	}
	cells := make([]Value, rRows)
	for r := 0; r < rRows; r++ {
		cells[r] = returnOp.arr.cells[r*rCols+found]
	}
	return arrayOperand(rRows, 1, cells)
}

func fnXMatch(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 4) {
		return fail(ErrValue)
	}
	target := e.scalarOf(sheet, args[0])
	if target.Kind == KindError {
		return scalar(target)
	}
	lookupOp := e.eval(sheet, args[1])
	if lookupOp.lambda != nil {
		return fail(ErrValue)
	}
	if !lookupOp.isRange && lookupOp.arr == nil {
		if lookupOp.value.Kind == KindError {
			return lookupOp
		}
		return fail(ErrValue)
	}
	var matchNode, searchNode node
	if len(args) >= 3 {
		matchNode = args[2]
	}
	if len(args) >= 4 {
		searchNode = args[3]
	}
	matchMode, searchMode, modeErr := parseXMatchModes(e, sheet, matchNode, searchNode)
	if modeErr != nil {
		return scalar(*modeErr)
	}
	var found int
	if lookupOp.isRange {
		if lookupOp.rng.rows() > 1 && lookupOp.rng.cols() > 1 {
			return fail(ErrValue)
		}
		vertical := lookupOp.rng.cols() == 1
		found = xmatchSearch(e, lookupOp.rng, vertical, target, matchMode, searchMode)
	} else {
		if lookupOp.arr.rows > 1 && lookupOp.arr.cols > 1 {
			return fail(ErrValue)
		}
		found = xmatchSearchArray(e, lookupOp.arr.cells, target, matchMode, searchMode)
	}
	if found < 0 {
		return fail(ErrNA)
	}
	return scalar(Number(float64(found + 1)))
}

func fnHLookup(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 3, 4) {
		return fail(ErrValue)
	}
	target := e.scalarOf(sheet, args[0])
	if target.Kind == KindError {
		return scalar(target)
	}
	table, failure := rangeArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	rowNum, failure := numberArg(e, sheet, args[2])
	if failure != nil {
		return scalar(*failure)
	}
	sorted := true
	if len(args) == 4 && !isEmptyNode(args[3]) {
		flag := e.scalarOf(sheet, args[3])
		if flag.Kind == KindError {
			return scalar(flag)
		}
		if sorted, failure = toBool(flag); failure != nil {
			return scalar(*failure)
		}
	}
	row := int(math.Floor(rowNum))
	if row < 1 {
		return fail(ErrValue)
	}
	if row > table.rows() {
		return fail(ErrRef)
	}
	firstRow := rangeRef{
		sheet: table.sheet,
		r:     Range{Start: table.r.Start, End: Cell{table.r.Start.Row, table.r.End.Col}},
		empty: table.empty,
	}
	col := -1
	if sorted {
		at := func(i int) Value { return table.at(e, 0, i) }
		col = approximate(table.cols(), at, target, false)
	} else {
		col = exactLookup(e, firstRow, false, target)
	}
	if col < 0 {
		return fail(ErrNA)
	}
	return scalar(table.at(e, row-1, col))
}

func fnLookup(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 3) {
		return fail(ErrValue)
	}
	target := e.scalarOf(sheet, args[0])
	if target.Kind == KindError {
		return scalar(target)
	}
	lookupArr, failure := rangeArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}

	if len(args) == 3 {
		// Vector form.
		resultArr, failure := rangeArg(e, sheet, args[2])
		if failure != nil {
			return scalar(*failure)
		}
		if lookupArr.rows() > 1 && lookupArr.cols() > 1 {
			return fail(ErrValue)
		}
		if resultArr.rows() > 1 && resultArr.cols() > 1 {
			return fail(ErrValue)
		}
		verticalL := lookupArr.rows() >= lookupArr.cols()
		if verticalL {
			lookupArr = sparseRows(e, lookupArr)
		}
		countL := lookupArr.cols()
		if verticalL {
			countL = lookupArr.rows()
		}
		pos := approximate(countL, func(i int) Value {
			if verticalL {
				return lookupArr.at(e, i, 0)
			}
			return lookupArr.at(e, 0, i)
		}, target, false)
		if pos < 0 {
			return fail(ErrNA)
		}
		verticalR := resultArr.rows() >= resultArr.cols()
		if verticalR {
			if pos >= resultArr.rows() {
				return fail(ErrNA)
			}
			return scalar(resultArr.at(e, pos, 0))
		}
		if pos >= resultArr.cols() {
			return fail(ErrNA)
		}
		return scalar(resultArr.at(e, 0, pos))
	}

	// Array form: wider than tall -> search first row, return last row;
	// taller or square -> search first column, return last column.
	if lookupArr.cols() > lookupArr.rows() {
		pos := approximate(lookupArr.cols(), func(i int) Value {
			return lookupArr.at(e, 0, i)
		}, target, false)
		if pos < 0 {
			return fail(ErrNA)
		}
		return scalar(lookupArr.at(e, lookupArr.rows()-1, pos))
	}
	lookupArr = sparseRows(e, lookupArr)
	pos := approximate(lookupArr.rows(), func(i int) Value {
		return lookupArr.at(e, i, 0)
	}, target, false)
	if pos < 0 {
		return fail(ErrNA)
	}
	return scalar(lookupArr.at(e, pos, lookupArr.cols()-1))
}

func fnChoose(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, -1) {
		return fail(ErrValue)
	}
	idxF, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	idx := int(math.Trunc(idxF))
	if idx < 1 || idx >= len(args) {
		return fail(ErrValue)
	}
	return e.eval(sheet, args[idx])
}

func fnRow(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 0, 1) {
		return fail(ErrValue)
	}
	if len(args) == 0 || isEmptyNode(args[0]) {
		return scalar(Number(float64(e.evalCell().Row + 1)))
	}
	rng, failure := rangeArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	return scalar(Number(float64(rng.r.Start.Row + 1)))
}

func fnColumn(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 0, 1) {
		return fail(ErrValue)
	}
	if len(args) == 0 || isEmptyNode(args[0]) {
		return scalar(Number(float64(e.evalCell().Col + 1)))
	}
	rng, failure := rangeArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	return scalar(Number(float64(rng.r.Start.Col + 1)))
}

func fnRows(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	op := e.eval(sheet, args[0])
	if op.arr != nil {
		return scalar(Number(float64(op.arr.rows)))
	}
	if op.isRange {
		return scalar(Number(float64(op.rng.rows())))
	}
	if op.lambda == nil && op.value.Kind == KindError {
		return op
	}
	return fail(ErrValue)
}

func fnColumns(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	op := e.eval(sheet, args[0])
	if op.arr != nil {
		return scalar(Number(float64(op.arr.cols)))
	}
	if op.isRange {
		return scalar(Number(float64(op.rng.cols())))
	}
	if op.lambda == nil && op.value.Kind == KindError {
		return op
	}
	return fail(ErrValue)
}

func fnOffset(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 3, 5) {
		return fail(ErrValue)
	}
	base, failure := rangeArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	dRowF, failure := numberArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	dColF, failure := numberArg(e, sheet, args[2])
	if failure != nil {
		return scalar(*failure)
	}
	height := base.rows()
	if len(args) >= 4 && !isEmptyNode(args[3]) {
		hF, failure := numberArg(e, sheet, args[3])
		if failure != nil {
			return scalar(*failure)
		}
		height = int(math.Trunc(hF))
	}
	width := base.cols()
	if len(args) >= 5 && !isEmptyNode(args[4]) {
		wF, failure := numberArg(e, sheet, args[4])
		if failure != nil {
			return scalar(*failure)
		}
		width = int(math.Trunc(wF))
	}
	if height <= 0 || width <= 0 {
		return fail(ErrRef)
	}
	startRow := base.r.Start.Row + int(math.Trunc(dRowF))
	startCol := base.r.Start.Col + int(math.Trunc(dColF))
	endRow := startRow + height - 1
	endCol := startCol + width - 1
	if startRow < 0 || startCol < 0 || endRow >= MaxRows || endCol >= MaxColumns {
		return fail(ErrRef)
	}
	return operand{
		isRange: true,
		rng:     rangeRef{sheet: base.sheet, r: Range{Start: Cell{startRow, startCol}, End: Cell{endRow, endCol}}},
	}
}

func parseR1C1Coord(s string, pos int, base int, limit int) (int, int, bool) {
	if pos < len(s) && s[pos] == '[' {
		end := strings.IndexByte(s[pos+1:], ']')
		if end < 1 {
			return 0, pos, false
		}
		delta, err := strconv.Atoi(s[pos+1 : pos+1+end])
		if err != nil {
			return 0, pos, false
		}
		val := base + delta
		if val < 0 || val >= limit {
			return 0, pos, false
		}
		return val, pos + 1 + end + 1, true
	}
	j := pos
	for j < len(s) && s[j] >= '0' && s[j] <= '9' {
		j++
	}
	if j == pos {
		// Bare R or C means relative offset 0 (current cell's row/col).
		if base < 0 || base >= limit {
			return 0, pos, false
		}
		return base, pos, true
	}
	abs, err := strconv.Atoi(s[pos:j])
	if err != nil || abs < 1 || abs > limit {
		return 0, pos, false
	}
	return abs - 1, j, true
}

func parseR1C1Cell(s string, base Cell) (Cell, bool) {
	s = strings.TrimSpace(s)
	if len(s) < 2 || (s[0] != 'R' && s[0] != 'r') {
		return Cell{}, false
	}
	row, pos, ok := parseR1C1Coord(s, 1, base.Row, MaxRows)
	if !ok || pos >= len(s) || (s[pos] != 'C' && s[pos] != 'c') {
		return Cell{}, false
	}
	col, end, ok := parseR1C1Coord(s, pos+1, base.Col, MaxColumns)
	if !ok || end != len(s) {
		return Cell{}, false
	}
	return Cell{Row: row, Col: col}, true
}

func parseR1C1Axis(s string, prefix byte, base int, limit int) (int, bool) {
	s = strings.TrimSpace(s)
	if len(s) < 1 || (s[0] != prefix && s[0] != prefix+'a'-'A') {
		return 0, false
	}
	val, end, ok := parseR1C1Coord(s, 1, base, limit)
	if !ok || end != len(s) {
		return 0, false
	}
	return val, true
}

func parseR1C1Range(ref string, base Cell) (Range, bool, bool) {
	ref = strings.TrimSpace(ref)
	left, right, pair := strings.Cut(ref, ":")
	if !pair {
		if c, ok := parseR1C1Cell(ref, base); ok {
			return Range{Start: c, End: c}, false, true
		}
		if r, ok := parseR1C1Axis(ref, 'R', base.Row, MaxRows); ok {
			return Range{Start: Cell{r, 0}, End: Cell{r, MaxColumns - 1}}, true, true
		}
		if c, ok := parseR1C1Axis(ref, 'C', base.Col, MaxColumns); ok {
			return Range{Start: Cell{0, c}, End: Cell{MaxRows - 1, c}}, true, true
		}
		return Range{}, false, false
	}
	if a, ok := parseR1C1Cell(left, base); ok {
		b, ok := parseR1C1Cell(right, base)
		if !ok {
			return Range{}, false, false
		}
		return normalizeRange(a, b), false, true
	}
	if a, ok := parseR1C1Axis(left, 'R', base.Row, MaxRows); ok {
		b, ok := parseR1C1Axis(right, 'R', base.Row, MaxRows)
		if !ok {
			return Range{}, false, false
		}
		return normalizeRange(Cell{a, 0}, Cell{b, MaxColumns - 1}), true, true
	}
	if a, ok := parseR1C1Axis(left, 'C', base.Col, MaxColumns); ok {
		b, ok := parseR1C1Axis(right, 'C', base.Col, MaxColumns)
		if !ok {
			return Range{}, false, false
		}
		return normalizeRange(Cell{0, a}, Cell{MaxRows - 1, b}), true, true
	}
	return Range{}, false, false
}

func isWholeA1Range(rest string) bool {
	left, _, pair := strings.Cut(strings.TrimSpace(rest), ":")
	if !pair {
		return false
	}
	if _, err := ParseCell(left); err == nil {
		return false
	}
	return true
}

func fnIndirect(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 2) {
		return fail(ErrValue)
	}
	refText, failure := textArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	a1 := true
	if len(args) == 2 && !isEmptyNode(args[1]) {
		flag := e.scalarOf(sheet, args[1])
		if flag.Kind == KindError {
			return scalar(flag)
		}
		if a1, failure = toBool(flag); failure != nil {
			return scalar(*failure)
		}
	}
	refText = strings.TrimSpace(refText)
	if refText == "" {
		return fail(ErrRef)
	}
	sheetName, rest, err := SplitSheetRef(refText)
	if err != nil {
		return fail(ErrRef)
	}
	hasSheet := strings.Contains(refText, "!")
	if hasSheet && sheetName == "" {
		return fail(ErrRef)
	}
	target := e.resolveSheet(sheet, sheetName, hasSheet)
	if target < 0 {
		return fail(ErrRef)
	}

	var rng Range
	var whole bool
	if a1 {
		r, err := ParseRange(rest)
		if err != nil {
			return fail(ErrRef)
		}
		rng = r
		whole = isWholeA1Range(rest)
	} else {
		r, w, ok := parseR1C1Range(rest, e.evalCell())
		if !ok {
			return fail(ErrRef)
		}
		rng = r
		whole = w
	}

	if whole {
		index := e.index(target)
		clipped := rng
		clipped.End.Row = min(clipped.End.Row, index.rows-1)
		clipped.End.Col = min(clipped.End.Col, index.cols-1)
		if clipped.End.Row < clipped.Start.Row || clipped.End.Col < clipped.Start.Col {
			return operand{isRange: true, rng: rangeRef{sheet: target, r: rng, empty: true}}
		}
		rng = clipped
	}
	return operand{isRange: true, rng: rangeRef{sheet: target, r: rng}}
}

func fnAddress(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 5) {
		return fail(ErrValue)
	}
	rowF, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	colF, failure := numberArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	rowNum := int(math.Trunc(rowF))
	colNum := int(math.Trunc(colF))
	if rowNum < 1 || rowNum > MaxRows || colNum < 1 || colNum > MaxColumns {
		return fail(ErrValue)
	}

	absNum := 1
	if len(args) >= 3 && !isEmptyNode(args[2]) {
		aF, failure := numberArg(e, sheet, args[2])
		if failure != nil {
			return scalar(*failure)
		}
		absNum = int(math.Trunc(aF))
		if absNum < 1 || absNum > 4 {
			return fail(ErrValue)
		}
	}

	a1 := true
	if len(args) >= 4 && !isEmptyNode(args[3]) {
		flag := e.scalarOf(sheet, args[3])
		if flag.Kind == KindError {
			return scalar(flag)
		}
		if a1, failure = toBool(flag); failure != nil {
			return scalar(*failure)
		}
	}

	sheetPrefix := ""
	if len(args) >= 5 && !isEmptyNode(args[4]) {
		st, failure := textArg(e, sheet, args[4])
		if failure != nil {
			return scalar(*failure)
		}
		if st != "" {
			sheetPrefix = QuoteSheet(st) + "!"
		}
	}

	absRow := absNum == 1 || absNum == 2
	absCol := absNum == 1 || absNum == 3
	var body string
	if a1 {
		colStr := ColumnName(colNum - 1)
		rowStr := strconv.Itoa(rowNum)
		if absCol {
			colStr = "$" + colStr
		}
		if absRow {
			rowStr = "$" + rowStr
		}
		body = colStr + rowStr
	} else {
		rowPart := "R[" + strconv.Itoa(rowNum) + "]"
		if absRow {
			rowPart = "R" + strconv.Itoa(rowNum)
		}
		colPart := "C[" + strconv.Itoa(colNum) + "]"
		if absCol {
			colPart = "C" + strconv.Itoa(colNum)
		}
		body = rowPart + colPart
	}
	return scalar(Text(sheetPrefix + body))
}
