package spreadsheets

import (
	"math"
	"sort"
	"strconv"
	"strings"
)

// Tier 3 dynamic array functions (15):
// FILTER, SORT, SORTBY, UNIQUE, SEQUENCE, TOCOL, TOROW, VSTACK, HSTACK,
// TAKE, DROP, CHOOSECOLS, CHOOSEROWS, TRANSPOSE, FREQUENCY.

func evalArrayArg(e *Evaluator, sheet int, n node, propagateScalarError bool) (*arrayVal, *Value) {
	op := e.eval(sheet, n)
	if op.lambda != nil {
		err := Error(ErrValue)
		return nil, &err
	}
	if propagateScalarError && !op.isRange && op.arr == nil && op.value.Kind == KindError {
		return nil, &op.value
	}
	return operandToArray(e, op)
}

func sortCompareValues(a, b Value, desc bool) int {
	if a.Kind == KindEmpty && b.Kind == KindEmpty {
		return 0
	}
	// Empty cells always sort last regardless of ascending/descending order.
	if a.Kind == KindEmpty {
		return 1
	}
	if b.Kind == KindEmpty {
		return -1
	}
	if a.Kind == KindError || b.Kind == KindError {
		if a.Kind == KindError && b.Kind == KindError {
			return 0
		}
		ra, rb := typeRank(a), typeRank(b)
		c := cmp(ra, rb)
		if desc {
			return -c
		}
		return c
	}
	c := compareValues(a, b)
	if desc {
		return -c
	}
	return c
}

func valueDedupKey(v Value) string {
	switch v.Kind {
	case KindEmpty:
		return "e:"
	case KindNumber:
		n := round15(v.Num)
		if n == 0 {
			n = 0
		}
		return "n:" + NumberText(n)
	case KindText:
		return "t:" + strings.ToLower(v.Text)
	case KindBool:
		if v.Bool {
			return "b:1"
		}
		return "b:0"
	case KindError:
		return "x:" + v.Text
	}
	return "e:"
}

func fnFilter(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 3) {
		return fail(ErrValue)
	}
	arr, errVal := evalArrayArg(e, sheet, args[0], true)
	if errVal != nil {
		return scalar(*errVal)
	}
	if arr.rows == 0 || arr.cols == 0 {
		if len(args) == 3 && !isEmptyNode(args[2]) {
			return e.eval(sheet, args[2])
		}
		return fail(ErrCalc)
	}
	inc, errVal := evalArrayArg(e, sheet, args[1], true)
	if errVal != nil {
		return scalar(*errVal)
	}

	if inc.cols == 1 && inc.rows == arr.rows {
		var keep []int
		for r := 0; r < arr.rows; r++ {
			v := inc.cells[r]
			if v.Kind == KindError {
				return scalar(v)
			}
			truth, bad := toBool(v)
			if bad != nil {
				return scalar(*bad)
			}
			if truth {
				keep = append(keep, r)
			}
		}
		if len(keep) == 0 {
			if len(args) == 3 && !isEmptyNode(args[2]) {
				return e.eval(sheet, args[2])
			}
			return fail(ErrCalc)
		}
		cells := make([]Value, len(keep)*arr.cols)
		for i, r := range keep {
			copy(cells[i*arr.cols:(i+1)*arr.cols], arr.cells[r*arr.cols:(r+1)*arr.cols])
		}
		return arrayOperand(len(keep), arr.cols, cells)
	}

	if inc.rows == 1 && inc.cols == arr.cols {
		var keep []int
		for c := 0; c < arr.cols; c++ {
			v := inc.cells[c]
			if v.Kind == KindError {
				return scalar(v)
			}
			truth, bad := toBool(v)
			if bad != nil {
				return scalar(*bad)
			}
			if truth {
				keep = append(keep, c)
			}
		}
		if len(keep) == 0 {
			if len(args) == 3 && !isEmptyNode(args[2]) {
				return e.eval(sheet, args[2])
			}
			return fail(ErrCalc)
		}
		cells := make([]Value, arr.rows*len(keep))
		for r := 0; r < arr.rows; r++ {
			for j, c := range keep {
				cells[r*len(keep)+j] = arr.cells[r*arr.cols+c]
			}
		}
		return arrayOperand(arr.rows, len(keep), cells)
	}

	return fail(ErrValue)
}

