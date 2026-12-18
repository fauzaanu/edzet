package spreadsheets

import (
	"context"
	"fmt"
	"math"
	"slices"
)

// RegressionDiagnostic retains one included observation. It is held off the
// summary response and paged alongside the physical worksheet row IDs.
type RegressionDiagnostic struct {
	MeanLower95       *float64 `json:"meanLower95,omitempty"`
	MeanUpper95       *float64 `json:"meanUpper95,omitempty"`
	PredictionLower95 *float64 `json:"predictionLower95,omitempty"`
	PredictionUpper95 *float64 `json:"predictionUpper95,omitempty"`
	ScaleLocation     *float64 `json:"scaleLocation,omitempty"`
	QQNormal          *float64 `json:"qqNormal,omitempty"`
	Row               int      `json:"row"`
	Fitted            *float64 `json:"fitted,omitempty"`
	Residual          *float64 `json:"residual,omitempty"`
	Leverage          *float64 `json:"leverage,omitempty"`
	Standardized      *float64 `json:"standardized,omitempty"`
	CookDistance      *float64 `json:"cookDistance,omitempty"`
	Status            string   `json:"status"`
}

// Allocate these values in a single block per fit to avoid a heap allocation
// for every nullable number. Pages are detached from this backing block.
type regressionNumbers struct {
	fitted, residual, leverage, standardized, cook float64
}

// RegressionPage follows the same included-row offsets as Drill. Returned
// estimates are detached so edits by a caller cannot alter another page.
func (r AnalysisRow) RegressionPage(offset int) ([]RegressionDiagnostic, error) {
	if len(r.diagnostics) == 0 {
		return nil, nil
	}
	if offset < 0 || offset > len(r.diagnostics) {
		return nil, fmt.Errorf("source offset outside the regression")
	}
	page := slices.Clone(r.diagnostics[offset:min(len(r.diagnostics), offset+200)])
	for i := range page {
		d := &page[i]
		for _, v := range []**float64{&d.Fitted, &d.Residual, &d.Leverage, &d.Standardized, &d.CookDistance, &d.MeanLower95, &d.MeanUpper95, &d.PredictionLower95, &d.PredictionUpper95, &d.ScaleLocation, &d.QQNormal} {
			if *v != nil {
				value := **v
				*v = &value
			}
		}
	}
	return page, nil
}

var regressionMetrics = [...]string{
	"intercept", "interceptSE", "interceptT", "interceptP", "interceptLogP", "interceptLower95", "interceptUpper95",
	"slope", "slopeSE", "slopeT", "slopeP", "slopeLogP", "slopeLower95", "slopeUpper95",
	"residualDF", "residualSE", "rSquared", "adjustedRSquared", "fStatistic", "fP",
}

