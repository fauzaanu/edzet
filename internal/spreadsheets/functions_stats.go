package spreadsheets

import (
	"math"
	"sort"
)

// Statistics, ranking, regression, and probability distribution functions (Tier 2).
// Mirrors frontend/src/lib/spreadsheets/formulaStats.ts.

func collectNumbers(e *Evaluator, sheet int, args []node) ([]float64, *Value) {
	var vals []float64
	if failure := forEachNumber(e, sheet, args, func(n float64) {
		vals = append(vals, n)
	}); failure != nil {
		return nil, failure
	}
	return vals, nil
}

func boolArg(e *Evaluator, sheet int, n node) (bool, *Value) {
	v := e.scalarOf(sheet, n)
	if v.Kind == KindError {
		return false, &v
	}
	return toBool(v)
}

// ------------------------------------------------ Descriptive & Order Stats

func fnMedian(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, -1) {
		return fail(ErrValue)
	}
	vals, failure := collectNumbers(e, sheet, args)
	if failure != nil {
		return scalar(*failure)
	}
	if len(vals) == 0 {
		return fail(ErrNum)
	}
	sort.Float64s(vals)
	n := len(vals)
	if n%2 == 1 {
		return scalar(numberResult(normalizeZero(vals[n/2])))
	}
	return scalar(numberResult(normalizeZero(round15((vals[n/2-1] + vals[n/2]) / 2.0))))
}

func fnModeSngl(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, -1) {
		return fail(ErrValue)
	}
	vals, failure := collectNumbers(e, sheet, args)
	if failure != nil {
		return scalar(*failure)
	}
	if len(vals) == 0 {
		return fail(ErrNA)
	}
	type entry struct {
		count int
		first int
	}
	counts := make(map[float64]entry, len(vals))
	for i, raw := range vals {
		v := normalizeZero(raw)
		if ent, ok := counts[v]; ok {
			ent.count++
			counts[v] = ent
		} else {
			counts[v] = entry{count: 1, first: i}
		}
	}
	bestCount := 1
	bestFirst := len(vals)
	bestVal := 0.0
	for v, ent := range counts {
		if ent.count > bestCount || (ent.count == bestCount && ent.count >= 2 && ent.first < bestFirst) {
			bestCount = ent.count
			bestFirst = ent.first
			bestVal = v
		}
	}
	if bestCount < 2 {
		return fail(ErrNA)
	}
	return scalar(numberResult(bestVal))
}

func fnVariance(sample, takeSqrt bool) function {
	return func(e *Evaluator, sheet int, args []node) operand {
		if !arity(args, 1, -1) {
			return fail(ErrValue)
		}
		count := 0
		mean := 0.0
		m2 := 0.0
		if failure := forEachNumber(e, sheet, args, func(x float64) {
			count++
			delta := x - mean
			mean += delta / float64(count)
			delta2 := x - mean
			m2 += delta * delta2
		}); failure != nil {
			return scalar(*failure)
		}
		if sample {
			if count < 2 {
				return fail(ErrDiv0)
			}
		} else if count < 1 {
			return fail(ErrDiv0)
		}
		if m2 < 0 {
			m2 = 0
		}
		denom := float64(count)
		if sample {
			denom = float64(count - 1)
		}
		res := m2 / denom
		if takeSqrt {
			res = math.Sqrt(res)
		}
		return scalar(numberResult(normalizeZero(res)))
	}
}

func calcPercentileInc(sorted []float64, k float64) (float64, bool) {
	n := len(sorted)
	if n == 0 || k < 0 || k > 1 || math.IsNaN(k) {
		return 0, false
	}
	if n == 1 {
		return sorted[0], true
	}
	pos := k * float64(n-1)
	lo := int(math.Floor(pos))
	hi := int(math.Ceil(pos))
	if lo == hi {
		return sorted[lo], true
	}
	frac := pos - float64(lo)
	return sorted[lo] + frac*(sorted[hi]-sorted[lo]), true
}

