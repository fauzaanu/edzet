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

// numbers collects the numeric arguments of an aggregate. Ranges contribute
// their numbers only; direct arguments are coerced. The first error wins.
func numbers(e *Evaluator, sheet int, args []node) ([]float64, *Value) {
	var result []float64
	for _, arg := range args {
		value := e.eval(sheet, arg)
		if value.isRange {
			var failure *Value
			value.rng.each(e, func(v Value) bool {
				switch v.Kind {
				case KindNumber:
					result = append(result, v.Num)
				case KindError:
					failure = &v
					return false
				}
				return true
			})
			if failure != nil {
				return nil, failure
			}
			continue
		}
		v := value.value
		if v.Kind == KindError {
			return nil, &v
		}
		if v.Kind == KindEmpty {
			continue
		}
		n, failure := toNumber(v)
		if failure != nil {
			return nil, failure
		}
		result = append(result, n)
	}
	return result, nil
}

func fnSum(e *Evaluator, sheet int, args []node) operand {
	values, failure := numbers(e, sheet, args)
	if failure != nil {
		return scalar(*failure)
	}
	total := 0.0
	for _, n := range values {
		total += n
	}
	return scalar(numberResult(round15(total)))
}

func fnAverage(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, -1) {
		return fail(ErrValue)
	}
	values, failure := numbers(e, sheet, args)
	if failure != nil {
		return scalar(*failure)
	}
	if len(values) == 0 {
		return fail(ErrDiv0)
	}
	total := 0.0
	for _, n := range values {
		total += n
	}
	return scalar(numberResult(round15(total / float64(len(values)))))
}

func fnMinMax(largest bool) function {
	return func(e *Evaluator, sheet int, args []node) operand {
		values, failure := numbers(e, sheet, args)
		if failure != nil {
			return scalar(*failure)
		}
		if len(values) == 0 {
			return scalar(Number(0))
		}
		result := values[0]
		for _, n := range values[1:] {
			if largest && n > result || !largest && n < result {
				result = n
			}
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

func parseCriteria(v Value) criteria {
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
		c.pattern = wildcard(text)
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
		return result(cmpFloat(round15(v.Num), round15(*c.number)), true)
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
		return result(strings.Compare(lower(v.Text), lower(c.text)), true)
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
	c := parseCriteria(test)
	count := 0
	if c.matches(Value{}) {
		// Blank cells match: walk every cell of the range.
		for row := 0; row < rng.rows(); row++ {
			for col := 0; col < rng.cols(); col++ {
				if c.matches(rng.at(e, row, col)) {
					count++
				}
			}
		}
		return scalar(Number(float64(count)))
	}
	rng.each(e, func(v Value) bool {
		if c.matches(v) {
			count++
		}
		return true
	})
	return scalar(Number(float64(count)))
}

// conditionalSum sums sumRange cells whose positions match every criterion.
func conditionalSum(e *Evaluator, sum rangeRef, tests []rangeRef, conditions []criteria) Value {
	total := 0.0
	for row := 0; row < sum.rows(); row++ {
		for col := 0; col < sum.cols(); col++ {
			matched := true
			for i, test := range tests {
				if row >= test.rows() || col >= test.cols() || !conditions[i].matches(test.at(e, row, col)) {
					matched = false
					break
				}
			}
			if !matched {
				continue
			}
			v := sum.at(e, row, col)
			if v.Kind == KindError {
				return v
			}
			if v.Kind == KindNumber {
				total += v.Num
			}
		}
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
	return scalar(conditionalSum(e, sum, []rangeRef{test}, []criteria{parseCriteria(condition)}))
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
		conditions = append(conditions, parseCriteria(condition))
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

// lookupEqual compares a lookup value with a cell for exact matches.
func lookupEqual(target, v Value) bool {
	if target.Kind == KindText && strings.ContainsAny(target.Text, "*?~") {
		return v.Kind == KindText && wildcard(target.Text).MatchString(v.Text)
	}
	if v.Kind == KindEmpty || v.Kind == KindError || typeRank(target) != typeRank(v) {
		return false
	}
	return compareValues(target, v) == 0
}

// approximate finds the last position whose value is not greater than the
// target (descending false) or not less than it (descending true), assuming
// the values are sorted. Values of another kind are skipped.
func approximate(count int, at func(int) Value, target Value, descending bool) int {
	found := -1
	for i := 0; i < count; i++ {
		v := at(i)
		if v.Kind == KindEmpty || v.Kind == KindError || typeRank(v) != typeRank(target) {
			continue
		}
		order := compareValues(v, target)
		if descending {
			order = -order
		}
		if order > 0 {
			break
		}
		found = i
		if order == 0 && !descending {
			continue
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
	at := func(i int) Value { return table.at(e, i, 0) }
	row := -1
	if sorted {
		row = approximate(table.rows(), at, target, false)
	} else {
		for i := 0; i < table.rows(); i++ {
			if lookupEqual(target, at(i)) {
				row = i
				break
			}
		}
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
	at := func(i int) Value {
		if vertical {
			return list.at(e, i, 0)
		}
		return list.at(e, 0, i)
	}
	found := -1
	switch {
	case mode == 0:
		for i := 0; i < count; i++ {
			if lookupEqual(target, at(i)) {
				found = i
				break
			}
		}
	case mode > 0:
		found = approximate(count, at, target, false)
	default:
		found = approximate(count, at, target, true)
	}
	if found < 0 {
		return fail(ErrNA)
	}
	return scalar(Number(float64(found + 1)))
}
