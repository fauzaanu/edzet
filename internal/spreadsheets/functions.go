package spreadsheets

import (
	"math"
	"regexp"
	"strings"
	"unicode/utf8"
)

type function func(e *Evaluator, sheet int, args []node) operand

var functions map[string]function

func init() {
	functions = map[string]function{
		"SUM":       fnSum,
		"SPARKLINE": fnSparkline,
		"AVERAGE":   fnAverage,
		"MIN":       fnMinMax(false),
		"MAX":       fnMinMax(true),
		"COUNT":     fnCount,
		"COUNTA":    fnCountA,
		"IF":        fnIf,
		"AND":       fnLogical(true),
		"OR":        fnLogical(false),
		"NOT":       fnNot,
		"COUNTIF":   fnCountIf,
		"SUMIF":     fnSumIf,
		"SUMIFS":    fnSumIfs,
		"ROUND":     fnRound(roundHalf),
		"ROUNDUP":   fnRound(math.Ceil),
		"ROUNDDOWN": fnRound(math.Floor),
		"ABS":       fnAbs,
		"IFERROR":   fnIfError,
		"CONCAT":    fnConcat,
		"LEN":       fnLen,
		"TRIM":      fnTrim,
		"LEFT":      fnLeftRight(true),
		"RIGHT":     fnLeftRight(false),
		"MID":       fnMid,
		"VLOOKUP":   fnVLookup,
		"INDEX":     fnIndex,
		"MATCH":     fnMatch,
	}
}

// Functions lists the supported function names.
func Functions() []string {
	names := make([]string, 0, len(functions))
	for name := range functions {
		names = append(names, name)
	}
	return names
}

func fail(code string) operand { return scalar(Error(code)) }

// arity checks the argument count.
func arity(args []node, least, most int) bool {
	return len(args) >= least && (most < 0 || len(args) <= most)
}

// forEachNumber visits the numeric arguments of an aggregate without allocating
// a slice. Ranges contribute their numbers only; direct arguments are coerced.
// The first error wins.
func forEachNumber(e *Evaluator, sheet int, args []node, visit func(float64)) *Value {
	for _, arg := range args {
		value := e.eval(sheet, arg)
		if value.isRange {
			var failure *Value
			value.rng.each(e, func(v Value) bool {
				switch v.Kind {
				case KindNumber:
					visit(v.Num)
				case KindError:
					failure = &v
					return false
				}
				return true
			})
			if failure != nil {
				return failure
			}
			continue
		}
		v := value.value
		if v.Kind == KindError {
			return &v
		}
		if v.Kind == KindEmpty {
			continue
		}
		n, failure := toNumber(v)
		if failure != nil {
			return failure
		}
		visit(n)
	}
	return nil
}

func fnSum(e *Evaluator, sheet int, args []node) operand {
	total := 0.0
	if failure := forEachNumber(e, sheet, args, func(n float64) { total += n }); failure != nil {
		return scalar(*failure)
	}
	return scalar(numberResult(round15(total)))
}

func fnAverage(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, -1) {
		return fail(ErrValue)
	}
	total := 0.0
	count := 0
	if failure := forEachNumber(e, sheet, args, func(n float64) {
		total += n
		count++
	}); failure != nil {
		return scalar(*failure)
	}
	if count == 0 {
		return fail(ErrDiv0)
	}
	return scalar(numberResult(round15(total / float64(count))))
}

func fnMinMax(largest bool) function {
	return func(e *Evaluator, sheet int, args []node) operand {
		seen := false
		result := 0.0
		if failure := forEachNumber(e, sheet, args, func(n float64) {
			if !seen {
				result = n
				seen = true
				return
			}
			if largest && n > result || !largest && n < result {
				result = n
			}
		}); failure != nil {
			return scalar(*failure)
		}
		return scalar(Number(result))
	}
}