func fnSort(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 4) {
		return fail(ErrValue)
	}
	arr, errVal := evalArrayArg(e, sheet, args[0], true)
	if errVal != nil {
		return scalar(*errVal)
	}
	if arr.rows == 0 || arr.cols == 0 {
		return fail(ErrCalc)
	}
	sortIndex := 1
	if len(args) >= 2 && !isEmptyNode(args[1]) {
		n, failure := numberArg(e, sheet, args[1])
		if failure != nil {
			return scalar(*failure)
		}
		sortIndex = int(math.Trunc(n))
	}
	sortOrder := 1
	if len(args) >= 3 && !isEmptyNode(args[2]) {
		n, failure := numberArg(e, sheet, args[2])
		if failure != nil {
			return scalar(*failure)
		}
		sortOrder = int(math.Trunc(n))
		if sortOrder != 1 && sortOrder != -1 {
			return fail(ErrValue)
		}
	}
	byCol := false
	if len(args) >= 4 && !isEmptyNode(args[3]) {
		v := e.scalarOf(sheet, args[3])
		if v.Kind == KindError {
			return scalar(v)
		}
		var failure *Value
		byCol, failure = toBool(v)
		if failure != nil {
			return scalar(*failure)
		}
	}

	desc := sortOrder == -1
	if !byCol {
		if sortIndex < 1 || sortIndex > arr.cols {
			return fail(ErrValue)
		}
		col := sortIndex - 1
		order := make([]int, arr.rows)
		for i := range order {
			order[i] = i
		}
		sort.SliceStable(order, func(i, j int) bool {
			return sortCompareValues(arr.cells[order[i]*arr.cols+col], arr.cells[order[j]*arr.cols+col], desc) < 0
		})
		cells := make([]Value, arr.rows*arr.cols)
		for i, r := range order {
			copy(cells[i*arr.cols:(i+1)*arr.cols], arr.cells[r*arr.cols:(r+1)*arr.cols])
		}
		return arrayOperand(arr.rows, arr.cols, cells)
	}

	if sortIndex < 1 || sortIndex > arr.rows {
		return fail(ErrValue)
	}
	row := sortIndex - 1
	order := make([]int, arr.cols)
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool {
		return sortCompareValues(arr.cells[row*arr.cols+order[i]], arr.cells[row*arr.cols+order[j]], desc) < 0
	})
	cells := make([]Value, arr.rows*arr.cols)
	for r := 0; r < arr.rows; r++ {
		for j, c := range order {
			cells[r*arr.cols+j] = arr.cells[r*arr.cols+c]
		}
	}
	return arrayOperand(arr.rows, arr.cols, cells)
}