func calcPercentileExc(sorted []float64, k float64) (float64, bool) {
	n := len(sorted)
	if n == 0 || math.IsNaN(k) || k <= 0 || k >= 1 {
		return 0, false
	}
	loBound := 1.0 / float64(n+1)
	hiBound := float64(n) / float64(n+1)
	if k < loBound || k > hiBound {
		return 0, false
	}
	idx := k*float64(n+1) - 1.0
	if idx < 0 {
		idx = 0
	}
	if idx > float64(n-1) {
		idx = float64(n - 1)
	}
	lo := int(math.Floor(idx))
	hi := int(math.Ceil(idx))
	if lo == hi {
		return sorted[lo], true
	}
	frac := idx - float64(lo)
	return sorted[lo] + frac*(sorted[hi]-sorted[lo]), true
}

func fnPercentile(exclusive bool) function {
	return func(e *Evaluator, sheet int, args []node) operand {
		if !arity(args, 2, 2) {
			return fail(ErrValue)
		}
		vals, failure := collectNumbers(e, sheet, args[:1])
		if failure != nil {
			return scalar(*failure)
		}
		k, failure := numberArg(e, sheet, args[1])
		if failure != nil {
			return scalar(*failure)
		}
		if len(vals) == 0 {
			return fail(ErrNum)
		}
		sort.Float64s(vals)
		var res float64
		var ok bool
		if exclusive {
			res, ok = calcPercentileExc(vals, k)
		} else {
			res, ok = calcPercentileInc(vals, k)
		}
		if !ok {
			return fail(ErrNum)
		}
		return scalar(numberResult(normalizeZero(res)))
	}
}

func fnQuartile(exclusive bool) function {
	return func(e *Evaluator, sheet int, args []node) operand {
		if !arity(args, 2, 2) {
			return fail(ErrValue)
		}
		vals, failure := collectNumbers(e, sheet, args[:1])
		if failure != nil {
			return scalar(*failure)
		}
		q, failure := numberArg(e, sheet, args[1])
		if failure != nil {
			return scalar(*failure)
		}
		if len(vals) == 0 || math.IsNaN(q) {
			return fail(ErrNum)
		}
		sort.Float64s(vals)
		var res float64
		var ok bool
		if exclusive {
			if q < 1 || q >= 4 {
				return fail(ErrNum)
			}
			qi := math.Trunc(q)
			res, ok = calcPercentileExc(vals, qi/4.0)
		} else {
			if q < 0 || q > 4 {
				return fail(ErrNum)
			}
			qi := math.Trunc(q)
			res, ok = calcPercentileInc(vals, qi/4.0)
		}
		if !ok {
			return fail(ErrNum)
		}
		return scalar(numberResult(normalizeZero(res)))
	}
}

func fnPercentRankInc(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 3) {
		return fail(ErrValue)
	}
	vals, failure := collectNumbers(e, sheet, args[:1])
	if failure != nil {
		return scalar(*failure)
	}
	x, failure := numberArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	sig := 3.0
	if len(args) == 3 && !isEmptyASTNode(args[2]) {
		if sig, failure = numberArg(e, sheet, args[2]); failure != nil {
			return scalar(*failure)
		}
	}
	if len(vals) == 0 || math.IsNaN(sig) || sig < 1 {
		return fail(ErrNum)
	}
	sigInt := math.Trunc(sig)
	sort.Float64s(vals)
	n := len(vals)
	if x < vals[0] || x > vals[n-1] {
		return fail(ErrNA)
	}
	var rank float64
	if n == 1 {
		rank = 1.0
	} else {
		// Find first index >= x.
		idx := sort.SearchFloat64s(vals, x)
		if idx < n && vals[idx] == x {
			rank = float64(idx) / float64(n-1)
		} else {
			lo := idx - 1
			hi := idx
			frac := (x - vals[lo]) / (vals[hi] - vals[lo])
			rank = (float64(lo) + frac) / float64(n-1)
		}
	}
	res := roundTo(rank, sigInt, math.Floor)
	return scalar(numberResult(normalizeZero(res)))
}

