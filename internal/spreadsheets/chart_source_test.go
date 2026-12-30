package spreadsheets

import (
	"strings"
	"testing"
)

func TestChartDisjointSource(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("Data", true)
	s := wb.Sheets[0]
	s.Cells = map[string]string{"A1": "Island", "A2": "އައްޑޫ", "A3": "Male", "B1": "Omitted", "B2": "999999", "C1": "Revenue", "C2": "8", "C3": "3", "O1": "Sales", "O2": "bad", "O3": "90000"}
	for _, kind := range []string{"column", "pie"} {
		c := Chart{ID: "c", Type: kind, Range: "A1:A3, C1:C3,O1:O3"}
		p, err := PreviewChart(wb, s, c)
		if err != nil {
			t.Fatal(err)
		}
		if p.Cells != 9 || p.Range != "A1:A3,C1:C3,O1:O3" || p.Fields[2].Column != "O" || p.columns[0].name != "Revenue" {
			t.Fatalf("wrong binding %+v", p)
		}
		if kind == "column" && (*p.Max != 90000 || p.Diagnostics[0].Ref != "O2" || p.Included != 3) {
			t.Fatal("lost tail or gap")
		}
		if kind == "pie" && !strings.Contains(exclusionLocations(p), "O2:O3") {
			t.Fatal(exclusionLocations(p))
		}
		svg, err := ChartSVG(c, p)
		if err != nil || strings.Contains(string(svg), "Omitted") {
			t.Fatalf("export %v", err)
		}
		s.Cells["B2"] += "0"
		next, err := PreviewChart(wb, s, c)
		if err != nil || next.Fingerprint != p.Fingerprint {
			t.Fatal("unselected edit invalidated source")
		}
	}
	for _, ref := range []string{"A1:A2,A1:B2", "B1:B2,A1:A2", "A1:A2,C1:C3", "A1:A2,", "A1:A2,,C1:C2"} {
		if ValidateChart(Chart{ID: "c", Type: "line", Range: ref}) == nil {
			t.Errorf("accepted %s", ref)
		}
	}
	if err := ValidateChart(Chart{ID: "c", Type: "line", Range: "A1:ZZ5"}); err != nil {
		t.Fatal(err)
	}
}

func TestChartCrossSheetLifecycle(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("Report", false)
	owner := wb.Sheets[0]
	owner.Cells = map[string]string{"A1": "Owner only", "B2": "9999"}
	data, err := wb.AddSheet("O'Brien & މާލެ", true, -1)
	if err != nil {
		t.Fatal(err)
	}
	data.Cells = map[string]string{"A1": "Month", "B1": "Sales", "A2": "Jan", "A3": "Feb", "B2": "=D2*2", "B3": "4", "D2": "8"}
	c := Chart{ID: "c", Schema: 2, SourceSheet: "o'brien & މާލެ", Type: "column", Range: "A1:B3"}
	owner.Charts = []Chart{c}
	p, err := PreviewChart(wb, owner, c)
	if err != nil || *p.Max != 16 || p.SourceSheet != data.Name {
		t.Fatal(p, err)
	}
	svg, err := ChartSVG(c, p)
	if err != nil || !strings.Contains(string(svg), "&amp; މާލެ") || strings.Contains(string(svg), "Owner only") {
		t.Fatal(err)
	}
	if err = wb.RenameSheet(data.Name, "Updated"); err != nil {
		t.Fatal(err)
	}
	saved, err := Stored(wb)
	if err != nil {
		t.Fatal(err)
	}
	wb = FromStored(saved)
	owner = wb.Sheets[0]
	if owner.Charts[0].SourceSheet != "Updated" {
		t.Fatal(owner.Charts)
	}
	if err = wb.DeleteSheet("UPDATED"); err != nil {
		t.Fatal(err)
	}
	if _, err = wb.AddSheet("Updated", false, -1); err != nil {
		t.Fatal(err)
	}
	c = owner.Charts[0]
	if c.Range != "#REF!" || c.SourceSheet != "" {
		t.Fatal(c)
	}
	if _, err = PreviewChart(wb, owner, c); err == nil {
		t.Fatal("silently rebound")
	}
	if _, err = Stored(wb); err != nil {
		t.Fatal(err)
	}
}
