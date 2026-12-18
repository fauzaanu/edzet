package spreadsheets

import (
	"context"
	"fmt"
	"math"
	"slices"
)

const (
	statsMaxRows      = 1024
	statsMaxFrequency = 1_000_000_000
)

type statsGroup struct {
	labels    []string
	indices   []int
	frequency int
}

// Validate projected work before creating per-pair data. The selected cell
// cap limits the worst case to 750,000 pair visits, even for 16 fields.
func analyzeStats(ctx context.Context, spec AnalysisSpec, data *analysisData) ([]AnalysisRow, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	n := len(spec.Values)
	if n < 1 || n > 16 || len(spec.Groups) > 4 || data.rows < 0 || data.rows > MaxChartCells/n {
		return nil, fmt.Errorf("select at most 16 numeric fields, four group fields and 100,000 cells")
	}
	perGroup := 12 * n
	switch spec.Method {
	case "summary":
		if !(spec.Quantile >= 0 && spec.Quantile <= 1) {
			return nil, fmt.Errorf("percentile probability must be between 0 and 1")
		}
		if spec.Weight != "" {
			perGroup += 2 * n
		}
	case "correlation":
		if n < 2 || spec.Weight != "" {
			return nil, fmt.Errorf("correlations require at least two numeric fields and no weight")
		}
		perGroup = 4 * n * (n - 1) / 2
	default:
		return nil, fmt.Errorf("unknown statistical method")
	}
	for _, col := range slices.Concat(spec.Groups, spec.Values, []string{spec.Weight}) {
		if col != "" && len(data.fields[col]) != data.rows {
			return nil, fmt.Errorf("analysis field %s does not span the source", col)
		}
	}
	groups := []statsGroup{}
	byLabel := map[[4]string]int{}
	var weights []int
	if spec.Weight != "" {
		weights = make([]int, data.rows)
	}
	for i := 0; i < data.rows; i++ {
		if i%256 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		var key [4]string
		for j, col := range spec.Groups {
			key[j] = analysisLabel(data.fields[col][i])
		}
		index, ok := byLabel[key]
		if !ok {
			if (len(groups)+1)*perGroup > statsMaxRows {
				return nil, fmt.Errorf("analysis exceeds %d output rows, select fewer groups or values", statsMaxRows)
			}
			index = len(groups)
			byLabel[key] = index
			groups = append(groups, statsGroup{labels: slices.Clone(key[:len(spec.Groups)])})
		}
		g := &groups[index]
		g.indices = append(g.indices, i)
		if spec.Weight != "" {
			v := data.fields[spec.Weight][i]
			if v.Kind != KindNumber {
				weights[i] = -1
				continue
			}
			if !statsNumber(v) || v.Num < 0 || math.Trunc(v.Num) != v.Num {
				return nil, fmt.Errorf("%s%d: frequency weights must be finite nonnegative integers", spec.Weight, data.firstRow+i)
			}
			if v.Num > float64(statsMaxFrequency-g.frequency) {
				return nil, fmt.Errorf("%s%d: total frequency exceeds %d in this group", spec.Weight, data.firstRow+i, statsMaxFrequency)
			}
			weights[i] = int(v.Num)
			g.frequency += weights[i]
		}
	}
	out := make([]AnalysisRow, 0, len(groups)*perGroup)
	for _, g := range groups {
		for j, col := range spec.Values {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if spec.Method == "summary" {
				if err := statsSummary(ctx, &out, data, g, col, weights, spec.Quantile); err != nil {
					return nil, err
				}
			} else {
				for _, other := range spec.Values[j+1:] {
					if err := statsPair(ctx, &out, data, g, col, other); err != nil {
						return nil, err
					}
				}
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func statsNumber(v Value) bool {
	return v.Kind == KindNumber && !math.IsInf(v.Num, 0) && !math.IsNaN(v.Num)
}

// All metrics in a block share one immutable list of included source rows.
// Undefined estimates are absent, never represented as zero or nonfinite JSON.
type statsBlock struct {
	base AnalysisRow
	out  *[]AnalysisRow
}

func (b statsBlock) emit(metric string, estimate float64, status string) {
	r := b.base
	r.Metric = metric
	r.Status = status
	if status == "ok" {
		if math.IsInf(estimate, 0) || math.IsNaN(estimate) {
			r.Status = "overflow"
		} else {
			r.Estimate = &estimate
		}
	}
	*b.out = append(*b.out, r)
}

func (b statsBlock) scaled(metric string, x float64, exponent int) {
	value := math.Ldexp(x, exponent)
	if value == 0 && x != 0 {
		b.emit(metric, 0, "underflow")
		return
	}
	b.emit(metric, value, "ok")
}

// Neumaier's compensated sum preserves low-order residuals of opposite signs.
type statsSum struct{ sum, correction float64 }

func (a *statsSum) add(v float64) {
	next := a.sum + v
	if math.Abs(a.sum) >= math.Abs(v) {
		a.correction += (a.sum - next) + v
	} else {
		a.correction += (v - next) + a.sum
	}
	a.sum = next
}

func (a statsSum) total() float64 { return a.sum + a.correction }

type statsObservation struct {
	value  float64
	weight int
}

func statsSort(obs []statsObservation) {
	slices.SortFunc(obs, func(a, b statsObservation) int {
		if a.value < b.value {
			return -1
		}
		if a.value > b.value {
			return 1
		}
		return 0
	})
}

// Type 7 on conceptual replicated data. Locate both order statistics in a
// single pass without allocating any expanded observations.
func statsQuantile(obs []statsObservation, total int, p float64) float64 {
	position := float64(total-1) * p
	lo, hi := int(math.Floor(position)), int(math.Ceil(position))
	at := 0
	var left float64
	for _, o := range obs {
		end := at + o.weight
		if at <= lo && lo < end {
			left = o.value
		}
		if hi < end {
			if left == o.value {
				return left
			}
			f := position - float64(lo)
			if math.Signbit(left) == math.Signbit(o.value) {
				return left + (o.value-left)*f
			}
			return (1-f)*left + f*o.value
		}
		at = end
	}
	return obs[len(obs)-1].value
}

func statsSummary(ctx context.Context, out *[]AnalysisRow, d *analysisData, g statsGroup, col string, weights []int, q float64) error {
	obs := make([]statsObservation, 0, len(g.indices))
	rows := make([]int, 0, len(g.indices))
	total, missing, zero := 0, 0, 0
	for j, i := range g.indices {
		if j%512 == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		v := d.fields[col][i]
		weight := 1
		if weights != nil {
			weight = weights[i]
		}
		if !statsNumber(v) || weight < 0 {
			missing++
			continue
		}
		if weight == 0 {
			zero++
			continue
		}
		obs = append(obs, statsObservation{v.Num, weight})
		total += weight
		rows = append(rows, d.firstRow+i)
	}
	b := statsBlock{AnalysisRow{Group: g.labels, Field: col, Count: len(rows), Missing: missing, sourceRows: rows}, out}
	b.emit("count", float64(len(rows)), "ok")
	b.emit("missing", float64(missing), "ok")
	if weights != nil {
		b.emit("frequency", float64(total), "ok")
		b.emit("zeroWeight", float64(zero), "ok")
	}
	if total == 0 {
		for _, metric := range []string{"sum", "mean", "min", "max", "varianceSample", "variancePopulation", "median", "mad", "iqr", "percentile"} {
			b.emit(metric, 0, "insufficient")
		}
		return nil
	}
	statsSort(obs)
	if err := ctx.Err(); err != nil {
		return err
	}
	low, high := obs[0].value, obs[len(obs)-1].value
	_, exp := math.Frexp(max(math.Abs(low), math.Abs(high)))
	// Exact power-of-two rescaling avoids overflowing the difference between
	// extreme opposite signs. Center relative to an observed value so a large
	// offset cannot erase a small sample variance.
	origin := math.Ldexp(low, -exp)
	var sum, deltas statsSum
	for _, o := range obs {
		v := math.Ldexp(o.value, -exp)
		sum.add(v * float64(o.weight))
		deltas.add((v - origin) * float64(o.weight))
	}
	meanDelta := deltas.total() / float64(total)
	var squares statsSum
	for _, o := range obs {
		delta := (math.Ldexp(o.value, -exp) - origin) - meanDelta
		squares.add(delta * delta * float64(o.weight))
	}
	b.scaled("sum", sum.total(), exp)
	b.scaled("mean", sum.total()/float64(total), exp)
	b.emit("min", low, "ok")
	b.emit("max", high, "ok")
	if total > 1 {
		b.scaled("varianceSample", squares.total()/float64(total-1), 2*exp)
	} else {
		b.emit("varianceSample", 0, "insufficient")
	}
	b.scaled("variancePopulation", squares.total()/float64(total), 2*exp)
	median := statsQuantile(obs, total, .5)
	iqr := statsQuantile(obs, total, .75) - statsQuantile(obs, total, .25)
	percentile := statsQuantile(obs, total, q)
	// Do not normalize deviations by the largest outlier. A very large
	// extreme must not erase the spread of a much smaller majority.
	for i, o := range obs {
		obs[i].value = math.Abs(o.value - median)
	}
	statsSort(obs)
	if err := ctx.Err(); err != nil {
		return err
	}
	b.emit("median", median, "ok")
	b.emit("mad", statsQuantile(obs, total, .5)*1.4826, "ok")
	b.emit("iqr", iqr, "ok")
	b.emit("percentile", percentile, "ok")
	return nil
}
