package distributionstats

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"reflect"
	"slices"
	"testing"
)

func ptr[T any](v T) *T { return &v }
func run(t testing.TB, rows []Row, o Options) Report {
	t.Helper()
	r, err := Analyze(t.Context(), rows, o)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := json.Marshal(r); err != nil {
		t.Fatal(err)
	}
	return r
}
func check(t *testing.T, e Estimate, want float64) {
	t.Helper()
	if e.Status != "ok" || e.Value == nil {
		t.Fatalf("expected %g, got %v", want, e)
	}
	if !finite(*e.Value) || math.Abs(*e.Value-want) > 1e-12+1e-9*math.Abs(want) {
		t.Fatalf("got %.17g, want %.17g", *e.Value, want)
	}
}

func TestReference(t *testing.T) {
	raw, err := os.ReadFile("testdata/reference.json")
	if err != nil {
		t.Fatal(err)
	}
	var ref struct {
		R, WebR string
		X, Y    []*float64
		Cases   []struct {
			Weights       []*float64
			Rows, Paired  []int
			Summary, Pair []float64
		}
	}
	if err = json.Unmarshal(raw, &ref); err != nil || ref.R != "4.6.0" || ref.WebR != "0.6.1" || len(ref.Cases) != 2 {
		t.Fatal("invalid reference", err)
	}
	for _, c := range ref.Cases {
		rows := make([]Row, len(ref.X))
		for i := range rows {
			rows[i] = Row{ID: i + 1, Values: []*float64{ref.X[i], ref.Y[i]}}
			if c.Weights != nil {
				rows[i].Weight = c.Weights[i]
			}
		}
		o := Options{Fields: []string{"x", "y"}, Pairs: true, Frequency: c.Weights != nil, Probabilities: []float64{0, .17, .89, 1}}
		r := run(t, rows, o)
		g := r.Groups[0]
		s, p := g.Summaries[0], g.Pairs[0]
		if !slices.Equal(s.Included, c.Rows) || !slices.Equal(p.Included, c.Paired) || s.Frequency != int64(c.Summary[0]) || p.Frequency != int64(c.Pair[0]) {
			t.Fatal("denominators", s.Population, p.Population)
		}
		metrics := []Estimate{s.Sum, s.Mean, s.Min, s.Max, s.VarianceSample, s.VariancePopulation, s.Q1, s.Median, s.Q3, s.IQR, s.MAD, s.LowerWhisker, s.UpperWhisker}
		for i, v := range append(metrics, s.Percentiles...) {
			check(t, v, c.Summary[i+1])
		}
		for i, v := range []Estimate{p.CovarianceSample, p.CovariancePopulation, p.Pearson, p.Spearman, p.Kendall} {
			check(t, v, c.Pair[i+1])
		}
		if !reflect.DeepEqual(r, run(t, rows, o)) {
			t.Fatal("nonrepeatable output")
		}
	}
}

func TestGroups(t *testing.T) {
	a, b, empty := "ހަ", "b", ""
	rows := []Row{
		{8, "second", []*float64{ptr(3.)}, ptr(2.), &a, &b},
		{4, "first", []*float64{nil}, ptr(1.), nil, &b},
		{1, "second", []*float64{nil}, ptr(4.), &a, &b},
		{3, "second", []*float64{ptr(2.)}, ptr(1.), &empty, &b},
		{5, "second", []*float64{nil}, ptr(0.), &a, nil},
		{7, "second", []*float64{ptr(0.)}, ptr(0.), &a, &b},
		{9, "second", []*float64{ptr(2.)}, nil, &a, &b},
	}
	r := run(t, rows, Options{Fields: []string{"a"}, Frequency: true, CrossTab: true})
	g := r.Groups[0]
	if g.Key != "second" || g.Rows != 6 || len(r.Groups) != 2 || r.Groups[1].Summaries[0].Mean.Status != "insufficient" {
		t.Fatal(r)
	}
	if !reflect.DeepEqual(g.Summaries[0].Population, Population{[]int{8, 3}, []int{1, 5, 9}, []int{7}, 3}) {
		t.Fatal(g.Summaries)
	}
	tab := g.Table
	if !reflect.DeepEqual(tab.Population, Population{[]int{8, 1, 3}, []int{5, 9}, []int{7}, 7}) || len(tab.Cells) != 2 || tab.ColumnTotals[b] != (Count{3, 7}) || tab.RowTotals[a] != (Count{2, 6}) || tab.RowTotals[empty] != (Count{1, 1}) || !reflect.DeepEqual(tab.Cells[0], Cell{a, b, Count{2, 6}, []int{8, 1}}) {
		t.Fatal(tab)
	}
}

