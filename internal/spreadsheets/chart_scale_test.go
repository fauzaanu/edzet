package spreadsheets

import (
	"encoding/json"
	"math"
	"slices"
	"strings"
	"testing"
)

func scalePtr[T any](v T) *T { return &v }

func scalePreview(t *testing.T, values ...string) *ChartPreview {
	t.Helper()
	wb := NewWorkbook("Data", false)
	s := wb.Sheets[0]
	s.Cells = map[string]string{"D5": "Day", "F5": "Revenue"}
	for i, v := range values {
		s.Cells[Cell{5 + i, 5}.String()] = v
	}
	p, err := PreviewChart(wb, s, Chart{Type: "line", ID: "trend", Range: "D5:D10,F5:F10", Headers: "first"})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestChartScaleValidation(t *testing.T) {
	t.Parallel()
	if err := (*ChartScale)(nil).Validate("pie", ""); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"line", "column", "horizontal", "area"} {
		if err := (&ChartScale{Min: scalePtr(0.), Crossing: scalePtr(0.), Decimals: scalePtr(0), Grid: "auto"}).Validate(kind, "grouped"); err != nil {
			t.Fatal(kind, err)
		}
	}
	for _, tc := range []struct {
		kind, mode string
		s          ChartScale
	}{
		{"combo", "", ChartScale{}}, {"step", "", ChartScale{}}, {"line", "stacked", ChartScale{}},
		{"column", "percent", ChartScale{}}, {"area", "", ChartScale{LogBase: 10}},
		{"horizontal", "", ChartScale{Min: scalePtr(1.)}}, {"column", "", ChartScale{Max: scalePtr(-1.)}},
		{"area", "", ChartScale{Crossing: scalePtr(1.)}}, {"line", "", ChartScale{Min: scalePtr(2.), Max: scalePtr(2.)}},
		{"line", "", ChartScale{Min: scalePtr(1.), Crossing: scalePtr(0.)}},
		{"line", "", ChartScale{Min: scalePtr(math.Inf(1))}}, {"line", "", ChartScale{Max: scalePtr(math.NaN())}},
		{"line", "", ChartScale{LogBase: 1}}, {"line", "", ChartScale{LogBase: 1001}}, {"line", "", ChartScale{LogBase: math.NaN()}},
		{"line", "", ChartScale{LogBase: 2, Crossing: scalePtr(0.)}}, {"line", "", ChartScale{LogBase: 10, Min: scalePtr(0.)}},
		{"line", "", ChartScale{Grid: "never"}}, {"line", "", ChartScale{Format: "<script>"}},
		{"line", "", ChartScale{Decimals: scalePtr(-1)}}, {"line", "", ChartScale{Decimals: scalePtr(7)}},
	} {
		if err := tc.s.Validate(tc.kind, tc.mode); err == nil {
			t.Errorf("accepted invalid scale %#v", tc)
		}
	}
}

func TestChartScaleLinear(t *testing.T) {
	t.Parallel()
	p := scalePreview(t, "1", "2", "3")
	s := &ChartScale{Min: scalePtr(1.), Max: scalePtr(6.), Crossing: scalePtr(2.), Grid: "off", Format: "currency", Decimals: scalePtr(1)}
	a, err := s.Resolve("line", "", p)
	if err != nil {
		t.Fatal(err)
	}
	if a.Grid || a.Crossing != 2 || a.Position(a.Crossing) != .2 || !slices.Equal(a.Ticks, []float64{1, 2, 3, 4, 5, 6}) || a.Labels[1] != "MVR 2.0" {
		t.Fatal(a)
	}
	*s.Decimals = 3
	*s.Min = -100
	if a.Min != 1 || a.Label(-1234.51) != "-MVR 1,234.5" {
		t.Fatal("resolved axis mutated", a)
	}
	for _, tc := range []struct{ format, want string }{
		{"", "1.25"}, {"number", "1.25"}, {"percent", "125.00%"}, {"currency", "MVR 1.25"}, {"scientific", "1.25e+00"},
	} {
		a, err := (&ChartScale{Format: tc.format}).Resolve("column", "", p)
		if err != nil || a.Label(1.25) != tc.want || a.Crossing != 0 || !a.Grid || a.Min != 0 {
			t.Fatal(tc, a, err)
		}
	}
}