func fnSortBy(e *Evaluator, sheet int, args []node) operand {
	if len(args) < 2 {
		return fail(ErrValue)
	}
	arr, errVal := evalArrayArg(e, sheet, args[0], true)
	if errVal != nil {
		return scalar(*errVal)
	}
	if arr.rows == 0 || arr.cols == 0 {
		return fail(ErrCalc)
	}

	type sortKey struct {
		vals []Value
		desc bool
	}
	var keys []sortKey
	byCol := false

	for i := 1; i < len(args); i += 2 {
		byArr, errVal := evalArrayArg(e, sheet, args[i], true)
		if errVal != nil {
			return scalar(*errVal)
		}
		if byArr.rows > 1 && byArr.cols > 1 {
			return fail(ErrValue)
		}
		if i == 1 {
			if byArr.cols == 1 && byArr.rows == arr.rows {
				byCol = false
			} else if byArr.rows == 1 && byArr.cols == arr.cols {
				byCol = true
			} else {
				return fail(ErrValue)
			}
		} else {
			if !byCol {
				if byArr.cols != 1 || byArr.rows != arr.rows {
					return fail(ErrValue)
				}
			} else {
				if byArr.rows != 1 || byArr.cols != arr.cols {
					return fail(ErrValue)
				}
			}
		}
		ord := 1
		if i+1 < len(args) && !isEmptyNode(args[i+1]) {
			n, failure := numberArg(e, sheet, args[i+1])
			if failure != nil {
				return scalar(*failure)
			}
			ord = int(math.Trunc(n))
			if ord != 1 && ord != -1 {
				return fail(ErrValue)
			}
		}
		keys = append(keys, sortKey{vals: byArr.cells, desc: ord == -1})
	}

	if !byCol {
		order := make([]int, arr.rows)
		for i := range order {
			order[i] = i
		}
		sort.SliceStable(order, func(i, j int) bool {
			a, b := order[i], order[j]
			for _, k := range keys {
				if c := sortCompareValues(k.vals[a], k.vals[b], k.desc); c != 0 {
					return c < 0
				}
			}
			return false
		})
		cells := make([]Value, arr.rows*arr.cols)
		for i, r := range order {
			copy(cells[i*arr.cols:(i+1)*arr.cols], arr.cells[r*arr.cols:(r+1)*arr.cols])
		}
		return arrayOperand(arr.rows, arr.cols, cells)
	}

	order := make([]int, arr.cols)
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool {
		a, b := order[i], order[j]
		for _, k := range keys {
			if c := sortCompareValues(k.vals[a], k.vals[b], k.desc); c != 0 {
				return c < 0
			}
		}
		return false
	})
	cells := make([]Value, arr.rows*arr.cols)
	for r := 0; r < arr.rows; r++ {
		for j, c := range order {
			cells[r*arr.cols+j] = arr.cells[r*arr.cols+c]
		}
	}
	return arrayOperand(arr.rows, arr.cols, cells)
}

func fnUnique(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 3) {
		return fail(ErrValue)
	}
	arr, errVal := evalArrayArg(e, sheet, args[0], true)
	if errVal != nil {
		return scalar(*errVal)
	}
	if arr.rows == 0 || arr.cols == 0 {
		return fail(ErrCalc)
	}
	byCol := false
	if len(args) >= 2 && !isEmptyNode(args[1]) {
		v := e.scalarOf(sheet, args[1])
		if v.Kind == KindError {
			return scalar(v)
		}
		var failure *Value
		byCol, failure = toBool(v)
		if failure != nil {
			return scalar(*failure)
		}
	}
	exactlyOnce := false
	if len(args) >= 3 && !isEmptyNode(args[2]) {
		v := e.scalarOf(sheet, args[2])
		if v.Kind == KindError {
			return scalar(v)
		}
		var failure *Value
		exactlyOnce, failure = toBool(v)
		if failure != nil {
			return scalar(*failure)
		}
	}

	if !byCol {
		keys := make([]string, arr.rows)
		counts := make(map[string]int, arr.rows)
		var sb strings.Builder
		for r := 0; r < arr.rows; r++ {
			sb.Reset()
			for c := 0; c < arr.cols; c++ {
				ek := valueDedupKey(arr.cells[r*arr.cols+c])
				sb.WriteString(strconv.Itoa(len(ek)))
				sb.WriteByte(':')
				sb.WriteString(ek)
				sb.WriteByte('|')
			}
			k := sb.String()
			keys[r] = k
			counts[k]++
		}
		seen := make(map[string]bool, len(counts))
		var keep []int
		for r, k := range keys {
			if exactlyOnce {
				if counts[k] == 1 {
					keep = append(keep, r)
				}
			} else if !seen[k] {
				seen[k] = true
				keep = append(keep, r)
			}
		}
		if len(keep) == 0 {
			return fail(ErrCalc)
		}
		cells := make([]Value, len(keep)*arr.cols)
		for i, r := range keep {
			copy(cells[i*arr.cols:(i+1)*arr.cols], arr.cells[r*arr.cols:(r+1)*arr.cols])
		}
		return arrayOperand(len(keep), arr.cols, cells)
	}

	keys := make([]string, arr.cols)
	counts := make(map[string]int, arr.cols)
	var sb strings.Builder
	for c := 0; c < arr.cols; c++ {
		sb.Reset()
		for r := 0; r < arr.rows; r++ {
			ek := valueDedupKey(arr.cells[r*arr.cols+c])
			sb.WriteString(strconv.Itoa(len(ek)))
			sb.WriteByte(':')
			sb.WriteString(ek)
			sb.WriteByte('|')
		}
		k := sb.String()
		keys[c] = k
		counts[k]++
	}
	seen := make(map[string]bool, len(counts))
	var keep []int
	for c, k := range keys {
		if exactlyOnce {
			if counts[k] == 1 {
				keep = append(keep, c)
			}
		} else if !seen[k] {
			seen[k] = true
			keep = append(keep, c)
		}
	}
	if len(keep) == 0 {
		return fail(ErrCalc)
	}
	cells := make([]Value, arr.rows*len(keep))
	for r := 0; r < arr.rows; r++ {
		for j, c := range keep {
			cells[r*len(keep)+j] = arr.cells[r*arr.cols+c]
		}
	}
	return arrayOperand(arr.rows, len(keep), cells)
}