func fnRank(avg bool) function {
	return func(e *Evaluator, sheet int, args []node) operand {
		if !arity(args, 2, 3) {
			return fail(ErrValue)
		}
		x, failure := numberArg(e, sheet, args[0])
		if failure != nil {
			return scalar(*failure)
		}
		rng, failure := rangeArg(e, sheet, args[1])
		if failure != nil {
			return scalar(*failure)
		}
		order := 0.0
		if len(args) == 3 && !isEmptyASTNode(args[2]) {
			if order, failure = numberArg(e, sheet, args[2]); failure != nil {
				return scalar(*failure)
			}
		}
		ascending := order != 0
		better := 0
		equal := 0
		var rangeErr *Value
		rng.each(e, func(v Value) bool {
			switch v.Kind {
			case KindError:
				rangeErr = &v
				return false
			case KindNumber:
				c := compareNumbers(v.Num, x)
				if c == 0 {
					equal++
				} else if (ascending && c < 0) || (!ascending && c > 0) {
					better++
				}
			}
			return true
		})
		if rangeErr != nil {
			return scalar(*rangeErr)
		}
		if equal == 0 {
			return fail(ErrNA)
		}
		if avg {
			return scalar(numberResult(float64(better+1) + float64(equal-1)/2.0))
		}
		return scalar(numberResult(float64(better + 1)))
	}
}

func fnLargeSmall(large bool) function {
	return func(e *Evaluator, sheet int, args []node) operand {
		if !arity(args, 2, 2) {
			return fail(ErrValue)
		}
		vals, failure := collectNumbers(e, sheet, args[:1])
		if failure != nil {
			return scalar(*failure)
		}
		kf, failure := numberArg(e, sheet, args[1])
		if failure != nil {
			return scalar(*failure)
		}
		n := len(vals)
		if n == 0 || math.IsNaN(kf) || kf < 1 || kf > float64(n) {
			return fail(ErrNum)
		}
		k := int(math.Trunc(kf))
		if k < 1 || k > n {
			return fail(ErrNum)
		}
		sort.Float64s(vals)
		if large {
			return scalar(numberResult(normalizeZero(vals[n-k])))
		}
		return scalar(numberResult(normalizeZero(vals[k-1])))
	}
}

// ------------------------------------------------ Paired Regression & Correl

type pairedStats struct {
	n     int
	meanX float64
	meanY float64
	sxx   float64
	syy   float64
	sxy   float64
}

// collectPairedStats collects paired numeric observations (y, x) from argY and argX.
// Mismatched lengths return #N/A; errors propagate; pairs with any non-numeric element are skipped.
func collectPairedStats(e *Evaluator, sheet int, argY, argX node) (pairedStats, *Value) {
	opY := e.eval(sheet, argY)
	opX := e.eval(sheet, argX)
	if opY.lambda != nil || opX.lambda != nil {
		ev := Error(ErrValue)
		return pairedStats{}, &ev
	}
	if !opY.isRange && opY.arr == nil && opY.value.Kind == KindError {
		return pairedStats{}, &opY.value
	}
	if !opX.isRange && opX.arr == nil && opX.value.Kind == KindError {
		return pairedStats{}, &opX.value
	}
	rowsY, colsY := 1, 1
	if opY.isRange {
		rowsY, colsY = opY.rng.rows(), opY.rng.cols()
	} else if opY.arr != nil {
		rowsY, colsY = opY.arr.rows, opY.arr.cols
	}
	rowsX, colsX := 1, 1
	if opX.isRange {
		rowsX, colsX = opX.rng.rows(), opX.rng.cols()
	} else if opX.arr != nil {
		rowsX, colsX = opX.arr.rows, opX.arr.cols
	}
	lenY := rowsY * colsY
	lenX := rowsX * colsX
	if lenY != lenX {
		ev := Error(ErrNA)
		return pairedStats{}, &ev
	}

	var xs, ys []float64
	// Fast path when both ranges have identical large shapes (e.g., whole columns):
	// clip row iteration to the union of populated rows.
	if opY.isRange && opX.isRange && rowsY == rowsX && colsY == colsX && rowsY > 1000 {
		idxY := e.index(opY.rng.sheet)
		idxX := e.index(opX.rng.sheet)
		maxR := max(max(idxY.rows, e.spills[opY.rng.sheet].maxRow)-opY.rng.r.Start.Row,
			max(idxX.rows, e.spills[opX.rng.sheet].maxRow)-opX.rng.r.Start.Row)
		if maxR < 0 {
			maxR = 0
		}
		if maxR < rowsY {
			rowsY = maxR
			lenY = rowsY * colsY
		}
	}

	for i := 0; i < lenY; i++ {
		var vy, vx Value
		if opY.isRange {
			vy = opY.rng.at(e, i/colsY, i%colsY)
		} else if opY.arr != nil {
			vy = opY.arr.cells[i]
		} else {
			vy = opY.value
		}
		if opX.isRange {
			vx = opX.rng.at(e, i/colsX, i%colsX)
		} else if opX.arr != nil {
			vx = opX.arr.cells[i]
		} else {
			vx = opX.value
		}
		if vy.Kind == KindError {
			return pairedStats{}, &vy
		}
		if vx.Kind == KindError {
			return pairedStats{}, &vx
		}
		if vy.Kind == KindNumber && vx.Kind == KindNumber {
			ys = append(ys, vy.Num)
			xs = append(xs, vx.Num)
		}
	}

	n := len(xs)
	if n == 0 {
		return pairedStats{}, nil
	}
	sumX, sumY := 0.0, 0.0
	for i := 0; i < n; i++ {
		sumX += xs[i]
		sumY += ys[i]
	}
	meanX := sumX / float64(n)
	meanY := sumY / float64(n)
	sxx, syy, sxy := 0.0, 0.0, 0.0
	for i := 0; i < n; i++ {
		dx := xs[i] - meanX
		dy := ys[i] - meanY
		sxx += dx * dx
		syy += dy * dy
		sxy += dx * dy
	}
	return pairedStats{
		n:     n,
		meanX: meanX,
		meanY: meanY,
		sxx:   sxx,
		syy:   syy,
		sxy:   sxy,
	}, nil
}

