package pivotengine

import (
	"context"
	"errors"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestExclusions(t *testing.T) {
	d := source([]Value{num(10), {}, num(3), num(math.Inf(1)), num(math.MaxFloat64), num(math.SmallestNonzeroFloat64), txt(""), {Kind: Error, Text: "#N/A"}, txt("0")}, []Value{num(2), num(1), num(0), num(1), num(.1), num(4), num(1), num(1), num(1)})
	s := Spec{Values: []string{"A", "B"}, Measures: []string{"count", "sum"}, Calculations: []Calculation{{"Rate", "A", "/", "B"}, {"Total", "A", "+", "B"}, {"Product", "A", "*", "B"}}}
	r := run(t, s, d)
	if !reflect.DeepEqual(r.Excluded["Rate"], map[string]int{"missingOperand": 4, "nonFiniteOperand": 1, "divisionByZero": 1, "overflow": 1, "underflow": 1}) || !reflect.DeepEqual(r.Excluded["A"], map[string]int{"empty": 1, "emptyString": 1, "error": 1, "nonNumeric": 1, "nonFiniteOperand": 1}) {
		t.Fatal(r.Excluded)
	}
	if *r.Rows[5].Estimate != 5 || r.Rows[5].Missing != 8 || !slices.Equal(r.Rows[5].SourceRows(), []int{2}) || *r.Rows[6].Estimate != 4 || *r.Rows[8].Estimate != 4 {
		t.Fatal(r.Rows)
	}
}

func TestArithmetic(t *testing.T) {
	s := Spec{Values: []string{"A"}, Measures: []string{"sum", "mean", "count"}}
	r := run(t, s, source([]Value{num(math.MaxFloat64), num(math.MaxFloat64), num(math.NaN())})).Rows
	if r[0].Status != "overflow" || r[0].Estimate != nil || *r[1].Estimate != math.MaxFloat64 || *r[2].Estimate != 2 {
		t.Fatal(r)
	}
	r = run(t, s, source([]Value{num(1e16), num(1), num(-1e16)})).Rows
	if *r[0].Estimate != 1 {
		t.Fatal(r)
	}
	s.Measures = []string{"sum", "count"}
	s.ShowAs = "percent"
	r = run(t, s, source([]Value{num(3), num(-3)})).Rows
	if r[0].Status != "undefined_total" || r[0].Estimate != nil || *r[0].Denominator != 0 || *r[1].Estimate != 100 {
		t.Fatal(r)
	}
	r = run(t, s, source([]Value{{}, txt("bad")})).Rows
	if r[0].Status != "insufficient" || r[1].Status != "undefined_total" || *r[1].Raw != 0 {
		t.Fatal(r)
	}
}

func TestDimensions(t *testing.T) {
	s := Spec{Groups: []string{"A"}, Values: []string{"B"}}
	d := source([]Value{{}, txt(""), txt("1"), num(1), {Kind: Bool, Bool: true}, txt("TRUE"), {Kind: Error, Text: "#N/A"}, num(math.Copysign(0, -1)), num(0)}, make([]Value, 9))
	r := run(t, s, d).Rows
	if len(r) != 8 || r[7].Missing != 2 {
		t.Fatal(r)
	}
	for i, k := range []string{"empty:", "text:", "text:1", "number:1", "boolean:TRUE", "text:TRUE", "error:#N/A", "number:0"} {
		if r[i].Group[0] != k {
			t.Fatal(i, r[i])
		}
	}
	for _, bad := range []Value{txt(strings.Repeat("x", 252)), txt("\xff"), num(math.NaN()), {Kind: 44}} {
		if _, err := Run(t.Context(), s, source([]Value{bad}, []Value{num(1)})); err == nil {
			t.Fatal(bad)
		}
	}
	for bin, want := range map[string]string{"year": "2021", "quarter": "2021-Q1", "month": "2021-01", "week": "2020-W53", "day": "2021-01-01"} {
		s.DateBins = map[string]string{"A": bin}
		if got := run(t, s, source([]Value{num(44197.9)}, []Value{num(1)})).Rows[0].Group[0]; got != want {
			t.Fatal(bin, got)
		}
	}
	for _, invalid := range []Value{{}, num(1), num(2958466), num(math.Inf(1)), txt("2024")} {
		if _, err := Run(t.Context(), s, source([]Value{invalid}, []Value{num(1)})); err == nil || !strings.Contains(err.Error(), "A2") {
			t.Fatal(invalid, err)
		}
	}
}

func TestBounds(t *testing.T) {
	s := Spec{Groups: []string{"A"}, Values: []string{"B"}}
	if len(run(t, s, synthetic(1024, 1024)).Rows) != 1024 {
		t.Fatal("boundary")
	}
	reject := func(s Spec, d Source) {
		t.Helper()
		if r, err := Run(t.Context(), s, d); err == nil || r.Rows != nil || r.Excluded != nil {
			t.Fatal("expected atomic failure", s, err)
		}
	}
	reject(s, synthetic(1025, 1025))
	d := synthetic(10, 1)
	for _, change := range []func(*Spec){
		func(s *Spec) { s.Sort = "bad" }, func(s *Spec) { s.ShowAs = "bad" }, func(s *Spec) { s.Groups = nil; s.Top = 1 },
		func(s *Spec) { s.Top = -1 }, func(s *Spec) { s.Top = 1024 }, func(s *Spec) { s.Values = nil },
		func(s *Spec) { s.Measures = []string{"variance"} }, func(s *Spec) { s.Measures = []string{"count", "count"} },
		func(s *Spec) { s.Measures = []string{"mean"}; s.ShowAs = "percent" },
		func(s *Spec) { s.Columns = []string{"A"} }, func(s *Spec) { s.Columns = []string{"Z"} },
		func(s *Spec) { s.DateBins = map[string]string{"A": "hour"} }, func(s *Spec) { s.DateBins = map[string]string{"B": "month"} },
		func(s *Spec) { s.Calculations = []Calculation{{"x", "A", "^", "B"}} },
		func(s *Spec) { s.Calculations = []Calculation{{"b", "A", "/", "B"}} },
		func(s *Spec) { s.Calculations = []Calculation{{"x", "A", "/", "y"}, {"y", "B", "+", "x"}} },
	} {
		bad := s
		change(&bad)
		reject(bad, d)
	}
	for _, ids := range [][]int{{1}, {2, 1}, {0, 1}, {1, 1}} {
		d := synthetic(2, 1)
		d.RowIDs = ids
		reject(s, d)
	}
	reject(s, synthetic(maxRows+1, 1))
	s.Top = 1
	reject(s, synthetic(maxRanks+1, maxRanks+1))
	s.Totals = true
	s.Calculations = []Calculation{{"double", "B", "+", "B"}}
	reject(s, synthetic(500001, 1))
}

func TestCancellationAndDrill(t *testing.T) {
	s := Spec{Values: []string{"B"}, Measures: []string{"sum", "count"}}
	d := synthetic(401, 1)
	r := run(t, s, d).Rows
	if &r[0].SourceRows()[0] != &r[1].SourceRows()[0] {
		t.Fatal("expected shared population")
	}
	for _, offset := range []int{0, 200, 400, 401} {
		ids, total, err := r[0].Drill(offset)
		if err != nil || total != 401 || len(ids) != min(200, 401-offset) {
			t.Fatal(offset, ids, total, err)
		}
		if len(ids) > 0 {
			ids[0] = 0
			if r[0].SourceRows()[offset] != offset+11 {
				t.Fatal("mutable page")
			}
		}
	}
	for _, offset := range []int{-1, 402} {
		if _, _, err := r[1].Drill(offset); err == nil {
			t.Fatal(offset)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	d.Fields["B"] = Column{d.Rows, func(i int) Value {
		if i == 50 {
			cancel()
		}
		return num(1)
	}}
	for range 2 {
		if out, err := Run(ctx, s, d); !errors.Is(err, context.Canceled) || out.Rows != nil {
			t.Fatal(err)
		}
	}
}