func TestWeightedTies(t *testing.T) {
	rng := rand.New(rand.NewPCG(42, 17))
	for n := 2; n < 65; n++ {
		rows := make([]Row, n)
		var ux, uy, c, d int64
		for i := range rows {
			x, y, w := rng.IntN(6), rng.IntN(8), rng.IntN(5)+1
			rows[i] = Row{ID: i + 1, Values: []*float64{ptr(float64(x)), ptr(float64(y))}, Weight: ptr(float64(w))}
			for _, r := range rows[:i] {
				dx, dy := x-int(*r.Values[0]), y-int(*r.Values[1])
				mass := int64(w) * int64(*r.Weight)
				if dx != 0 {
					ux += mass
				}
				if dy != 0 {
					uy += mass
				}
				if dx*dy > 0 {
					c += mass
				} else if dx*dy < 0 {
					d += mass
				}
			}
		}
		p := run(t, rows, Options{Fields: []string{"x", "y"}, Frequency: true, Pairs: true}).Groups[0].Pairs[0]
		if p.UntiedX != ux || p.UntiedY != uy || p.Concordant != c || p.Discordant != d {
			t.Fatal(n, p)
		}
	}
}

func TestDiagnostics(t *testing.T) {
	o := Options{Fields: []string{"x", "y"}, Pairs: true}
	row := func(id int, x, y float64) Row { return Row{ID: id, Values: []*float64{&x, &y}} }
	g := run(t, []Row{row(1, 2, 3)}, o).Groups[0]
	if g.Pairs[0].Pearson.Status != "insufficient" || g.Pairs[0].CovarianceSample.Value != nil || g.Summaries[0].VarianceSample.Status != "insufficient" {
		t.Fatal(g)
	}
	check(t, g.Pairs[0].CovariancePopulation, 0)
	g = run(t, []Row{row(1, 2, 3), row(2, 2, 4)}, o).Groups[0]
	p := g.Pairs[0]
	if !p.ConstantX || p.ConstantY || p.Spearman.Status != "constant" || p.Kendall.Value != nil || p.Pearson.Value != nil || !g.Summaries[0].Constant {
		t.Fatal(g)
	}
	check(t, p.CovarianceSample, 0)
	// NIST StRD NumAcc1, followed by a larger binary64 offset.
	for _, base := range []float64{10000002, 1 << 52} {
		g = run(t, []Row{row(1, base-1, 2), row(2, base+1, 4), row(3, base, 3)}, o).Groups[0]
		if *g.Summaries[0].Mean.Value != base || *g.Summaries[0].VarianceSample.Value != 1 {
			t.Fatal(g)
		}
		check(t, g.Pairs[0].Pearson, 1)
	}
	for status, v := range map[string]float64{"overflow": math.MaxFloat64, "underflow": 1e-200} {
		g = run(t, []Row{row(1, v, -v), row(2, -v, v)}, o).Groups[0]
		if g.Pairs[0].CovarianceSample.Status != status || g.Summaries[0].VarianceSample.Status != status {
			t.Fatal(g)
		}
		check(t, g.Pairs[0].Pearson, -1)
	}
	o.Frequency = true
	rows := []Row{row(1, 1, 3), row(2, 3, 1)}
	for i := range rows {
		rows[i].Weight = ptr(5e8)
	}
	g = run(t, rows, o).Groups[0]
	check(t, g.Pairs[0].Kendall, -1)
	check(t, g.Summaries[0].Median, 2)
	if g.Pairs[0].Discordant != 250000000000000000 {
		t.Fatal(g)
	}
}