func fnCount(e *Evaluator, sheet int, args []node) operand {
	count := 0
	for _, arg := range args {
		value := e.eval(sheet, arg)
		if value.isRange {
			value.rng.each(e, func(v Value) bool {
				if v.Kind == KindNumber {
					count++
				}
				return true
			})
			continue
		}
		switch v := value.value; v.Kind {
		case KindNumber, KindBool:
			count++
		case KindText:
			if _, ok := ParseNumber(v.Text); ok {
				count++
			}
		}
	}
	return scalar(Number(float64(count)))
}

func fnCountA(e *Evaluator, sheet int, args []node) operand {
	count := 0
	for _, arg := range args {
		value := e.eval(sheet, arg)
		if value.isRange {
			value.rng.each(e, func(v Value) bool {
				if v.Kind != KindEmpty {
					count++
				}
				return true
			})
			continue
		}
		if value.value.Kind != KindEmpty {
			count++
		}
	}
	return scalar(Number(float64(count)))
}

func fnIf(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 3) {
		return fail(ErrValue)
	}
	condition := e.scalarOf(sheet, args[0])
	if condition.Kind == KindError {
		return scalar(condition)
	}
	truth, failure := toBool(condition)
	if failure != nil {
		return scalar(*failure)
	}
	if truth {
		return scalar(e.scalarOf(sheet, args[1]))
	}
	if len(args) < 3 {
		return scalar(Bool(false))
	}
	return scalar(e.scalarOf(sheet, args[2]))
}

func fnLogical(all bool) function {
	return func(e *Evaluator, sheet int, args []node) operand {
		if !arity(args, 1, -1) {
			return fail(ErrValue)
		}
		seen := false
		result := all
		var failure *Value
		take := func(v Value, fromRange bool) bool {
			switch v.Kind {
			case KindError:
				failure = &v
				return false
			case KindEmpty:
				return true
			case KindText:
				if fromRange {
					return true
				}
			}
			truth, bad := toBool(v)
			if bad != nil {
				failure = bad
				return false
			}
			seen = true
			if all {
				result = result && truth
			} else {
				result = result || truth
			}
			return true
		}
		for _, arg := range args {
			value := e.eval(sheet, arg)
			if value.isRange {
				value.rng.each(e, func(v Value) bool { return take(v, true) })
			} else {
				take(value.value, false)
			}
			if failure != nil {
				return scalar(*failure)
			}
		}
		if !seen {
			return fail(ErrValue)
		}
		return scalar(Bool(result))
	}
}

func fnNot(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	v := e.scalarOf(sheet, args[0])
	if v.Kind == KindError {
		return scalar(v)
	}
	truth, failure := toBool(v)
	if failure != nil {
		return scalar(*failure)
	}
	return scalar(Bool(!truth))
}

// criteria matches cells for COUNTIF, SUMIF and SUMIFS.
type criteria struct {
	op      string
	number  *float64
	boolean *bool
	text    string
	pattern *regexp.Regexp
}

func parseCriteria(e *Evaluator, v Value) criteria {
	switch v.Kind {
	case KindNumber:
		n := v.Num
		return criteria{op: "=", number: &n}
	case KindBool:
		b := v.Bool
		return criteria{op: "=", boolean: &b}
	case KindEmpty:
		return criteria{op: "=", text: ""}
	}
	text := v.Text
	op := "="
	for _, prefix := range []string{">=", "<=", "<>", ">", "<", "="} {
		if rest, ok := strings.CutPrefix(text, prefix); ok {
			op, text = prefix, rest
			break
		}
	}
	c := criteria{op: op, text: text}
	if n, ok := ParseNumber(text); ok {
		c.number = &n
		return c
	}
	switch strings.ToUpper(text) {
	case "TRUE", "FALSE":
		b := strings.ToUpper(text) == "TRUE"
		c.boolean = &b
		return c
	}
	if (op == "=" || op == "<>") && strings.ContainsAny(text, "*?") {
		c.pattern = e.wildcardRegex(text)
	}
	return c
}

