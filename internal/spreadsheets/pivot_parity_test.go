package spreadsheets

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"testing"

	"edzet/internal/spreadsheets/pivotengine"
)

// Feed both reducers the same normalized recipe and evaluated worksheet cells.
func parityRun(t *testing.T, s AnalysisSpec, d analysisData) (pivotengine.Result, error) {
	t.Helper()
	spec := pivotengine.Spec{
		Groups: s.Groups, Columns: s.Columns, Values: s.Values, Measures: s.Measures,
		DateBins: s.DateBins, ShowAs: s.ShowAs, Sort: s.Sort, Top: s.Top, Totals: s.Totals,
	}
	for _, c := range s.Calculations {
		spec.Calculations = append(spec.Calculations, pivotengine.Calculation(c))
	}
	src := pivotengine.Source{FirstRow: d.firstRow, Rows: d.rows, Fields: map[string]pivotengine.Column{}}
	for key, values := range d.fields {
		src.Fields[key] = pivotengine.Column{Len: len(values), At: func(i int) pivotengine.Value {
			v := values[i]
			return pivotengine.Value{Kind: pivotengine.Kind(v.Kind), Num: v.Num, Text: v.Text, Bool: v.Bool}
		}}
	}
	return pivotengine.Run(t.Context(), spec, src)
}

func checkPivotParity(t *testing.T, s AnalysisSpec, d analysisData, reject bool) {
	t.Helper()
	var profile AnalysisProfile
	want, oldErr := runPivot(t.Context(), s, &d, &profile)
	got, err := parityRun(t, s, d)
	if (err != nil) != reject || (oldErr != nil) != reject || len(got.Rows) != len(want) {
		t.Fatalf("production: %d rows, %v; pivotengine: %d rows, %v", len(want), oldErr, len(got.Rows), err)
	}
	if reject {
		if len(want) != 0 {
			t.Fatal("partial results on rejection")
		}
		return
	}
	for _, c := range s.Calculations {
		if !maps.Equal(got.Excluded[c.Name], profile.Excluded[c.Name]) {
			t.Fatalf("%s exclusions: got %v, want %v", c.Name, got.Excluded[c.Name], profile.Excluded[c.Name])
		}
	}
	for i, w := range want {
		g := got.Rows[i]
		if !slices.Equal(g.Group, w.Group) || !slices.Equal(g.Column, w.Column) || g.Field != w.Field ||
			g.Metric != w.Metric || g.Status != w.Status || g.Count != w.Count || g.Missing != w.Missing ||
			(g.Estimate == nil) != (w.Estimate == nil) {
			t.Fatalf("row %d: got %+v, want %+v", i, g, w)
		}
		if g.Estimate != nil && *g.Estimate != *w.Estimate {
			t.Fatalf("row %d %s %s: got %g, want %g", i, g.Field, g.Metric, *g.Estimate, *w.Estimate)
		}
		for start := 0; start < w.Count; start += 200 {
			page, total, err := g.Drill(start)
			if err != nil || total != w.Count || !slices.Equal(page, w.sourceRows[start:min(start+200, w.Count)]) {
				t.Fatalf("row %d drill at %d: page %v total %d err %v", i, start, page, total, err)
			}
		}
		if !slices.Equal(g.SourceRows(), w.sourceRows) || len(g.SourceRows()) != w.Count {
			t.Fatalf("row %d sources: got %v, want %v", i, g.SourceRows(), w.sourceRows)
		}
	}
}

func TestPivotParitySparse(t *testing.T) {
	t.Parallel()
	d := analysisData{firstRow: 37, rows: 8, fields: map[string][]Value{
		"A": {Text("(Other)"), Bool(true), Text("(Other)"), Bool(true), {}, Text(""), Error("#N/A"), Bool(true)},
		"B": {Number(1), Text("1"), Text("1"), Bool(false), {}, Number(0), Number(math.Copysign(0, -1)), Text("1")},
		"C": {Number(2), Number(60), Number(61), Number(2958465.9), Number(45292), Number(45352), Number(45292), Number(60)},
		"D": {Text("y"), Text("x"), Text("x"), Text("y"), Text("x"), Text("y"), Text("z"), Text("x")},
		"E": {Number(5), Number(2), Number(5), Number(-5), Number(-10), {}, Error("#N/A"), Number(3)},
		"F": {Number(1), Number(2), Number(0), Number(1), Number(1), Text(""), Number(1), Number(3)},
	}}
	for _, sort := range []string{"source", "ascending", "descending"} {
		for _, top := range []int{0, 2, 7} {
			for _, mode := range []string{"value", "running", "percent"} {
				for _, totals := range []bool{false, true} {
					t.Run(fmt.Sprintf("%s/top%d/%s/totals%t", sort, top, mode, totals), func(t *testing.T) {
						s := pivotRecipe()
						s.Calculations = []AnalysisCalculation{{Name: "Ratio", Left: "E", Op: "/", Right: "F"}}
						s.Values = []string{"E", "F"}
						s.Sort, s.Top, s.ShowAs, s.Totals = sort, top, mode, totals
						if mode != "value" {
							s.Measures = []string{"sum", "count"}
						}
						checkPivotParity(t, s, d, false)
					})
				}
			}
		}
	}
}

