package spreadsheets

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"edzet/internal/spreadsheets/regressionfit"
)

// Match the independent lm/glm results in regressionfit/testdata/reference.R
// through worksheet projection, including a dropped physical row.
func TestAnalysisModelR(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("regressionfit/testdata/reference.json")
	if err != nil {
		t.Fatal(err)
	}
	var ref map[string][]float64
	if err = json.Unmarshal(data, &ref); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		key   string
		opts  ModelOptions
		y     []int
		terms []string
	}{
		{"linear", ModelOptions{Family: "linear", Factors: map[string]string{"C": "B"}, Interactions: []ModelInteraction{{"B", "C"}}}, []int{1, 5, 2, 4, 4, 6, 3, 7, 8, 9, 8, 12}, []string{"(Intercept)", "B", "C[A]", "B:C[A]"}},
		{"binary", ModelOptions{Family: "binomial"}, []int{0, 1, 0, 0, 1, 1, 0, 1, 0, 1, 1, 0}, []string{"(Intercept)", "B", "C"}},
		{"counts", ModelOptions{Family: "poisson", Offset: "D"}, []int{0, 1, 2, 1, 5, 2, 3, 1, 6, 7, 4, 3}, []string{"(Intercept)", "B", "C"}},
	} {
		t.Run(tc.key, func(t *testing.T) {
			wb := NewWorkbook("Model", false)
			sh := wb.Sheets[0]
			sh.Cells = map[string]string{"A1": "Outcome", "B1": "X", "C1": "Z", "D1": "Offset", "A5": "1", "B5": "1", "C5": "=1/0", "D5": "0"}
			ids := []int{2, 3, 4, 6, 7, 8, 9, 10, 11, 12, 13, 14}
			for i, z := range []int{1, 4, 0, 2, 5, 3, 6, 1, 3, 2, 0, 4} {
				r := strconv.Itoa(ids[i])
				sh.Cells["A"+r] = strconv.Itoa(tc.y[i])
				sh.Cells["B"+r] = strconv.Itoa(i - 4)
				sh.Cells["C"+r] = strconv.Itoa(z)
				if tc.key == "linear" {
					sh.Cells["C"+r] = []string{"A", "B"}[i%2]
				}
				sh.Cells["D"+r] = fmt.Sprintf("=%.17f+0", math.Log(float64(z+1)))
			}
			s := AnalysisSpec{Schema: 1, ID: "fit", Range: "A1:D14", Method: "model", Values: []string{"A", "B", "C"}, Model: &tc.opts}
			out, err := RunAnalysis(t.Context(), wb, sh, s)
			if err != nil {
				t.Fatal(err)
			}
			p := len(tc.terms)
			if len(out.Results) != 4*p+6 || out.Profile.Missing["C"] != 1 || out.Profile.Excluded["C"]["error"] != 1 {
				t.Fatal(len(out.Results), out.Profile)
			}
			if tc.key == "binary" && !strings.Contains(strings.Join(out.Warnings, " "), "heuristic") {
				t.Fatal(out.Warnings)
			}
			want := ref[tc.key]
			for j, r := range out.Results {
				rows, total, err := r.Drill(0)
				if err != nil || !slices.Equal(rows, ids) || total != 12 || r.Count != 12 || r.Missing != 1 || r.Status != "ok" {
					t.Fatal(j, r.Metric, rows, err)
				}
				if j < 4*p {
					if r.Field != tc.terms[j/4] || r.Other != "A" || r.Metric != []string{"coefficient", "coefficientSE", "coefficientLower95", "coefficientUpper95"}[j%4] {
						t.Fatal(j, r.Field, r.Other, r.Metric)
					}
					regressionClose(t, r.Field, r.Estimate, want[j%4*p+j/4])
				}
				if r.Metric == "deviance" {
					regressionClose(t, r.Metric, r.Estimate, want[len(want)-1])
				}
			}
			page, err := out.Results[0].RegressionPage(0)
			if err != nil || len(page) != 12 {
				t.Fatal(err, len(page))
			}
			for i, r := range page {
				if r.Row != ids[i] || r.Status != "ok" || r.QQNormal == nil {
					t.Fatal(i, r)
				}
				v := []*float64{r.Fitted, r.Residual, r.Leverage, r.Standardized, r.CookDistance, r.MeanLower95, r.MeanUpper95}
				if tc.key == "linear" {
					v = append(v, r.PredictionLower95, r.PredictionUpper95)
				} else if r.PredictionLower95 != nil || r.PredictionUpper95 != nil {
					t.Fatal("GLM prediction interval")
				}
				for k, x := range v {
					regressionClose(t, "diagnostic", x, want[4*p+k*12+i])
				}
				regressionClose(t, "scale-location", r.ScaleLocation, math.Sqrt(math.Abs(*r.Standardized)))
				*r.MeanLower95 = 999
				*r.QQNormal = 999
			}
			next, err := out.Results[len(out.Results)-1].RegressionPage(1)
			if err != nil || len(next) != 11 || *next[0].MeanLower95 == 999 || *next[0].QQNormal == 999 {
				t.Fatal("shared diagnostic pointers", err)
			}
		})
	}
}

