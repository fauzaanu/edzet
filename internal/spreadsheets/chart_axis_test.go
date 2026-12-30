package spreadsheets

import (
	"strings"
	"testing"
)

func TestChartValueAxisExport(t *testing.T) {
	t.Parallel()
	maxVal, crossing := 2000., 100.
	decimals := 1
	for _, tt := range []struct{ kind, format, grid, label string }{{"line", "number", "off", "100.0"}, {"area", "currency", "on", "MVR"}, {"horizontal", "scientific", "on", "e+"}, {"column", "percent", "off", "%"}} {
		wb, _ := monthlyCombo()
		s := wb.Sheets[0]
		scale := &ChartScale{Format: tt.format, Max: &maxVal, Decimals: &decimals, Grid: tt.grid}
		if tt.kind == "line" {
			scale.LogBase = 10
			scale.Crossing = &crossing
			s.Cells["B2"] = "1"
			s.Cells["B3"] = "10"
			s.Cells["B4"] = "100"
		}
		c := Chart{Schema: 2, ID: "axis", Range: "A1:B5", Type: tt.kind, Scale: scale}
		s.Charts = []Chart{c}
		stored, err := Stored(wb)
		if err != nil {
			t.Fatal(err)
		}
		wb = FromStored(stored)
		s = wb.Sheets[0]
		c = s.Charts[0]
		copy := wb.Clone()
		*copy.Sheets[0].Charts[0].Scale.Max = 1
		p, err := PreviewChart(wb, s, c)
		if err != nil || p.Scale == nil || p.Scale.Max != 2000 {
			t.Fatal(err)
		}
		svg, err := ChartSVG(c, p)
		if err != nil || !strings.Contains(string(svg), tt.label) || strings.Contains(string(svg), "#dce3e7") != (tt.grid == "on") {
			t.Errorf("%s %v %v", tt.kind, err, p.Scale.Labels)
		}
		if _, err = ChartSVG(copy.Sheets[0].Charts[0], p); err == nil {
			t.Fatal("reused scale hid data")
		}
	}
}
