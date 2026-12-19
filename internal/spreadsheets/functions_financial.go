package spreadsheets

import "math"

// Financial functions (Tier 2).
// Mirrors frontend/src/lib/spreadsheets/formulaFinancial.ts.

func optionalNumberArg(e *Evaluator, sheet int, args []node, idx int, def float64) (float64, *Value) {
	if idx >= len(args) || isEmptyASTNode(args[idx]) {
		return def, nil
	}
	return numberArg(e, sheet, args[idx])
}

func calcPMT(rate, nper, pv, fv, typ float64) (float64, string) {
	if nper == 0 {
		return 0, ErrNum
	}
	if rate == 0 {
		return -(pv + fv) / nper, ""
	}
	pvif := math.Pow(1.0+rate, nper)
	if math.IsNaN(pvif) || math.IsInf(pvif, 0) {
		return 0, ErrNum
	}
	denom := (1.0 + rate*typ) * (pvif - 1.0)
	if denom == 0 {
		return 0, ErrNum
	}
	return -rate * (pv*pvif + fv) / denom, ""
}

func calcFV(rate, nper, pmt, pv, typ float64) (float64, string) {
	if rate == 0 {
		return -(pv + pmt*nper), ""
	}
	pvif := math.Pow(1.0+rate, nper)
	if math.IsNaN(pvif) || math.IsInf(pvif, 0) {
		return 0, ErrNum
	}
	return -(pv*pvif + pmt*(1.0+rate*typ)*(pvif-1.0)/rate), ""
}

func calcPV(rate, nper, pmt, fv, typ float64) (float64, string) {
	if rate == 0 {
		return -(fv + pmt*nper), ""
	}
	pvif := math.Pow(1.0+rate, nper)
	if math.IsNaN(pvif) || math.IsInf(pvif, 0) || pvif == 0 {
		return 0, ErrNum
	}
	return -(fv + pmt*(1.0+rate*typ)*(pvif-1.0)/rate) / pvif, ""
}

func calcIPMT(rate, per, nper, pv, fv, typ float64) (float64, string) {
	if per < 1 || per > nper || nper <= 0 {
		return 0, ErrNum
	}
	if rate == 0 {
		return 0, ""
	}
	if typ != 0 && per == 1 {
		return 0, ""
	}
	pmt, errCode := calcPMT(rate, nper, pv, fv, typ)
	if errCode != "" {
		return 0, errCode
	}
	bal, errCode := calcFV(rate, per-1.0, pmt, pv, typ)
	if errCode != "" {
		return 0, errCode
	}
	if typ != 0 {
		if 1.0+rate == 0 {
			return 0, ErrDiv0
		}
		return bal * rate / (1.0 + rate), ""
	}
	return bal * rate, ""
}

func fnPMT(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 3, 5) {
		return fail(ErrValue)
	}
	rate, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	nper, failure := numberArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	pv, failure := numberArg(e, sheet, args[2])
	if failure != nil {
		return scalar(*failure)
	}
	fv, failure := optionalNumberArg(e, sheet, args, 3, 0)
	if failure != nil {
		return scalar(*failure)
	}
	typF, failure := optionalNumberArg(e, sheet, args, 4, 0)
	if failure != nil {
		return scalar(*failure)
	}
	typ := 0.0
	if typF != 0 {
		typ = 1.0
	}
	res, errCode := calcPMT(rate, nper, pv, fv, typ)
	if errCode != "" {
		return fail(errCode)
	}
	return scalar(numberResult(normalizeZero(res)))
}

func fnIPMT(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 4, 6) {
		return fail(ErrValue)
	}
	rate, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	per, failure := numberArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	nper, failure := numberArg(e, sheet, args[2])
	if failure != nil {
		return scalar(*failure)
	}
	pv, failure := numberArg(e, sheet, args[3])
	if failure != nil {
		return scalar(*failure)
	}
	fv, failure := optionalNumberArg(e, sheet, args, 4, 0)
	if failure != nil {
		return scalar(*failure)
	}
	typF, failure := optionalNumberArg(e, sheet, args, 5, 0)
	if failure != nil {
		return scalar(*failure)
	}
	typ := 0.0
	if typF != 0 {
		typ = 1.0
	}
	res, errCode := calcIPMT(rate, per, nper, pv, fv, typ)
	if errCode != "" {
		return fail(errCode)
	}
	return scalar(numberResult(normalizeZero(res)))
}