func fnCorrel(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 2) {
		return fail(ErrValue)
	}
	ps, failure := collectPairedStats(e, sheet, args[0], args[1])
	if failure != nil {
		return scalar(*failure)
	}
	if ps.n < 2 || ps.sxx == 0 || ps.syy == 0 {
		return fail(ErrDiv0)
	}
	r := ps.sxy / math.Sqrt(ps.sxx*ps.syy)
	if r > 1 {
		r = 1
	} else if r < -1 {
		r = -1
	}
	return scalar(numberResult(normalizeZero(r)))
}

func fnRSQ(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 2) {
		return fail(ErrValue)
	}
	ps, failure := collectPairedStats(e, sheet, args[0], args[1])
	if failure != nil {
		return scalar(*failure)
	}
	if ps.n < 2 || ps.sxx == 0 || ps.syy == 0 {
		return fail(ErrDiv0)
	}
	r := ps.sxy / math.Sqrt(ps.sxx*ps.syy)
	r2 := r * r
	if r2 > 1 {
		r2 = 1
	}
	return scalar(numberResult(normalizeZero(r2)))
}

func fnSlope(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 2) {
		return fail(ErrValue)
	}
	ps, failure := collectPairedStats(e, sheet, args[0], args[1])
	if failure != nil {
		return scalar(*failure)
	}
	if ps.n < 2 || ps.sxx == 0 {
		return fail(ErrDiv0)
	}
	return scalar(numberResult(normalizeZero(ps.sxy / ps.sxx)))
}

func fnIntercept(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 2) {
		return fail(ErrValue)
	}
	ps, failure := collectPairedStats(e, sheet, args[0], args[1])
	if failure != nil {
		return scalar(*failure)
	}
	if ps.n < 2 || ps.sxx == 0 {
		return fail(ErrDiv0)
	}
	slope := ps.sxy / ps.sxx
	return scalar(numberResult(normalizeZero(ps.meanY - slope*ps.meanX)))
}

func fnForecastLinear(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 3, 3) {
		return fail(ErrValue)
	}
	x, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	ps, failure := collectPairedStats(e, sheet, args[1], args[2])
	if failure != nil {
		return scalar(*failure)
	}
	if ps.n < 2 || ps.sxx == 0 {
		return fail(ErrDiv0)
	}
	slope := ps.sxy / ps.sxx
	return scalar(numberResult(normalizeZero(ps.meanY + slope*(x-ps.meanX))))
}

// ------------------------------------------------ Probability Distributions

