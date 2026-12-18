package spreadsheets

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"

	"edzet/internal/spreadsheets/distributionstats"
)

const (
	statsMaxRows      = 1024
	statsMaxFrequency = 1_000_000_000
)

type statsGroup struct {
	labels  []string
	indices []int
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
	opts := distributionstats.Options{Fields: spec.Values, Frequency: spec.Weight != ""}
	perGroup := 12 * n
	switch spec.Method {
	case "summary":
		opts.Probabilities = []float64{spec.Quantile}
		if !(spec.Quantile >= 0 && spec.Quantile <= 1) {
			return nil, fmt.Errorf("percentile probability must be between 0 and 1")
		}
		if spec.Weight != "" {
			perGroup += 2 * n
		}
	case "correlation":
		if n < 2 {
			return nil, fmt.Errorf("correlations require at least two numeric fields")
		}
		opts.Pairs = true
		perGroup = 4 * n * (n - 1) / 2
	case "crosstab":
		if n != 2 {
			return nil, fmt.Errorf("crosstab requires two category fields")
		}
		opts.Fields, opts.CrossTab = nil, true
		perGroup = 1 // At least the grand total. Check sparse cells and margins below.
	default:
		return nil, fmt.Errorf("unknown statistical method")
	}
	for _, col := range slices.Concat(spec.Groups, spec.Values, []string{spec.Weight}) {
		if col != "" && len(data.fields[col]) != data.rows {
			return nil, fmt.Errorf("analysis field %s does not span the source", col)
		}
	}
	type bucket struct {
		key       string
		labels    []string
		frequency int
	}
	groups := make([]*bucket, 0)
	byLabel := map[[4]string]*bucket{}
	rows := make([]distributionstats.Row, data.rows)
	values := make([]*float64, data.rows*len(opts.Fields))
	for i := range rows {
		if i%256 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		var key [4]string
		for j, col := range spec.Groups {
			key[j] = analysisLabel(data.fields[col][i])
		}
		g := byLabel[key]
		if g == nil {
			if (len(groups)+1)*perGroup > statsMaxRows {
				return nil, statsLimitError()
			}
			// Opaque IDs keep arbitrary typed tuples collision-free. Analyze
			// returns the groups in this same first-encounter order.
			g = &bucket{key: strconv.Itoa(len(groups)), labels: slices.Clone(key[:len(spec.Groups)])}
			byLabel[key] = g
			groups = append(groups, g)
		}
		r := &rows[i]
		r.ID, r.Group = data.firstRow+i, g.key
		if opts.CrossTab {
			r.RowKey = statsCategory(data.fields[spec.Values[0]][i])
			r.ColumnKey = statsCategory(data.fields[spec.Values[1]][i])
		} else {
			r.Values = values[i*n : (i+1)*n]
			for j, col := range spec.Values {
				v := &data.fields[col][i]
				if statsNumber(*v) {
					r.Values[j] = &v.Num
				}
			}
		}
		if opts.Frequency {
			v := &data.fields[spec.Weight][i]
			if v.Kind != KindNumber {
				continue
			}
			if !statsNumber(*v) || v.Num < 0 || math.Trunc(v.Num) != v.Num {
				return nil, fmt.Errorf("%s%d: frequency weights must be finite nonnegative integers", spec.Weight, r.ID)
			}
			if v.Num > float64(statsMaxFrequency-g.frequency) {
				return nil, fmt.Errorf("%s%d: total frequency exceeds %d in this group", spec.Weight, r.ID, statsMaxFrequency)
			}
			r.Weight = &v.Num
			g.frequency += int(v.Num)
		}
	}
	report, err := distributionstats.Analyze(ctx, rows, opts)
	if err != nil {
		return nil, err
	}
	out := make([]AnalysisRow, 0, len(groups)*perGroup)
	for i, group := range report.Groups {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		labels := groups[i].labels
		switch spec.Method {
		case "summary":
			for _, s := range group.Summaries {
				b := statsPopulation(&out, labels, s.Field, s.Population)
				b.emit("count", float64(b.base.Count), "ok")
				b.emit("missing", float64(b.base.Missing), "ok")
				if opts.Frequency {
					b.emit("frequency", float64(s.Frequency), "ok")
					b.emit("zeroWeight", float64(len(s.ZeroWeight)), "ok")
				}
				b.estimate("sum", s.Sum)
				b.estimate("mean", s.Mean)
				b.estimate("min", s.Min)
				b.estimate("max", s.Max)
				b.estimate("varianceSample", s.VarianceSample)
				b.estimate("variancePopulation", s.VariancePopulation)
				b.estimate("median", s.Median)
				b.estimate("mad", s.MAD)
				b.estimate("iqr", s.IQR)
				b.estimate("percentile", s.Percentiles[0])
			}
		case "correlation":
			for _, p := range group.Pairs {
				b := statsPopulation(&out, labels, p.X, p.Population)
				b.base.Other = p.Y
				b.base.ConstantX, b.base.ConstantY = p.ConstantX, p.ConstantY
				b.estimate("covariance", p.CovarianceSample)
				b.estimate("pearson", p.Pearson)
				b.estimate("spearman", p.Spearman)
				b.estimate("kendall", p.Kendall)
			}
		case "crosstab":
			if err := statsTable(ctx, &out, spec.Values, labels, group.Table, rows, data.firstRow); err != nil {
				return nil, err
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func statsLimitError() error {
	return fmt.Errorf("analysis exceeds %d output rows, select fewer groups or values", statsMaxRows)
}

func statsPopulation(out *[]AnalysisRow, labels []string, field string, p distributionstats.Population) statsBlock {
	return statsBlock{AnalysisRow{Group: labels, Field: field, Count: len(p.Included), Frequency: p.Frequency, Missing: len(p.Missing), sourceRows: p.Included}, out}
}

func (b statsBlock) estimate(metric string, e distributionstats.Estimate) {
	r := b.base
	r.Metric, r.Status, r.Estimate = metric, e.Status, e.Value
	*b.out = append(*b.out, r)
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
