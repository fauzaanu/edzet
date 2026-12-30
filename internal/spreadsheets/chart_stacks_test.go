package spreadsheets

import (
	"strings"
	"testing"
)

func TestSignedChartStacks(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("Data", true)
	sheet := wb.Sheets[0]
	sheet.Cells = map[string]string{
		"A1": "Month", "B1": "Total", "C1": "ޚަރަދު", "D1": "Refunds",
		"A2": "Jan", "B2": "2", "C2": "6", "D2": "-1",
		"A3": "Feb", "B3": "4", "C3": "-3", "D3": "-1",
		"A4": "މާލެ", "B4": "0", "C4": "0", "D4": "0",
		"A5": "Apr", "B5": "3", "C5": "=1/0", "D5": "2",
		"A6": "May", "B6": "1", "C6": "3", "D6": "2"}
	for _, kind := range []string{"column", "horizontal", "area", "step", "line", "doughnut"} {
		for _, mode := range []string{"grouped", "stacked", "percent"} {
			chart := Chart{ID: "c", Schema: 2, Type: kind, Range: "A1:D6", Stacking: mode}
			if kind == "doughnut" {
				if ValidateChart(chart) == nil {
					t.Fatal("accepted stacked doughnut")
				}
				if mode != "grouped" {
					continue
				}
				chart.Stacking = ""
				chart.Range = "A1:B6"
			}
			p, err := PreviewChart(wb, sheet, chart)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "percent" {
				cols := p.plot.columns
				if cols[0].end[0] != 25 || cols[1].base[0] != 25 || cols[1].end[0] != 100 || cols[2].end[1] != -100 || cols[2].base[1] != -75 || cols[2].end[2] != 0 || cols[2].base[3] != 60 || p.Excluded["error"] != 1 {
					t.Fatalf("bad signed proportions: %+v", cols)
				}
			}
			data := testSVG(t, chart, sheet.Cells)
			if strings.Contains(string(data), "NaN") || strings.Contains(string(data), "Inf") {
				t.Fatal("nonfinite SVG")
			}
			if mode == "percent" && !strings.Contains(string(data), "25%") {
				t.Fatal("missing share")
			}
			if kind == "doughnut" && !strings.Contains(string(data), `r="76"`) {
				t.Fatal("ring missing")
			}
		}
	}
}

func TestChartStackOverflow(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("Data", false)
	s := wb.Sheets[0]
	s.Cells = map[string]string{"B1": "1e308", "C1": "1e308"}
	_, err := PreviewChart(wb, s, Chart{ID: "c", Type: "column", Stacking: "stacked", Range: "A1:C1"})
	if err == nil || !strings.Contains(err.Error(), "C1") {
		t.Fatalf("overflow: %v", err)
	}
}