const (
	invSqrt2Pi = 0.39894228040143267793994605993438
	logSqrt2Pi = 0.91893853320467274178032973640562
)

func stdNormPDF(z float64) float64 {
	return invSqrt2Pi * math.Exp(-0.5*z*z)
}

func stdNormCDF(z float64) float64 {
	return 0.5 * math.Erfc(-z/math.Sqrt2)
}

// stdNormInv computes the inverse standard normal CDF using Acklam's rational
// approximation followed by two Halley refinement steps for full float64 precision.
func stdNormInv(p float64) float64 {
	if p == 0.5 {
		return 0
	}
	const (
		a1 = -3.969683028665376e+01
		a2 = 2.209460984245205e+02
		a3 = -2.759285104469687e+02
		a4 = 1.383577518672690e+02
		a5 = -3.066479806614716e+01
		a6 = 2.506628277459239e+00

		b1 = -5.447609879822406e+01
		b2 = 1.615858368580409e+02
		b3 = -1.556989798598866e+02
		b4 = 6.680131188771972e+01
		b5 = -1.328068155288572e+01

		c1 = -7.784894002430293e-03
		c2 = -3.223964580411365e-01
		c3 = -2.400758277161838e+00
		c4 = -2.549732539343734e+00
		c5 = 4.374664141464968e+00
		c6 = 2.938163982698783e+00

		d1 = 7.784695709041462e-03
		d2 = 3.224671290700398e-01
		d3 = 2.445134137142996e+00
		d4 = 3.754408661907416e+00

		pLow  = 0.02425
		pHigh = 1.0 - pLow
	)

	var x float64
	if p < pLow {
		q := math.Sqrt(-2.0 * math.Log(p))
		x = (((((c1*q+c2)*q+c3)*q+c4)*q+c5)*q + c6) / ((((d1*q+d2)*q+d3)*q+d4)*q + 1.0)
	} else if p <= pHigh {
		q := p - 0.5
		r := q * q
		x = (((((a1*r+a2)*r+a3)*r+a4)*r+a5)*r + a6) * q / (((((b1*r+b2)*r+b3)*r+b4)*r+b5)*r + 1.0)
	} else {
		q := math.Sqrt(-2.0 * math.Log(1.0-p))
		x = -(((((c1*q+c2)*q+c3)*q+c4)*q+c5)*q + c6) / ((((d1*q+d2)*q+d3)*q+d4)*q + 1.0)
	}

	// Two Halley refinement steps achieve machine precision.
	for i := 0; i < 2; i++ {
		err := stdNormCDF(x) - p
		pdf := stdNormPDF(x)
		if pdf == 0 {
			break
		}
		u := err / pdf
		x -= u / (1.0 + 0.5*x*u)
	}
	return x
}

// logGamma computes ln(Gamma(x)) using Lanczos approximation (g=7, n=9).
func logGamma(x float64) float64 {
	var p = [...]float64{
		0.99999999999980993,
		676.5203681218851,
		-1259.1392167224028,
		771.32342877765313,
		-176.61502916214059,
		12.507343278686905,
		-0.13857109526572012,
		9.9843695780195716e-6,
		1.5056327351493116e-7,
	}
	if x < 0.5 {
		return math.Log(math.Pi/math.Sin(math.Pi*x)) - logGamma(1.0-x)
	}
	z := x - 1.0
	sum := p[0]
	for i := 1; i < len(p); i++ {
		sum += p[i] / (z + float64(i))
	}
	t := z + 7.5
	return logSqrt2Pi + (z+0.5)*math.Log(t) - t + math.Log(sum)
}

// logGammaHalfDiff computes ln(Gamma(a + 0.5)) - ln(Gamma(a)) without
// catastrophic cancellation for large a.
func logGammaHalfDiff(a float64) float64 {
	if a > 50.0 {
		inv := 1.0 / a
		inv2 := inv * inv
		return 0.5*math.Log(a) - 0.125*inv + (1.0/192.0)*inv*inv2 - (1.0/640.0)*inv*inv2*inv2
	}
	return logGamma(a+0.5) - logGamma(a)
}