func TestPivotParityOperands(t *testing.T) {
	t.Parallel()
	d := analysisData{firstRow: 91, rows: 9, fields: map[string][]Value{
		"A": {Number(2), Number(60), Number(61), Number(45351.5), Number(2958465), Number(2), Number(2), Number(61), Number(61)},
		"B": {Number(1), Number(math.NaN()), {}, Number(3), Number(math.MaxFloat64), Number(math.SmallestNonzeroFloat64), Number(2), Number(4), Number(5)},
		"C": {Number(0), Number(2), Number(3), Number(math.Inf(-1)), Number(.5), Number(2), Error("#N/A"), Text(""), Number(2)},
	}}
	s := AnalysisSpec{Groups: []string{"A"}, Values: []string{"B"}, Measures: []string{"sum", "count", "mean", "min", "max"}, Totals: true, Sort: "source", ShowAs: "value"}
	for _, op := range []string{"+", "-", "*", "/"} {
		s.Calculations = append(s.Calculations, AnalysisCalculation{Name: "Calc" + op, Left: "B", Op: op, Right: "C"})
	}
	for _, bin := range []string{"year", "quarter", "month"} {
		s.DateBins = map[string]string{"A": bin}
		checkPivotParity(t, s, d, false)
	}
	for _, bad := range []Value{Number(1.99), Number(2958466), Text("1900-01-01")} {
		d.fields["A"][0] = bad
		checkPivotParity(t, s, d, true)
	}
}

func TestPivotParityLimits(t *testing.T) {
	t.Parallel()
	s := AnalysisSpec{Groups: []string{"A"}, Values: []string{"B"}, Measures: []string{"sum", "count"}, Totals: true, Sort: "source", ShowAs: "value"}
	d := analysisData{firstRow: 12, rows: 512, fields: map[string][]Value{"A": make([]Value, 512), "B": make([]Value, 512)}}
	for i := range d.rows {
		d.fields["A"][i], d.fields["B"][i] = Number(float64(i)), Number(1)
	}
	checkPivotParity(t, s, d, true) // 512 groups plus grand total
	s.Top = 510
	checkPivotParity(t, s, d, false) // 510 plus Other and grand total
	s.Top = 1024
	checkPivotParity(t, s, d, true)
	s.Top = 0
	s.Totals = false
	d.fields["A"][0] = Text(strings.Repeat("a", 251))
	checkPivotParity(t, s, d, false)
	d.fields["A"][0] = Text(strings.Repeat("a", 252))
	checkPivotParity(t, s, d, true)
}

// These cases distinguish numerical safeguards from regressions in the shared
// contract. Keep the safer result when the production reducer changes.
func TestPivotParityUnderflow(t *testing.T) {
	t.Parallel()
	s := AnalysisSpec{Groups: []string{"A"}, Values: []string{"B"}, Measures: []string{"sum"}, Sort: "source", ShowAs: "percent"}
	d := analysisData{firstRow: 5, rows: 3, fields: map[string][]Value{
		"A": {Text("tiny"), Text("tiny"), Text("large")},
		"B": {Number(math.SmallestNonzeroFloat64), Number(0), Number(1000)},
	}}
	got, err := analyzePivot(t.Context(), s, &d)
	if err != nil || len(got) != 2 || got[0].Status != "underflow" || got[0].Estimate != nil {
		t.Fatalf("tiny percent: %+v, %v", got, err)
	}
	s.Measures, s.Sort, s.ShowAs = []string{"mean"}, "ascending", "value"
	got, err = analyzePivot(t.Context(), s, &d)
	if err == nil || !strings.Contains(err.Error(), "underflow") || len(got) != 0 {
		t.Fatalf("mean ranking: %+v, %v", got, err)
	}
}
func TestPivotParityValueKinds(t *testing.T) {
	t.Parallel()
	for i, v := range []Value{{}, Number(1), Text("a"), Bool(true), Error("#N/A")} {
		if pivotengine.Kind(v.Kind) != []pivotengine.Kind{pivotengine.Empty, pivotengine.Number, pivotengine.Text, pivotengine.Bool, pivotengine.Error}[i] {
			t.Fatalf("kind mismatch %d", i)
		}
	}
}