// wildcard compiles a pattern where * matches any text, ? one character and
// ~ escapes the next character. Matching ignores case.
func wildcard(pattern string) *regexp.Regexp {
	var out strings.Builder
	out.WriteString("(?is)^")
	runes := []rune(pattern)
	for i := 0; i < len(runes); i++ {
		switch r := runes[i]; {
		case r == '~' && i+1 < len(runes):
			i++
			out.WriteString(regexp.QuoteMeta(string(runes[i])))
		case r == '*':
			out.WriteString(".*")
		case r == '?':
			out.WriteString(".")
		default:
			out.WriteString(regexp.QuoteMeta(string(r)))
		}
	}
	out.WriteString("$")
	return regexp.MustCompile(out.String())
}

func (c criteria) matches(v Value) bool {
	if v.Kind == KindError {
		return false
	}
	result := func(order int, comparable bool) bool {
		if !comparable {
			return c.op == "<>"
		}
		switch c.op {
		case "=":
			return order == 0
		case "<>":
			return order != 0
		case "<":
			return order < 0
		case ">":
			return order > 0
		case "<=":
			return order <= 0
		default:
			return order >= 0
		}
	}
	switch {
	case c.number != nil:
		if v.Kind != KindNumber {
			return result(0, false)
		}
		return result(compareNumbers(v.Num, *c.number), true)
	case c.boolean != nil:
		if v.Kind != KindBool {
			return result(0, false)
		}
		return result(cmp(boolInt(v.Bool), boolInt(*c.boolean)), true)
	case c.text == "":
		empty := v.Kind == KindEmpty || v.Kind == KindText && v.Text == ""
		if c.op == "=" {
			return empty
		}
		if c.op == "<>" {
			return !empty
		}
		return false
	case c.pattern != nil:
		if v.Kind != KindText {
			return c.op == "<>"
		}
		return c.pattern.MatchString(v.Text) == (c.op == "=")
	default:
		if v.Kind != KindText {
			return result(0, false)
		}
		return result(compareFold(v.Text, c.text), true)
	}
}

// rangeArg evaluates an argument that must be a range.
func rangeArg(e *Evaluator, sheet int, n node) (rangeRef, *Value) {
	value := e.eval(sheet, n)
	if !value.isRange {
		if value.value.Kind == KindError {
			return rangeRef{}, &value.value
		}
		failure := Error(ErrValue)
		return rangeRef{}, &failure
	}
	return value.rng, nil
}

func fnCountIf(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 2) {
		return fail(ErrValue)
	}
	rng, failure := rangeArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	test := e.scalarOf(sheet, args[1])
	if test.Kind == KindError {
		return scalar(test)
	}
	c := parseCriteria(e, test)
	if c.matches(Value{}) {
		// Every empty cell in rng matches: start from total area and subtract
		// populated cells that do not match.
		count := rng.rows() * rng.cols()
		rng.each(e, func(v Value) bool {
			if !c.matches(v) {
				count--
			}
			return true
		})
		return scalar(Number(float64(count)))
	}
	count := 0
	rng.each(e, func(v Value) bool {
		if c.matches(v) {
			count++
		}
		return true
	})
	return scalar(Number(float64(count)))
}

// conditionalSum sums populated sumRange cells whose positions match every criterion.
func conditionalSum(e *Evaluator, sum rangeRef, tests []rangeRef, conditions []criteria) Value {
	rows, cols := sum.rows(), sum.cols()
	for _, test := range tests {
		rows = min(rows, test.rows())
		cols = min(cols, test.cols())
	}
	if rows <= 0 || cols <= 0 {
		return Number(0)
	}
	clip := func(r rangeRef) rangeRef {
		return rangeRef{
			sheet: r.sheet,
			r:     Range{Start: r.r.Start, End: Cell{r.r.Start.Row + rows - 1, r.r.Start.Col + cols - 1}},
		}
	}
	estimate := func(r rangeRef) int {
		idx := e.index(r.sheet)
		endRow := min(r.r.End.Row, idx.rows-1)
		endCol := min(r.r.End.Col, idx.cols-1)
		if endRow < r.r.Start.Row || endCol < r.r.Start.Col {
			return 0
		}
		span := len(idx.rowSlice(r.r.Start.Row, endRow))
		area := int64(endRow-r.r.Start.Row+1) * int64(endCol-r.r.Start.Col+1)
		if area < int64(span) {
			return int(area)
		}
		return span
	}

	// Empty cells in sum never contribute to total or produce errors, so we only
	// ever need to visit populated cells of sum (or an even sparser test range
	// whose criterion rejects empty cells).
	driver := clip(sum)
	driverIdx := -1 // -1 means sum is the driver
	bestCount := estimate(driver)
	for i, test := range tests {
		if conditions[i].matches(Value{}) {
			continue
		}
		cand := clip(test)
		if n := estimate(cand); n < bestCount {
			bestCount = n
			driver = cand
			driverIdx = i
		}
	}
	if bestCount == 0 {
		return Number(0)
	}

	total := 0.0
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
			v = sum.at(e, row, col)
		}
		if v.Kind == KindError {
			failure = &v
			return false
		}
		if v.Kind == KindNumber {
			total += v.Num
		}
		return true
	})
	if failure != nil {
		return *failure
	}
	return numberResult(round15(total))
}

