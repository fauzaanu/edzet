package spreadsheets

import (
	"fmt"
	"math"
	"strings"
)

// SPARKLINE(range [, kind [, minimum, maximum]]) has a portable scalar
// summary. The grid draws the values locally. The drawing is never persisted.
func fnSparkline(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 4) || len(args) == 3 {
		return fail(ErrValue)
	}
	r, failure := rangeArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	if r.rows() > 1 && r.cols() > 1 {
		return fail(ErrValue)
	}
	length := max(r.rows(), r.cols())
	if length > 256 {
		return fail(ErrNum)
	}
	kind := "line"
	if len(args) > 1 {
		name, failure := textArg(e, sheet, args[1])
		if failure != nil {
			return scalar(*failure)
		}
		kind = strings.ToLower(strings.TrimSpace(name))
		switch kind {
		case "line", "column", "bar", "winloss":
		case "win/loss":
			kind = "winloss"
		default:
			return fail(ErrValue)
		}
	}
	count := 0
	lo, hi := 0.0, 0.0
	for i := 0; i < length; i++ {
		v := r.at(e, i/r.cols(), i%r.cols())
		if v.Kind != KindNumber {
			continue
		}
		count++
		switch kind {
		case "bar":
			if v.Num < 0 {
				lo += v.Num
			} else {
				hi += v.Num
			}
		case "winloss":
			lo, hi = -1, 1
		case "line":
			if count == 1 {
				lo, hi = v.Num, v.Num
			}
			fallthrough
		case "column":
			lo, hi = min(lo, v.Num), max(hi, v.Num)
		}
	}
	if count == 0 {
		return fail(ErrNA)
	}
	if len(args) == 4 {
		a, failure := numberArg(e, sheet, args[2])
		if failure != nil {
			return scalar(*failure)
		}
		b, failure := numberArg(e, sheet, args[3])
		if failure != nil {
			return scalar(*failure)
		}
		// Never silently crop a point, the zero baseline or a signed stack.
		if a >= b || a > lo || b < hi || (kind == "winloss" && (a != -1 || b != 1)) {
			return fail(ErrNum)
		}
		lo, hi = a, b
	} else if lo == hi {
		lo, hi = min(0, lo), max(0, hi)
		if lo == hi {
			hi = 1
		}
	}
	if math.IsInf(lo, 0) || math.IsInf(hi, 0) || math.IsNaN(lo) || math.IsNaN(hi) {
		return fail(ErrNum)
	}
	return scalar(Text(fmt.Sprintf("%s · values %d/%d · gaps %d · scale %s to %s", kind, count, length, length-count, NumberText(lo), NumberText(hi))))
}
