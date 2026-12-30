package spreadsheets

import (
	"slices"
	"strings"
	"testing"
)

func rowChartFixture(t *testing.T) (*Workbook, Chart) {
	t.Helper()
	wb := NewWorkbook("Summary", false)
	wb.Sheets[0].Cells["A1"] = "7"
	source, err := wb.AddSheet("Data މާލެ", true, -1)
	if err != nil {
		t.Fatal(err)
	}
	source.Cells = map[string]string{
		"C7": "Month", "D7": "Jan", "E7": "Feb", "F7": "މާލެ", "G7": "Apr", "H7": "May",
		"C8": "ޚަރަދު", "D8": "2", "E8": "=1/0", "F8": "0", "G8": "=D8*3", "H8": "=Summary!A1+G8",
		"C9": "Sales", "D9": "5", "E9": "4", "H9": "9",
	}
	return wb, Chart{Schema: 2, ID: "trend", SourceSheet: source.Name, Orientation: "rows", Type: "column", Range: "C7:H9", Theme: "ocean"}
}

func TestChartOrientationRowDrillAndReopen(t *testing.T) {
	t.Parallel()
	wb, c := rowChartFixture(t)
	owner := wb.Sheets[0]
	owner.Charts = []Chart{c}
	p, err := PreviewChart(wb, owner, c)
	if err != nil {
		t.Fatal(err)
	}
	if p.Range != "C7:H9" || p.Cells != 18 || p.Rows != 5 || p.Series != 2 || !p.Header || p.Orientation != "rows" || p.Included != 7 || p.SourceSheet != c.SourceSheet || p.Fields[0].Column != "7" || p.Fields[1].Column != "8" || p.Fields[2].Column != "9" {
		t.Fatal(p)
	}
	if p.columns[0].name != "ޚަރަދު" || p.columns[1].name != "Sales" || p.Diagnostics[0].Ref != "E8" || p.Diagnostics[1].Ref != "F9" || p.Diagnostics[2].Ref != "G9" || !strings.Contains(exclusionLocations(p), "F9:G9") {
		t.Fatal(p.Diagnostics, exclusionLocations(p))
	}
	page, err := p.Page(t.Context(), 3, 1, 3)
	if err != nil || page.FirstRow != 5 || page.Orientation != "rows" || page.NextOffset == nil || *page.NextOffset != 4 || page.Columns[0].Column != "8" || page.Columns[1].Column != "9" || !slices.Equal(page.Labels, []string{"Feb", "މާލެ", "Apr"}) {
		t.Fatal(page, err)
	}
	values := page.Columns[0].Values
	if values[0] != nil || page.Columns[0].Gaps[0] != "error" || *values[1] != 0 || *values[2] != 6 {
		t.Fatal(page.Columns)
	}
	end, err := p.Page(t.Context(), 4, 4, 10)
	if err != nil || end.NextOffset != nil || end.FirstRow != 8 || *end.Columns[0].Values[0] != 13 {
		t.Fatal(end, err)
	}
	if wb.Sheets[1].Cells["H8"] != "=Summary!A1+G8" {
		t.Fatal("rewrote source formula")
	}
	stored, err := Stored(wb)
	if err != nil {
		t.Fatal(err)
	}
	wb = FromStored(stored)
	wb.Sheets[0].Cells["A1"] = "20"
	restored := wb.Sheets[0].Charts[0]
	refreshed, err := PreviewChart(wb, wb.Sheets[0], restored)
	if err != nil || restored.Orientation != "rows" || refreshed.Fingerprint == p.Fingerprint || refreshed.columns[0].values[4] != 26 {
		t.Fatal(restored, refreshed, err)
	}
}

func TestChartOrientationHeadersAndWideSources(t *testing.T) {
	t.Parallel()
	wb, c := rowChartFixture(t)
	c.Headers = "none"
	p, err := PreviewChart(wb, wb.Sheets[0], c)
	if err != nil || p.Rows != 6 || p.Header || p.firstRow != 2 || p.Diagnostics[0].Ref != "C8" || p.labels[0] != "Month" {
		t.Fatal(p, err)
	}
	c.Headers = "auto"
	wb.Sheets[1].Cells["C9"] = "90"
	p, err = PreviewChart(wb, wb.Sheets[0], c)
	if err != nil || p.Header || p.columns[1].values[0] != 90 {
		t.Fatal(p, err)
	}
	c.Headers = "first"
	p, err = PreviewChart(wb, wb.Sheets[0], c)
	if err != nil || !p.Header || p.columns[1].name != "90" || !strings.Contains(p.Summary, "first column is a header") {
		t.Fatal(p, err)
	}
	c.Range = "C8:H8"
	p, err = PreviewChart(wb, wb.Sheets[0], c)
	if err != nil || p.Series != 1 || p.Rows != 5 || p.labels[4] != "5" || p.columns[0].values[4] != 13 {
		t.Fatal(p, err)
	}
	c.Range = "A1000000:XFD1000001"
	wb.Sheets[1].Cells["XFD1000001"] = "450"
	p, err = PreviewChart(wb, wb.Sheets[0], c)
	if err != nil || p.Rows != 16383 || p.Range != c.Range || p.Fields[1].Column != "1000001" {
		t.Fatal(p, err)
	}
	tail, err := p.Page(t.Context(), 1, p.Rows-1, 1)
	if err != nil || tail.FirstRow != 16384 || tail.Columns[0].Column != "1000001" || *tail.Columns[0].Values[0] != 450 {
		t.Fatal(tail, err)
	}
	c.Range = "A1:B1048576"
	if _, err = PreviewChart(wb, wb.Sheets[0], c); err == nil {
		t.Fatal("unbounded source row count")
	}
	c.Range = "A1:XFD7"
	if _, err = PreviewChart(wb, wb.Sheets[0], c); err == nil {
		t.Fatal("source exceeded cell budget")
	}
}

