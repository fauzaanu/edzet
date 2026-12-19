package spreadsheets

import "math"

const maxSafeInt = 9007199254740992.0 // 2^53

func normalizeZero(x float64) float64 {
	if x == 0 {
		return 0
	}
	return x
}

func fnInt(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	x, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	return scalar(numberResult(normalizeZero(math.Floor(x))))
}

func fnTrunc(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 2) {
		return fail(ErrValue)
	}
	x, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	digits := 0.0
	if len(args) == 2 && !isEmptyASTNode(args[1]) {
		if digits, failure = numberArg(e, sheet, args[1]); failure != nil {
			return scalar(*failure)
		}
	}
	return scalar(numberResult(normalizeZero(roundTo(x, math.Trunc(digits), math.Floor))))
}

func fnMod(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 2) {
		return fail(ErrValue)
	}
	n, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	d, failure := numberArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	if d == 0 {
		return fail(ErrDiv0)
	}
	q := math.Floor(round15(n / d))
	r := round15(n - d*q)
	return scalar(numberResult(normalizeZero(r)))
}

func fnPower(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 2) {
		return fail(ErrValue)
	}
	x, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	p, failure := numberArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	if x == 0 && p < 0 {
		return fail(ErrDiv0)
	}
	return scalar(numberResult(math.Pow(x, p)))
}

func fnSqrt(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	x, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	if x < 0 {
		return fail(ErrNum)
	}
	return scalar(numberResult(math.Sqrt(x)))
}

func fnSign(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	x, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	switch {
	case x > 0:
		return scalar(Number(1))
	case x < 0:
		return scalar(Number(-1))
	default:
		return scalar(Number(0))
	}
}

func fnCeiling(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 2) {
		return fail(ErrValue)
	}
	x, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	s, failure := numberArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	if s == 0 || x == 0 {
		return scalar(Number(0))
	}
	if x > 0 && s < 0 {
		return fail(ErrNum)
	}
	return scalar(numberResult(normalizeZero(round15(math.Ceil(round15(x/s)) * s))))
}

func fnFloor(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 2) {
		return fail(ErrValue)
	}
	x, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	s, failure := numberArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	if s == 0 {
		return fail(ErrDiv0)
	}
	if x == 0 {
		return scalar(Number(0))
	}
	if x > 0 && s < 0 {
		return fail(ErrNum)
	}
	return scalar(numberResult(normalizeZero(round15(math.Floor(round15(x/s)) * s))))
}

func fnMRound(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 2) {
		return fail(ErrValue)
	}
	x, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	m, failure := numberArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	if m == 0 || x == 0 {
		return scalar(Number(0))
	}
	if (x > 0 && m < 0) || (x < 0 && m > 0) {
		return fail(ErrNum)
	}
	q := math.Floor(round15(x/m) + 0.5)
	return scalar(numberResult(normalizeZero(round15(q * m))))
}

func fnPi(_ *Evaluator, _ int, args []node) operand {
	if !arity(args, 0, 0) {
		return fail(ErrValue)
	}
	return scalar(Number(math.Pi))
}

func fnExp(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	x, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	return scalar(numberResult(math.Exp(x)))
}

func fnLn(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	x, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	if x <= 0 {
		return fail(ErrNum)
	}
	return scalar(numberResult(math.Log(x)))
}

func fnLog(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 2) {
		return fail(ErrValue)
	}
	x, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	base := 10.0
	if len(args) == 2 && !isEmptyASTNode(args[1]) {
		if base, failure = numberArg(e, sheet, args[1]); failure != nil {
			return scalar(*failure)
		}
	}
	if x <= 0 || base <= 0 || base == 1 {
		return fail(ErrNum)
	}
	if base == 10 {
		return scalar(numberResult(math.Log10(x)))
	}
	return scalar(numberResult(math.Log(x) / math.Log(base)))
}

func fnLog10(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	x, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	if x <= 0 {
		return fail(ErrNum)
	}
	return scalar(numberResult(math.Log10(x)))
}

func fnRand(e *Evaluator, _ int, args []node) operand {
	if !arity(args, 0, 0) {
		return fail(ErrValue)
	}
	return scalar(Number(e.rand()))
}

func fnRandBetween(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 2) {
		return fail(ErrValue)
	}
	bottom, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	top, failure := numberArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	lo := math.Ceil(bottom)
	hi := math.Floor(top)
	if bottom > top || lo > hi {
		return fail(ErrNum)
	}
	r := e.rand()
	if r < 0 {
		r = 0
	}
	if r >= 1 {
		r = math.Nextafter(1, 0)
	}
	return scalar(numberResult(lo + math.Floor(r*(hi-lo+1))))
}

