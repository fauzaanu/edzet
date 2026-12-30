package spreadsheets

import (
	"bytes"
	"io"
	"reflect"
	"strings"
	"testing"
)

func TestXLSXMaterializesOnlyResolvedExtent(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("Board", false)
	owner := wb.Sheets[0]
	source := NewSheet("Source", false)
	wb.Sheets = append(wb.Sheets, source)
	source.Cells = map[string]string{
		"A1": "Category", "C1": "Sales", "A2": "A", "C2": "1", "A3": "B", "C3": "2", "A4": "C", "C4": "=C2+C3",
		"B5": "unselected", "A6": "outside", "C6": "111999",
		"E8": "Month", "F8": "Jan", "G8": "Feb", "H8": "Mar", "J8": "outside",
		"E9": "Fees", "F9": "7", "H9": "=F9+1", "J9": "111999",
		"A12": "X", "B12": "Y", "C12": "Weight", "A13": "2", "B13": "15", "C13": "1",
		"A14": "5", "B14": "20", "C14": "3", "A16": "5", "B16": "111999", "C16": "2",
	}
	owner.Charts = []Chart{
		{ID: "column", Schema: ChartSchema, Type: "column", SourceSheet: "Source", Headers: "first", Range: "A1:A2,C1:C2", Extend: true},
		{ID: "rows", Schema: ChartSchema, Type: "line", SourceSheet: "Source", Headers: "first", Range: "E8:F9", Orientation: "rows", Extend: true},
		{ID: "bubble", Schema: ChartSchema, Type: "bubble", SourceSheet: "Source", Headers: "first", Range: "A12:C13", Extend: true},
		{ID: "unchanged", Schema: ChartSchema, Type: "line", SourceSheet: "Source", Headers: "first", Range: "E8:H9", Orientation: "rows", Extend: true},
	}
	original := append([]Chart(nil), owner.Charts...)
	if err := WriteXLSX(io.Discard, wb); err == nil || !strings.Contains(err.Error(), "dynamic_range") {
		t.Fatal("silent conversion", err)
	}
	var out bytes.Buffer
	report, err := WriteXLSXWithReport(&out, wb)
	if err != nil || len(report.Losses) != len(owner.Charts) || !reflect.DeepEqual(original, owner.Charts) {
		t.Fatal(report, err)
	}
	for i, loss := range report.Losses {
		if loss.Code != "dynamic_range" || loss.Sheet != "Board" || loss.ChartID != original[i].ID {
			t.Fatal(loss)
		}
	}
	parts := xlsxParts(t, out.Bytes())
	for path, refs := range map[string][]string{
		"xl/charts/chart1.xml": {"Source!$A$2:$A$4", "Source!$C$2:$C$4", `<c:pt idx="2"><c:v>3</c:v></c:pt>`},
		"xl/charts/chart2.xml": {"Source!$F$8:$H$8", "Source!$F$9:$H$9", `<c:pt idx="2"><c:v>8</c:v></c:pt>`},
		"xl/charts/chart3.xml": {"Source!$A$13:$A$14", "Source!$B$13:$B$14", "Source!$C$13:$C$14"},
	} {
		for _, ref := range refs {
			if !strings.Contains(parts[path], ref) || strings.Contains(parts[path], "111999") {
				t.Fatal("wrong fixed chart extent", path, ref)
			}
		}
	}
	back, err := ReadXLSX(out.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"A1:A4,C1:C4", "E8:H9", "A12:C14", "E8:H9"} {
		if got := back.Sheets[0].Charts[i]; got.Extend || got.Range != want {
			t.Fatal(got)
		}
	}
}

func TestXLSXRejectsOverlongGrowth(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("Data", false)
	sheet := wb.Sheets[0]
	sheet.Charts = []Chart{{Schema: ChartSchema, ID: "limit", Type: "line", Range: "A1:B50000", Headers: "none", Extend: true}}
	sheet.Cells["B50001"] = "5"
	if _, err := WriteXLSXWithReport(io.Discard, wb); err == nil || !strings.Contains(err.Error(), "extended chart") {
		t.Fatal("growth silently truncated", err)
	}
}