// betacf evaluates the continued fraction for the regularized incomplete beta function.
func betacf(x, a, b float64) float64 {
	const (
		maxIter = 400
		eps     = 3e-15
		fpmin   = 1e-300
	)
	qab := a + b
	qap := a + 1.0
	qam := a - 1.0
	c := 1.0
	d := 1.0 - qab*x/qap
	if math.Abs(d) < fpmin {
		d = fpmin
	}
	d = 1.0 / d
	h := d
	for m := 1; m <= maxIter; m++ {
		mf := float64(m)
		m2 := 2.0 * mf
		aa := mf * (b - mf) * x / ((qam + m2) * (a + m2))
		d = 1.0 + aa*d
		if math.Abs(d) < fpmin {
			d = fpmin
		}
		c = 1.0 + aa/c
		if math.Abs(c) < fpmin {
			c = fpmin
		}
		d = 1.0 / d
		h *= d * c

		aa = -(a + mf) * (qab + mf) * x / ((a + m2) * (qap + m2))
		d = 1.0 + aa*d
		if math.Abs(d) < fpmin {
			d = fpmin
		}
		c = 1.0 + aa/c
		if math.Abs(c) < fpmin {
			c = fpmin
		}
		d = 1.0 / d
		del := d * c
		h *= del
		if math.Abs(del-1.0) < eps {
			break
		}
	}
	return h
}

// regularizedBeta computes I_x(a, b) with cancellation-safe log front factor.
func regularizedBeta(x, a, b float64) float64 {
	if x <= 0 {
		return 0
	}
	if x >= 1 {
		return 1
	}
	var logBeta float64
	if b == 0.5 {
		logBeta = logGamma(0.5) - logGammaHalfDiff(a)
	} else if a == 0.5 {
		logBeta = logGamma(0.5) - logGammaHalfDiff(b)
	} else {
		logBeta = logGamma(a) + logGamma(b) - logGamma(a+b)
	}
	bt := math.Exp(a*math.Log(x) + b*math.Log1p(-x) - logBeta)
	if x < (a+1.0)/(a+b+2.0) {
		return bt * betacf(x, a, b) / a
	}
	return 1.0 - bt*betacf(1.0-x, b, a)/b
}

func studentTPDF(x, df float64) float64 {
	logCoeff := logGammaHalfDiff(0.5*df) - 0.5*math.Log(df*math.Pi)
	return math.Exp(logCoeff - 0.5*(df+1.0)*math.Log1p((x*x)/df))
}

func studentTCDF(x, df float64) float64 {
	if x == 0 {
		return 0.5
	}
	if df == 1 {
		return 0.5 + math.Atan(x)/math.Pi
	}
	if df == 2 {
		return 0.5 + x/(2.0*math.Sqrt(2.0+x*x))
	}
	u := df / (df + x*x)
	// When u is very close to 1 (large df, small |x|), compute via complement
	// so 1 - u = x^2 / (df + x^2) has zero cancellation.
	var pTwoTail float64
	a := 0.5 * df
	b := 0.5
	if u < (a+1.0)/(a+b+2.0) {
		pTwoTail = regularizedBeta(u, a, b)
	} else {
		oneMinusU := (x * x) / (df + x*x)
		pTwoTail = 1.0 - regularizedBeta(oneMinusU, b, a)
	}
	if x > 0 {
		return 1.0 - 0.5*pTwoTail
	}
	return 0.5 * pTwoTail
}

