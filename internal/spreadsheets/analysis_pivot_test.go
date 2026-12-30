package spreadsheets

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func pivotRecipe() AnalysisSpec {
	return AnalysisSpec{Schema: AnalysisSchema, ID: "table", Method: "pivot", Range: "A1:G9", Headers: "first", Groups: []string{"A", "B"}, Columns: []string{"C", "D"}, Values: []string{"E"}, DateBins: map[string]string{"C": "quarter"}, Measures: []string{"sum", "count", "mean", "min", "max"}, Totals: true, Calculations: []AnalysisCalculation{{Name: "Profit", Left: "E", Op: "-", Right: "F"}, {Name: "Per unit", Left: "E", Op: "/", Right: "G"}}}
}

func TestPivotIndependentPopulations(t *testing.T) {
	t.Parallel()
	var fixture struct {
		Rows     [][]string
		Expected []struct {
			Group, Column []string
			Field         string
			Drill         []int
			Missing       int
			Estimates     []*float64
		}
	}
	raw, err := os.ReadFile("testdata/analysis_pivot_reference.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	wb := NewWorkbook("History", false)
	sheet := wb.Sheets[0]
	for i, r := range fixture.Rows {
		for j, v := range r {
			sheet.Cells[Cell{i, j}.String()] = v
		}
	}
	spec := pivotRecipe()
	output, err := RunAnalysis(context.Background(), wb, sheet, spec)
	if err != nil {
		t.Fatal(err)
	}
	type key struct{ group, column, field, metric string }
	index := map[key]AnalysisRow{}
	for _, r := range output.Results {
		k := key{strings.Join(r.Group, "/"), strings.Join(r.Column, "/"), r.Field, r.Metric}
		if _, ok := index[k]; ok {
			t.Fatal("duplicate result", k)
		}
		index[k] = r
	}
	if len(index) != 600 || len(fixture.Expected) != 120 {
		t.Fatal(len(index))
	}
	for _, want := range fixture.Expected {
		var shared *int
		for j, estimate := range want.Estimates {
			k := key{strings.Join(want.Group, "/"), strings.Join(want.Column, "/"), want.Field, spec.Measures[j]}
			r, ok := index[k]
			if !ok || r.Missing != want.Missing || r.Count != len(want.Drill) || !slices.Equal(r.sourceRows, want.Drill) {
				t.Fatal(k, r, want)
			}
			if r.Count > 0 {
				if shared != nil && shared != &r.sourceRows[0] {
					t.Fatal("drill slices not shared", k)
				}
				shared = &r.sourceRows[0]
			}
			if estimate == nil {
				if r.Status == "ok" || r.Estimate != nil {
					t.Fatal(k, r)
				}
			} else if r.Status != "ok" || r.Estimate == nil || math.Abs(*r.Estimate-*estimate) > 1e-12+1e-9*math.Abs(*estimate) {
				t.Fatalf("%+v: %+v, want %g", k, r, *estimate)
			}
		}
	}
	if last := output.Results[len(output.Results)-1]; len(last.Group)+len(last.Column) != 0 {
		t.Fatal("missing grand total", last)
	}
}

func pivotInput(n int) *analysisData {
	d := &analysisData{rows: n, firstRow: 11, fields: map[string][]Value{}}
	for _, f := range []string{"A", "B", "C"} {
		d.fields[f] = make([]Value, n)
	}
	for i := 0; i < n; i++ {
		d.fields["A"][i] = Text(strconv.Itoa(i))
		d.fields["B"][i] = Number(float64(i + 1))
		d.fields["C"][i] = Number(1)
	}
	return d
}
func simplePivot() AnalysisSpec {
	return AnalysisSpec{Method: "pivot", Groups: []string{"A"}, Values: []string{"B"}, Measures: []string{"sum"}, ShowAs: "value", Sort: "source"}
}
func pivotResults(t *testing.T, s AnalysisSpec, d *analysisData) []AnalysisRow {
	t.Helper()
	out, err := analyzePivot(context.Background(), s, d)
	if err != nil {
		t.Fatal(err)
	}
	return out
}
func TestPivotDisplayAndDrill(t *testing.T) {
	t.Parallel()
	d := pivotInput(6)
	d.fields["A"] = []Value{Text("x"), Text("y"), Text("x"), Text("z"), Text("w"), Text("z")}
	d.fields["B"] = []Value{Number(1), Number(6), Number(5), Number(2), Number(4), Text("missing")}
	s := simplePivot()
	s.Top, s.Sort, s.Totals = 2, "descending", true
	s.ShowAs = "percent"
	out := pivotResults(t, s, d)
	if len(out) != 4 {
		t.Fatal(out)
	}
	for i, want := range []float64{100.0 / 3, 100.0 / 3, 100.0 / 3, 100} {
		if out[i].Estimate == nil || math.Abs(*out[i].Estimate-want) > 1e-10 {
			t.Fatal(out[i])
		}
	}
	if out[0].Group[0] != "text:x" || out[1].Group[0] != "text:y" || out[2].Group[0] != pivotOther || out[2].Missing != 1 || !slices.Equal(out[2].sourceRows, []int{14, 15}) {
		t.Fatal(out)
	}
	s.ShowAs = "running"
	out = pivotResults(t, s, d)
	for i, want := range []float64{6, 12, 18, 18} {
		if out[i].Estimate == nil || math.Abs(*out[i].Estimate-want) > 1e-10 {
			t.Fatal(out[i])
		}
	}
	if !slices.Equal(out[2].sourceRows, []int{11, 13, 12, 14, 15}) || out[2].Count != 5 || out[2].Missing != 1 {
		t.Fatal(out[2])
	}
	ids, n, err := out[2].Drill(1)
	if err != nil || n != 5 || !slices.Equal(ids, []int{13, 12, 14, 15}) {
		t.Fatal(ids, n, err)
	}
	ids[0] = -1
	if out[2].sourceRows[1] == -1 {
		t.Fatal("mutated drill population")
	}
	s.ShowAs = "value"
	s.Measures = []string{"mean"}
	s.Top = 1
	s.Sort = "ascending"
	out = pivotResults(t, s, d)
	if out[0].Group[0] != "text:y" || *out[1].Estimate != 3 || math.Abs(*out[2].Estimate-3.6) > 1e-12 {
		t.Fatal(out)
	}
}

func TestPivotTypedGroupsAndDateBins(t *testing.T) {
	t.Parallel()
	s := simplePivot()
	d := pivotInput(7)
	d.fields["A"] = []Value{Text("1"), Number(1), Bool(true), Text("TRUE"), {}, Text(""), Error(ErrNA)}
	if got := pivotResults(t, s, d); len(got) != 7 {
		t.Fatal(got)
	}
	d = pivotInput(2)
	d.fields["A"] = []Value{ParseInput("2024-03-31"), ParseInput("2024-04-01")}
	for bin, want := range map[string][]string{"month": {"2024-03", "2024-04"}, "quarter": {"2024-Q1", "2024-Q2"}, "year": {"2024"}} {
		s.DateBins = map[string]string{"A": bin}
		got := pivotResults(t, s, d)
		if len(got) != len(want) {
			t.Fatal(got)
		}
		for i, key := range want {
			if got[i].Group[0] != key {
				t.Fatal(got)
			}
		}
	}
	for _, bad := range []Value{Text("unknown"), {}, Number(math.NaN()), Number(2958466)} {
		d.fields["A"][1] = bad
		if _, err := analyzePivot(context.Background(), s, d); err == nil || !strings.Contains(err.Error(), "A12") {
			t.Fatal(err)
		}
	}
}

func TestPivotLimitsAndCancellation(t *testing.T) {
	t.Parallel()
	s := simplePivot()
	d := pivotInput(50000)
	if rows, err := analyzePivot(context.Background(), s, d); err == nil || rows != nil {
		t.Fatal("expected bounded cardinality")
	}
	s.Top = 3
	out := pivotResults(t, s, d)
	if len(out) != 4 || out[3].Count != 49997 || out[3].Group[0] != pivotOther {
		t.Fatal("bad residual")
	}
	s.Top = 0
	if got := pivotResults(t, s, pivotInput(1024)); len(got) != 1024 {
		t.Fatal(len(got))
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if rows, err := analyzePivot(ctx, s, d); !errors.Is(err, context.Canceled) || rows != nil {
		t.Fatal(rows, err)
	}
}

func TestPivotExclusionsAndExtremes(t *testing.T) {
	t.Parallel()
	s := simplePivot()
	s.Groups = nil
	s.Measures = []string{"sum", "mean", "count"}
	d := pivotInput(5)
	d.fields["B"] = []Value{Number(math.MaxFloat64), Number(math.MaxFloat64), Number(math.NaN()), Number(math.Inf(1)), Error(ErrNA)}
	out := pivotResults(t, s, d)
	if out[0].Estimate != nil || out[0].Status != "overflow" || *out[1].Estimate != math.MaxFloat64 || *out[2].Estimate != 2 || out[1].Missing != 3 {
		t.Fatal(out)
	}
	d.fields["B"] = []Value{Number(1e16), Number(1), Number(-1e16), {}, Text("0")}
	out = pivotResults(t, s, d)
	if *out[0].Estimate != 1 || out[0].Missing != 2 || !reflect.DeepEqual(out[0].sourceRows, []int{11, 12, 13}) {
		t.Fatal(out)
	}
	d.fields["B"] = []Value{Number(1e16 + 2), Number(-1e16), {}, {}, {}}
	if got := pivotResults(t, s, d)[0]; *got.Estimate != 2 {
		t.Fatal("large-offset difference", *got.Estimate)
	}
	d.fields["B"] = []Value{Number(1e16), Number(1), Number(-1e16), {}, Text("0")}
	s.ShowAs = "percent"
	s.Measures = []string{"sum"}
	d.fields["B"][1] = Number(0)
	if r := pivotResults(t, s, d)[0]; r.Estimate != nil || r.Status != "undefined_total" {
		t.Fatal(r)
	}
}

func TestPivotCalculatedExclusionReasons(t *testing.T) {
	t.Parallel()
	d := pivotInput(6)
	d.fields["B"] = []Value{Number(10), {}, Number(3), Number(math.Inf(1)), Number(math.MaxFloat64), Number(math.SmallestNonzeroFloat64)}
	d.fields["C"] = []Value{Number(2), Number(1), Number(0), Number(1), Number(.1), Number(4)}
	s := simplePivot()
	s.Groups = nil
	s.Calculations = []AnalysisCalculation{{Name: "Ratio", Left: "B", Right: "C", Op: "/"}}
	var p AnalysisProfile
	if _, err := runPivot(context.Background(), s, d, &p); err != nil {
		t.Fatal(err)
	}
	if p.Missing["Ratio"] != 5 || !reflect.DeepEqual(p.Excluded["Ratio"], map[string]int{"missingOperand": 1, "nonFiniteOperand": 1, "divisionByZero": 1, "overflow": 1, "underflow": 1}) {
		t.Fatal(p)
	}
	got := pivotResults(t, s, d)[1]
	if got.Count != 1 || got.Missing != 5 || *got.Estimate != 5 || !slices.Equal(got.sourceRows, []int{11}) {
		t.Fatal(got)
	}
}

func TestPivotTopHierarchyAndTypedNames(t *testing.T) {
	t.Parallel()
	d := pivotInput(5)
	d.fields["A"] = []Value{Text("east"), Text("east"), Text("east"), Text("west"), Text("north")}
	d.fields["C"] = []Value{Text("a"), Text("b"), Text("(Other)"), Text("a"), Text("b")}
	d.fields["B"] = []Value{Number(1), Number(2), Number(6), Number(3), Number(4)}
	s := simplePivot()
	s.Groups = []string{"A", "C"}
	s.Totals = true
	s.Top = 2
	s.Sort = "descending"
	got := pivotResults(t, s, d)
	want := []struct {
		path  string
		sum   float64
		drill []int
	}{
		{"text:east/text:(Other)", 6, []int{13}},
		{"text:east/(Other)", 3, []int{11, 12}},
		{"text:east", 9, []int{11, 12, 13}},
		{"text:north/text:b", 4, []int{15}},
		{"text:north", 4, []int{15}},
		{"(Other)", 3, []int{14}},
		{"", 16, []int{11, 12, 13, 14, 15}},
	}
	if len(got) != len(want) {
		t.Fatal(got)
	}
	for i, w := range want {
		r := got[i]
		if strings.Join(r.Group, "/") != w.path || *r.Estimate != w.sum || !slices.Equal(r.sourceRows, w.drill) {
			t.Fatal(i, r, w)
		}
	}
}

func TestPivotValidation(t *testing.T) {
	t.Parallel()
	for _, mutate := range []func(*AnalysisSpec){
		func(s *AnalysisSpec) { s.Top = -1 },
		func(s *AnalysisSpec) { s.Top = 1024 },
		func(s *AnalysisSpec) { s.Groups = nil; s.Sort = "ascending" },
		func(s *AnalysisSpec) { s.Columns = []string{"A"} },
		func(s *AnalysisSpec) { s.Measures = []string{"median"} },
		func(s *AnalysisSpec) { s.Measures = []string{"sum", "sum"} },
		func(s *AnalysisSpec) { s.Measures = []string{"mean"}; s.ShowAs = "running" },
		func(s *AnalysisSpec) { s.Measures = []string{"max"}; s.ShowAs = "percent" },
		func(s *AnalysisSpec) { s.DateBins = map[string]string{"A": "decade"} },
		func(s *AnalysisSpec) { s.DateBins = map[string]string{"B": "year"} },
		func(s *AnalysisSpec) {
			s.Calculations = []AnalysisCalculation{{Name: "B", Left: "B", Right: "C", Op: "+"}}
		},
		func(s *AnalysisSpec) {
			s.Calculations = []AnalysisCalculation{{Name: "Net", Left: "B", Right: "C", Op: "^"}}
		},
		func(s *AnalysisSpec) {
			s.Calculations = []AnalysisCalculation{{Name: "Net", Left: "B", Right: "B9", Op: "-"}}
		},
		func(s *AnalysisSpec) {
			s.Calculations = []AnalysisCalculation{{Name: "Net", Left: "B", Right: "C", Op: "-"}, {Name: "net", Left: "B", Right: "C", Op: "+"}}
		},
		func(s *AnalysisSpec) {
			s.Calculations = []AnalysisCalculation{{Name: strings.Repeat("a", 129), Left: "B", Right: "C", Op: "-"}}
		},
	} {
		s := simplePivot()
		mutate(&s)
		if err := validatePivot(s); err == nil {
			t.Fatal(s)
		}
	}
	d := pivotInput(1)
	d.fields["A"][0] = Text(strings.Repeat("a", 256))
	if _, err := analyzePivot(context.Background(), simplePivot(), d); err == nil {
		t.Fatal("oversized bridge label")
	}
}

func BenchmarkPivotTop50000(b *testing.B) {
	d := pivotInput(50000)
	s := simplePivot()
	s.Top = 10
	s.Sort = "descending"
	s.Totals = true
	s.Measures = []string{"sum", "count", "mean", "min", "max"}
	b.ReportAllocs()
	for b.Loop() {
		rows, err := analyzePivot(context.Background(), s, d)
		if err != nil || len(rows) != 60 {
			b.Fatal(len(rows), err)
		}
	}
}
func BenchmarkPivotRunning1000(b *testing.B) {
	d := pivotInput(50000)
	for i := range d.fields["A"] {
		d.fields["A"][i] = Text(strconv.Itoa(i % 1000))
	}
	s := simplePivot()
	s.ShowAs = "running"
	b.ReportAllocs()
	for b.Loop() {
		rows, err := analyzePivot(context.Background(), s, d)
		if err != nil || len(rows) != 1000 || rows[999].Count != 50000 {
			b.Fatal(len(rows), err)
		}
	}
}

func TestPivotPerColumnRunningAndGrandPercent(t *testing.T) {
	t.Parallel()
	d := pivotInput(4)
	d.fields["A"] = []Value{Text("one"), Text("one"), Text("two"), Text("two")}
	d.fields["C"] = []Value{Bool(false), Bool(true), Bool(false), Bool(true)}
	s := simplePivot()
	s.Columns = []string{"C"}
	s.ShowAs = "running"
	s.Totals = true
	got := pivotResults(t, s, d)
	for i, want := range []float64{1, 2, 3, 4, 6, 10, 4, 6, 10} {
		if *got[i].Estimate != want {
			t.Fatal(i, got[i], want)
		}
	}
	if !slices.Equal(got[3].sourceRows, []int{11, 13}) || !slices.Equal(got[4].sourceRows, []int{12, 14}) {
		t.Fatal(got)
	}
	s.ShowAs = "percent"
	got = pivotResults(t, s, d)
	for i, want := range []float64{10, 20, 30, 30, 40, 70, 40, 60, 100} {
		if math.Abs(*got[i].Estimate-want) > 1e-12 {
			t.Fatal(i, got[i], want)
		}
	}
}

func TestPivotEditedInputsAndExclusions(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("Prices", false)
	sheet := wb.Sheets[0]
	sheet.Cells = map[string]string{"A1": "X", "B1": "=D1*4", "C1": "0", "D1": "3"}
	s := simplePivot()
	s.Schema, s.ID, s.Range, s.Headers = AnalysisSchema, "cost", "A1:C1", "none"
	s.Calculations = []AnalysisCalculation{{Name: "Rate", Left: "B", Op: "/", Right: "C"}}
	before, err := RunAnalysis(context.Background(), wb, sheet, s)
	if err != nil || before.Profile.Excluded["Rate"]["divisionByZero"] != 1 || before.Results[1].Estimate != nil {
		t.Fatal(before, err)
	}
	sheet.Cells["D1"] = "6"
	sheet.Cells["C1"] = "2"
	after, err := RunAnalysis(context.Background(), wb, sheet, s)
	if err != nil || before.Profile.Fingerprint == after.Profile.Fingerprint || *after.Results[1].Estimate != 12 || after.Profile.Missing["Rate"] != 0 {
		t.Fatal(after, err)
	}
}

func analyzePivot(ctx context.Context, s AnalysisSpec, d *analysisData) ([]AnalysisRow, error) {
	return runPivot(ctx, s, d, &AnalysisProfile{})
}
