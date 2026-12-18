package spreadsheets

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
)

type statsReference struct {
	Name          string
	X, Y, Weights []*float64
	P             float64
	Rows          []int
	Expected      map[string]*float64
}

func statsValues(v []*float64) []Value {
	values := make([]Value, len(v))
	for i, x := range v {
		if x != nil {
			values[i] = Number(*x)
		}
	}
	return values
}

func TestAnalysisStatsR(t *testing.T) {
	data, err := os.ReadFile("testdata/analysis_stats_r.json")
	if err != nil {
		t.Fatal(err)
	}
	var reference struct {
		R, WebR          string
		Summaries, Pairs []statsReference
	}
	if err = json.Unmarshal(data, &reference); err != nil || reference.R != "4.6.0" || reference.WebR != "0.6.1" || len(reference.Summaries) != 7 || len(reference.Pairs) != 6 {
		t.Fatal("invalid fixture", err)
	}
	for _, tt := range slices.Concat(reference.Summaries, reference.Pairs) {
		t.Run(tt.Name, func(t *testing.T) {
			d := &analysisData{firstRow: 7, rows: len(tt.X), fields: map[string][]Value{"B": statsValues(tt.X)}}
			spec := AnalysisSpec{Method: "summary", Values: []string{"B"}, Quantile: tt.P}
			if tt.Weights != nil {
				d.fields["D"] = statsValues(tt.Weights)
				spec.Weight = "D"
			}
			if tt.Y != nil {
				d.fields["C"] = statsValues(tt.Y)
				spec.Method = "correlation"
				spec.Values = append(spec.Values, "C")
			}
			got, err := analyzeStats(t.Context(), spec, d)
			if err != nil || len(got) != len(tt.Expected) {
				t.Fatal(err, got)
			}
			for i := range tt.Rows {
				tt.Rows[i] += d.firstRow - 1
			}
			missing := d.rows - len(tt.Rows)
			if tt.Weights != nil {
				missing = int(*tt.Expected["missing"])
			}
			for _, r := range got {
				want, ok := tt.Expected[r.Metric]
				if !ok {
					t.Fatal("unknown or duplicate metric", r.Metric)
				}
				delete(tt.Expected, r.Metric)
				if r.Count != len(tt.Rows) || r.Missing != missing || !slices.Equal(r.sourceRows, tt.Rows) {
					t.Fatal("source IDs or denominator", r, tt.Rows)
				}
				if want == nil {
					status := "insufficient"
					if spec.Method == "correlation" && len(tt.Rows) >= 2 {
						status = "constant"
					}
					if r.Status != status || r.Estimate != nil {
						t.Fatal(r, status)
					}
					continue
				}
				if r.Status != "ok" || r.Estimate == nil || !(math.Abs(*r.Estimate-*want) <= 1e-12+1e-9*math.Abs(*want)) {
					t.Fatalf("%s got %s %v want %.17g", r.Metric, r.Status, r.Estimate, *want)
				}
			}
		})
	}
}

func TestAnalysisStatsGroupsAndPairDeletion(t *testing.T) {
	group := []Value{{}, Text(""), Text("1"), Number(1), Bool(true), Error(ErrNA), Text("މާލެ"), Text("މާލެ")}
	d := &analysisData{rows: len(group), firstRow: 11, fields: map[string][]Value{"A": group}}
	for _, field := range []string{"B", "C", "D"} {
		for i := range group {
			d.fields[field] = append(d.fields[field], Number(float64(i)))
		}
	}
	d.fields["C"][6] = Bool(true)
	d.fields["D"][7] = Error(ErrDiv0)
	s := AnalysisSpec{Method: "correlation", Groups: []string{"A"}, Values: []string{"B", "C", "D"}}
	out, err := analyzeStats(t.Context(), s, d)
	if err != nil || len(out) != 84 {
		t.Fatal(err, len(out))
	}
	for i, label := range []string{"empty:", "text:", "text:1", "number:1", "boolean:TRUE", "error:#N/A", "text:މާލެ"} {
		if out[i*12].Group[0] != label {
			t.Fatal(i, out[i*12])
		}
	}
	for i, want := range [][]int{{18}, {17}, {}} {
		r := out[72+i*4]
		if r.Missing != 2-len(want) || !slices.Equal(r.sourceRows, want) {
			t.Fatal(i, r)
		}
	}
}