func studentTInv(p, df float64) float64 {
	if p == 0.5 {
		return 0
	}
	if df == 1 {
		return math.Tan(math.Pi * (p - 0.5))
	}
	if df == 2 {
		return (2.0*p - 1.0) / math.Sqrt(2.0*p*(1.0-p))
	}
	if p < 0.5 {
		return -studentTInv(1.0-p, df)
	}
	// Initial guess via Cornish-Fisher expansion from z = stdNormInv(p).
	z := stdNormInv(p)
	z2 := z * z
	g1 := (z2 + 1.0) * z / 4.0
	g2 := ((5.0*z2+16.0)*z2 + 3.0) * z / 96.0
	g3 := (((3.0*z2+19.0)*z2+17.0)*z2 - 15.0) * z / 384.0
	g4 := ((((79.0*z2+776.0)*z2+1482.0)*z2-1920.0)*z2 - 945.0) * z / 92160.0
	invDF := 1.0 / df
	t := z + invDF*(g1+invDF*(g2+invDF*(g3+invDF*g4)))
	if t <= 0 || math.IsNaN(t) || math.IsInf(t, 0) {
		t = z
	}

	// Safeguarded Halley/Newton iteration with dynamic bracket [lo, hi].
	lo := 0.0
	hi := math.Max(t*2.0, 2.0)
	for studentTCDF(hi, df) < p {
		lo = hi
		hi *= 2.0
		if hi > 1e150 {
			break
		}
	}
	if t <= lo || t >= hi {
		t = 0.5 * (lo + hi)
	}
	for iter := 0; iter < 60; iter++ {
		f := studentTCDF(t, df) - p
		if f < 0 {
			lo = t
		} else {
			hi = t
		}
		if math.Abs(f) <= 1e-15 {
			break
		}
		pdf := studentTPDF(t, df)
		var next float64
		if pdf > 0 {
			u := f / pdf
			// Halley's method: f''(t)/f'(t) = -(df+1)*t / (df + t^2)
			r := -(df + 1.0) * t / (df + t*t)
			denom := 1.0 - 0.5*u*r
			if denom > 0 {
				next = t - u/denom
			} else {
				next = t - u
			}
		} else {
			next = 0.5 * (lo + hi)
		}
		if next <= lo || next >= hi || math.IsNaN(next) {
			next = 0.5 * (lo + hi)
		}
		if math.Abs(next-t) <= 1e-14*math.Max(1.0, math.Abs(next)) {
			t = next
			break
		}
		t = next
	}
	return t
}

// regularizedGammaP computes the regularized lower incomplete gamma P(a, x).
func regularizedGammaP(a, x float64) float64 {
	if x <= 0 {
		return 0
	}
	// For very large a, use Temme's uniform asymptotic expansion (O(1), accuracy < 3e-11).
	if a > 50000.0 {
		lam := x / a
		mu := lam - 1.0
		var eta, c0 float64
		if math.Abs(mu) < 1e-5 {
			eta = mu * (1.0 - mu/3.0 + 7.0*mu*mu/36.0 - 73.0*mu*mu*mu/540.0 + 1331.0*mu*mu*mu*mu/12960.0)
			c0 = 1.0/3.0 - mu/12.0 + 23.0*mu*mu/540.0 - 353.0*mu*mu*mu/12960.0
		} else {
			w := 2.0 * (mu - math.Log(lam))
			if w < 0 {
				w = 0
			}
			eta = math.Sqrt(w)
			if mu < 0 {
				eta = -eta
			}
			c0 = 1.0/eta - 1.0/mu
		}
		res := stdNormCDF(eta*math.Sqrt(a)) + math.Exp(-0.5*a*eta*eta)/math.Sqrt(2.0*math.Pi*a)*c0
		if res < 0 {
			return 0
		}
		if res > 1 {
			return 1
		}
		return res
	}

	const (
		maxIter = 20000
		eps     = 3e-15
		fpmin   = 1e-300
	)
	gln := logGamma(a)
	if x < a+1.0 {
		// Series representation.
		ap := a
		sum := 1.0 / a
		del := sum
		for n := 1; n <= maxIter; n++ {
			ap += 1.0
			del *= x / ap
			sum += del
			if math.Abs(del) < math.Abs(sum)*eps {
				break
			}
		}
		res := sum * math.Exp(-x+a*math.Log(x)-gln)
		if res > 1 {
			return 1
		}
		return res
	}
	// Continued fraction representation for Q(a, x), then P = 1 - Q.
	b := x + 1.0 - a
	c := 1.0 / fpmin
	d := 1.0 / b
	h := d
	for i := 1; i <= maxIter; i++ {
		fi := float64(i)
		an := -fi * (fi - a)
		b += 2.0
		d = an*d + b
		if math.Abs(d) < fpmin {
			d = fpmin
		}
		c = b + an/c
		if math.Abs(c) < fpmin {
			c = fpmin
		}
		d = 1.0 / d
		del := d * c
		h *= del
		if math.Abs(del-1.0) < eps {
			break
		}
	}
	q := math.Exp(-x+a*math.Log(x)-gln) * h
	res := 1.0 - q
	if res < 0 {
		return 0
	}
	if res > 1 {
		return 1
	}
	return res
}

