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

func regressionClose(t *testing.T, label string, got *float64, want float64) {
	t.Helper()
	if got == nil {
		t.Fatalf("%s absent, want %.17g", label, want)
	}
	if !(math.Abs(*got-want) <= 1e-12+1e-9*math.Abs(want)) {
		t.Fatalf("%s got %.17g, want %.17g", label, *got, want)
	}
}

func TestAnalysisRegressionR(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("testdata/analysis_regression_r.json")
	if err != nil {
		t.Fatal(err)
	}
	var ref struct {
		R, WebR string
		Cases   []struct {
			Name        string
			X, Y        []*float64
			Rows        []int
			Expected    map[string]float64
			Diagnostics map[string][]float64
		}
		Tails []struct {
			DF                   int
			T, P, LogP, Critical float64
		}
	}
	if err = json.Unmarshal(data, &ref); err != nil || ref.R != "4.6.0" || ref.WebR != "0.6.1" || len(ref.Cases) != 5 || len(ref.Tails) != 8 {
		t.Fatal("invalid reference", err)
	}
	for _, tt := range ref.Cases {
		t.Run(tt.Name, func(t *testing.T) {
			d := &analysisData{firstRow: 9, rows: len(tt.X), fields: map[string][]Value{"D": statsValues(tt.X), "H": statsValues(tt.Y)}}
			out, err := analyzeRegression(t.Context(), AnalysisSpec{Method: "regression", Values: []string{"D", "H"}}, d)
			if err != nil || len(out) != 20 || len(tt.Expected) != 20 {
				t.Fatal(err, len(out))
			}
			for i := range tt.Rows {
				tt.Rows[i] += 8
			}
			for _, r := range out {
				if r.Status != "ok" || r.Count != len(tt.Rows) || r.Missing != len(tt.X)-len(tt.Rows) || r.Field != "D" || r.Other != "H" || !slices.Equal(r.sourceRows, tt.Rows) {
					t.Fatal(r.Metric, r.Status, r.Count, r.sourceRows)
				}
				want, ok := tt.Expected[r.Metric]
				if !ok {
					t.Fatal("unexpected metric", r.Metric)
				}
				regressionClose(t, r.Metric, r.Estimate, want)
				delete(tt.Expected, r.Metric)
			}
			page, err := out[5].RegressionPage(0)
			if err != nil || len(page) != len(tt.Rows) {
				t.Fatal(err, len(page))
			}
			for i, r := range page {
				if r.Status != "ok" || r.Row != tt.Rows[i] {
					t.Fatal(r)
				}
				for key, estimate := range map[string]*float64{"fitted": r.Fitted, "residual": r.Residual, "leverage": r.Leverage, "standardized": r.Standardized, "cookDistance": r.CookDistance} {
					regressionClose(t, key, estimate, tt.Diagnostics[key][i])
				}
			}
			if tt.Name == "NIST Norris" {
				// NIST StRD certified estimates and regression ANOVA.
				// https://www.itl.nist.gov/div898/strd/lls/data/LINKS/DATA/Norris.dat
				for name, want := range map[string]float64{
					"intercept": -.262323073774029, "slope": 1.00211681802045,
					"interceptSE": .232818234301152, "slopeSE": .429796848199937e-3,
					"residualSE": .884796396144373, "rSquared": .999993745883712,
					"fStatistic": 5436385.54079785, "residualDF": 34,
				} {
					regressionClose(t, name, statsMetric(t, out, name).Estimate, want)
				}
			}
		})
	}
	for _, tt := range ref.Tails {
		lp, err := regressionLogP(tt.T, tt.DF)
		if err != nil {
			t.Fatal(tt, err)
		}
		regressionClose(t, "log probability", &lp, tt.LogP)
		if p := math.Exp(lp); tt.P == 0 && p != 0 || tt.P != 0 && math.Abs(p/tt.P-1) > 1e-9 {
			t.Fatal(tt, p)
		}
		critical, err := regressionCritical95(tt.DF)
		if err != nil {
			t.Fatal(tt, err)
		}
		regressionClose(t, "critical", &critical, tt.Critical)
	}
}