// sparseRows narrows a range to the used rows of its sheet so a whole
// column condition does not walk a million rows.
func sparseRows(e *Evaluator, r rangeRef) rangeRef {
	if r.empty {
		return r
	}
	index := e.index(r.sheet)
	if r.r.End.Row >= index.rows {
		r.r.End.Row = max(r.r.Start.Row, index.rows-1)
	}
	return r
}

func fnSumIf(e *Evaluator, sheet int, args []node) operand {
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
	sum := test
	if len(args) == 3 {
		if sum, failure = rangeArg(e, sheet, args[2]); failure != nil {
			return scalar(*failure)
		}
		// The sum range takes the shape of the test range from its top left.
		sum.r.End = Cell{sum.r.Start.Row + test.rows() - 1, sum.r.Start.Col + test.cols() - 1}
		sum.empty = test.empty
	}
	test, sum = sparseRows(e, test), sparseRows(e, sum)
	return scalar(conditionalSum(e, sum, []rangeRef{test}, []criteria{parseCriteria(e, condition)}))
}

func fnSumIfs(e *Evaluator, sheet int, args []node) operand {
	if len(args) < 3 || len(args)%2 == 0 {
		return fail(ErrValue)
	}
	sum, failure := rangeArg(e, sheet, args[0])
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
		if test.rows() != sum.rows() || test.cols() != sum.cols() {
			return fail(ErrValue)
		}
		condition := e.scalarOf(sheet, args[i+1])
		if condition.Kind == KindError {
			return scalar(condition)
		}
		tests = append(tests, sparseRows(e, test))
		conditions = append(conditions, parseCriteria(e, condition))
	}
	return scalar(conditionalSum(e, sparseRows(e, sum), tests, conditions))
}

func roundHalf(x float64) float64 { return math.Floor(x + 0.5) }

func fnRound(mode func(float64) float64) function {
	return func(e *Evaluator, sheet int, args []node) operand {
		if !arity(args, 1, 2) {
			return fail(ErrValue)
		}
		x, failure := numberArg(e, sheet, args[0])
		if failure != nil {
			return scalar(*failure)
		}
		digits := 0.0
		if len(args) == 2 {
			if digits, failure = numberArg(e, sheet, args[1]); failure != nil {
				return scalar(*failure)
			}
		}
		return scalar(numberResult(roundTo(x, math.Trunc(digits), mode)))
	}
}

// roundTo rounds the magnitude of x at digits decimal places with mode.
func roundTo(x, digits float64, mode func(float64) float64) float64 {
	if digits > 15 {
		digits = 15
	}
	if digits < -15 {
		return 0
	}
	sign := 1.0
	if x < 0 {
		sign, x = -1, -x
	}
	factor := math.Pow(10, math.Abs(digits))
	if digits >= 0 {
		return sign * mode(round15(x*factor)) / factor
	}
	return sign * mode(round15(x/factor)) * factor
}

func numberArg(e *Evaluator, sheet int, n node) (float64, *Value) {
	v := e.scalarOf(sheet, n)
	if v.Kind == KindError {
		return 0, &v
	}
	return toNumber(v)
}