func fnNormDist(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 4, 4) {
		return fail(ErrValue)
	}
	x, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	mean, failure := numberArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	sd, failure := numberArg(e, sheet, args[2])
	if failure != nil {
		return scalar(*failure)
	}
	cum, failure := boolArg(e, sheet, args[3])
	if failure != nil {
		return scalar(*failure)
	}
	if sd <= 0 {
		return fail(ErrNum)
	}
	z := (x - mean) / sd
	if cum {
		return scalar(numberResult(stdNormCDF(z)))
	}
	return scalar(numberResult(stdNormPDF(z) / sd))
}

func fnNormInv(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 3, 3) {
		return fail(ErrValue)
	}
	p, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	mean, failure := numberArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	sd, failure := numberArg(e, sheet, args[2])
	if failure != nil {
		return scalar(*failure)
	}
	if p <= 0 || p >= 1 || sd <= 0 {
		return fail(ErrNum)
	}
	return scalar(numberResult(normalizeZero(mean + sd*stdNormInv(p))))
}

func fnNormSDist(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 2) {
		return fail(ErrValue)
	}
	z, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	cum, failure := boolArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	if cum {
		return scalar(numberResult(stdNormCDF(z)))
	}
	return scalar(numberResult(stdNormPDF(z)))
}

func fnNormSInv(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	p, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	if p <= 0 || p >= 1 {
		return fail(ErrNum)
	}
	return scalar(numberResult(normalizeZero(stdNormInv(p))))
}

func fnTDist(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 3, 3) {
		return fail(ErrValue)
	}
	x, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	dfF, failure := numberArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	cum, failure := boolArg(e, sheet, args[2])
	if failure != nil {
		return scalar(*failure)
	}
	df := math.Trunc(dfF)
	if df < 1 || math.IsNaN(df) || math.IsInf(df, 0) {
		return fail(ErrNum)
	}
	if cum {
		return scalar(numberResult(studentTCDF(x, df)))
	}
	return scalar(numberResult(studentTPDF(x, df)))
}

func fnTInv(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 2) {
		return fail(ErrValue)
	}
	p, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	dfF, failure := numberArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	df := math.Trunc(dfF)
	if p <= 0 || p >= 1 || df < 1 || math.IsNaN(df) || math.IsInf(df, 0) {
		return fail(ErrNum)
	}
	return scalar(numberResult(normalizeZero(studentTInv(p, df))))
}

func fnChisqDist(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 3, 3) {
		return fail(ErrValue)
	}
	x, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	dfF, failure := numberArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	cum, failure := boolArg(e, sheet, args[2])
	if failure != nil {
		return scalar(*failure)
	}
	df := math.Trunc(dfF)
	if x < 0 || df < 1 || df > 1e10 || math.IsNaN(x) || math.IsNaN(df) {
		return fail(ErrNum)
	}
	if cum {
		if x == 0 {
			return scalar(Number(0))
		}
		return scalar(numberResult(regularizedGammaP(0.5*df, 0.5*x)))
	}
	// PDF
	if x == 0 {
		if df == 1 {
			return fail(ErrNum)
		}
		if df == 2 {
			return scalar(Number(0.5))
		}
		return scalar(Number(0))
	}
	k := 0.5 * df
	logPDF := (k-1.0)*math.Log(x) - 0.5*x - k*math.Ln2 - logGamma(k)
	return scalar(numberResult(math.Exp(logPDF)))
}

func fnConfidenceNorm(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 3, 3) {
		return fail(ErrValue)
	}
	alpha, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	sd, failure := numberArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	size, failure := numberArg(e, sheet, args[2])
	if failure != nil {
		return scalar(*failure)
	}
	if alpha <= 0 || alpha >= 1 || sd <= 0 || size < 1 {
		return fail(ErrNum)
	}
	n := math.Trunc(size)
	z := stdNormInv(1.0 - alpha/2.0)
	return scalar(numberResult(z * sd / math.Sqrt(n)))
}