func fnPPMT(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 4, 6) {
		return fail(ErrValue)
	}
	rate, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	per, failure := numberArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	nper, failure := numberArg(e, sheet, args[2])
	if failure != nil {
		return scalar(*failure)
	}
	pv, failure := numberArg(e, sheet, args[3])
	if failure != nil {
		return scalar(*failure)
	}
	fv, failure := optionalNumberArg(e, sheet, args, 4, 0)
	if failure != nil {
		return scalar(*failure)
	}
	typF, failure := optionalNumberArg(e, sheet, args, 5, 0)
	if failure != nil {
		return scalar(*failure)
	}
	typ := 0.0
	if typF != 0 {
		typ = 1.0
	}
	if per < 1 || per > nper || nper <= 0 {
		return fail(ErrNum)
	}
	pmt, errCode := calcPMT(rate, nper, pv, fv, typ)
	if errCode != "" {
		return fail(errCode)
	}
	ipmt, errCode := calcIPMT(rate, per, nper, pv, fv, typ)
	if errCode != "" {
		return fail(errCode)
	}
	return scalar(numberResult(normalizeZero(pmt - ipmt)))
}

func fnPV(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 3, 5) {
		return fail(ErrValue)
	}
	rate, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	nper, failure := numberArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	pmt, failure := numberArg(e, sheet, args[2])
	if failure != nil {
		return scalar(*failure)
	}
	fv, failure := optionalNumberArg(e, sheet, args, 3, 0)
	if failure != nil {
		return scalar(*failure)
	}
	typF, failure := optionalNumberArg(e, sheet, args, 4, 0)
	if failure != nil {
		return scalar(*failure)
	}
	typ := 0.0
	if typF != 0 {
		typ = 1.0
	}
	res, errCode := calcPV(rate, nper, pmt, fv, typ)
	if errCode != "" {
		return fail(errCode)
	}
	return scalar(numberResult(normalizeZero(res)))
}

func fnFV(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 3, 5) {
		return fail(ErrValue)
	}
	rate, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	nper, failure := numberArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	pmt, failure := numberArg(e, sheet, args[2])
	if failure != nil {
		return scalar(*failure)
	}
	pv, failure := optionalNumberArg(e, sheet, args, 3, 0)
	if failure != nil {
		return scalar(*failure)
	}
	typF, failure := optionalNumberArg(e, sheet, args, 4, 0)
	if failure != nil {
		return scalar(*failure)
	}
	typ := 0.0
	if typF != 0 {
		typ = 1.0
	}
	res, errCode := calcFV(rate, nper, pmt, pv, typ)
	if errCode != "" {
		return fail(errCode)
	}
	return scalar(numberResult(normalizeZero(res)))
}

func fnNPER(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 3, 5) {
		return fail(ErrValue)
	}
	rate, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	pmt, failure := numberArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	pv, failure := numberArg(e, sheet, args[2])
	if failure != nil {
		return scalar(*failure)
	}
	fv, failure := optionalNumberArg(e, sheet, args, 3, 0)
	if failure != nil {
		return scalar(*failure)
	}
	typF, failure := optionalNumberArg(e, sheet, args, 4, 0)
	if failure != nil {
		return scalar(*failure)
	}
	typ := 0.0
	if typF != 0 {
		typ = 1.0
	}
	if rate == 0 {
		if pmt == 0 {
			return fail(ErrDiv0)
		}
		return scalar(numberResult(normalizeZero(-(pv + fv) / pmt)))
	}
	if rate <= -1 {
		return fail(ErrNum)
	}
	z := pmt * (1.0 + rate*typ) / rate
	den := pv + z
	if den == 0 {
		return fail(ErrNum)
	}
	ratio := (z - fv) / den
	if ratio <= 0 || math.IsNaN(ratio) || math.IsInf(ratio, 0) {
		return fail(ErrNum)
	}
	return scalar(numberResult(normalizeZero(math.Log(ratio) / math.Log1p(rate))))
}

