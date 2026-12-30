package spreadsheets

import (
	"bytes"
	"os"
	"reflect"
	"testing"
)

func TestXLSXIndependentElapsed(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("testdata/xlsx_elapsed.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	wb, report, err := ReadXLSXWithReport(raw)
	if err != nil || report.Charts != 3 || len(report.Losses) > 0 {
		t.Fatal(report, err)
	}
	for _, tc := range []struct {
		part, from, to, code string
		count                int
	}{
		{"xl/workbook.xml", "<workbookPr ", `<workbookPr date1904="1" `, "epoch_1904", 3},
		{"xl/charts/chart1.xml", `<c:symbol val="circle"/>`, `<c:symbol val="square"/>`, "property", 1},
		{"xl/charts/chart1.xml", "</c:dateAx>", `<c:baseTimeUnit val="months"/></c:dateAx>`, "property", 1},
	} {
		changed := changeXLSXPart(t, raw, tc.part, tc.from, tc.to)
		_, report, err := ReadXLSXWithReport(changed)
		if err != nil || len(report.Losses) != tc.count || report.Losses[0].Code != tc.code {
			t.Fatal(report, err)
		}
		if _, err := ReadXLSX(changed); err == nil {
			t.Fatal("missing conversion warning", tc.code)
		}
	}
	sheet := wb.Sheets[0]
	for i, c := range sheet.Charts {
		if c.Spacing != "elapsed" || c.HideMarkers != (i == 1) || c.Range != "A1:B5" {
			t.Fatal(c)
		}
	}
	var out bytes.Buffer
	if err := WriteXLSX(&out, wb); err != nil {
		t.Fatal(err)
	}
	back, err := ReadXLSX(out.Bytes())
	if err != nil || !reflect.DeepEqual(sheet.Charts, back.Sheets[0].Charts) {
		t.Fatal("date axes changed", err)
	}
	sheet.Cells["A2"] = "45000.75"
	out.Reset()
	report, err = WriteXLSXWithReport(&out, wb)
	if err != nil || len(report.Losses) != 3 || report.Losses[0].Code != "subday_axis" {
		t.Fatal(report, err)
	}
	back, err = ReadXLSX(out.Bytes())
	if err != nil || back.Sheets[0].Cells["A2"] != "45000.75" {
		t.Fatal("date fraction lost", err)
	}
}