func textArg(e *Evaluator, sheet int, n node) (string, *Value) {
	v := e.scalarOf(sheet, n)
	if v.Kind == KindError {
		return "", &v
	}
	return v.String(), nil
}

func fnAbs(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	x, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	return scalar(Number(math.Abs(x)))
}

func fnIfError(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 2) {
		return fail(ErrValue)
	}
	v := e.scalarOf(sheet, args[0])
	if v.Kind == KindError {
		return scalar(e.scalarOf(sheet, args[1]))
	}
	return scalar(v)
}

func fnConcat(e *Evaluator, sheet int, args []node) operand {
	var out strings.Builder
	for _, arg := range args {
		value := e.eval(sheet, arg)
		if value.isRange {
			var failure *Value
			value.rng.each(e, func(v Value) bool {
				if v.Kind == KindError {
					failure = &v
					return false
				}
				out.WriteString(v.String())
				return true
			})
			if failure != nil {
				return scalar(*failure)
			}
			continue
		}
		if value.value.Kind == KindError {
			return value
		}
		out.WriteString(value.value.String())
	}
	if utf8.RuneCountInString(out.String()) > MaxCellText {
		return fail(ErrValue)
	}
	return scalar(Text(out.String()))
}

func fnLen(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	text, failure := textArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	return scalar(Number(float64(utf8.RuneCountInString(text))))
}

func fnTrim(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	text, failure := textArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	fields := strings.FieldsFunc(text, func(r rune) bool { return r == ' ' })
	return scalar(Text(strings.Join(fields, " ")))
}

func fnLeftRight(left bool) function {
	return func(e *Evaluator, sheet int, args []node) operand {
		if !arity(args, 1, 2) {
			return fail(ErrValue)
		}
		text, failure := textArg(e, sheet, args[0])
		if failure != nil {
			return scalar(*failure)
		}
		count := 1.0
		if len(args) == 2 {
			if count, failure = numberArg(e, sheet, args[1]); failure != nil {
				return scalar(*failure)
			}
		}
		if count < 0 {
			return fail(ErrValue)
		}
		runes := []rune(text)
		n := min(int(math.Floor(count)), len(runes))
		if left {
			return scalar(Text(string(runes[:n])))
		}
		return scalar(Text(string(runes[len(runes)-n:])))
	}
}

func fnMid(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 3, 3) {
		return fail(ErrValue)
	}
	text, failure := textArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	start, failure := numberArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	count, failure := numberArg(e, sheet, args[2])
	if failure != nil {
		return scalar(*failure)
	}
	if start < 1 || count < 0 {
		return fail(ErrValue)
	}
	runes := []rune(text)
	from := int(math.Floor(start)) - 1
	if from >= len(runes) {
		return scalar(Text(""))
	}
	to := min(len(runes), from+int(math.Floor(count)))
	return scalar(Text(string(runes[from:to])))
}

func makeLookupScalarKey(v Value) (lookupScalarKey, bool) {
	switch v.Kind {
	case KindNumber:
		n := round15(v.Num)
		if n == 0 {
			n = 0 // normalize -0.0
		}
		return lookupScalarKey{kind: KindNumber, num: n}, true
	case KindText:
		return lookupScalarKey{kind: KindText, text: strings.ToLower(v.Text)}, true
	case KindBool:
		return lookupScalarKey{kind: KindBool, b: v.Bool}, true
	}
	return lookupScalarKey{}, false
}