func fnProduct(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, -1) {
		return fail(ErrValue)
	}
	seen := false
	prod := 1.0
	if failure := forEachNumber(e, sheet, args, func(n float64) {
		seen = true
		prod *= n
	}); failure != nil {
		return scalar(*failure)
	}
	if !seen {
		return scalar(Number(0))
	}
	return scalar(numberResult(normalizeZero(round15(prod))))
}

func fnQuotient(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 2) {
		return fail(ErrValue)
	}
	num, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	den, failure := numberArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	if den == 0 {
		return fail(ErrDiv0)
	}
	return scalar(numberResult(normalizeZero(math.Trunc(round15(num / den)))))
}

func gcdInt64(a, b int64) int64 {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

func fnGCD(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, -1) {
		return fail(ErrValue)
	}
	var res int64
	seen := false
	var numErr *Value
	if failure := forEachNumber(e, sheet, args, func(n float64) {
		if numErr != nil {
			return
		}
		if n < 0 || n >= maxSafeInt || math.IsNaN(n) || math.IsInf(n, 0) {
			ev := Error(ErrNum)
			numErr = &ev
			return
		}
		v := int64(math.Trunc(n))
		if !seen {
			res = v
			seen = true
		} else {
			res = gcdInt64(res, v)
		}
	}); failure != nil {
		return scalar(*failure)
	}
	if numErr != nil {
		return scalar(*numErr)
	}
	return scalar(Number(float64(res)))
}

func fnLCM(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, -1) {
		return fail(ErrValue)
	}
	var res int64
	seen := false
	hasZero := false
	var numErr *Value
	if failure := forEachNumber(e, sheet, args, func(n float64) {
		if numErr != nil {
			return
		}
		if n < 0 || n >= maxSafeInt || math.IsNaN(n) || math.IsInf(n, 0) {
			ev := Error(ErrNum)
			numErr = &ev
			return
		}
		v := int64(math.Trunc(n))
		if v == 0 {
			hasZero = true
			seen = true
			res = 0
			return
		}
		if hasZero {
			return
		}
		if !seen {
			res = v
			seen = true
			return
		}
		g := gcdInt64(res, v)
		next := (float64(res) / float64(g)) * float64(v)
		if next >= maxSafeInt || math.IsInf(next, 0) || math.IsNaN(next) {
			ev := Error(ErrNum)
			numErr = &ev
			return
		}
		res = (res / g) * v
	}); failure != nil {
		return scalar(*failure)
	}
	if numErr != nil {
		return scalar(*numErr)
	}
	return scalar(Number(float64(res)))
}

func fnFact(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	x, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	if x < 0 || math.IsNaN(x) || math.IsInf(x, 0) {
		return fail(ErrNum)
	}
	n := math.Trunc(x)
	if n > 170 {
		return fail(ErrNum)
	}
	res := 1.0
	for i := 2; i <= int(n); i++ {
		res *= float64(i)
	}
	return scalar(numberResult(res))
}

func fnCombin(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 2) {
		return fail(ErrValue)
	}
	nf, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	kf, failure := numberArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	if nf < 0 || kf < 0 || math.IsNaN(nf) || math.IsNaN(kf) || math.IsInf(nf, 0) || math.IsInf(kf, 0) {
		return fail(ErrNum)
	}
	n := math.Trunc(nf)
	k := math.Trunc(kf)
	if k > n {
		return fail(ErrNum)
	}
	if k == 0 || k == n {
		return scalar(Number(1))
	}
	if k > n-k {
		k = n - k
	}
	res := 1.0
	for i := 1.0; i <= k; i++ {
		res = res * (n - k + i) / i
		if math.IsInf(res, 0) || math.IsNaN(res) {
			return fail(ErrNum)
		}
	}
	if res < 1e15 {
		res = math.Round(res)
	}
	return scalar(numberResult(res))
}

func fnPermut(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 2) {
		return fail(ErrValue)
	}
	nf, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	kf, failure := numberArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	if nf < 0 || kf < 0 || math.IsNaN(nf) || math.IsNaN(kf) || math.IsInf(nf, 0) || math.IsInf(kf, 0) {
		return fail(ErrNum)
	}
	n := math.Trunc(nf)
	k := math.Trunc(kf)
	if k > n {
		return fail(ErrNum)
	}
	if k == 0 {
		return scalar(Number(1))
	}
	res := 1.0
	for i := 0.0; i < k; i++ {
		res *= n - i
		if math.IsInf(res, 0) || math.IsNaN(res) {
			return fail(ErrNum)
		}
	}
	return scalar(numberResult(res))
}

func fnSin(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	x, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	return scalar(numberResult(math.Sin(x)))
}

func fnCos(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	x, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	return scalar(numberResult(math.Cos(x)))
}

func fnTan(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	x, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	return scalar(numberResult(math.Tan(x)))
}

func fnRadians(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	x, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	return scalar(numberResult(x * math.Pi / 180.0))
}

func fnDegrees(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	x, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	return scalar(numberResult(x * 180.0 / math.Pi))
}