// solveRoot1D attempts Newton-Raphson from guess, falling back to bracketed bisection.
func solveRoot1D(guess, scale float64, f, df func(float64) float64) (float64, bool) {
	if scale < 1.0 {
		scale = 1.0
	}
	tolF := 1e-11 * scale
	looseF := 1e-7 * scale

	tryNewton := func(start float64) (float64, bool) {
		r := start
		for iter := 0; iter < 100; iter++ {
			if r <= -1.0 || math.IsNaN(r) || math.IsInf(r, 0) {
				return 0, false
			}
			y := f(r)
			if math.IsNaN(y) || math.IsInf(y, 0) {
				return 0, false
			}
			if math.Abs(y) <= tolF {
				return r, true
			}
			dy := df(r)
			if dy == 0 || math.IsNaN(dy) || math.IsInf(dy, 0) {
				return 0, false
			}
			next := r - y/dy
			if next <= -1.0 {
				next = 0.5 * (r - 1.0)
			}
			if math.Abs(next-r) <= 1e-12*math.Max(1.0, math.Abs(next)) {
				yn := f(next)
				if !math.IsNaN(yn) && !math.IsInf(yn, 0) && math.Abs(yn) <= looseF {
					return next, true
				}
				return 0, false
			}
			r = next
		}
		return 0, false
	}

	if r, ok := tryNewton(guess); ok {
		return r, true
	}

	// Bracketed bisection fallback over a deterministic grid in (-1, 1000].
	grid := [...]float64{
		-0.999999, -0.9999, -0.999, -0.99, -0.95, -0.9, -0.8, -0.7, -0.6, -0.5,
		-0.4, -0.3, -0.2, -0.1, -0.05, -0.01, 0.0, 0.01, 0.05, 0.1, 0.2, 0.3,
		0.5, 0.75, 1.0, 1.5, 2.0, 3.0, 5.0, 10.0, 20.0, 50.0, 100.0, 500.0, 1000.0,
	}
	bestDist := math.Inf(1)
	foundBracket := false
	bestLo, bestHi := 0.0, 0.0
	bestFLo, bestFHi := 0.0, 0.0

	prevX := grid[0]
	prevY := f(prevX)
	for i := 1; i < len(grid); i++ {
		curX := grid[i]
		curY := f(curX)
		if !math.IsNaN(curY) && !math.IsInf(curY, 0) && math.Abs(curY) <= tolF {
			return curX, true
		}
		if !math.IsNaN(prevY) && !math.IsInf(prevY, 0) && !math.IsNaN(curY) && !math.IsInf(curY, 0) {
			if (prevY < 0 && curY > 0) || (prevY > 0 && curY < 0) {
				mid := 0.5 * (prevX + curX)
				dist := math.Abs(mid - guess)
				if dist < bestDist {
					bestDist = dist
					foundBracket = true
					bestLo, bestHi = prevX, curX
					bestFLo, bestFHi = prevY, curY
				}
			}
		}
		prevX, prevY = curX, curY
	}
	if !foundBracket {
		return 0, false
	}

	lo, hi := bestLo, bestHi
	fLo, _ := bestFLo, bestFHi
	for iter := 0; iter < 100; iter++ {
		mid := 0.5 * (lo + hi)
		fMid := f(mid)
		if math.IsNaN(fMid) || math.IsInf(fMid, 0) {
			return 0, false
		}
		if math.Abs(fMid) <= tolF || (hi-lo) <= 1e-13*math.Max(1.0, math.Abs(mid)) {
			if math.Abs(fMid) <= looseF {
				return mid, true
			}
			return 0, false
		}
		if (fLo < 0 && fMid < 0) || (fLo > 0 && fMid > 0) {
			lo = mid
			fLo = fMid
		} else {
			hi = mid
		}
	}
	mid := 0.5 * (lo + hi)
	if math.Abs(f(mid)) <= looseF {
		return mid, true
	}
	return 0, false
}

func fnRATE(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 3, 6) {
		return fail(ErrValue)
	}
	nper, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	pmt, failure := numberArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	pv, failure := numberArg(e, sheet, args[2])
	if failure != nil {
		return scalar(*failure)
	}
	fv, failure := optionalNumberArg(e, sheet, args, 3, 0)
	if failure != nil {
		return scalar(*failure)
	}
	typF, failure := optionalNumberArg(e, sheet, args, 4, 0)
	if failure != nil {
		return scalar(*failure)
	}
	guess, failure := optionalNumberArg(e, sheet, args, 5, 0.1)
	if failure != nil {
		return scalar(*failure)
	}
	if nper <= 0 {
		return fail(ErrNum)
	}
	typ := 0.0
	if typF != 0 {
		typ = 1.0
	}
	scale := math.Abs(pv) + math.Abs(fv) + math.Abs(pmt)*nper

	f := func(r float64) float64 {
		if math.Abs(r) < 1e-12 {
			return pv + pmt*nper + fv
		}
		t := math.Pow(1.0+r, nper)
		return pv*t + pmt*(1.0+r*typ)*(t-1.0)/r + fv
	}
	df := func(r float64) float64 {
		if math.Abs(r) < 1e-12 {
			return pv*nper + pmt*nper*(nper-1.0+2.0*typ)/2.0
		}
		t := math.Pow(1.0+r, nper)
		dt := nper * math.Pow(1.0+r, nper-1.0)
		ann := (pmt*typ*(t-1.0)+pmt*(1.0+r*typ)*dt)/r - pmt*(1.0+r*typ)*(t-1.0)/(r*r)
		return pv*dt + ann
	}

	r, ok := solveRoot1D(guess, scale, f, df)
	if !ok {
		return fail(ErrNum)
	}
	if math.Abs(r) < 1e-13 && math.Abs(pv+pmt*nper+fv) <= 1e-11*math.Max(1.0, scale) {
		r = 0
	}
	return scalar(numberResult(normalizeZero(r)))
}