func TestAnalysisRegressionSpecialCases(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name, status string
		x, y         []float64
	}{
		{"singleton", "insufficient", []float64{1}, []float64{3}},
		{"constant predictor", "rankDeficient", []float64{1, 1, 1}, []float64{1, 2, 3}},
		{"constant response", "constantOutcome", []float64{1, 2, 3}, []float64{9, 9, 9}},
		{"two observations", "insufficientDF", []float64{1, 2}, []float64{2, 5}},
		{"exact fit", "perfectFit", []float64{-1, 1, 2, 3}, []float64{-1, 3, 5, 7}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d := &analysisData{firstRow: 2, rows: len(tt.x), fields: map[string][]Value{}}
			for i := range tt.x {
				d.fields["A"] = append(d.fields["A"], Number(tt.x[i]))
				d.fields["B"] = append(d.fields["B"], Number(tt.y[i]))
			}
			out, err := analyzeRegression(t.Context(), AnalysisSpec{Values: []string{"A", "B"}}, d)
			if err != nil {
				t.Fatal(err)
			}
			for _, metric := range []string{"interceptSE", "slopeT", "slopeP", "slopeLower95", "fP"} {
				r := statsMetric(t, out, metric)
				if r.Status != tt.status || r.Estimate != nil {
					t.Fatal(metric, r.Status, r.Estimate)
				}
			}
			if _, err := json.Marshal(out); err != nil {
				t.Fatal(err)
			}
			for _, r := range out[0].diagnostics {
				if r.Status != tt.status || r.Standardized != nil || r.CookDistance != nil {
					t.Fatal(r)
				}
			}
		})
	}
}

func TestAnalysisRegressionDrillAndConditioning(t *testing.T) {
	t.Parallel()
	d := &analysisData{firstRow: 8, rows: 203, fields: map[string][]Value{}}
	for i := range d.rows {
		d.fields["X"] = append(d.fields["X"], Number(1e14+float64(i)))
		d.fields["Y"] = append(d.fields["Y"], Number(3*float64(i)+float64(i%2)))
		d.fields["G"] = append(d.fields["G"], Text("މާލެ"))
	}
	d.fields["G"][201] = Text("Elsewhere")
	s := AnalysisSpec{Method: "regression", Values: []string{"X", "Y"}, Groups: []string{"G"}}
	out, err := analyzeRegression(t.Context(), s, d)
	if err != nil || len(out) != 40 || out[0].Group[0] != "text:މާލެ" || out[20].Status != "insufficient" {
		t.Fatal(err, len(out))
	}
	page, err := out[0].RegressionPage(0)
	if err != nil || len(page) != 200 || page[0].Row != 8 {
		t.Fatal(err, len(page))
	}
	if math.Abs(*page[0].Fitted-.5) > .02 || math.Abs(*statsMetric(t, out, "slope").Estimate-3) > .001 {
		t.Fatal("lost small differences at large offset")
	}
	*page[0].Fitted = 12
	page, err = out[1].RegressionPage(0)
	if err != nil || *page[0].Fitted == 12 {
		t.Fatal("mutable diagnostic leaked")
	}
	last, err := out[17].RegressionPage(200)
	if err != nil || len(last) != 2 || last[0].Row != 208 || last[1].Row != 210 {
		t.Fatal(last, err)
	}
	if _, err = out[1].RegressionPage(203); err == nil {
		t.Fatal("invalid page")
	}
	for _, v := range []int{0, 1, 2, 3, 4} {
		d.fields["X"][v] = Number(0)
	}
	d.fields["X"][4] = Number(1)
	d.rows = 5
	for k, col := range d.fields {
		d.fields[k] = col[:5]
	}
	out, err = analyzeRegression(t.Context(), s, d)
	if err != nil || out[0].diagnostics[4].Status != "leverageOne" || out[0].diagnostics[4].Standardized != nil {
		t.Fatal(err)
	}
}