func fnSequence(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 4) {
		return fail(ErrValue)
	}
	rowsF, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	colsF := 1.0
	if len(args) >= 2 && !isEmptyNode(args[1]) {
		if colsF, failure = numberArg(e, sheet, args[1]); failure != nil {
			return scalar(*failure)
		}
	}
	start := 1.0
	if len(args) >= 3 && !isEmptyNode(args[2]) {
		if start, failure = numberArg(e, sheet, args[2]); failure != nil {
			return scalar(*failure)
		}
	}
	step := 1.0
	if len(args) >= 4 && !isEmptyNode(args[3]) {
		if step, failure = numberArg(e, sheet, args[3]); failure != nil {
			return scalar(*failure)
		}
	}
	if math.IsNaN(rowsF) || math.IsInf(rowsF, 0) || math.IsNaN(colsF) || math.IsInf(colsF, 0) {
		return fail(ErrNum)
	}
	rows := int(math.Trunc(rowsF))
	cols := int(math.Trunc(colsF))
	if rows <= 0 || cols <= 0 {
		return fail(ErrCalc)
	}
	if err := checkArrayBounds(rows, cols); err != nil {
		return scalar(*err)
	}
	n := rows * cols
	cells := make([]Value, n)
	for i := 0; i < n; i++ {
		cells[i] = numberResult(round15(start + float64(i)*step))
	}
	return arrayOperand(rows, cols, cells)
}

func evalToColRow(e *Evaluator, sheet int, args []node, toRow bool) operand {
	if !arity(args, 1, 3) {
		return fail(ErrValue)
	}
	arr, errVal := evalArrayArg(e, sheet, args[0], false)
	if errVal != nil {
		return scalar(*errVal)
	}
	ignore := 0
	if len(args) >= 2 && !isEmptyNode(args[1]) {
		n, failure := numberArg(e, sheet, args[1])
		if failure != nil {
			return scalar(*failure)
		}
		ignore = int(math.Trunc(n))
		if ignore < 0 || ignore > 3 {
			return fail(ErrValue)
		}
	}
	scanByCol := false
	if len(args) >= 3 && !isEmptyNode(args[2]) {
		v := e.scalarOf(sheet, args[2])
		if v.Kind == KindError {
			return scalar(v)
		}
		var failure *Value
		scanByCol, failure = toBool(v)
		if failure != nil {
			return scalar(*failure)
		}
	}
	ignoreBlanks := ignore == 1 || ignore == 3
	ignoreErrors := ignore == 2 || ignore == 3
	var out []Value
	keep := func(v Value) {
		if ignoreBlanks && v.Kind == KindEmpty {
			return
		}
		if ignoreErrors && v.Kind == KindError {
			return
		}
		out = append(out, v)
	}
	if !scanByCol {
		for r := 0; r < arr.rows; r++ {
			for c := 0; c < arr.cols; c++ {
				keep(arr.cells[r*arr.cols+c])
			}
		}
	} else {
		for c := 0; c < arr.cols; c++ {
			for r := 0; r < arr.rows; r++ {
				keep(arr.cells[r*arr.cols+c])
			}
		}
	}
	if len(out) == 0 {
		return fail(ErrCalc)
	}
	if toRow {
		if err := checkArrayBounds(1, len(out)); err != nil {
			return scalar(*err)
		}
		return arrayOperand(1, len(out), out)
	}
	if err := checkArrayBounds(len(out), 1); err != nil {
		return scalar(*err)
	}
	return arrayOperand(len(out), 1, out)
}