// ------------------------------------------------ Cash Flows

func fnNPV(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, -1) {
		return fail(ErrValue)
	}
	rate, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	if rate == -1.0 {
		return fail(ErrDiv0)
	}
	vals, failure := collectNumbers(e, sheet, args[1:])
	if failure != nil {
		return scalar(*failure)
	}
	sum := 0.0
	for i, cf := range vals {
		sum += cf / math.Pow(1.0+rate, float64(i+1))
	}
	return scalar(numberResult(normalizeZero(sum)))
}

// collectCashFlowDates reads paired (values, dates) ranges for XNPV and XIRR.
func collectCashFlowDates(e *Evaluator, sheet int, valNode, dateNode node) ([]float64, []float64, *Value) {
	opV := e.eval(sheet, valNode)
	opD := e.eval(sheet, dateNode)
	if opV.lambda != nil || opD.lambda != nil {
		ev := Error(ErrValue)
		return nil, nil, &ev
	}
	if !opV.isRange && opV.arr == nil && opV.value.Kind == KindError {
		return nil, nil, &opV.value
	}
	if !opD.isRange && opD.arr == nil && opD.value.Kind == KindError {
		return nil, nil, &opD.value
	}
	rowsV, colsV := 1, 1
	if opV.isRange {
		rowsV, colsV = opV.rng.rows(), opV.rng.cols()
	} else if opV.arr != nil {
		rowsV, colsV = opV.arr.rows, opV.arr.cols
	}
	rowsD, colsD := 1, 1
	if opD.isRange {
		rowsD, colsD = opD.rng.rows(), opD.rng.cols()
	} else if opD.arr != nil {
		rowsD, colsD = opD.arr.rows, opD.arr.cols
	}
	lenV := rowsV * colsV
	lenD := rowsD * colsD
	if lenV != lenD || lenV == 0 {
		ev := Error(ErrNum)
		return nil, nil, &ev
	}

	vals := make([]float64, 0, lenV)
	dates := make([]float64, 0, lenV)
	for i := 0; i < lenV; i++ {
		var vv, dv Value
		if opV.isRange {
			vv = opV.rng.at(e, i/colsV, i%colsV)
		} else if opV.arr != nil {
			vv = opV.arr.cells[i]
		} else {
			vv = opV.value
		}
		if opD.isRange {
			dv = opD.rng.at(e, i/colsD, i%colsD)
		} else if opD.arr != nil {
			dv = opD.arr.cells[i]
		} else {
			dv = opD.value
		}
		if vv.Kind == KindError {
			return nil, nil, &vv
		}
		if dv.Kind == KindError {
			return nil, nil, &dv
		}
		var cf float64
		switch vv.Kind {
		case KindNumber:
			cf = vv.Num
		case KindEmpty:
			cf = 0
		default:
			ev := Error(ErrValue)
			return nil, nil, &ev
		}
		var ds float64
		switch dv.Kind {
		case KindNumber:
			ds = math.Trunc(dv.Num)
		case KindText:
			parsed, ok := parseDateTimeText(dv.Text, e.date1904)
			if !ok {
				ev := Error(ErrValue)
				return nil, nil, &ev
			}
			ds = math.Trunc(parsed)
		default:
			ev := Error(ErrValue)
			return nil, nil, &ev
		}
		if ds < 0 {
			ev := Error(ErrNum)
			return nil, nil, &ev
		}
		vals = append(vals, cf)
		dates = append(dates, ds)
	}
	d0 := dates[0]
	for _, d := range dates {
		if d < d0 {
			ev := Error(ErrNum)
			return nil, nil, &ev
		}
	}
	return vals, dates, nil
}

