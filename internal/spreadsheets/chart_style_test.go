package spreadsheets

import (
	"strings"
	"testing"
)

func TestChartPointIdentity(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"column", "horizontal", "pie", "doughnut"} {
		wb, _ := monthlyCombo()
		s := wb.Sheets[0]
		c := Chart{Schema: 2, ID: "m", Range: "A1:B5", Type: kind, Theme: "ocean", Points: []ChartPoint{{Column: "B", Category: "Mar", Color: "#881155"}}}
		p, err := PreviewChart(wb, s, c)
		if err != nil || c.PointColors(p)[Cell{3, 1}] != "#881155" {
			t.Fatal(err)
		}
		s.Charts = []Chart{c}
		clone := wb.Clone()
		clone.Sheets[0].Charts[0].Points[0].Color = "#000000"
		if c.Points[0].Color != "#881155" {
			t.Fatal("clone aliased point")
		}
		s.Cells["A6"], s.Cells["B6"] = s.Cells["A4"], "1700"
		s.Cells["A4"], s.Cells["B4"] = "May", "700"
		s.Charts[0].Range = "A1:B6"
		s.Charts[0].Theme = "ember"
		stored, err := Stored(wb)
		if err != nil {
			t.Fatal(err)
		}
		wb = FromStored(stored)
		s = wb.Sheets[0]
		c = s.Charts[0]
		p, err = PreviewChart(wb, s, c)
		if err != nil || c.PointColors(p)[Cell{5, 1}] != "#881155" {
			t.Fatal(err)
		}
		svg, err := ChartSVG(c, p)
		if err != nil || !strings.Contains(string(svg), "#881155") || !strings.Contains(string(svg), emberPalette[0]) {
			t.Fatalf("point lost %s %v", kind, err)
		}
		s.Cells["A3"] = "Mar"
		p, err = PreviewChart(wb, s, c)
		if err != nil || len(c.PointColors(p)) != 0 || len(p.Warnings) == 0 {
			t.Fatal("duplicate category rebound")
		}
		c.Points[0].Color = `" onload="alert(1)`
		if ValidateChart(c) == nil {
			t.Fatal("unsafe attribute")
		}
	}
}

func TestChartThemeKeepsSeriesColor(t *testing.T) {
	t.Parallel()
	wb, c := monthlyCombo()
	c.Theme = "ocean"
	svg := testSVG(t, c, wb.Sheets[0].Cells)
	if !strings.Contains(string(svg), oceanPalette[0]) || !strings.Contains(string(svg), "#7839BF") {
		t.Fatal("theme replaced explicit color")
	}
}
