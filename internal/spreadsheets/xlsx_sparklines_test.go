package spreadsheets

import (
	"bytes"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestXLSXNativeSparklines(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("testdata/xlsx_sparks.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	wb, report, err := ReadXLSXWithReport(raw)
	if err != nil || report.Sparklines != 3 || len(report.Losses) != 0 {
		t.Fatalf("%+v %v", report, err)
	}
	cells := wb.Sheets[0].Cells
	for ref, want := range map[string]string{
		"E1": `=SPARKLINE(A1:D1,"line")`,
		"E2": `=SPARKLINE(A2:D2,"column",-5,10)`,
		"E3": `=SPARKLINE(A3:D3,"winloss")`,
	} {
		if cells[ref] != want {
			t.Fatalf("%s: %s", ref, cells[ref])
		}
	}
	var out bytes.Buffer
	if err := WriteXLSX(&out, wb); err != nil {
		t.Fatal(err)
	}
	xml := xlsxParts(t, out.Bytes())["xl/worksheets/sheet1.xml"]
	if strings.Count(xml, `<x14:sparklineGroup `) != 3 || strings.Contains(xml, "SPARKLINE(") {
		t.Fatal("non-native sparkline export")
	}
	back, err := ReadXLSX(out.Bytes())
	if err != nil || !reflect.DeepEqual(back.Sheets[0].Cells, cells) {
		t.Fatal("native sparkline roundtrip", err)
	}
	cells["E4"] = `=SPARKLINE(A1:D1,"bar")`
	cells["F4"] = "-7"
	cells["E5"] = `=SPARKLINE(A1:D1,"column",F4,9)`
	report, err = WriteXLSXWithReport(io.Discard, wb)
	if err != nil || len(report.Losses) != 2 || report.Losses[0].Code != "sparkline" || report.Losses[1].Code != "sparkline_limit" {
		t.Fatalf("%+v %v", report, err)
	}
	if err := WriteXLSX(io.Discard, wb); err == nil {
		t.Fatal("unsupported native sparkline quietly exported")
	}
}

func TestXLSXSparklineUntrustedReferences(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("Data", false)
	for _, source := range []string{"A1:A2,42)", "[book]Data!A1:B1", "Other!A1:A2", "A1:B2", "A1:A257"} {
		if _, err := (xlsxSpark{source: source}).formula(wb, "Data"); err == nil {
			t.Fatalf("accepted %s", source)
		}
	}
	const worksheet = `<worksheet xmlns:x14="http://schemas.microsoft.com/office/spreadsheetml/2009/9/main" xmlns:xm="http://schemas.microsoft.com/office/excel/2006/main"><sheetData><row r="1"><c r="E1"><v>100</v></c></row></sheetData><extLst><ext><x14:sparklineGroup><x14:sparklines><x14:sparkline><xm:f>A1:D1</xm:f><xm:sqref>E1</xm:sqref></x14:sparkline></x14:sparklines></x14:sparklineGroup></ext></extLst></worksheet>`
	var report XLSXReport
	var drawing string
	imp := xlsxImporter{budget: &xlsxBudget{}, wb: wb, report: &report}
	if err := imp.readSheet(strings.NewReader(worksheet), wb.Sheets[0], &drawing); err != nil {
		t.Fatal(err)
	}
	if len(report.Losses) != 1 || report.Losses[0].Code != "sparkline_target" || wb.Sheets[0].Cells["E1"] != "100" {
		t.Fatal("overwrote occupied target")
	}
}