func TestChartOrientationRefusalsAndStalePreview(t *testing.T) {
	t.Parallel()
	wb, c := rowChartFixture(t)
	for _, kind := range []string{"bubble", "scatter", "combo"} {
		bad := c
		bad.Type = kind
		if err := ValidateChart(bad); err == nil || !strings.Contains(err.Error(), "orientation") {
			t.Fatal(kind, err)
		}
	}
	for _, change := range []func(*Chart){
		func(c *Chart) { c.Orientation = "sideways" },
		func(c *Chart) { c.Range = "C7:D9,G7:H9" },
		func(c *Chart) { c.Points = []ChartPoint{{Column: "D", Category: "Jan", Color: "#335577"}} },
		func(c *Chart) { c.Series = []ChartSeries{{Column: "D"}} },
		func(c *Chart) { c.Extra = map[string]any{"orientation": "rows"} },
		func(c *Chart) { c.Type = "line"; c.Spacing = "elapsed"; c.Range = "D8:H8" },
	} {
		bad := c
		change(&bad)
		if ValidateChart(bad) == nil {
			t.Fatal(bad)
		}
	}
	p, err := PreviewChart(wb, wb.Sheets[0], c)
	if err != nil {
		t.Fatal(err)
	}
	c.Orientation = "columns"
	if _, err := ChartSVG(c, p); err == nil {
		t.Fatal("used stale transposed preview")
	}
	cols, err := PreviewChart(wb, wb.Sheets[0], c)
	if err != nil {
		t.Fatal(err)
	}
	c.Orientation = ""
	implicit, err := PreviewChart(wb, wb.Sheets[0], c)
	if err != nil || implicit.Fingerprint != cols.Fingerprint || implicit.Fingerprint == p.Fingerprint {
		t.Fatal(err)
	}
}

func TestChartOrientationErrorsUsePhysicalCells(t *testing.T) {
	t.Parallel()
	wb, c := rowChartFixture(t)
	s := wb.Sheets[1]
	check := func(ref string) {
		t.Helper()
		_, err := PreviewChart(wb, wb.Sheets[0], c)
		if err == nil || !strings.Contains(err.Error(), ref+":") {
			t.Fatal(ref, err)
		}
	}
	c.Type = "line"
	c.Scale = &ChartScale{LogBase: 10}
	check("F8")
	c.Scale = &ChartScale{Max: scalePtr(10.)}
	check("H8")
	c.Scale = nil
	c.Spacing = "elapsed"
	check("D7")
	for i, date := range []string{"2024-01-01", "2024-01-02", "2024-01-05", "2024-01-06", "2024-01-09"} {
		s.Cells[Cell{6, i + 3}.String()] = date
	}
	p, err := PreviewChart(wb, wb.Sheets[0], c)
	if err != nil || p.elapsed[4]-p.elapsed[0] != 8 {
		t.Fatal(p, err)
	}
	c.Spacing = ""
	c.Type = "pie"
	s.Cells["D8"] = "-1"
	check("D8")
	c.Type = "area"
	c.Stacking = "stacked"
	s.Cells["D8"], s.Cells["D9"] = "1e308", "1e308"
	check("D9")
}

func TestChartOrientationSVG(t *testing.T) {
	t.Parallel()
	wb, c := rowChartFixture(t)
	for _, kind := range []string{"column", "horizontal", "line", "area", "step", "pie", "doughnut"} {
		c.Type = kind
		p, err := PreviewChart(wb, wb.Sheets[0], c)
		if err != nil {
			t.Fatal(kind, err)
		}
		data, err := ChartSVG(c, p)
		if err != nil {
			t.Fatal(kind, err)
		}
		for _, want := range []string{"H8 · May · 13", "error E8", "މާލެ", "ޚަރަދު", "5 columns"} {
			if !strings.Contains(string(data), want) {
				t.Errorf("%s missing %s", kind, want)
			}
		}
		if kind == "pie" || kind == "doughnut" {
			if !strings.Contains(string(data), "unusedSeries D9:H9") || *p.Denominator != 21 {
				t.Fatal(kind, exclusionLocations(p), *p.Denominator)
			}
		} else if !strings.Contains(string(data), "blank F9:G9") {
			t.Fatal(kind, exclusionLocations(p))
		}
	}
}