func fnXNPV(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 3, 3) {
		return fail(ErrValue)
	}
	rate, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	if rate <= -1.0 {
		return fail(ErrNum)
	}
	vals, dates, failure := collectCashFlowDates(e, sheet, args[1], args[2])
	if failure != nil {
		return scalar(*failure)
	}
	d0 := dates[0]
	sum := 0.0
	for i := range vals {
		sum += vals[i] / math.Pow(1.0+rate, (dates[i]-d0)/365.0)
	}
	return scalar(numberResult(normalizeZero(sum)))
}

func hasSignChange(vals []float64) bool {
	hasPos := false
	hasNeg := false
	for _, v := range vals {
		if v > 0 {
			hasPos = true
		} else if v < 0 {
			hasNeg = true
		}
	}
	return hasPos && hasNeg
}

func fnIRR(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 2) {
		return fail(ErrValue)
	}
	vals, failure := collectNumbers(e, sheet, args[:1])
	if failure != nil {
		return scalar(*failure)
	}
	guess, failure := optionalNumberArg(e, sheet, args, 1, 0.1)
	if failure != nil {
		return scalar(*failure)
	}
	if len(vals) < 2 || !hasSignChange(vals) {
		return fail(ErrNum)
	}
	scale := 0.0
	for _, v := range vals {
		scale += math.Abs(v)
	}
	f := func(r float64) float64 {
		sum := 0.0
		base := 1.0 + r
		for i, cf := range vals {
			sum += cf / math.Pow(base, float64(i))
		}
		return sum
	}
	df := func(r float64) float64 {
		sum := 0.0
		base := 1.0 + r
		for i := 1; i < len(vals); i++ {
			sum -= float64(i) * vals[i] / math.Pow(base, float64(i+1))
		}
		return sum
	}
	r, ok := solveRoot1D(guess, scale, f, df)
	if !ok {
		return fail(ErrNum)
	}
	return scalar(numberResult(normalizeZero(r)))
}

func fnXIRR(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 3) {
		return fail(ErrValue)
	}
	vals, dates, failure := collectCashFlowDates(e, sheet, args[0], args[1])
	if failure != nil {
		return scalar(*failure)
	}
	guess, failure := optionalNumberArg(e, sheet, args, 2, 0.1)
	if failure != nil {
		return scalar(*failure)
	}
	if len(vals) < 2 || !hasSignChange(vals) {
		return fail(ErrNum)
	}
	d0 := dates[0]
	years := make([]float64, len(dates))
	scale := 0.0
	for i := range dates {
		years[i] = (dates[i] - d0) / 365.0
		scale += math.Abs(vals[i])
	}
	f := func(r float64) float64 {
		sum := 0.0
		base := 1.0 + r
		for i, cf := range vals {
			sum += cf / math.Pow(base, years[i])
		}
		return sum
	}
	df := func(r float64) float64 {
		sum := 0.0
		base := 1.0 + r
		for i, cf := range vals {
			if years[i] != 0 {
				sum -= years[i] * cf / math.Pow(base, years[i]+1.0)
			}
		}
		return sum
	}
	r, ok := solveRoot1D(guess, scale, f, df)
	if !ok {
		return fail(ErrNum)
	}
	return scalar(numberResult(normalizeZero(r)))
}

func fnMIRR(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 3, 3) {
		return fail(ErrValue)
	}
	vals, failure := collectNumbers(e, sheet, args[:1])
	if failure != nil {
		return scalar(*failure)
	}
	financeRate, failure := numberArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	reinvestRate, failure := numberArg(e, sheet, args[2])
	if failure != nil {
		return scalar(*failure)
	}
	if len(vals) < 2 || !hasSignChange(vals) {
		return fail(ErrDiv0)
	}
	if financeRate == -1.0 || reinvestRate == -1.0 {
		return fail(ErrDiv0)
	}
	n := len(vals)
	npvPos := 0.0
	npvNeg := 0.0
	for i, cf := range vals {
		if cf > 0 {
			npvPos += cf / math.Pow(1.0+reinvestRate, float64(i+1))
		} else if cf < 0 {
			npvNeg += cf / math.Pow(1.0+financeRate, float64(i+1))
		}
	}
	denom := npvNeg * (1.0 + financeRate)
	if denom == 0 {
		return fail(ErrDiv0)
	}
	ratio := (-npvPos * math.Pow(1.0+reinvestRate, float64(n))) / denom
	if ratio < 0 || math.IsNaN(ratio) || math.IsInf(ratio, 0) {
		return fail(ErrNum)
	}
	return scalar(numberResult(normalizeZero(math.Pow(ratio, 1.0/float64(n-1)) - 1.0)))
}

