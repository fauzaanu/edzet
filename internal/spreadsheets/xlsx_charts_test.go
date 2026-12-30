package spreadsheets

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
)

func xlsxFixture(t *testing.T) []byte {
	t.Helper()
	raw, err := os.ReadFile("testdata/xlsx_charts.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestXLSXIndependentChartFixture(t *testing.T) {
	t.Parallel()
	wb, report, err := ReadXLSXWithReport(xlsxFixture(t))
	if err != nil || report.Charts != 3 || len(report.Losses) != 0 {
		t.Fatalf("chart import: %+v, %v", report, err)
	}
	sheet := wb.Sheets[0]
	if !sheet.RTL || sheet.Cells["B5"] != "=B2-B3" {
		t.Fatal("lost direction or formula")
	}
	for i, kind := range []string{"column", "line", "pie"} {
		chart := sheet.Charts[i]
		want := "A1:C5"
		if kind == "pie" {
			want = "A1:B5"
		}
		if chart.Type != kind || chart.Range != want || chart.Title != "އަދަދު & "+kind || chart.Headers != "first" {
			t.Fatalf("incorrect binding: %+v", chart)
		}
		a, err := chartAnchor(chart, i)
		if err != nil || a.To == nil || a.From.Col != 5 || a.From.Row != 2+i*18 || a.From.ColOff != 76200 {
			t.Fatalf("anchor %v %v", a, err)
		}
	}
	sheet.Cells["B2"] = "20"
	var out bytes.Buffer
	if err := WriteXLSX(&out, wb); err != nil {
		t.Fatal(err)
	}
	back, err := ReadXLSX(out.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back.Sheets[0].Charts, sheet.Charts) {
		t.Fatal("bindings or anchors changed after editing a source cell")
	}
	raw := xlsxParts(t, out.Bytes())["xl/charts/chart1.xml"]
	for _, expected := range []string{`'ދާއިރާ O''Brien'!$B$2:$B$5`, `<c:pt idx="0"><c:v>20</c:v></c:pt>`, `<c:pt idx="3"><c:v>12</c:v></c:pt>`} {
		if !strings.Contains(raw, expected) {
			t.Fatalf("missing %s", expected)
		}
	}
	if strings.Contains(raw, `<c:pt idx="2"><c:v>0</c:v></c:pt>`) {
		t.Fatal("cached a missing value as zero")
	}
}

func TestXLSXComboChart(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("Monthly", false)
	sheet := wb.Sheets[0]
	sheet.Cells = map[string]string{"B4": "Month", "C4": "Sales", "D4": "Margin", "B5": "Jan", "B6": "Feb", "C5": "2000", "C6": "2400", "D5": "0.3", "D6": "0.4"}
	c := Chart{Schema: ChartSchema, ID: "margin", Type: "combo", Title: "Revenue & rate", Description: "Monthly", Range: "B4:D6", Headers: "first", PrimaryTitle: "Sales (USD)", SecondaryTitle: "Margin (%)", Series: []ChartSeries{
		{Column: "C", Mark: "column", Axis: "primary", Color: "#346788", Trend: true, Error: 4.5},
		{Column: "D", Mark: "line", Axis: "secondary", Color: "#fea012", Trend: true, Error: 0.02},
	}}
	sheet.Charts = []Chart{c}
	var out bytes.Buffer
	if err := WriteXLSX(&out, wb); err != nil {
		t.Fatal(err)
	}
	back, err := ReadXLSX(out.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	got := back.Sheets[0].Charts[0]
	a, err := chartAnchor(got, 0)
	if err != nil || a.Ext == nil || a.Ext.CX != 480*9525 {
		t.Fatal("one-cell anchor lost")
	}
	got.Extra = nil
	if !reflect.DeepEqual(got, c) {
		t.Fatalf("changed combo: %+v", got)
	}
}

func xlsxParts(t *testing.T, raw []byte) map[string]string {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	parts := map[string]string{}
	for _, file := range z.File {
		r, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		parts[file.Name] = string(b)
	}
	return parts
}

func changeXLSX(t *testing.T, part, from, to string) []byte {
	t.Helper()
	return changeXLSXPart(t, xlsxFixture(t), part, from, to)
}
func changeXLSXPart(t *testing.T, raw []byte, part, from, to string) []byte {
	t.Helper()
	files := xlsxParts(t, raw)
	if !strings.Contains(files[part], from) {
		t.Fatalf("missing pattern %s", from)
	}
	files[part] = strings.Replace(files[part], from, to, 1)
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	for name, body := range files {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, body); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestXLSXChartDefenses(t *testing.T) {
	t.Parallel()
	const chart = "xl/charts/chart1.xml"
	const rels = "xl/drawings/_rels/drawing1.xml.rels"
	for _, tc := range []struct{ part, from, to string }{
		{"xl/drawings/drawing1.xml", `r:id="rId1"`, ""},
		{rels, `Target="../charts/chart1.xml"`, `TargetMode="External" Target="https://example.invalid/chart1.xml"`},
		{rels, `../charts/chart1.xml`, `../../../outside.xml`},
		{rels, `../charts/chart1.xml`, `../charts/%2e%2e/chart1.xml`},
		{rels, `../charts/chart1.xml`, `../charts/missing.xml`},
		{chart, "<c:plotArea>", `<c:plotArea>` + strings.Repeat("<c:ser/>", MaxChartSeries+1)},
		{chart, "<c:plotArea>", `<c:plotArea>` + strings.Repeat("<deep>", 70) + strings.Repeat("</deep>", 70)},
	} {
		if _, _, err := ReadXLSXWithReport(changeXLSX(t, tc.part, tc.from, tc.to)); err == nil {
			t.Errorf("accepted hostile part %s", tc.part)
		}
	}
	for _, tc := range []struct{ from, to, code string }{
		{`<c:style val="1"/>`, `<c:style val="49"/>`, "property"},
		{"<c:barDir val=\"col\"/>", "<c:barDir val=\"unsupported\"/>", "binding"},
		{"$B$2:$B$5", "$B$2:$B$6", "binding"},
		{"<c:ser>", "<c:ser><c:dPt><c:idx val=\"0\"/></c:dPt>", "property"},
		{"</c:chartSpace>", "<c:extLst><c:ext uri=\"example\"/></c:extLst></c:chartSpace>", "property"},
	} {
		data := changeXLSX(t, chart, tc.from, tc.to)
		wb, report, err := ReadXLSXWithReport(data)
		if err != nil || wb.Sheets[0].Cells["B2"] != "12" || len(report.Losses) != 1 || report.Losses[0].Code != tc.code {
			t.Fatalf("loss: %+v %v", report, err)
		}
		if _, err := ReadXLSX(data); err == nil {
			t.Fatal("silent conversion loss")
		}
	}
}

func TestXLSXChartExtensionLoss(t *testing.T) {
	t.Parallel()
	wb := sampleWorkbook()
	wb.Sheets[0].Charts[0].Extra = map[string]any{"vendor": "opaque"}
	if err := WriteXLSX(io.Discard, wb); err == nil {
		t.Fatal("unreported extension loss")
	}
	report, err := WriteXLSXWithReport(io.Discard, wb)
	raw, _ := json.Marshal(report)
	if err != nil || !strings.Contains(string(raw), `"code":"extension"`) || strings.Contains(string(raw), "opaque") {
		t.Fatal(fmt.Sprint(report), err)
	}
}

func TestXLSXIndependentOfficeCharts(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("testdata/xlsx_office.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	wb, report, err := ReadXLSXWithReport(raw)
	if err != nil || report.Charts != 10 || len(report.Losses) > 0 {
		t.Fatalf("office import: %+v %v", report, err)
	}
	charts := wb.Sheets[0].Charts
	combo := charts[0]
	if combo.Type != "combo" || combo.SecondaryTitle != "Rate (%)" || combo.PrimaryTitle != "Sales (USD)" || len(combo.Series) != 2 || !combo.Series[0].Trend || combo.Series[0].Error != 4.5 || combo.Series[1].Axis != "secondary" || combo.Series[1].Color != "#FEA012" {
		t.Fatalf("combo %+v", combo)
	}
	for i, kind := range []string{"column", "horizontal", "line", "area"} {
		for j, group := range []string{"stacked", "percent"} {
			c := charts[1+i*2+j]
			if c.Type != kind || c.Stacking != group || c.Range != "A1:C4" {
				t.Fatalf("%+v", c)
			}
		}
	}
	if charts[9].Type != "doughnut" || charts[9].Range != "A1:B4" {
		t.Fatal(charts[9])
	}
	var out bytes.Buffer
	if err := WriteXLSX(&out, wb); err != nil {
		t.Fatal(err)
	}
	back, err := ReadXLSX(out.Bytes())
	if err != nil || !reflect.DeepEqual(charts, back.Sheets[0].Charts) {
		t.Fatalf("office roundtrip %v", err)
	}
}

func TestXLSXChartLossPolicy(t *testing.T) {
	t.Parallel()
	wb := sampleWorkbook()
	sheet := wb.Sheets[0]
	sheet.Cells["C1"] = "Other"
	sheet.Cells["C2"] = "-4"
	sheet.Charts[0].Range = "A1:C3"
	for _, tc := range []struct{ mark, stacking, code string }{{"step", "", "step"}, {"area", "percent", "signed_percent"}, {"doughnut", "", "pie_series"}} {
		sheet.Charts[0].Type = tc.mark
		sheet.Charts[0].Stacking = tc.stacking
		if err := WriteXLSX(io.Discard, wb); err == nil {
			t.Fatalf("no %s loss error", tc.code)
		}
		report, err := WriteXLSXWithReport(io.Discard, wb)
		if err != nil || len(report.Losses) != 1 || report.Losses[0].Code != tc.code {
			t.Fatalf("expected %s, got %+v %v", tc.code, report, err)
		}
	}
}

func TestXLSXSharedDrawingBudget(t *testing.T) {
	t.Parallel()
	budget := 10
	first := chartPartWriter{dst: io.Discard, remaining: 6, budget: &budget}
	second := chartPartWriter{dst: io.Discard, remaining: 6, budget: &budget}
	if n, err := first.Write([]byte("abcdef")); err != nil || n != 6 {
		t.Fatal(n, err)
	}
	if _, err := first.Write([]byte("x")); err == nil {
		t.Fatal("per-part bound ignored")
	}
	if _, err := second.Write([]byte("12345")); err == nil {
		t.Fatal("aggregate bound ignored")
	}
	if n, err := second.Write([]byte("1234")); err != nil || n != 4 || budget != 0 {
		t.Fatal(n, err, budget)
	}
}
func TestXLSXChartWithOtherDrawings(t *testing.T) {
	t.Parallel()
	raw := changeXLSX(t, "xl/drawings/drawing1.xml", "</xdr:wsDr>", "<xdr:twoCellAnchor><xdr:pic/><xdr:clientData/></xdr:twoCellAnchor></xdr:wsDr>")
	wb, err := ReadXLSX(raw)
	if err != nil || len(wb.Sheets[0].Charts) != 3 {
		t.Fatal("unrelated drawing broke chart import", err)
	}
}

func TestXLSXSingleMarkCombo(t *testing.T) {
	t.Parallel()
	wb := sampleWorkbook()
	c := &wb.Sheets[0].Charts[0]
	c.Type = "combo"
	var out bytes.Buffer
	if err := WriteXLSX(&out, wb); err != nil {
		t.Fatal(err)
	}
	back, err := ReadXLSX(out.Bytes())
	if err != nil || back.Sheets[0].Charts[0].Type != "combo" || back.Sheets[0].Charts[0].ID != c.ID {
		t.Fatal("lost single-mark combo", err)
	}
	c.SecondaryTitle = "Orphan"
	report, err := WriteXLSXWithReport(io.Discard, wb)
	if err != nil || len(report.Losses) != 1 || report.Losses[0].Code != "unused_axis" {
		t.Fatal(report, err)
	}
}

func TestXLSXPercentImportWarnings(t *testing.T) {
	t.Parallel()
	wb := sampleWorkbook()
	sheet := wb.Sheets[0]
	sheet.Cells["C1"] = "Other"
	sheet.Charts = []Chart{{ID: "signed", Schema: ChartSchema, Type: "column", Stacking: "percent", Range: "A1:C2", Headers: "first"}}
	sheet.Cells["B2"] = "10"
	for raw, want := range map[string]string{"-3": "signed_percent", "=B2": "unchecked_percent"} {
		sheet.Cells["C2"] = raw
		var out bytes.Buffer
		if _, err := WriteXLSXWithReport(&out, wb); err != nil {
			t.Fatal(err)
		}
		back, report, err := ReadXLSXWithReport(out.Bytes())
		if err != nil || len(report.Losses) != 1 || report.Losses[0].Code != want || back.Sheets[0].Cells["C2"] != raw {
			t.Fatal(report, err)
		}
	}
}

func TestXLSXChartStylePersistence(t *testing.T) {
	t.Parallel()
	wb, err := ReadXLSX(xlsxFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := Stored(wb)
	if err != nil {
		t.Fatal(err)
	}
	wb = FromStored(raw)
	for i, want := range []string{"1", "17", "48"} {
		if got := wb.Sheets[0].Charts[i].Extra[xlsxStyleKey]; got != want {
			t.Fatal(got, want)
		}
	}
	for _, bad := range []any{"0", "49", "+1", 1.5, `1"/><c:extLst/>`} {
		wb.Sheets[0].Charts[0].Extra[xlsxStyleKey] = bad
		if err := WriteXLSX(io.Discard, wb); err == nil {
			t.Fatalf("accepted style %v", bad)
		}
	}
}

func TestDistributionXLSXLoss(t *testing.T) {
	t.Parallel()
	wb := sampleWorkbook()
	sh := wb.Sheets[0]
	other := sh.Charts[0]
	sh.Charts = []Chart{{ID: "dist", Type: "histogram", Range: "B1:B3", Schema: ChartSchema}, other}
	var buf bytes.Buffer
	report, err := WriteXLSXWithReport(&buf, wb)
	if err != nil || report.Charts != 1 || len(report.Losses) != 1 || report.Losses[0].Code != "distribution_chart" {
		t.Fatal(report, err)
	}
	back, err := ReadXLSX(buf.Bytes())
	if err != nil || len(back.Sheets[0].Charts) != 1 || back.Sheets[0].Charts[0].ID != other.ID {
		t.Fatal("lost other editable chart", err)
	}
	if WriteXLSX(io.Discard, wb) == nil {
		t.Fatal("silent loss")
	}
	sh.Charts[0].Range = "#REF!"
	if err := wb.Validate(); err != nil {
		t.Fatal(err)
	}
}
