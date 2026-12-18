package pivotengine

import "math"

type field struct {
	name, op    string
	left, right Column
}

func operand(v Value) (float64, string) {
	switch v.Kind {
	case Number:
		if math.IsNaN(v.Num) || math.IsInf(v.Num, 0) {
			return 0, "nonFiniteOperand"
		}
		return v.Num, ""
	case Empty:
		return 0, "empty"
	case Error:
		return 0, "error"
	case Text:
		if v.Text == "" {
			return 0, "emptyString"
		}
	}
	return 0, "nonNumeric"
}

func (f field) number(i int) (float64, string) {
	a, reason := operand(f.left.At(i))
	if f.op == "" {
		return a, reason
	}
	if reason != "" {
		return 0, calcReason(reason)
	}
	b, reason := operand(f.right.At(i))
	if reason != "" {
		return 0, calcReason(reason)
	}
	var x float64
	switch f.op {
	case "+":
		x = a + b
	case "-":
		x = a - b
	case "*":
		x = a * b
	case "/":
		if b == 0 {
			return 0, "divisionByZero"
		}
		x = a / b
	}
	if math.IsInf(x, 0) {
		return 0, "overflow"
	}
	if x == 0 && a != 0 && b != 0 && (f.op == "*" || f.op == "/") {
		return 0, "underflow"
	}
	return x, ""
}

func calcReason(reason string) string {
	if reason == "nonFiniteOperand" {
		return reason
	}
	return "missingOperand"
}

// Neumaier accumulation with binary scaling for headroom through 1M rows.
type stat struct {
	sum, correction, low, high float64
	scale, count, missing      int
}

func (a *stat) accumulate(x float64) {
	next := a.sum + x
	if math.Abs(a.sum) >= math.Abs(x) {
		a.correction += (a.sum - next) + x
	} else {
		a.correction += (x - next) + a.sum
	}
	a.sum = next
}

func (a *stat) rescale(scale int) {
	if scale <= a.scale {
		return
	}
	a.sum = math.Ldexp(a.sum, a.scale-scale)
	a.correction = math.Ldexp(a.correction, a.scale-scale)
	a.scale = scale
}

func (a *stat) add(x float64, ok bool) {
	if !ok {
		a.missing++
		return
	}
	if a.count == 0 {
		a.low, a.high = x, x
	} else {
		a.low = min(a.low, x)
		a.high = max(a.high, x)
	}
	a.count++
	if math.Abs(x) >= 0x1p1000 {
		_, e := math.Frexp(x)
		a.rescale(e - 1000)
	}
	if a.scale != 0 {
		x = math.Ldexp(x, -a.scale)
	}
	a.accumulate(x)
}

// Running windows are restricted to count and sum.
func (a *stat) merge(b stat) {
	a.count += b.count
	a.missing += b.missing
	a.rescale(b.scale)
	a.accumulate(math.Ldexp(b.sum, b.scale-a.scale))
	a.accumulate(math.Ldexp(b.correction, b.scale-a.scale))
}

func (a stat) estimate(m string) (float64, string) {
	if m == "count" {
		return float64(a.count), "ok"
	}
	if a.count == 0 {
		return 0, "insufficient"
	}
	switch m {
	case "min":
		return a.low, "ok"
	case "max":
		return a.high, "ok"
	}
	v := a.sum + a.correction
	if m == "mean" {
		v /= float64(a.count)
		if v == 0 && a.sum+a.correction != 0 {
			return 0, "underflow"
		}
	}
	v = math.Ldexp(v, a.scale)
	if math.IsInf(v, 0) {
		return 0, "overflow"
	}
	return v, "ok"
}
