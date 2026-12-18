package spreadsheets

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode/utf8"
)

const pivotResultLimit = 1024

// Common validation has already resolved defaults and checked every source
// column against the selected range.
func validatePivot(s AnalysisSpec) error {
	if s.Sort != "source" && s.Sort != "ascending" && s.Sort != "descending" {
		return fmt.Errorf("pivot sort must be source, ascending or descending")
	}
	if s.ShowAs != "value" && s.ShowAs != "percent" && s.ShowAs != "running" {
		return fmt.Errorf("pivot showAs must be value, percent or running")
	}
	if s.Top < 0 || s.Top >= pivotResultLimit {
		return fmt.Errorf("pivot top must be 0 to %d", pivotResultLimit-1)
	}
	if len(s.Groups) == 0 && (s.Top != 0 || s.Sort != "source" || s.ShowAs == "running") {
		return fmt.Errorf("row groups are required for pivot top, sorting and running totals")
	}
	if len(s.Measures) == 0 || len(s.Measures) > 5 || len(s.Values) == 0 || len(s.Values) > 16 || len(s.Groups) > 4 || len(s.Columns) > 4 || len(s.Calculations) > 8 {
		return fmt.Errorf("invalid pivot field dimensions")
	}
	for i, m := range s.Measures {
		switch m {
		case "sum", "count":
		case "mean", "min", "max":
			if s.ShowAs != "value" {
				return fmt.Errorf("pivot percentages and running totals require sum or count")
			}
		default:
			return fmt.Errorf("choose pivot measures from sum, count, mean, min and max")
		}
		if slices.Contains(s.Measures[:i], m) {
			return fmt.Errorf("duplicate pivot measure %q", m)
		}
	}
	for _, key := range s.Columns {
		if slices.Contains(s.Groups, key) {
			return fmt.Errorf("pivot dimension %s cannot group both axes", key)
		}
	}
	for field, bin := range s.DateBins {
		if !slices.Contains(s.Groups, field) && !slices.Contains(s.Columns, field) {
			return fmt.Errorf("pivot date bins require a grouping field")
		}
		if bin != "year" && bin != "quarter" && bin != "month" {
			return fmt.Errorf("pivot date bins must be year, quarter or month")
		}
	}
	names := map[string]bool{}
	for _, field := range slices.Concat(s.Values, s.Groups, s.Columns) {
		names[strings.ToLower(field)] = true
	}
	for _, c := range s.Calculations {
		names[strings.ToLower(c.Left)] = true
		names[strings.ToLower(c.Right)] = true
	}
	for i, c := range s.Calculations {
		name := strings.ToLower(c.Name)
		if len(name) == 0 || len(c.Name) > 128 || !utf8.ValidString(c.Name) || strings.TrimSpace(c.Name) != c.Name || names[name] {
			return fmt.Errorf("pivot calculation %d needs a distinct name of 1 to 128 bytes without outer spaces", i+1)
		}
		names[name] = true
		if c.Op != "+" && c.Op != "-" && c.Op != "*" && c.Op != "/" {
			return fmt.Errorf("pivot calculation %d needs +, -, * or /", i+1)
		}
		for _, field := range []string{c.Left, c.Right} {
			if field == "" || ColumnName(ColumnIndex(field)) != field {
				return fmt.Errorf("pivot calculation %d needs source column letters", i+1)
			}
		}
	}
	return nil
}

type pivotPath [4]string
type pivotCell struct{ group, column pivotPath }

func (p pivotPath) prefix(n int) pivotPath { clear(p[n:]); return p }
func (p pivotPath) labels() []string {
	for i, v := range p {
		if v == "" {
			return p[:i]
		}
	}
	return p[:]
}

func pivotDimension(d *analysisData, fields []string, bins map[string]string, row int) (pivotPath, error) {
	var p pivotPath
	for i, f := range fields {
		v := d.fields[f][row]
		bin := bins[f]
		if bin != "" {
			if v.Kind != KindNumber || !(v.Num >= 2 && v.Num < 2958466) {
				return p, fmt.Errorf("%s%d: pivot %s bin needs a valid date from 1900 through 9999", f, d.firstRow+row, bin)
			}
			date := excelEpochDays.AddDate(0, 0, int(v.Num))
			switch bin {
			case "year":
				p[i] = date.Format("2006")
			case "quarter":
				p[i] = fmt.Sprintf("%04d-Q%d", date.Year(), (int(date.Month())-1)/3+1)
			case "month":
				p[i] = date.Format("2006-01")
			}
		} else {
			if v.Kind == KindNumber && (math.IsInf(v.Num, 0) || math.IsNaN(v.Num)) {
				return p, fmt.Errorf("%s%d: nonfinite pivot dimension", f, d.firstRow+row)
			}
			p[i] = analysisLabel(v)
		}
		if len(p[i]) > 256 || !utf8.ValidString(p[i]) {
			return p, fmt.Errorf("%s%d: pivot grouping label exceeds 256 UTF-8 bytes", f, d.firstRow+row)
		}
	}
	return p, nil
}