func analyzeRegression(ctx context.Context, s AnalysisSpec, d *analysisData) ([]AnalysisRow, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(s.Values) != 2 || s.Values[0] == s.Values[1] || len(s.Groups) > 4 || s.Weight != "" || d.rows < 0 || d.rows > MaxChartCells/2 {
		return nil, fmt.Errorf("simple regression requires a distinct predictor and outcome, up to four grouping fields and no weights")
	}
	for _, col := range slices.Concat(s.Groups, s.Values) {
		if len(d.fields[col]) != d.rows {
			return nil, fmt.Errorf("regression field %s does not span the source", col)
		}
	}
	var groups []statsGroup
	keys := map[[4]string]int{}
	for i := 0; i < d.rows; i++ {
		if i%256 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		var key [4]string
		for j, col := range s.Groups {
			key[j] = analysisLabel(d.fields[col][i])
		}
		index, ok := keys[key]
		if !ok {
			if (len(groups)+1)*len(regressionMetrics) > statsMaxRows {
				return nil, fmt.Errorf("select at most %d regression groups", statsMaxRows/len(regressionMetrics))
			}
			index = len(groups)
			keys[key] = index
			groups = append(groups, statsGroup{labels: slices.Clone(key[:len(s.Groups)])})
		}
		groups[index].indices = append(groups[index].indices, i)
	}
	results := make([]AnalysisRow, 0, len(groups)*len(regressionMetrics))
	for _, g := range groups {
		if err := fitRegression(ctx, d, g, s.Values[0], s.Values[1], &results); err != nil {
			return nil, err
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return results, nil
}

// Scale by an exact power of two, then center relative to a real observation.
// Preserve the offset separately for fitting large-abscissa data.
func centerRegression(values []float64) (exp int, origin, offset, norm float64) {
	var largest float64
	for _, v := range values {
		largest = max(largest, math.Abs(v))
	}
	_, exp = math.Frexp(largest)
	origin = math.Ldexp(values[0], -exp)
	var delta, square statsSum
	for i, v := range values {
		values[i] = math.Ldexp(v, -exp) - origin
		delta.add(values[i])
	}
	offset = delta.total() / float64(len(values))
	for i := range values {
		values[i] -= offset
		square.add(values[i] * values[i])
	}
	return exp, origin, offset, math.Sqrt(square.total())
}

func fitRegression(ctx context.Context, d *analysisData, g statsGroup, predictor, outcome string, out *[]AnalysisRow) error {
	x, y := make([]float64, 0, len(g.indices)), make([]float64, 0, len(g.indices))
	ids := make([]int, 0, len(g.indices))
	for j, i := range g.indices {
		if j%512 == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		a, b := d.fields[predictor][i], d.fields[outcome][i]
		if statsNumber(a) && statsNumber(b) {
			x = append(x, a.Num)
			y = append(y, b.Num)
			ids = append(ids, d.firstRow+i)
		}
	}
	n := len(ids)
	diagnostics := make([]RegressionDiagnostic, n)
	b := statsBlock{AnalysisRow{Field: predictor, Other: outcome, Group: g.labels, Count: n, Missing: len(g.indices) - n, sourceRows: ids, diagnostics: diagnostics}, out}
	unavailable := func(status string) {
		for _, metric := range regressionMetrics {
			b.emit(metric, 0, status)
		}
		for i, row := range ids {
			diagnostics[i] = RegressionDiagnostic{Row: row, Status: status}
		}
	}
	if n < 2 {
		unavailable("insufficient")
		return nil
	}
	xe, x0, dx, xnorm := centerRegression(x)
	if xnorm == 0 {
		unavailable("rankDeficient")
		return nil
	}
	ye, y0, dy, ynorm := centerRegression(y)
	// For an intercept and one predictor the two orthonormal columns are
	// 1/sqrt(n) and centered X divided by its length. Project onto them
	// directly, without building or inverting the normal equations.
	var projection statsSum
	for i := range x {
		projection.add((x[i] / xnorm) * y[i])
	}
	slope := projection.total() / xnorm
	intercept := math.FMA(-slope, x0, y0) + math.FMA(-slope, dx, dy)
	var rss statsSum
	for i := range x {
		residual := math.FMA(-slope, x[i], y[i])
		rss.add(residual * residual)
	}
	df := n - 2
	var sigma, critical float64
	if df > 0 {
		sigma = math.Sqrt(rss.total() / float64(df))
	}
	inference := "ok"
	switch {
	case df == 0:
		inference = "insufficientDF"
	case ynorm == 0:
		inference = "constantOutcome"
	case math.Sqrt(rss.total()) <= 16*0x1p-52*ynorm:
		inference = "perfectFit"
	default:
		var err error
		critical, err = regressionCritical95(df)
		if err != nil {
			return err
		}
	}
	invN := 1 / float64(n)
	se0 := sigma * math.Hypot(math.Sqrt(invN), (x0+dx)/xnorm)
	se1 := sigma / xnorm
	coefficient := func(name string, value, se float64, exponent int) (float64, error) {
		b.scaled(name, value, exponent)
		if inference != "ok" {
			for _, suffix := range []string{"SE", "T", "P", "LogP", "Lower95", "Upper95"} {
				b.emit(name+suffix, 0, inference)
			}
			return 0, nil
		}
		t := value / se
		lp, err := regressionLogP(t, df)
		if err != nil {
			return 0, err
		}
		b.scaled(name+"SE", se, exponent)
		b.emit(name+"T", t, "ok")
		regressionP(b, name+"P", lp)
		b.emit(name+"LogP", lp, "ok")
		b.scaled(name+"Lower95", value-critical*se, exponent)
		b.scaled(name+"Upper95", value+critical*se, exponent)
		return lp, nil
	}
	if _, err := coefficient("intercept", intercept, se0, ye); err != nil {
		return err
	}
	logP, err := coefficient("slope", slope, se1, ye-xe)
	if err != nil {
		return err
	}
	b.emit("residualDF", float64(df), "ok")
	if df == 0 {
		b.emit("residualSE", 0, inference)
	} else {
		b.scaled("residualSE", sigma, ye)
	}
	if ynorm == 0 {
		b.emit("rSquared", 0, "constantOutcome")
		b.emit("adjustedRSquared", 0, "constantOutcome")
	} else {
		r := projection.total() / ynorm
		r2 := min(1, r*r)
		b.emit("rSquared", r2, "ok")
		if df == 0 {
			b.emit("adjustedRSquared", 0, inference)
		} else {
			b.emit("adjustedRSquared", 1-(1-r2)*(float64(n-1)/float64(df)), "ok")
		}
	}
	if inference == "ok" {
		t := slope / se1
		b.emit("fStatistic", t*t, "ok")
		regressionP(b, "fP", logP)
	} else {
		b.emit("fStatistic", 0, inference)
		b.emit("fP", 0, inference)
	}
	numbers := make([]regressionNumbers, n)
	for i, row := range ids {
		if i%256 == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		hat := min(1, invN+(x[i]/xnorm)*(x[i]/xnorm))
		res := math.FMA(-slope, x[i], y[i])
		fitted := math.Ldexp(y0+math.FMA(slope, x[i], dy), ye)
		residual := math.Ldexp(res, ye)
		v := &numbers[i]
		v.fitted, v.residual, v.leverage = fitted, residual, hat
		diag := RegressionDiagnostic{Row: row, Status: inference, Leverage: &v.leverage}
		if math.IsInf(fitted, 0) || math.IsInf(residual, 0) {
			diag.Status = "overflow"
		} else {
			diag.Fitted, diag.Residual = &v.fitted, &v.residual
			if inference == "ok" {
				if 1-hat <= 16*0x1p-52 {
					diag.Status = "leverageOne"
				} else {
					z := res / (sigma * math.Sqrt(1-hat))
					cook := z * z * hat / (2 * (1 - hat))
					v.standardized, v.cook = z, cook
					diag.Standardized, diag.CookDistance = &v.standardized, &v.cook
				}
			}
		}
		diagnostics[i] = diag
	}
	return nil
}

func regressionP(b statsBlock, name string, logP float64) {
	p := math.Exp(logP)
	if p == 0 {
		b.emit(name, 0, "underflow")
	} else {
		b.emit(name, p, "ok")
	}
}