func fnToCol(e *Evaluator, sheet int, args []node) operand {
	return evalToColRow(e, sheet, args, false)
}

func fnToRow(e *Evaluator, sheet int, args []node) operand {
	return evalToColRow(e, sheet, args, true)
}

func fnVStack(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, -1) {
		return fail(ErrValue)
	}
	arrs := make([]*arrayVal, 0, len(args))
	totalRows := 0
	maxCols := 0
	for _, arg := range args {
		if isEmptyNode(arg) {
			return fail(ErrValue)
		}
		arr, errVal := evalArrayArg(e, sheet, arg, false)
		if errVal != nil {
			return scalar(*errVal)
		}
		if arr.rows == 0 || arr.cols == 0 {
			continue
		}
		arrs = append(arrs, arr)
		totalRows += arr.rows
		if arr.cols > maxCols {
			maxCols = arr.cols
		}
	}
	if totalRows == 0 || maxCols == 0 {
		return fail(ErrCalc)
	}
	if err := checkArrayBounds(totalRows, maxCols); err != nil {
		return scalar(*err)
	}
	cells := make([]Value, totalRows*maxCols)
	rowOut := 0
	for _, a := range arrs {
		for r := 0; r < a.rows; r++ {
			for c := 0; c < maxCols; c++ {
				if c < a.cols {
					cells[rowOut*maxCols+c] = a.cells[r*a.cols+c]
				} else {
					cells[rowOut*maxCols+c] = Error(ErrNA)
				}
			}
			rowOut++
		}
	}
	return arrayOperand(totalRows, maxCols, cells)
}

func fnHStack(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, -1) {
		return fail(ErrValue)
	}
	arrs := make([]*arrayVal, 0, len(args))
	maxRows := 0
	totalCols := 0
	for _, arg := range args {
		if isEmptyNode(arg) {
			return fail(ErrValue)
		}
		arr, errVal := evalArrayArg(e, sheet, arg, false)
		if errVal != nil {
			return scalar(*errVal)
		}
		if arr.rows == 0 || arr.cols == 0 {
			continue
		}
		arrs = append(arrs, arr)
		if arr.rows > maxRows {
			maxRows = arr.rows
		}
		totalCols += arr.cols
	}
	if maxRows == 0 || totalCols == 0 {
		return fail(ErrCalc)
	}
	if err := checkArrayBounds(maxRows, totalCols); err != nil {
		return scalar(*err)
	}
	cells := make([]Value, maxRows*totalCols)
	colOffset := 0
	for _, a := range arrs {
		for r := 0; r < maxRows; r++ {
			for c := 0; c < a.cols; c++ {
				if r < a.rows {
					cells[r*totalCols+colOffset+c] = a.cells[r*a.cols+c]
				} else {
					cells[r*totalCols+colOffset+c] = Error(ErrNA)
				}
			}
		}
		colOffset += a.cols
	}
	return arrayOperand(maxRows, totalCols, cells)
}

func fnTake(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 3) {
		return fail(ErrValue)
	}
	arr, errVal := evalArrayArg(e, sheet, args[0], true)
	if errVal != nil {
		return scalar(*errVal)
	}
	if arr.rows == 0 || arr.cols == 0 {
		return fail(ErrCalc)
	}
	hasRows := !isEmptyNode(args[1])
	hasCols := len(args) >= 3 && !isEmptyNode(args[2])
	if !hasRows && !hasCols {
		return fail(ErrValue)
	}
	rStart, rEnd := 0, arr.rows
	if hasRows {
		rf, failure := numberArg(e, sheet, args[1])
		if failure != nil {
			return scalar(*failure)
		}
		r := int(math.Trunc(rf))
		if r == 0 {
			return fail(ErrCalc)
		}
		if r > 0 {
			rEnd = min(r, arr.rows)
		} else {
			take := min(-r, arr.rows)
			rStart = arr.rows - take
		}
	}
	cStart, cEnd := 0, arr.cols
	if hasCols {
		cf, failure := numberArg(e, sheet, args[2])
		if failure != nil {
			return scalar(*failure)
		}
		c := int(math.Trunc(cf))
		if c == 0 {
			return fail(ErrCalc)
		}
		if c > 0 {
			cEnd = min(c, arr.cols)
		} else {
			take := min(-c, arr.cols)
			cStart = arr.cols - take
		}
	}
	outRows := rEnd - rStart
	outCols := cEnd - cStart
	if outRows <= 0 || outCols <= 0 {
		return fail(ErrCalc)
	}
	cells := make([]Value, outRows*outCols)
	for r := 0; r < outRows; r++ {
		for c := 0; c < outCols; c++ {
			cells[r*outCols+c] = arr.cells[(rStart+r)*arr.cols+(cStart+c)]
		}
	}
	return arrayOperand(outRows, outCols, cells)
}