type pivotField struct {
	name, op    string
	left, right []Value
}

func (f pivotField) number(i int) (float64, string) {
	l := f.left[i]
	if l.Kind != KindNumber {
		return 0, "missingOperand"
	}
	if math.IsNaN(l.Num) || math.IsInf(l.Num, 0) {
		return 0, "nonFiniteOperand"
	}
	if f.op == "" {
		return l.Num, ""
	}
	r := f.right[i]
	if r.Kind != KindNumber {
		return 0, "missingOperand"
	}
	if math.IsNaN(r.Num) || math.IsInf(r.Num, 0) {
		return 0, "nonFiniteOperand"
	}
	x := l.Num
	switch f.op {
	case "+":
		x += r.Num
	case "-":
		x -= r.Num
	case "*":
		x *= r.Num
	case "/":
		if r.Num == 0 {
			return 0, "divisionByZero"
		}
		x /= r.Num
	}
	if math.IsInf(x, 0) || math.IsNaN(x) {
		return 0, "overflow"
	}
	if x == 0 && l.Num != 0 && r.Num != 0 && (f.op == "*" || f.op == "/") {
		return 0, "underflow"
	}
	return x, ""
}

// Use the same per-observation arithmetic as the aggregate. Exclusions are
// counted once per source row, irrespective of measures and subtotal levels.
func pivotCalculationExclusions(ctx context.Context, s AnalysisSpec, d *analysisData, p *AnalysisProfile) error {
	if p.Missing == nil {
		p.Missing = map[string]int{}
	}
	if p.Excluded == nil {
		p.Excluded = map[string]map[string]int{}
	}
	for _, c := range s.Calculations {
		f := pivotField{name: c.Name, op: c.Op, left: d.fields[c.Left], right: d.fields[c.Right]}
		if len(f.left) != d.rows || len(f.right) != d.rows {
			return fmt.Errorf("pivot calculation %q has incomplete input", c.Name)
		}
		for i := 0; i < d.rows; i++ {
			if i%256 == 0 && ctx.Err() != nil {
				return ctx.Err()
			}
			if _, reason := f.number(i); reason != "" {
				if p.Excluded[c.Name] == nil {
					p.Excluded[c.Name] = map[string]int{}
				}
				p.Excluded[c.Name][reason]++
				p.Missing[c.Name]++
			}
		}
	}
	return ctx.Err()
}

// Use exact binary rescaling near overflow. At most 100,000 observations
// contribute, so a normalized exponent of 1000 leaves room for their sum.
// A mean can remain finite even when its intermediate sum would overflow.
type pivotStat struct {
	min, max       float64
	scale          int
	total          statsSum
	count, missing int
	source         []int
}

func (a *pivotStat) add(v float64, ok bool, row int) {
	if !ok {
		a.missing++
		return
	}
	if a.count == 0 {
		a.min, a.max = v, v
	} else {
		a.min = min(a.min, v)
		a.max = max(a.max, v)
	}
	a.count++
	if row > 0 {
		a.source = append(a.source, row)
	}
	if v == 0 {
		return
	}
	if math.Abs(v) >= 0x1p1000 {
		_, exp := math.Frexp(v)
		a.rescale(exp - 1000)
	}
	a.total.add(math.Ldexp(v, -a.scale))
}

func (a *pivotStat) rescale(exp int) {
	if exp <= a.scale {
		return
	}
	a.total.sum = math.Ldexp(a.total.sum, a.scale-exp)
	a.total.correction = math.Ldexp(a.total.correction, a.scale-exp)
	a.scale = exp
}

// Running mode permits only additive measures.
func (a *pivotStat) merge(b *pivotStat) {
	a.source = append(a.source, b.source...)
	a.count += b.count
	a.missing += b.missing
	a.rescale(b.scale)
	a.total.add(math.Ldexp(b.total.sum, b.scale-a.scale))
	a.total.add(math.Ldexp(b.total.correction, b.scale-a.scale))
}

func (a *pivotStat) estimate(metric string) (float64, string) {
	if metric == "count" {
		return float64(a.count), "ok"
	}
	if a.count == 0 {
		return 0, "insufficient"
	}
	switch metric {
	case "min":
		return a.min, "ok"
	case "max":
		return a.max, "ok"
	case "mean":
		mean := math.Ldexp(a.total.total()/float64(a.count), a.scale)
		if mean == 0 && a.total.total() != 0 {
			return 0, "underflow"
		}
		return mean, "ok"
	}
	sum := math.Ldexp(a.total.total(), a.scale)
	if math.IsInf(sum, 0) {
		return 0, "overflow"
	}
	return sum, "ok"
}

