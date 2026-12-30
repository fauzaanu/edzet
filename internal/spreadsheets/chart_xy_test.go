package spreadsheets

import (
	"strings"
	"testing"
)

func TestXYBindingsAndArea(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("Data", true)
	s := wb.Sheets[0]
	s.Cells = map[string]string{
		"A1": "X", "B1": "އަދަދު", "C1": "Size", "D1": "Time", "E1": "Rate",
		"A2": "1", "B2": "12", "C2": "1", "D2": "3", "E2": "6",
		"A3": "2", "B3": "5", "C3": "4", "D3": "11", "E3": "10",
		"A4": "3", "B4": "=1/0", "C4": "25", "D4": "13", "E4": "5",
		"A5": "10", "B5": "7", "C5": "2", "D5": "7", "E5": "13"}
	for _, mark := range []string{"points", "straight", "smooth", "hidden", "bubble"} {
		c := Chart{Schema: 2, Type: "scatter", ID: "xy", Range: "A1:E5", PrimaryTitle: "Revenue", SecondaryTitle: "Time", Series: []ChartSeries{{Column: "B", XColumn: "A", Mark: mark}, {Column: "E", XColumn: "D", Mark: mark, Color: "#974758"}}}
		if mark == "hidden" {
			for i := range c.Series {
				c.Series[i].HideMarkers = true
				c.Series[i].Mark = "straight"
			}
		}
		if mark == "bubble" {
			c.Type = "bubble"
			c.Series = []ChartSeries{{Column: "B", XColumn: "A", SizeColumn: "C"}}
		}
		p, err := PreviewChart(wb, s, c)
		if err != nil {
			t.Fatal(err)
		}
		if p.Excluded["error"] != 1 || p.Included != len(c.Series)*4-1 || p.Diagnostics[0].Ref != "B4" {
			t.Fatal(p)
		}
		if mark == "bubble" {
			if p.xy.maxSize != 4 || bubbleRadius(4, 4) != 2*bubbleRadius(1, 4) {
				t.Fatal("bubble area scaling")
			}
		} else if p.xy.layers[1].x[3] != 7 || p.xy.layers[0].x[3] != 10 {
			t.Fatal("X source order changed")
		}
		data := testSVG(t, c, s.Cells)
		if strings.Contains(string(data), "NaN") || strings.Contains(string(data), "Inf") {
			t.Fatal("invalid geometry")
		}
		if mark == "smooth" && strings.Count(string(data), `stroke-width="2"`) != 4 {
			t.Fatal("path crossed a gap")
		}
	}
	s.Cells["C3"] = "-1"
	if _, err := PreviewChart(wb, s, Chart{Type: "bubble", ID: "b", Range: "A1:C5"}); err == nil || !strings.Contains(err.Error(), "C3") {
		t.Fatal(err)
	}
	if _, err := PreviewChart(wb, s, Chart{Type: "bubble", ID: "b", Range: "A1:E5"}); err == nil {
		t.Fatal("ambiguous bubble binding")
	}
}

func TestXYMissingRolesHaveExactReferences(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("Data", false)
	sheet := wb.Sheets[0]
	sheet.Cells = map[string]string{"B1": "2", "C1": "3", "A2": "4", "B2": "5", "A3": "1", "B3": "2", "C3": "0"}
	c := Chart{ID: "b", Type: "bubble", Range: "A1:C3", Headers: "none"}
	p, err := PreviewChart(wb, sheet, c)
	if err != nil || p.Included != 1 || p.Excluded["blank"] != 2 {
		t.Fatal(p, err)
	}
	if got := exclusionLocations(p); got != "blank A1. blank C2. " {
		t.Fatalf("gap location: %q", got)
	}
}