func TestAnalysisModelErrors(t *testing.T) {
	t.Parallel()
	s := AnalysisSpec{Schema: 1, ID: "m", Range: "A1:C5", Method: "model", Values: []string{"A", "B", "C"}, Model: &ModelOptions{Family: "linear"}}
	for _, m := range []*ModelOptions{nil, {Family: "logit"}, {Family: "linear", Offset: "C"}, {Family: "linear", Factors: map[string]string{"A": "ref"}}, {Family: "linear", Interactions: []ModelInteraction{{"B", "C"}, {"C", "B"}}}, {Family: "linear", Interactions: []ModelInteraction{{"B", "B"}}}} {
		bad := s
		bad.Model = m
		if _, _, _, err := validateAnalysis(bad); err == nil {
			t.Fatal("accepted", m)
		}
	}
	d := &analysisData{firstRow: 1, rows: 5, fields: map[string][]Value{
		"A": {Number(1), Number(1), Number(1), Number(1), Number(1)},
		"B": {Number(1), Number(2), Number(3), Number(4), Number(5)},
	}}
	d.fields["C"] = d.fields["B"]
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := analyzeModel(ctx, s, d); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	var rank *regressionfit.RankError
	if rows, _, err := analyzeModel(t.Context(), s, d); !errors.As(err, &rank) || rows != nil {
		t.Fatal("rank", err)
	}
	s.Model.Factors = map[string]string{"C": "ref"}
	if _, _, err := analyzeModel(t.Context(), s, d); err == nil {
		t.Fatal("missing reference")
	}
	s.Model.Factors = nil
	s.Values = s.Values[:2]
	s.Model.Family = "binomial"
	if _, _, err := analyzeModel(t.Context(), s, d); !errors.Is(err, regressionfit.ErrSeparation) {
		t.Fatal("boundary", err)
	}
	s.Model.Family = "linear"
	rows, warnings, err := analyzeModel(t.Context(), s, d)
	if err != nil || len(warnings) != 2 || statsMetric(t, rows, "rSquared").Status != "constantOutcome" || rows[0].diagnostics[0].Status != "perfectFit" {
		t.Fatal(err, warnings)
	}
}

func TestAnalysisModelAdmission(t *testing.T) {
	t.Parallel()
	s := AnalysisSpec{Values: []string{"A", "B", "C"}, Model: &ModelOptions{Family: "linear", Factors: map[string]string{"B": "0", "C": "0"}, Interactions: []ModelInteraction{{"B", "C"}}}}
	d := &analysisData{firstRow: 1, rows: 100, fields: map[string][]Value{}}
	for i := range d.rows {
		d.fields["A"] = append(d.fields["A"], Number(0))
		d.fields["B"] = append(d.fields["B"], Number(float64(i%9)))
		d.fields["C"] = append(d.fields["C"], Number(float64(i/9)))
	}
	if rows, _, err := analyzeModel(t.Context(), s, d); err == nil || !strings.Contains(err.Error(), "64 terms") || rows != nil {
		t.Fatal(err)
	}
}

func TestAnalysisModelFactorProjection(t *testing.T) {
	t.Parallel()
	s := AnalysisSpec{Values: []string{"A", "B"}, Model: &ModelOptions{Family: "linear", Factors: map[string]string{"B": "TRUE"}, Offset: "C"}}
	d := &analysisData{firstRow: 8, rows: 6, fields: map[string][]Value{
		"A": {Number(3), Number(2), Number(7), Number(3), Number(4), Number(5)},
		"B": {Text("Z"), Text("  "), Bool(true), Text("A"), Text("dropped"), Text("Z")},
		"C": {Number(1), Number(0), Number(2), Number(0), Text("invalid"), Number(0)},
	}}
	input, p, err := projectModel(t.Context(), s, d)
	if err != nil || p != 3 || !slices.Equal(input.Rows, []int{8, 10, 11, 13}) || !slices.Equal(input.Fields[0].Levels, []string{"TRUE", "Z", "A"}) || !slices.Equal(input.Offset, []float64{1, 2, 0, 0}) {
		t.Fatal(input, p, err)
	}
	for _, bad := range []Value{Text("TRUE"), Text(strings.Repeat("a", 129))} {
		d.fields["B"][5] = bad
		if _, _, err := projectModel(t.Context(), s, d); err == nil {
			t.Fatal("accepted invalid label")
		}
	}
}