func TestReject(t *testing.T) {
	reject := func(rows []Row, o Options) {
		t.Helper()
		r, err := Analyze(t.Context(), rows, o)
		if err == nil || !reflect.DeepEqual(r, Report{}) {
			t.Fatal("expected rejection", err)
		}
	}
	o := Options{Fields: []string{"v"}, Frequency: true}
	row := Row{ID: 1, Values: []*float64{ptr(1.)}, Weight: ptr(1.)}
	for _, w := range []float64{-1, 1.5, math.Inf(1), math.NaN(), 1e9 + 1} {
		bad := row
		bad.Weight = &w
		reject([]Row{bad}, o)
	}
	reject([]Row{row, row}, o)
	reject([]Row{row}, Options{Fields: o.Fields})
	reject(nil, Options{Fields: []string{"x", "x"}})
	reject(nil, Options{Fields: o.Fields, Probabilities: []float64{math.NaN()}})
	reject(make([]Row, 100001), o)
	reject(nil, Options{Fields: make([]string, 100000), Pairs: true})
	row.Values[0] = ptr(math.Inf(1))
	reject([]Row{row}, o)
	rows := make([]Row, 4097)
	for i := range rows {
		rows[i] = Row{ID: i + 1, RowKey: ptr(fmt.Sprint(i)), ColumnKey: ptr("c")}
	}
	reject(rows, Options{CrossTab: true})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if r, err := Analyze(ctx, nil, o); err != context.Canceled || r.Groups != nil {
		t.Fatal(r, err)
	}
}

type cancelDuringAnalysis struct {
	context.Context
	checks int
}

func (c *cancelDuringAnalysis) Err() error {
	c.checks--
	if c.checks <= 0 {
		return context.Canceled
	}
	return nil
}

func TestCancellationAfterSummary(t *testing.T) {
	rows := []Row{{ID: 1, Values: []*float64{ptr(1.), ptr(2.)}}, {ID: 2, Values: []*float64{ptr(3.), ptr(1.)}}}
	ctx := &cancelDuringAnalysis{t.Context(), 6}
	r, err := Analyze(ctx, rows, Options{Fields: []string{"x", "y"}, Pairs: true})
	if err != context.Canceled || !reflect.DeepEqual(r, Report{}) {
		t.Fatal(r, err)
	}
}

func TestSparseTableOnly(t *testing.T) {
	rows := []Row{
		{ID: 4, RowKey: ptr("a"), ColumnKey: ptr("1")},
		{ID: 1, RowKey: ptr("a"), ColumnKey: ptr("2")},
		{ID: 7, RowKey: ptr("b"), ColumnKey: ptr("1")},
		{ID: 2, RowKey: ptr("b")},
	}
	r := run(t, rows, Options{CrossTab: true})
	tab := r.Groups[0].Table
	if tab.Frequency != 3 || len(tab.Cells) != 3 || tab.RowTotals["a"] != (Count{2, 2}) || tab.ColumnTotals["1"] != (Count{2, 2}) || !slices.Equal(tab.Missing, []int{2}) {
		t.Fatal(tab)
	}
}

func TestReportLimits(t *testing.T) {
	rows := make([]Row, 4097)
	for i := range rows {
		rows[i] = Row{ID: i + 1, Group: fmt.Sprint(i % 2), RowKey: ptr(fmt.Sprint(i)), ColumnKey: ptr("c")}
	}
	if _, err := Analyze(t.Context(), rows, Options{CrossTab: true}); err == nil {
		t.Fatal("cross-group cell limit")
	}
	for i := range rows {
		rows[i].Group = fmt.Sprint(i)
	}
	if _, err := Analyze(t.Context(), rows, Options{CrossTab: true}); err == nil {
		t.Fatal("group limit")
	}
}
