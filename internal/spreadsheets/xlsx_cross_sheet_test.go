package spreadsheets

import (
	"bytes"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestXLSXIndependentCrossSheet(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("testdata/xlsx_cross_sheet.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	wb, err := ReadXLSX(raw)
	if err != nil {
		t.Fatal(err)
	}
	owner, data := wb.Sheets[0], wb.Sheets[1]
	if len(owner.Charts) != 2 || len(data.Charts) != 0 || !data.RTL || data.Cells["C4"] != "=C2+C3" {
		t.Fatal("wrong source sheet")
	}
	bars, scatter := owner.Charts[0], owner.Charts[1]
	if bars.SourceSheet != data.Name || scatter.SourceSheet != data.Name || bars.Range != "A1:A4,C1:C4" || scatter.Range != "B1:C4" || len(bars.Points) != 1 || bars.Points[0].Category != "Feb" {
		t.Fatal(owner.Charts)
	}
	data.Cells["C2"] = "17"
	owner.Charts[0].SourceSheet = strings.ToLower(data.Name)
	var out bytes.Buffer
	if err := WriteXLSX(&out, wb); err != nil {
		t.Fatal(err)
	}
	parts := xlsxParts(t, out.Bytes())
	for _, part := range []string{"xl/charts/chart1.xml", "xl/charts/chart2.xml"} {
		xml := parts[part]
		if !strings.Contains(xml, "'O''Brien ދާއިރާ'!$C$2:$C$4") || !strings.Contains(xml, `<c:pt idx="2"><c:v>30</c:v></c:pt>`) || strings.Contains(xml, "987654321") || strings.Contains(xml, "Overview!") {
			t.Fatalf("stale or misbound cross-sheet cache: %s", part)
		}
	}
	owner.Charts[0].SourceSheet = data.Name
	back, err := ReadXLSX(out.Bytes())
	if err != nil || !reflect.DeepEqual(owner.Charts, back.Sheets[0].Charts) {
		t.Fatal("cross-sheet chart bindings changed", err)
	}
	owner.Charts[0].SourceSheet = "Missing"
	if err := WriteXLSX(io.Discard, wb); err == nil {
		t.Fatal("fallback to owner")
	}
}

func TestXLSXCrossSheetDefenses(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("testdata/xlsx_cross_sheet.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	const source = "'O''Brien ދާއިރާ'!"
	for _, tc := range []struct{ part, ref, replacement string }{
		{"xl/charts/chart1.xml", "$C$2:$C$4", "Missing!"},
		{"xl/charts/chart1.xml", "$C$2:$C$4", "'[Book]Overview'!"},
		{"xl/charts/chart1.xml", "$A$2:$A$4", "Overview!"},
		{"xl/charts/chart2.xml", "$B$2:$B$4", "Overview!"},
		{"xl/charts/chart2.xml", "$C$1", "Overview!"},
	} {
		changed := changeXLSXPart(t, raw, tc.part, source+tc.ref, tc.replacement+tc.ref)
		wb, report, err := ReadXLSXWithReport(changed)
		if err != nil || report.Charts != 1 || len(report.Losses) != 1 || report.Losses[0].Code != "binding" || wb.Sheets[0].Charts[0].SourceSheet != wb.Sheets[1].Name {
			t.Fatal(tc, report, err)
		}
		if _, err := ReadXLSX(changed); err == nil {
			t.Fatal("silently accepted foreign or mixed source", tc)
		}
	}
}

func TestXLSXCrossSheetDomainChecks(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("Board", false)
	board := wb.Sheets[0]
	sales := NewSheet("Sales", false)
	wb.Sheets = append(wb.Sheets, sales)
	board.Cells = map[string]string{"A1": "Local", "B1": "1", "C1": "2"}
	sales.Cells = map[string]string{"A1": "Jan", "B1": "-3", "C1": "1"}
	board.Charts = []Chart{{Schema: ChartSchema, ID: "signs", SourceSheet: "Sales", Type: "area", Stacking: "percent", Range: "A1:C1", Headers: "none"}}
	var out bytes.Buffer
	if _, err := WriteXLSXWithReport(&out, wb); err != nil {
		t.Fatal(err)
	}
	_, report, err := ReadXLSXWithReport(out.Bytes())
	if err != nil || len(report.Losses) != 1 || report.Losses[0].Code != "signed_percent" || report.Losses[0].Sheet != "Board" {
		t.Fatal(report, err)
	}
	out.Reset()
	hi := 4.0
	sales.Cells["B1"] = "=C1+1"
	board.Charts[0].Stacking = ""
	board.Charts[0].Scale = &ChartScale{Max: &hi}
	if err := WriteXLSX(&out, wb); err != nil {
		t.Fatal(err)
	}
	_, report, err = ReadXLSXWithReport(out.Bytes())
	if err != nil || len(report.Losses) != 1 || report.Losses[0].Code != "unchecked_scale" {
		t.Fatal(report, err)
	}
}