// vectorPositions collects the populated offsets of a 1D lookup range in ascending
// order without evaluating any formulas.
func vectorPositions(e *Evaluator, vec rangeRef, vertical bool) []int {
	if vec.empty {
		return nil
	}
	idx := e.index(vec.sheet)
	if vertical {
		col := vec.r.Start.Col
		endRow := min(vec.r.End.Row, idx.rows-1)
		if endRow < vec.r.Start.Row {
			return nil
		}
		span := idx.rowSlice(vec.r.Start.Row, endRow)
		if len(span) == 0 {
			return nil
		}
		rows := endRow - vec.r.Start.Row + 1
		if rows*2 < len(span) {
			raw := idx.raw
			var positions []int
			for row := vec.r.Start.Row; row <= endRow; row++ {
				if raw[uint64(row)<<16|uint64(col)] != "" {
					positions = append(positions, row-vec.r.Start.Row)
				}
			}
			return positions
		}
		var positions []int
		for _, cell := range span {
			if cell.Col == col {
				positions = append(positions, cell.Row-vec.r.Start.Row)
			}
		}
		return positions
	}
	row := vec.r.Start.Row
	endCol := min(vec.r.End.Col, idx.cols-1)
	if endCol < vec.r.Start.Col {
		return nil
	}
	span := idx.rowSlice(row, row)
	var positions []int
	for _, cell := range span {
		if cell.Col >= vec.r.Start.Col && cell.Col <= endCol {
			positions = append(positions, cell.Col-vec.r.Start.Col)
		}
	}
	return positions
}

// exactLookup finds the first position in a 1D range matching target.
// Wildcard targets use a cached regex over populated cells; plain exact targets
// use a lazy, cursor-based per-range hash index so repeated lookups are O(1)
// while preserving first-match and cycle semantics.
func exactLookup(e *Evaluator, vec rangeRef, vertical bool, target Value) int {
	if vec.empty {
		return -1
	}
	if target.Kind == KindText && strings.ContainsAny(target.Text, "*?~") {
		re := e.wildcardRegex(target.Text)
		found := -1
		vec.eachCell(e, func(cell Cell, v Value) bool {
			if v.Kind == KindText && re.MatchString(v.Text) {
				if vertical {
					found = cell.Row - vec.r.Start.Row
				} else {
					found = cell.Col - vec.r.Start.Col
				}
				return false
			}
			return true
		})
		return found
	}
	targetKey, ok := makeLookupScalarKey(target)
	if !ok {
		return -1
	}
	vecKey := lookupVecKey{sheet: vec.sheet, r: vec.r, vertical: vertical}
	idx := e.exactLookups[vecKey]
	if idx == nil {
		if e.exactLookups == nil {
			e.exactLookups = make(map[lookupVecKey]*exactLookupIndex)
		}
		positions := vectorPositions(e, vec, vertical)
		idx = &exactLookupIndex{
			entries:   make(map[lookupScalarKey]int),
			positions: positions,
		}
		e.exactLookups[vecKey] = idx
	}
	if pos, found := idx.entries[targetKey]; found {
		return pos
	}
	for idx.posIdx < len(idx.positions) {
		pos := idx.positions[idx.posIdx]
		idx.posIdx++
		var cell Cell
		if vertical {
			cell = Cell{vec.r.Start.Row + pos, vec.r.Start.Col}
		} else {
			cell = Cell{vec.r.Start.Row, vec.r.Start.Col + pos}
		}
		v := e.Value(vec.sheet, cell)
		if k, valid := makeLookupScalarKey(v); valid {
			if _, exists := idx.entries[k]; !exists {
				idx.entries[k] = pos
			}
			if k == targetKey {
				return pos
			}
		}
	}
	return -1
}

// approximate finds the last position whose value is not greater than the
// target (descending false) or not less than it (descending true), assuming
// the values are sorted. Values of another kind are skipped.
func approximate(count int, at func(int) Value, target Value, descending bool) int {
	if count <= 0 || target.Kind == KindEmpty || target.Kind == KindError {
		return -1
	}
	targetRank := typeRank(target)
	comparable := func(v Value) bool {
		return v.Kind != KindEmpty && v.Kind != KindError && typeRank(v) == targetRank
	}
	lo, hi := 0, count
	found := -1
	for lo < hi {
		mid := lo + (hi-lo)/2
		v := at(mid)
		if comparable(v) {
			order := compareValues(v, target)
			if descending {
				order = -order
			}
			if order > 0 {
				hi = mid
			} else {
				found = mid
				lo = mid + 1
			}
			continue
		}
		// Midpoint is empty or a different type: probe outward in lockstep to
		// find the nearest comparable cell within [lo, hi).
		probe := -1
		var pv Value
		for step := 1; mid+step < hi || mid-step >= lo; step++ {
			if r := mid + step; r < hi {
				if rv := at(r); comparable(rv) {
					probe, pv = r, rv
					break
				}
			}
			if l := mid - step; l >= lo {
				if lv := at(l); comparable(lv) {
					probe, pv = l, lv
					break
				}
			}
		}
		if probe < 0 {
			break
		}
		order := compareValues(pv, target)
		if descending {
			order = -order
		}
		if order > 0 {
			if probe > mid {
				hi = mid
			} else {
				hi = probe
			}
		} else {
			if probe > found {
				found = probe
			}
			if probe < mid {
				lo = mid + 1
			} else {
				lo = probe + 1
			}
		}
	}
	return found
}

