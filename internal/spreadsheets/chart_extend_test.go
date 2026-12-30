package spreadsheets

import (
	"strings"
	"testing"
)

func TestChartGrowth(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("Summary", false)
	owner := wb.Sheets[0]
	sheet, err := wb.AddSheet("Data", true, -1)
	if err != nil {
		t.Fatal(err)
	}
	c := Chart{ID: "a", Type: "line", SourceSheet: "Data", Range: "A1:A2,C1:C2", Extend: true}
	sheet.Cells = map[string]string{"A1": "City", "C1": "Total", "A2": "North", "C2": "4", "C3": `=""`, "A4": "East", "C4": "=C2*3", "B5": "Unselected", "A6": "Other", "C6": "90000"}
	p, err := PreviewChart(wb, owner, c)
	if err != nil {
		t.Fatal(err)
	}
	if p.SeedRange != c.Range || p.Range != "A1:A4,C1:C4" || p.Rows != 3 || p.Excluded["formulaEmpty"] != 1 || *p.Max != 12 {
		t.Fatal(p)
	}
	if _, err = ChartSVG(c, p); err != nil {
		t.Fatal(err)
	}
	changed := c
	changed.Range = p.Range
	if _, err = ChartSVG(changed, p); err == nil {
		t.Fatal("reused wrong seed")
	}
	sheet.Cells["A5"] = "New"
	q, err := PreviewChart(wb, owner, c)
	if err != nil || *q.Max != 90000 || p.Fingerprint == q.Fingerprint {
		t.Fatal(q, err)
	}
	delete(sheet.Cells, "C3")
	q, err = PreviewChart(wb, owner, c)
	if err != nil || q.Range != c.Range || q.Rows != 1 {
		t.Fatal(q, err)
	}
	c.Orientation = "rows"
	c.Range = "A1:B2"
	q, err = PreviewChart(wb, owner, c)
	if err != nil || q.Range != "A1:C2" {
		t.Fatal(q, err)
	}
	c.Orientation = ""
	c.Range = "A1:B50000"
	sheet.Cells["A50001"] = "End"
	if _, err = PreviewChart(wb, owner, c); err == nil || !strings.Contains(err.Error(), "automatic growth") {
		t.Fatal(err)
	}
}

func TestChartGrowthXY(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("Data", false)
	sheet := wb.Sheets[0]
	sheet.Cells = map[string]string{"A1": "1", "B1": "2", "C1": "1", "A2": "3", "B2": "4", "C2": "8"}
	p, err := PreviewChart(wb, sheet, Chart{ID: "b", Type: "bubble", Range: "A1:C1", Extend: true})
	if err != nil || p.Range != "A1:C2" || p.Included != 2 {
		t.Fatal(p, err)
	}
}