func TestChartScaleLogarithmic(t *testing.T) {
	t.Parallel()
	p := scalePreview(t, "1", "=1/0", "100", "1000")
	a, err := (&ChartScale{LogBase: 10}).Resolve("line", "", p)
	if err != nil || !slices.Equal(a.Ticks, []float64{1, 10, 100, 1000}) || a.Crossing != 1 || math.Abs(a.Position(10)-1./3) > 1e-14 {
		t.Fatal(a, err)
	}
	for _, base := range []float64{2, math.E, 1000} {
		a, err := (&ChartScale{LogBase: base, Min: scalePtr(.1), Max: scalePtr(1e4), Crossing: scalePtr(10.)}).Resolve("line", "", p)
		if err != nil || a.Crossing != 10 || math.Abs(a.Position(a.Crossing)-.4) > 1e-14 {
			t.Fatal(base, a, err)
		}
	}
	for _, bad := range []string{"0", "-2", "=2-2"} {
		_, err := (&ChartScale{LogBase: 10}).Resolve("line", "", scalePreview(t, "1", "#N/A", "", bad))
		if err == nil || !strings.Contains(err.Error(), "F9:") || !strings.Contains(err.Error(), "positive") {
			t.Fatal(bad, err)
		}
	}
}

func TestChartScaleRefusesMisleadingAxes(t *testing.T) {
	t.Parallel()
	p := scalePreview(t, "10", "30", "0")
	for _, tc := range []struct {
		s    ChartScale
		want string
	}{
		{ChartScale{Max: scalePtr(20.)}, "F7:"},
		{ChartScale{Min: scalePtr(1.)}, "F8:"},
		{ChartScale{Crossing: scalePtr(40.)}, "crossing"},
		{ChartScale{Max: scalePtr(1e20), Format: "currency"}, "too long"},
		{ChartScale{Max: scalePtr(math.MaxFloat64), Format: "percent"}, "overflow"},
	} {
		if _, err := tc.s.Resolve("line", "", p); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatal(tc, err)
		}
	}
	if _, err := (&ChartScale{Decimals: scalePtr(0)}).Resolve("line", "", scalePreview(t, "0.1", "0.2")); err == nil || !strings.Contains(err.Error(), "coincide") {
		t.Fatal(err)
	}
}

func TestChartScaleNeverLabelsPositiveLogTicksAsZero(t *testing.T) {
	t.Parallel()
	_, err := (&ChartScale{LogBase: 10, Format: "number"}).Resolve("line", "", scalePreview(t, "0.001", "1"))
	if err == nil || !strings.Contains(err.Error(), "rounds to zero") {
		t.Fatal(err)
	}
}

func TestChartScaleExtremePositions(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ lo, hi, base float64 }{
		{0, 0, 0}, {0, math.SmallestNonzeroFloat64, 0},
		{-math.MaxFloat64, math.MaxFloat64, 0},
		{math.SmallestNonzeroFloat64, math.MaxFloat64, 2},
		{math.MaxFloat64, math.MaxFloat64, 10}, {math.SmallestNonzeroFloat64, math.SmallestNonzeroFloat64, 10},
	} {
		p := &ChartPreview{Min: &tc.lo, Max: &tc.hi}
		a, err := (&ChartScale{LogBase: tc.base}).Resolve("line", "", p)
		if err != nil || a.Min > tc.lo || a.Max < tc.hi || a.Position(a.Min) != 0 || a.Position(a.Max) != 1 || len(a.Ticks) > 10 || len(a.Ticks) < 2 {
			t.Fatal(tc, a, err)
		}
		if _, err := json.Marshal(a); err != nil {
			t.Fatal(tc, err)
		}
		last := -1.
		for _, tick := range a.Ticks {
			f := a.Position(tick)
			if !(f > last && f <= 1) {
				t.Fatal(tc, a, tick, f)
			}
			last = f
		}
	}
}
