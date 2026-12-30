package spreadsheets

import (
	"math"
	"strings"
	"testing"
)

func TestChartElapsed(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("Series", false)
	s := wb.Sheets[0]
	s.Cells = map[string]string{"A1": "Date", "B1": "Visitors", "A2": "2024-01-01", "A3": "2024-01-02", "A4": "2024-01-02", "A5": "2024-01-06", "A6": "2024-01-11", "B2": "1", "B3": "4", "B4": "2", "B6": "6"}
	for _, tt := range []struct {
		kind, stack string
		hide        bool
	}{{"line", "", true}, {"line", "stacked", true}, {"area", "", false}, {"step", "percent", false}} {
		c := Chart{ID: "d", Type: tt.kind, Spacing: "elapsed", Range: "A1:B6", HideMarkers: tt.hide, Stacking: tt.stack}
		p, err := PreviewChart(wb, s, c)
		if err != nil {
			t.Fatal(err)
		}
		x := func(i int) float64 { return p.categoryX(i, 0, 100) }
		if x(1) != x(2) || math.Abs(x(0)+.1*(x(4)-x(0))-x(1)) > 1e-9 || p.labels[2] != "2024-01-02" || p.Included != 4 {
			t.Fatal(p.elapsed, p.labels)
		}
		page, err := p.Page(t.Context(), 0, 1, 2)
		if err != nil || len(page.Elapsed) != 2 || page.Elapsed[0] != p.elapsed[1] {
			t.Fatal(page, err)
		}
		page.Elapsed[0] = 0
		if p.elapsed[1] == 0 {
			t.Fatal("aliased page")
		}
		svg, err := ChartSVG(c, p)
		if err != nil {
			t.Fatal(err)
		}
		if tt.hide && (strings.Count(string(svg), "<circle ") != 1 || !strings.Contains(string(svg), "B6 ·")) {
			t.Fatal("isolated value missing")
		}
		c.Spacing = "category"
		if _, err = ChartSVG(c, p); err == nil {
			t.Fatal("stale spacing")
		}
	}
	for _, bad := range []string{"", "2023-01-01", "60", "2958466", "=1/0"} {
		s.Cells["A3"] = bad
		if _, err := PreviewChart(wb, s, Chart{ID: "d", Type: "line", Range: "A1:B6", Spacing: "elapsed"}); err == nil || !strings.Contains(err.Error(), "A3") {
			t.Errorf("bad date %s: %v", bad, err)
		}
	}
	if date, ok := DateSerial("9999", "12", "31"); !ok || date != 2958465 {
		t.Fatal(date)
	}
}
