package spreadsheets

import (
	"bytes"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestXLSXIndependentStackedCombo(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("testdata/xlsx_combo_stack.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	wb, err := ReadXLSX(raw)
	if err != nil {
		t.Fatal(err)
	}
	charts := wb.Sheets[0].Charts
	if len(charts) != 2 {
		t.Fatal(charts)
	}
	for _, c := range charts {
		if c.Type != "combo" || c.Stacking != "stacked" || len(c.Series) != 3 {
			t.Fatal(c)
		}
	}
	if charts[0].Range != "A1:D4" || charts[0].Series[0].Mark != "area" || charts[0].Series[1].Mark != "area" || !charts[0].Series[2].Trend ||
		charts[1].Range != "A1:A4,D1:F4" || charts[1].Series[0].Mark != "column" || charts[1].Series[1].Axis != "secondary" || charts[1].Series[2].Axis != "secondary" {
		t.Fatal(charts)
	}
	var out bytes.Buffer
	if err := WriteXLSX(&out, wb); err != nil {
		t.Fatal(err)
	}
	back, err := ReadXLSX(out.Bytes())
	if err != nil || !reflect.DeepEqual(back.Sheets[0].Charts, charts) {
		t.Fatal("stacked combo readback", err)
	}
	for _, tc := range []struct{ from, to, code string }{
		{`<c:grouping val="stacked"/>`, `<c:grouping val="percentStacked"/>`, "binding"},
		{`<c:grouping val="standard"/>`, `<c:grouping val="stacked"/>`, "binding"},
		{`<c:cat>`, `<c:trendline><c:trendlineType val="linear"/></c:trendline><c:cat>`, "property"},
	} {
		bad := changeXLSXPart(t, raw, "xl/charts/chart1.xml", tc.from, tc.to)
		_, r, err := ReadXLSXWithReport(bad)
		if err != nil || len(r.Losses) != 1 || r.Losses[0].Code != tc.code {
			t.Fatal(tc, r, err)
		}
	}
}

func TestXLSXSeparateInterleavedAreaGroups(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("Data", false)
	sheet := wb.Sheets[0]
	sheet.Cells = map[string]string{"A1": "one", "A2": "two", "B1": "3", "B2": "4", "C1": "8", "C2": "12", "D1": "2", "D2": "6", "E1": "-2", "E2": "-4", "F1": "12", "F2": "24", "G1": "-6", "G2": "-8"}
	c := Chart{ID: "mix", Schema: ChartSchema, Theme: "ember", Headers: "none", Type: "combo", Stacking: "stacked", Range: "A1:G2", Series: []ChartSeries{
		{Column: "B", Mark: "area", Axis: "primary"},
		{Column: "C", Mark: "line", Axis: "primary"},
		{Column: "D", Mark: "area", Axis: "primary"},
		{Column: "E", Mark: "area", Axis: "secondary"},
		{Column: "F", Mark: "column", Axis: "primary"},
		{Column: "G", Mark: "area", Axis: "secondary"},
	}}
	sheet.Charts = []Chart{c}
	var out bytes.Buffer
	if err := WriteXLSX(&out, wb); err != nil {
		t.Fatal(err)
	}
	part := xlsxParts(t, out.Bytes())["xl/charts/chart1.xml"]
	if strings.Count(part, `<c:areaChart><c:grouping val="stacked"/>`) != 2 || !strings.Contains(part, `<c:lineChart><c:grouping val="standard"/>`) || !strings.Contains(part, `<c:barChart><c:barDir val="col"/><c:grouping val="clustered"/>`) {
		t.Fatal("incorrect combo groupings")
	}
	back, err := ReadXLSX(out.Bytes())
	if err != nil || !reflect.DeepEqual(back.Sheets[0].Charts[0].Series, c.Series) {
		t.Fatal("grouping changed order", err)
	}
	sheet.Cells["G2"] = "8"
	out.Reset()
	r, err := WriteXLSXWithReport(&out, wb)
	if err != nil || len(r.Losses) != 1 || r.Losses[0].Code != "signed_area" {
		t.Fatal(r, err)
	}
	_, r, err = ReadXLSXWithReport(out.Bytes())
	if err != nil || len(r.Losses) != 1 || r.Losses[0].Code != "signed_area" {
		t.Fatal(r, err)
	}
	if err := WriteXLSX(io.Discard, wb); err == nil {
		t.Fatal("silent baseline ambiguity")
	}
}

func TestXLSXComboAxisScaleLoss(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("testdata/xlsx_office.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	raw = changeXLSXPart(t, raw, "xl/charts/chart1.xml", `<c:valAx><c:axId val="50010002"/><c:scaling>`, `<c:valAx><c:axId val="50010002"/><c:scaling><c:max val="5000"/>`)
	wb, report, err := ReadXLSXWithReport(raw)
	if err != nil || len(report.Losses) != 1 || !strings.Contains(report.Losses[0].Detail, "axisScale") || wb.Sheets[0].Charts[0].Type != "combo" {
		t.Fatal(report, err)
	}
	if _, err := ReadXLSX(raw); err == nil {
		t.Fatal("lost numeric combo scale")
	}
	c := &wb.Sheets[0].Charts[0]
	c.Scale = &ChartScale{Grid: "off"}
	if err := WriteXLSX(io.Discard, wb); err == nil {
		t.Fatal("exported unsupported numeric combo scale")
	}
}