func statsMetric(t *testing.T, rows []AnalysisRow, name string) AnalysisRow {
	t.Helper()
	for _, r := range rows {
		if r.Metric == name {
			return r
		}
	}
	t.Fatal("missing", name)
	return AnalysisRow{}
}

func TestAnalysisStatsAccuracy(t *testing.T) {
	// NIST StRD NumAcc1 certified mean 10000002 and sample standard deviation 1.
	// https://www.itl.nist.gov/div898/strd/univ/data/NumAcc1.dat
	for _, base := range []float64{10000002, 1 << 52} {
		d := &analysisData{rows: 3, firstRow: 1, fields: map[string][]Value{"A": {Number(base - 1), Number(base + 1), Number(base)}}}
		out, err := analyzeStats(t.Context(), AnalysisSpec{Method: "summary", Values: []string{"A"}, Quantile: .5}, d)
		if err != nil || *statsMetric(t, out, "mean").Estimate != base || *statsMetric(t, out, "varianceSample").Estimate != 1 {
			t.Fatal(base, err, out)
		}
	}
	for _, x := range []float64{math.MaxFloat64, 1e-260} {
		d := &analysisData{rows: 3, firstRow: 1, fields: map[string][]Value{"A": {Number(-x), Number(0), Number(x)}, "B": {Number(x), Number(0), Number(-x)}}}
		out, err := analyzeStats(t.Context(), AnalysisSpec{Method: "correlation", Values: []string{"A", "B"}}, d)
		if err != nil {
			t.Fatal(err)
		}
		status := "overflow"
		if x < 1 {
			status = "underflow"
		}
		if out[0].Status != status || out[0].Estimate != nil || math.Abs(*out[1].Estimate+1) > 1e-14 {
			t.Fatal(out)
		}
		summary, err := analyzeStats(t.Context(), AnalysisSpec{Method: "summary", Values: []string{"A"}, Quantile: .5}, d)
		if err != nil || statsMetric(t, summary, "varianceSample").Status != status || *statsMetric(t, summary, "mean").Estimate != 0 {
			t.Fatal(summary, err)
		}
		if _, err = json.Marshal(summary); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAnalysisStatsWeightsAndLimits(t *testing.T) {
	s := AnalysisSpec{Method: "summary", Values: []string{"A"}, Weight: "B", Quantile: .99}
	d := &analysisData{rows: 2, firstRow: 19, fields: map[string][]Value{"A": {Number(3), Number(111)}, "B": {Number(999999999), Number(1)}}}
	out, err := analyzeStats(t.Context(), s, d)
	if err != nil || *statsMetric(t, out, "percentile").Estimate != 3 || *statsMetric(t, out, "frequency").Estimate != 1e9 {
		t.Fatal(out, err)
	}
	for _, bad := range []float64{-1, 1.5, math.Inf(1), math.NaN(), 2} {
		d.fields["B"][1] = Number(bad)
		if out, err := analyzeStats(t.Context(), s, d); err == nil || out != nil || !strings.Contains(err.Error(), "B20") {
			t.Fatal(bad, out, err)
		}
	}
	s.Weight = ""
	s.Groups = []string{"B"}
	d.rows = 86
	d.fields["A"] = make([]Value, d.rows)
	d.fields["B"] = make([]Value, d.rows)
	for i := range d.rows {
		d.fields["B"][i] = Number(float64(i))
	}
	if out, err := analyzeStats(t.Context(), s, d); err == nil || out != nil || !strings.Contains(err.Error(), "1024") {
		t.Fatal(out, err)
	}
	d.rows = 100001
	if out, err := analyzeStats(t.Context(), s, d); err == nil || out != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if out, err := analyzeStats(ctx, s, d); !errors.Is(err, context.Canceled) || out != nil {
		t.Fatal(err)
	}
}

func TestAnalysisStatsKendallTies(t *testing.T) {
	// A direct O(n²) reference restricted to small samples. Include ties on
	// one margin and both, and vary traversal order independently.
	for n := 2; n <= 75; n++ {
		x, y := make([]float64, n), make([]float64, n)
		for i := range n {
			x[i] = float64((i*7 + n) % 11)
			y[i] = float64((i*i + i*5 + n) % 13)
		}
		order, rx, nx := statsRanks(x)
		_, ry, ny := statsRanks(y)
		var score, xd, yd float64
		for i := range n {
			for j := 0; j < i; j++ {
				dx, dy := x[i]-x[j], y[i]-y[j]
				if dx != 0 {
					xd++
				}
				if dy != 0 {
					yd++
				}
				if dx*dy > 0 {
					score++
				} else if dx*dy < 0 {
					score--
				}
			}
		}
		got, err := statsKendall(t.Context(), order, rx, ry, nx, ny)
		if err != nil || got != score/math.Sqrt(xd*yd) {
			t.Fatal(n, got, score, err)
		}
	}
}

func BenchmarkAnalysisStats(b *testing.B) {
	for _, method := range []string{"summary", "correlation"} {
		b.Run(method, func(b *testing.B) {
			n := 25000
			data := &analysisData{rows: n, firstRow: 2, fields: map[string][]Value{}}
			s := AnalysisSpec{Method: method, Values: []string{"A", "B", "C", "D"}, Quantile: .9}
			for j, col := range s.Values {
				values := make([]Value, n)
				for i := range values {
					values[i] = Number(float64((i * (j + 31)) % 997))
				}
				data.fields[col] = values
			}
			b.ReportAllocs()
			for b.Loop() {
				if out, err := analyzeStats(b.Context(), s, data); err != nil || len(out) == 0 {
					b.Fatal(err)
				}
			}
		})
	}
}

// Cancel deterministically during the second field, after the first field
// has already emitted its metrics into the private working slice.
type statsCancelContext struct {
	context.Context
	checks int
}

func (c *statsCancelContext) Err() error {
	c.checks++
	if c.checks > 7 {
		return context.Canceled
	}
	return c.Context.Err()
}

func TestAnalysisStatsCancellationNeverPublishesPartialResults(t *testing.T) {
	d := &analysisData{rows: 2, firstRow: 1, fields: map[string][]Value{"A": {Number(1), Number(2)}, "B": {Number(2), Number(3)}}}
	ctx := &statsCancelContext{Context: t.Context()}
	if out, err := analyzeStats(ctx, AnalysisSpec{Method: "summary", Values: []string{"A", "B"}, Quantile: .5}, d); !errors.Is(err, context.Canceled) || out != nil {
		t.Fatal(err, out)
	}
}

func TestAnalysisStatsFormulaDrill(t *testing.T) {
	wb := NewWorkbook("Data", true)
	s := wb.Sheets[0]
	s.Cells = map[string]string{"C6": "Group", "D6": "Measure", "E6": "Weight",
		"C7": "މާލެ", "D7": "=H7*2", "H7": "4", "E7": "2",
		"C8": "މާލެ", "D8": "=1/0", "E8": "2",
		"C9": "މާލެ", "D9": "0", "E9": "1",
		"C10": "މާލެ", "D10": "100", "E10": "0",
		"C11": "މާލެ", "D11": "10", "E11": "bad"}
	spec := AnalysisSpec{Schema: AnalysisSchema, ID: "weighted", Range: "C6:E11", Method: "summary", Groups: []string{"C"}, Values: []string{"D"}, Weight: "E"}
	out, err := RunAnalysis(t.Context(), wb, s, spec)
	if err != nil {
		t.Fatal(err)
	}
	mean := statsMetric(t, out.Results, "mean")
	if *mean.Estimate != 16./3 || mean.Count != 2 || mean.Missing != 2 || mean.Group[0] != "text:މާލެ" || *statsMetric(t, out.Results, "zeroWeight").Estimate != 1 {
		t.Fatal(mean)
	}
	ids, n, err := mean.Drill(0)
	if err != nil || n != 2 || !slices.Equal(ids, []int{7, 9}) {
		t.Fatal(ids, n, err)
	}
	ids[0] = 0
	again, _, err := mean.Drill(0)
	if err != nil || again[0] != 7 {
		t.Fatal("drill shared writable storage")
	}
	s.Cells["H7"] = "7"
	next, err := RunAnalysis(t.Context(), wb, s, spec)
	if err != nil || next.Profile.Fingerprint == out.Profile.Fingerprint || *statsMetric(t, next.Results, "mean").Estimate != 28./3 {
		t.Fatal(err, next.Profile)
	}
}