func fnDrop(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 3) {
		return fail(ErrValue)
	}
	arr, errVal := evalArrayArg(e, sheet, args[0], true)
	if errVal != nil {
		return scalar(*errVal)
	}
	if arr.rows == 0 || arr.cols == 0 {
		return fail(ErrCalc)
	}
	hasRows := !isEmptyNode(args[1])
	hasCols := len(args) >= 3 && !isEmptyNode(args[2])
	if !hasRows && !hasCols {
		return fail(ErrValue)
	}
	rStart, rEnd := 0, arr.rows
	if hasRows {
		rf, failure := numberArg(e, sheet, args[1])
		if failure != nil {
			return scalar(*failure)
		}
		r := int(math.Trunc(rf))
		if r >= 0 {
			rStart = r
		} else {
			rEnd = arr.rows + r
		}
	}
	cStart, cEnd := 0, arr.cols
	if hasCols {
		cf, failure := numberArg(e, sheet, args[2])
		if failure != nil {
			return scalar(*failure)
		}
		c := int(math.Trunc(cf))
		if c >= 0 {
			cStart = c
		} else {
			cEnd = arr.cols + c
		}
	}
	if rStart >= rEnd || cStart >= cEnd {
		return fail(ErrCalc)
	}
	outRows := rEnd - rStart
	outCols := cEnd - cStart
	cells := make([]Value, outRows*outCols)
	for r := 0; r < outRows; r++ {
		for c := 0; c < outCols; c++ {
			cells[r*outCols+c] = arr.cells[(rStart+r)*arr.cols+(cStart+c)]
		}
	}
	return arrayOperand(outRows, outCols, cells)
}

func collectIndices(e *Evaluator, sheet int, args []node, dim int) ([]int, *Value) {
	var indices []int
	for _, arg := range args {
		if isEmptyNode(arg) {
			err := Error(ErrValue)
			return nil, &err
		}
		arr, errVal := evalArrayArg(e, sheet, arg, true)
		if errVal != nil {
			return nil, errVal
		}
		for _, v := range arr.cells {
			if v.Kind == KindError {
				cp := v
				return nil, &cp
			}
			nf, failure := toNumber(v)
			if failure != nil {
				return nil, failure
			}
			idx := int(math.Trunc(nf))
			if idx == 0 {
				err := Error(ErrValue)
				return nil, &err
			}
			var zeroBased int
			if idx > 0 {
				zeroBased = idx - 1
			} else {
				zeroBased = dim + idx
			}
			if zeroBased < 0 || zeroBased >= dim {
				err := Error(ErrValue)
				return nil, &err
			}
			indices = append(indices, zeroBased)
		}
	}
	if len(indices) == 0 {
		err := Error(ErrValue)
		return nil, &err
	}
	return indices, nil
}

func fnChooseCols(e *Evaluator, sheet int, args []node) operand {
	if len(args) < 2 {
		return fail(ErrValue)
	}
	arr, errVal := evalArrayArg(e, sheet, args[0], true)
	if errVal != nil {
		return scalar(*errVal)
	}
	if arr.rows == 0 || arr.cols == 0 {
		return fail(ErrCalc)
	}
	cols, errVal := collectIndices(e, sheet, args[1:], arr.cols)
	if errVal != nil {
		return scalar(*errVal)
	}
	if err := checkArrayBounds(arr.rows, len(cols)); err != nil {
		return scalar(*err)
	}
	cells := make([]Value, arr.rows*len(cols))
	for r := 0; r < arr.rows; r++ {
		for j, c := range cols {
			cells[r*len(cols)+j] = arr.cells[r*arr.cols+c]
		}
	}
	return arrayOperand(arr.rows, len(cols), cells)
}