// ------------------------------------------------ Depreciation

func fnSLN(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 3, 3) {
		return fail(ErrValue)
	}
	cost, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	salvage, failure := numberArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	life, failure := numberArg(e, sheet, args[2])
	if failure != nil {
		return scalar(*failure)
	}
	if life == 0 {
		return fail(ErrDiv0)
	}
	return scalar(numberResult(normalizeZero((cost - salvage) / life)))
}

func fnDB(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 4, 5) {
		return fail(ErrValue)
	}
	cost, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	salvage, failure := numberArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	life, failure := numberArg(e, sheet, args[2])
	if failure != nil {
		return scalar(*failure)
	}
	period, failure := numberArg(e, sheet, args[3])
	if failure != nil {
		return scalar(*failure)
	}
	monthF, failure := optionalNumberArg(e, sheet, args, 4, 12)
	if failure != nil {
		return scalar(*failure)
	}
	month := math.Trunc(monthF)
	if cost < 0 || salvage < 0 || life <= 0 || period < 1 || month < 1 || month > 12 {
		return fail(ErrNum)
	}
	maxPeriod := life
	if month < 12 {
		maxPeriod = life + 1.0
	}
	if period > maxPeriod {
		return fail(ErrNum)
	}
	if cost == 0 {
		return scalar(Number(0))
	}
	rate := roundTo(1.0-math.Pow(salvage/cost, 1.0/life), 3, roundHalf)
	p := int(math.Trunc(period))
	total := 0.0
	dep := 0.0
	for i := 1; i <= p; i++ {
		if i == 1 {
			dep = cost * rate * month / 12.0
		} else if float64(i) > life {
			dep = (cost - total) * rate * (12.0 - month) / 12.0
		} else {
			dep = (cost - total) * rate
		}
		total += dep
	}
	return scalar(numberResult(normalizeZero(dep)))
}

func fnDDB(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 4, 5) {
		return fail(ErrValue)
	}
	cost, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	salvage, failure := numberArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	life, failure := numberArg(e, sheet, args[2])
	if failure != nil {
		return scalar(*failure)
	}
	period, failure := numberArg(e, sheet, args[3])
	if failure != nil {
		return scalar(*failure)
	}
	factor, failure := optionalNumberArg(e, sheet, args, 4, 2)
	if failure != nil {
		return scalar(*failure)
	}
	if cost < 0 || salvage < 0 || life <= 0 || period <= 0 || factor <= 0 || period > life {
		return fail(ErrNum)
	}
	if cost <= salvage {
		return scalar(Number(0))
	}
	rate := factor / life
	if rate >= 1.0 {
		if period <= 1.0 {
			return scalar(numberResult(normalizeZero(cost - salvage)))
		}
		return scalar(Number(0))
	}
	var oldVal, newVal float64
	if period < 1.0 {
		oldVal = cost
		newVal = cost * math.Pow(1.0-rate, period)
	} else {
		oldVal = cost * math.Pow(1.0-rate, period-1.0)
		newVal = cost * math.Pow(1.0-rate, period)
	}
	if oldVal < salvage {
		oldVal = salvage
	}
	if newVal < salvage {
		newVal = salvage
	}
	dep := oldVal - newVal
	if dep < 0 {
		dep = 0
	}
	return scalar(numberResult(normalizeZero(dep)))
}

// ------------------------------------------------ Interest Rate Conversions

func fnEffect(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 2) {
		return fail(ErrValue)
	}
	nominal, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	npery, failure := numberArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	if nominal <= 0 || npery < 1 {
		return fail(ErrNum)
	}
	n := math.Trunc(npery)
	return scalar(numberResult(normalizeZero(math.Pow(1.0+nominal/n, n) - 1.0)))
}

func fnNominal(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 2) {
		return fail(ErrValue)
	}
	effect, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	npery, failure := numberArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	if effect <= 0 || npery < 1 {
		return fail(ErrNum)
	}
	n := math.Trunc(npery)
	return scalar(numberResult(normalizeZero(n * (math.Pow(1.0+effect, 1.0/n) - 1.0))))
}
