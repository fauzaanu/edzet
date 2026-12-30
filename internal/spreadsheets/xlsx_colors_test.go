package spreadsheets

import (
	"bytes"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestXLSXIndependentPointFills(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("testdata/xlsx_colors.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	wb, err := ReadXLSX(raw)
	if err != nil {
		t.Fatal(err)
	}
	sheet := wb.Sheets[0]
	want := []ChartPoint{{Column: "B", Category: "Jan", Color: "#1166AA"}, {Column: "B", Category: "Mar", Color: "#CC3344"}}
	if len(sheet.Charts) != 4 {
		t.Fatal(sheet.Charts)
	}
	for _, c := range sheet.Charts {
		if !reflect.DeepEqual(c.Points, want) {
			t.Fatal(c)
		}
	}
	sheet.Cells["A4"], sheet.Cells["A5"] = sheet.Cells["A5"], sheet.Cells["A4"]
	for i, theme := range []string{"ocean", "ember", "classic", "ocean"} {
		sheet.Charts[i].Theme = theme
	}
	var out bytes.Buffer
	if err := WriteXLSX(&out, wb); err != nil {
		t.Fatal(err)
	}
	parts := xlsxParts(t, out.Bytes())
	for _, part := range []string{"xl/charts/chart1.xml", "xl/charts/chart2.xml", "xl/charts/chart3.xml", "xl/charts/chart4.xml"} {
		if !strings.Contains(parts[part], `<c:dPt><c:idx val="3"/><c:spPr><a:solidFill><a:srgbClr val="CC3344"/>`) {
			t.Fatal("color did not follow Mar", part)
		}
	}
	if !strings.Contains(parts["xl/charts/chart4.xml"], `<c:dPt><c:idx val="2"/><c:spPr><a:solidFill><a:srgbClr val="368852"/>`) {
		t.Fatal("pie palette must skip missing values")
	}
	back, err := ReadXLSX(out.Bytes())
	if err != nil || !reflect.DeepEqual(back.Sheets[0].Charts, sheet.Charts) {
		t.Fatal("lost theme or fills", err)
	}
	sheet.Cells["A4"] = "Jan"
	report, err := WriteXLSXWithReport(io.Discard, wb)
	if err != nil || len(report.Losses) != 4 || report.Losses[0].Code != "suspended_points" {
		t.Fatal(report, err)
	}
	formula := changeXLSXPart(t, raw, "xl/worksheets/sheet1.xml", `<c r="A2" t="s"><v>2</v></c>`, `<c r="A2" t="str"><f>"Jan"</f><v>Jan</v></c>`)
	_, report, err = ReadXLSXWithReport(formula)
	if err != nil || len(report.Losses) != 4 || !strings.Contains(report.Losses[0].Detail, "pointFormula") {
		t.Fatal(report, err)
	}
	for from, to := range map[string]string{`<t>Apr</t>`: `<t>Jan</t>`, `<t>Mar</t>`: `<t>Jan</t>`} {
		changed := changeXLSXPart(t, raw, "xl/sharedStrings.xml", from, to)
		_, rep, err := ReadXLSXWithReport(changed)
		if err != nil || len(rep.Losses) != 4 || !strings.Contains(rep.Losses[0].Detail, "ambiguousPointCategory") {
			t.Fatal(rep, err)
		}
	}
}

func TestXLSXExplicitPalettes(t *testing.T) {
	t.Parallel()
	for _, mark := range []string{"column", "horizontal", "area", "line", "pie", "doughnut", "combo", "bubble", "scatter"} {
		wb := NewWorkbook("Test", false)
		sheet := wb.Sheets[0]
		sheet.Cells = map[string]string{"A1": "10", "A2": "20", "B1": "2", "B2": "4", "C1": "3", "C2": "6"}
		src := "A1:B2"
		if mark == "bubble" {
			src = "A1:C2"
		}
		sheet.Charts = []Chart{{Schema: ChartSchema, ID: "A", Theme: "ember", Type: mark, Range: src, Headers: "none"}}
		var out bytes.Buffer
		if err := WriteXLSX(&out, wb); err != nil {
			t.Fatal(mark, err)
		}
		chart := xlsxParts(t, out.Bytes())["xl/charts/chart1.xml"]
		if !strings.Contains(chart, `srgbClr val="b8402a"`) {
			t.Fatal(mark, "missing palette")
		}
		back, err := ReadXLSX(out.Bytes())
		if err != nil || len(back.Sheets[0].Charts) != 1 {
			t.Fatal(mark, err)
		}
		c := back.Sheets[0].Charts[0]
		if c.Type != mark || c.Theme != "ember" || len(c.Points) > 0 {
			t.Fatal(c)
		}
	}
}