func fnChooseRows(e *Evaluator, sheet int, args []node) operand {
	if len(args) < 2 {
		return fail(ErrValue)
	}
	arr, errVal := evalArrayArg(e, sheet, args[0], true)
	if errVal != nil {
		return scalar(*errVal)
	}
	if arr.rows == 0 || arr.cols == 0 {
		return fail(ErrCalc)
	}
	rows, errVal := collectIndices(e, sheet, args[1:], arr.rows)
	if errVal != nil {
		return scalar(*errVal)
	}
	if err := checkArrayBounds(len(rows), arr.cols); err != nil {
		return scalar(*err)
	}
	cells := make([]Value, len(rows)*arr.cols)
	for i, r := range rows {
		copy(cells[i*arr.cols:(i+1)*arr.cols], arr.cells[r*arr.cols:(r+1)*arr.cols])
	}
	return arrayOperand(len(rows), arr.cols, cells)
}

func fnTranspose(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	arr, errVal := evalArrayArg(e, sheet, args[0], false)
	if errVal != nil {
		return scalar(*errVal)
	}
	if arr.rows == 0 || arr.cols == 0 {
		return fail(ErrCalc)
	}
	if err := checkArrayBounds(arr.cols, arr.rows); err != nil {
		return scalar(*err)
	}
	cells := make([]Value, arr.rows*arr.cols)
	for r := 0; r < arr.rows; r++ {
		for c := 0; c < arr.cols; c++ {
			cells[c*arr.rows+r] = arr.cells[r*arr.cols+c]
		}
	}
	return arrayOperand(arr.cols, arr.rows, cells)
}

func collectNumericValues(e *Evaluator, sheet int, n node) ([]float64, *Value) {
	op := e.eval(sheet, n)
	if op.lambda != nil {
		err := Error(ErrValue)
		return nil, &err
	}
	var out []float64
	if op.arr != nil {
		for _, v := range op.arr.cells {
			if v.Kind == KindError {
				cp := v
				return nil, &cp
			}
			if v.Kind == KindNumber {
				out = append(out, v.Num)
			}
		}
		return out, nil
	}
	if op.isRange {
		var failure *Value
		op.rng.each(e, func(v Value) bool {
			switch v.Kind {
			case KindError:
				cp := v
				failure = &cp
				return false
			case KindNumber:
				out = append(out, v.Num)
			}
			return true
		})
		if failure != nil {
			return nil, failure
		}
		return out, nil
	}
	if op.value.Kind == KindError {
		cp := op.value
		return nil, &cp
	}
	if op.value.Kind == KindNumber {
		out = append(out, op.value.Num)
	}
	return out, nil
}

func fnFrequency(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 2) {
		return fail(ErrValue)
	}
	data, errVal := collectNumericValues(e, sheet, args[0])
	if errVal != nil {
		return scalar(*errVal)
	}
	bins, errVal := collectNumericValues(e, sheet, args[1])
	if errVal != nil {
		return scalar(*errVal)
	}
	m := len(bins)
	if err := checkArrayBounds(m+1, 1); err != nil {
		return scalar(*err)
	}
	counts := make([]int, m+1)
	if m == 0 {
		counts[0] = len(data)
	} else {
		type binEntry struct {
			val     float64
			origIdx int
		}
		sorted := make([]binEntry, m)
		for i, b := range bins {
			sorted[i] = binEntry{val: b, origIdx: i}
		}
		// Stable sort ensures that for duplicate bin values, the first
		// occurrence receives the count and later duplicates receive 0.
		sort.SliceStable(sorted, func(i, j int) bool {
			return compareNumbers(sorted[i].val, sorted[j].val) < 0
		})
		for _, d := range data {
			pos := sort.Search(m, func(i int) bool {
				return compareNumbers(sorted[i].val, d) >= 0
			})
			if pos < m {
				counts[sorted[pos].origIdx]++
			} else {
				counts[m]++
			}
		}
	}
	cells := make([]Value, m+1)
	for i, c := range counts {
		cells[i] = Number(float64(c))
	}
	return arrayOperand(m+1, 1, cells)
}
