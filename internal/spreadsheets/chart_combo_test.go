package spreadsheets

import (
	"math"
	"strings"
	"testing"
)

func monthlyCombo() (*Workbook, Chart) {
	wb := NewWorkbook("Monthly", true)
	wb.Sheets[0].Cells = map[string]string{"A1": "Month", "B1": "އަދަދު", "C1": "Rate", "D1": "Plan", "A2": "Jan", "B2": "1200", "C2": "2", "D2": "900", "A3": "Feb", "B3": "800", "C3": "=1/0", "D3": "700", "A4": "Mar", "B4": "1300", "C4": "6", "D4": "1000", "A5": "Apr", "B5": "1560", "C5": "8", "D5": "1400"}
	return wb, Chart{Schema: 2, ID: "sales", Title: "Monthly totals and rate", Type: "combo", Range: "A1:D5", PrimaryTitle: "Revenue (MVR)", SecondaryTitle: "Rate (%)", Series: []ChartSeries{{Column: "C", Mark: "line", Color: "#7839BF", Axis: "secondary", Trend: true, Error: 1}, {Column: "D", Mark: "area"}}}
}

func TestComboScalesAndExport(t *testing.T) {
	t.Parallel()
	wb, c := monthlyCombo()
	s := wb.Sheets[0]
	s.Charts = []Chart{c}
	stored, err := Stored(wb)
	if err != nil {
		t.Fatal(err)
	}
	wb = FromStored(stored)
	s = wb.Sheets[0]
	c = s.Charts[0]
	p, err := PreviewChart(wb, s, c)
	if err != nil {
		t.Fatal(err)
	}
	axes := p.Axes
	fit := axes.Layers[1].Fit
	if len(axes.Layers) != 3 || axes.Primary[len(axes.Primary)-1] != 2000 || axes.Secondary[len(axes.Secondary)-1] != 10 || fit.Count != 3 || fit.Start != 0 || fit.End != 3 || math.Abs(fit.First-2) > 1e-12 || math.Abs(fit.Last-8) > 1e-12 {
		t.Fatalf("%+v fit=%+v", axes, fit)
	}
	svg := string(testSVG(t, c, s.Cells))
	for _, want := range []string{"Rate (%)", "Revenue (MVR)", "Linear fit · 3 observations", "Right · line · fit ±1", "Left · area", "#7839BF", "error C3."} {
		if !strings.Contains(svg, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(svg, "NaN") || strings.Contains(svg, "Inf") {
		t.Fatal("nonfinite geometry")
	}
}

func TestComboRefusesInvalidOverrides(t *testing.T) {
	t.Parallel()
	wb, c := monthlyCombo()
	for _, bad := range []ChartSeries{{Column: "A"}, {Column: "E"}, {Column: "B", Color: "url(#image)"}, {Column: "B", Error: -1}, {Column: "B", Mark: "script"}, {Column: "B", Axis: "third"}, {Column: "D"}} {
		c.Series[0] = bad
		if ValidateChart(c) == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	c.Series = []ChartSeries{{Column: "C", Trend: true}}
	c.Range = "A1:D3"
	if _, err := PreviewChart(wb, wb.Sheets[0], c); err == nil {
		t.Fatal("fit with one observation")
	}
}

func TestComboStackedAreas(t *testing.T) {
	t.Parallel()
	wb, c := monthlyCombo()
	s := wb.Sheets[0]
	c.Stacking = "stacked"
	c.Series = append(c.Series, ChartSeries{Column: "B", Mark: "area"})
	c.Range = "A1:E5"
	s.Cells["E1"] = "Count"
	s.Cells["E2"] = "70"
	s.Cells["E3"] = "300"
	s.Cells["E4"] = "250"
	s.Cells["E5"] = "440"
	for _, mode := range []string{"positive", "signed", "axes"} {
		if mode == "signed" {
			s.Cells["D3"] = "-700"
			s.Cells["B4"] = "-1300"
			s.Cells["D4"] = "-1000"
		}
		if mode == "axes" {
			c.Series = append(c.Series, ChartSeries{Column: "E", Mark: "area", Axis: "secondary"})
		}
		p, err := PreviewChart(wb, s, c)
		if err != nil {
			t.Fatal(err)
		}
		page, err := p.Page(t.Context(), 0, 0, 4)
		if err != nil {
			t.Fatal(err)
		}
		d := page.Columns[2]
		if *d.Values[0] != 900 || *d.Base[0] != 1200 || *d.End[0] != 2100 || *page.Columns[3].Base[0] != 0 || *page.Columns[3].End[0] != 70 || *page.Columns[1].End[0] != 2 {
			t.Fatal("wrong stack or population")
		}
		if mode != "positive" && (*d.Base[1] != 0 || *d.End[1] != -700 || *d.End[2] != -2300) {
			t.Fatal("negative stack mixed signs")
		}
		svg, err := ChartSVG(c, p)
		if err != nil || !strings.Contains(string(svg), "area · stacked") {
			t.Fatal(err)
		}
	}
	c.Series[1].Axis = "secondary"
	c.Series = c.Series[:3]
	if ValidateChart(c) == nil {
		t.Fatal("accepted a stack split across axes")
	}
	c.Range = "#REF!"
	s.Charts = []Chart{c}
	if _, err := Stored(wb); err != nil {
		t.Fatal(err)
	}
}
