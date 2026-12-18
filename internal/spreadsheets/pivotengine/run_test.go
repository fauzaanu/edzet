package pivotengine

import (
	"encoding/json"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func num(x float64) Value { return Value{Kind: Number, Num: x} }
func txt(s string) Value  { return Value{Kind: Text, Text: s} }
func source(cols ...[]Value) Source {
	d := Source{FirstRow: 2, Rows: len(cols[0]), Fields: map[string]Column{}}
	for i, c := range cols {
		d.Fields[string(rune('A'+i))] = Column{len(c), func(i int) Value { return c[i] }}
	}
	return d
}

func run(t testing.TB, s Spec, d Source) Result {
	t.Helper()
	r, err := Run(t.Context(), s, d)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestExistingReference(t *testing.T) {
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
	data, err := os.ReadFile("../testdata/analysis_pivot_reference.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	cols := make([][]Value, 7)
	for _, row := range fixture.Rows[1:] {
		for j, v := range row {
			x := txt(v)
			switch {
			case j == 2:
				day, err := time.Parse(time.DateOnly, v)
				if err != nil {
					t.Fatal(err)
				}
				x = num(float64(day.Unix()/86400 + 25569))
			case v == "":
				x = Value{}
			case v == "#N/A":
				x = Value{Kind: Error, Text: v}
			case j > 3:
				n, err := strconv.ParseFloat(v, 64)
				if err != nil {
					t.Fatal(err)
				}
				x = num(n)
			}
			cols[j] = append(cols[j], x)
		}
	}
	s := Spec{Groups: []string{"A", "B"}, Columns: []string{"C", "D"}, Values: []string{"E"}, Measures: []string{"sum", "count", "mean", "min", "max"}, DateBins: map[string]string{"C": "quarter"}, Totals: true, Calculations: []Calculation{{"Profit", "E", "-", "F"}, {"Per unit", "E", "/", "G"}}}
	result := run(t, s, source(cols...))
	type key struct{ g, c, f, m string }
	rows := map[key]Row{}
	for _, r := range result.Rows {
		rows[key{strings.Join(r.Group, "/"), strings.Join(r.Column, "/"), r.Field, r.Metric}] = r
	}
	if len(rows) != 600 || len(result.Rows) != 600 || len(fixture.Expected) != 120 {
		t.Fatal(len(rows))
	}
	for _, e := range fixture.Expected {
		for j, v := range e.Estimates {
			k := key{strings.Join(e.Group, "/"), strings.Join(e.Column, "/"), e.Field, s.Measures[j]}
			r, ok := rows[k]
			if !ok || r.Count != len(e.Drill) || r.Missing != e.Missing || !slices.Equal(r.SourceRows(), e.Drill) {
				t.Fatal(k, r, e)
			}
			if v == nil {
				if r.Estimate != nil || r.Status != "insufficient" {
					t.Fatal(k, r)
				}
			} else if r.Status != "ok" || r.Estimate == nil || math.Abs(*r.Estimate-*v) > 1e-12+1e-9*math.Abs(*v) {
				t.Fatal(k, r, *v)
			}
		}
	}
}

func TestHierarchy(t *testing.T) {
	d := source([]Value{txt("މާލެ"), txt("މާލެ"), txt("މާލެ"), txt("W"), txt("N")}, []Value{txt("a"), txt("b"), txt(Other), txt("a"), txt("b")}, []Value{num(1), num(2), num(6), num(3), num(4)})
	d.RowIDs = []int{8, 11, 12, 14, 19}
	s := Spec{Groups: []string{"A", "B"}, Values: []string{"C"}, Top: 2, Sort: "descending", Totals: true, ShowAs: "running"}
	got := run(t, s, d).Rows
	want := []struct {
		label      string
		raw, value float64
		ids        []int
	}{
		{"text:މާލެ/text:(Other)", 6, 6, []int{12}},
		{"text:މާލެ/(Other)", 3, 9, []int{12, 8, 11}},
		{"text:މާލެ", 9, 9, []int{8, 11, 12}},
		{"text:N/text:b", 4, 13, []int{12, 8, 11, 19}},
		{"text:N", 4, 4, []int{19}},
		{"(Other)", 3, 16, []int{12, 8, 11, 19, 14}},
		{"", 16, 16, []int{8, 11, 12, 14, 19}},
	}
	if len(got) != len(want) {
		t.Fatal(got)
	}
	for i, w := range want {
		r := got[i]
		if strings.Join(r.Group, "/") != w.label || *r.Raw != w.raw || *r.Estimate != w.value || !slices.Equal(r.SourceRows(), w.ids) {
			t.Fatal(i, r, w)
		}
	}
}

func TestRunningAndPercent(t *testing.T) {
	d := source([]Value{txt("a"), txt("a"), txt("b"), txt("b")}, []Value{num(1), num(2), num(1), num(2)}, []Value{num(1), num(2), num(3), num(4)})
	s := Spec{Groups: []string{"A"}, Columns: []string{"B"}, Values: []string{"C"}, ShowAs: "running", Totals: true}
	got := run(t, s, d).Rows
	for i, v := range []float64{1, 2, 3, 4, 6, 10, 4, 6, 10} {
		if *got[i].Estimate != v {
			t.Fatal(i, got[i])
		}
	}
	s.ShowAs = "percent"
	got = run(t, s, d).Rows
	for i, v := range []float64{10, 20, 30, 30, 40, 70, 40, 60, 100} {
		if *got[i].Estimate != v || *got[i].Denominator != 10 {
			t.Fatal(i, got[i])
		}
	}
}

func TestSQLiteWindows(t *testing.T) {
	var f struct {
		Rows     [][]any
		Expected []struct {
			Label, Month, Field   string
			Raw, Percent, Running *float64
			N, Missing, Seen      int
			IDs, Cumulative       []int
		}
	}
	b, err := os.ReadFile("testdata/windows.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	var ids []int
	var regions, dates, amount, units []Value
	for _, row := range f.Rows {
		ids = append(ids, int(row[0].(float64)))
		regions = append(regions, txt(row[1].(string)))
		date, err := time.Parse(time.DateOnly, row[2].(string))
		if err != nil {
			t.Fatal(err)
		}
		dates = append(dates, num(float64(date.Unix()/86400+25569)))
		x := Value{}
		if row[3] != nil {
			x = num(row[3].(float64))
		}
		amount = append(amount, x)
		units = append(units, num(row[4].(float64)))
	}
	d := source(regions, dates, amount, units)
	d.RowIDs = ids
	s := Spec{Groups: []string{"A"}, Columns: []string{"B"}, DateBins: map[string]string{"B": "month"}, Values: []string{"C"}, Calculations: []Calculation{{"ratio", "C", "/", "D"}}, Top: 2, Sort: "descending"}
	equal := func(a, b *float64) bool {
		if a == nil || b == nil {
			return a == b
		}
		return math.Abs(*a-*b) <= 1e-12+1e-9*math.Abs(*b)
	}
	for _, mode := range []string{"value", "running", "percent"} {
		s.ShowAs = mode
		rows := run(t, s, d).Rows
		if len(rows) != len(f.Expected) {
			t.Fatal(len(rows))
		}
		for i, r := range rows {
			e := f.Expected[i]
			value, drill, missing := e.Raw, e.IDs, e.Missing
			if mode == "running" {
				value, drill, missing = e.Running, e.Cumulative, e.Seen-len(e.Cumulative)
			}
			if mode == "percent" {
				value = e.Percent
			}
			if r.Group[0] != e.Label || r.Column[0] != e.Month || r.Field != e.Field || !equal(r.Raw, e.Raw) || !equal(r.Estimate, value) || r.Count != len(drill) || r.Missing != missing || !slices.Equal(r.SourceRows(), drill) || (r.Status == "ok") != (value != nil) {
				t.Fatalf("%s row %d: got %+v, want %+v", mode, i, r, e)
			}
		}
	}
}