// Each field and population owns one set of source references. All measures
// over it reuse that slice, including cumulative prefixes in running mode.
func analyzePivot(ctx context.Context, s AnalysisSpec, d *analysisData) ([]AnalysisRow, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := validatePivot(s); err != nil {
		return nil, err
	}
	if d == nil || d.rows < 1 || d.firstRow < 1 || d.rows > 100000/(len(s.Values)+len(s.Groups)+len(s.Columns)) {
		return nil, fmt.Errorf("pivot needs a nonempty source within 100000 cells")
	}
	for _, field := range slices.Concat(s.Groups, s.Columns, s.Values) {
		if len(d.fields[field]) != d.rows {
			return nil, fmt.Errorf("pivot field %s does not span the source", field)
		}
	}
	fields := make([]pivotField, 0, len(s.Values)+len(s.Calculations))
	for _, name := range s.Values {
		fields = append(fields, pivotField{name: name, left: d.fields[name]})
	}
	for _, c := range s.Calculations {
		if len(d.fields[c.Left]) != d.rows || len(d.fields[c.Right]) != d.rows {
			return nil, fmt.Errorf("pivot calculation %q has incomplete input", c.Name)
		}
		fields = append(fields, pivotField{name: c.Name, op: c.Op, left: d.fields[c.Left], right: d.fields[c.Right]})
	}
	limit := pivotResultLimit / (len(fields) * len(s.Measures))
	rows, order, err := rankPivotRows(ctx, s, d, fields[0], limit)
	if err != nil {
		return nil, err
	}
	cols := pivotOrder{}
	cells := map[pivotCell][]pivotStat{}
	keys := []pivotCell{}
	grand := make([]pivotStat, len(fields))
	for i := 0; i < d.rows; i++ {
		if i%128 == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		col, err := pivotDimension(d, s.Columns, s.DateBins, i)
		if err != nil {
			return nil, err
		}
		cols.record(col)
		group := rows[i].key
		rowDepth, colDepth := len(group.labels()), len(s.Columns)
		rowMin, colMin := rowDepth, colDepth
		if s.Totals {
			rowMin, colMin = 0, 0
		}
		var targets [25][]pivotStat
		n := 0
		for r := rowDepth; r >= rowMin; r-- {
			for c := colDepth; c >= colMin; c-- {
				k := pivotCell{group.prefix(r), col.prefix(c)}
				if cells[k] == nil {
					if len(keys) >= limit {
						return nil, pivotSizeError()
					}
					cells[k] = make([]pivotStat, len(fields))
					keys = append(keys, k)
				}
				targets[n] = cells[k]
				n++
			}
		}
		for j, f := range fields {
			v, reason := f.number(i)
			ok := reason == ""
			if s.ShowAs == "percent" {
				grand[j].add(v, ok, 0)
			}
			for _, target := range targets[:n] {
				target[j].add(v, ok, d.firstRow+i)
			}
		}
	}
	slices.SortFunc(keys, func(a, b pivotCell) int {
		if a.group != b.group {
			return order.compare(a.group, b.group)
		}
		return cols.compare(a.column, b.column)
	})
	out := make([]AnalysisRow, 0, len(keys)*len(fields)*len(s.Measures))
	running := map[pivotPath][]pivotStat{}
	for _, k := range keys {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		group, col := k.group.labels(), k.column.labels()
		stats := cells[k]
		if s.ShowAs == "running" && (len(group) == len(s.Groups) || len(group) > 0 && group[len(group)-1] == pivotOther) {
			if running[k.column] == nil {
				running[k.column] = make([]pivotStat, len(fields))
			}
			for j := range stats {
				running[k.column][j].merge(&stats[j])
			}
			stats = running[k.column]
		}
		for j, a := range stats {
			for _, m := range s.Measures {
				v, status := a.estimate(m)
				if s.ShowAs == "percent" && status == "ok" {
					denom, why := grand[j].estimate(m)
					switch {
					case why != "ok" || denom == 0:
						status = "undefined_total"
					default:
						v = v / denom * 100
					}
				}
				if math.IsInf(v, 0) || math.IsNaN(v) {
					status = "overflow"
				}
				row := AnalysisRow{Group: group, Column: col, Field: fields[j].name, Metric: m, Count: a.count, Missing: a.missing, Status: status, sourceRows: a.source[:len(a.source):len(a.source)]}
				if status == "ok" {
					row.Estimate = &v
				}
				out = append(out, row)
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