func TestAnalysisRegressionBoundsAndCancellation(t *testing.T) {
	t.Parallel()
	d := &analysisData{firstRow: 1, rows: 52, fields: map[string][]Value{}}
	for _, col := range []string{"A", "B", "C"} {
		for i := range d.rows {
			d.fields[col] = append(d.fields[col], Number(float64(i)))
		}
	}
	s := AnalysisSpec{Method: "regression", Values: []string{"A", "B"}, Groups: []string{"C"}}
	if out, err := analyzeRegression(t.Context(), s, d); err == nil || out != nil || !strings.Contains(err.Error(), "51") {
		t.Fatal(err)
	}
	s.Groups = nil
	s.Weight = "C"
	if out, err := analyzeRegression(t.Context(), s, d); err == nil || out != nil {
		t.Fatal(err)
	}
	s.Weight = ""
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if out, err := analyzeRegression(ctx, s, d); !errors.Is(err, context.Canceled) || out != nil {
		t.Fatal(err)
	}
}

func TestAnalysisRegressionFormulaProvenance(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("Data", true)
	sheet := wb.Sheets[0]
	sheet.Cells = map[string]string{
		"C7": "Day", "D7": "Sales", "C8": "1", "D8": "=F1*2", "F1": "3",
		"C9": "2", "D9": "2", "C10": "3", "D10": "=1/0",
		"C11": "4", "D11": "6", "C12": "5", "D12": "12",
	}
	spec := AnalysisSpec{Schema: AnalysisSchema, ID: "fit", Method: "regression", Values: []string{"C", "D"}, Range: "C7:D12"}
	output, err := RunAnalysis(t.Context(), wb, sheet, spec)
	if err != nil {
		t.Fatal(err)
	}
	result := statsMetric(t, output.Results, "slope")
	ids, count, err := result.Drill(0)
	if err != nil || count != 4 || result.Missing != 1 || !slices.Equal(ids, []int{8, 9, 11, 12}) {
		t.Fatal(ids, err)
	}
	diagnostics, err := result.RegressionPage(0)
	if err != nil || len(diagnostics) != len(ids) {
		t.Fatal(err)
	}
	for i, d := range diagnostics {
		if d.Row != ids[i] || d.Status != "ok" {
			t.Fatal(d)
		}
	}
	serialized, err := json.Marshal(result)
	if err != nil || strings.Contains(string(serialized), "fitted") {
		t.Fatal("diagnostics leaked into summary")
	}
	sheet.Cells["F1"] = "12"
	next, err := RunAnalysis(t.Context(), wb, sheet, output.Spec)
	if err != nil || output.Spec.SourceHash == next.Spec.SourceHash || *result.Estimate == *statsMetric(t, next.Results, "slope").Estimate {
		t.Fatal(err)
	}
}

func regressionBenchmarkInput(n int) *analysisData {
	d := &analysisData{firstRow: 1, rows: n, fields: map[string][]Value{"A": make([]Value, n), "B": make([]Value, n)}}
	for i := range n {
		d.fields["A"][i] = Number(float64(i))
		d.fields["B"][i] = Number(float64(i*3 + i%41))
	}
	return d
}

func TestAnalysisRegressionLogTailAndCancellation(t *testing.T) {
	t.Parallel()
	d := regressionBenchmarkInput(5000)
	s := AnalysisSpec{Method: "regression", Values: []string{"A", "B"}}
	out, err := analyzeRegression(t.Context(), s, d)
	if err != nil {
		t.Fatal(err)
	}
	if p := statsMetric(t, out, "slopeP"); p.Status != "underflow" || p.Estimate != nil {
		t.Fatal(p.Status)
	}
	lp := statsMetric(t, out, "slopeLogP")
	if lp.Status != "ok" || !(*lp.Estimate < -750) {
		t.Fatal(lp.Status)
	}
	ctx := &statsCancelContext{Context: t.Context()}
	if out, err := analyzeRegression(ctx, s, d); !errors.Is(err, context.Canceled) || out != nil {
		t.Fatal(err)
	}
}

func BenchmarkAnalysisRegression(b *testing.B) {
	d := regressionBenchmarkInput(50000)
	s := AnalysisSpec{Method: "regression", Values: []string{"A", "B"}}
	b.ReportAllocs()
	for b.Loop() {
		out, err := analyzeRegression(b.Context(), s, d)
		if err != nil || len(out) != 20 || len(out[0].diagnostics) != d.rows {
			b.Fatal(err)
		}
	}
}