func fnVLookup(e *Evaluator, sheet int, args []node) operand {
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
	column, failure := numberArg(e, sheet, args[2])
	if failure != nil {
		return scalar(*failure)
	}
	sorted := true
	if len(args) == 4 {
		flag := e.scalarOf(sheet, args[3])
		if flag.Kind == KindError {
			return scalar(flag)
		}
		if sorted, failure = toBool(flag); failure != nil {
			return scalar(*failure)
		}
	}
	col := int(math.Floor(column))
	if col < 1 {
		return fail(ErrValue)
	}
	if col > table.cols() {
		return fail(ErrRef)
	}
	table = sparseRows(e, table)
	row := -1
	if sorted {
		at := func(i int) Value { return table.at(e, i, 0) }
		row = approximate(table.rows(), at, target, false)
	} else {
		firstCol := rangeRef{
			sheet: table.sheet,
			r:     Range{Start: table.r.Start, End: Cell{table.r.End.Row, table.r.Start.Col}},
			empty: table.empty,
		}
		row = exactLookup(e, firstCol, true, target)
	}
	if row < 0 {
		return fail(ErrNA)
	}
	return scalar(table.at(e, row, col-1))
}

func fnIndex(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 3) {
		return fail(ErrValue)
	}
	table, failure := rangeArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	row, failure := numberArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	col := 0.0
	if len(args) == 3 {
		if col, failure = numberArg(e, sheet, args[2]); failure != nil {
			return scalar(*failure)
		}
	}
	r, c := int(math.Floor(row)), int(math.Floor(col))
	// One index into a single row or column picks along it.
	if len(args) == 2 && table.rows() == 1 && table.cols() > 1 {
		r, c = 1, r
	}
	if c == 0 && table.cols() == 1 {
		c = 1
	}
	if r == 0 && table.rows() == 1 {
		r = 1
	}
	if r < 1 || c < 1 || r > table.rows() || c > table.cols() {
		return fail(ErrRef)
	}
	return scalar(table.at(e, r-1, c-1))
}

func fnMatch(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 3) {
		return fail(ErrValue)
	}
	target := e.scalarOf(sheet, args[0])
	if target.Kind == KindError {
		return scalar(target)
	}
	list, failure := rangeArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	mode := 1.0
	if len(args) == 3 {
		if mode, failure = numberArg(e, sheet, args[2]); failure != nil {
			return scalar(*failure)
		}
	}
	if list.rows() > 1 && list.cols() > 1 {
		return fail(ErrNA)
	}
	vertical := list.cols() == 1
	if vertical {
		list = sparseRows(e, list)
	}
	count := list.cols()
	if vertical {
		count = list.rows()
	}
	found := -1
	switch {
	case mode == 0:
		found = exactLookup(e, list, vertical, target)
	case mode > 0:
		at := func(i int) Value {
			if vertical {
				return list.at(e, i, 0)
			}
			return list.at(e, 0, i)
		}
		found = approximate(count, at, target, false)
	default:
		at := func(i int) Value {
			if vertical {
				return list.at(e, i, 0)
			}
			return list.at(e, 0, i)
		}
		found = approximate(count, at, target, true)
	}
	if found < 0 {
		return fail(ErrNA)
	}
	return scalar(Number(float64(found + 1)))
}
