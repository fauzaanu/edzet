package spreadsheets

import (
	"bytes"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestXLSXIndependentRowCharts(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("testdata/xlsx_rows.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	wb, err := ReadXLSX(raw)
	if err != nil {
		t.Fatal(err)
	}
	chartSheet, data := wb.Sheets[0], wb.Sheets[1]
	if len(chartSheet.Charts) != 6 {
		t.Fatal(chartSheet.Charts)
	}
	for i, kind := range []string{"line", "area", "column", "horizontal", "pie", "doughnut"} {
		c := chartSheet.Charts[i]
		want := "C5:G7"
		if i >= 4 {
			want = "C5:G6"
		}
		if c.Orientation != "rows" || c.Range != want || c.Headers != "first" || c.Type != kind || c.SourceSheet != "History" {
			t.Fatal(c)
		}
		chartSheet.Charts[i].Theme = "ocean"
	}
	data.Cells["G7"] = "=D7+F7+10"
	var out bytes.Buffer
	if err := WriteXLSX(&out, wb); err != nil {
		t.Fatal(err)
	}
	part := xlsxParts(t, out.Bytes())["xl/charts/chart1.xml"]
	if !strings.Contains(part, "History!$D$7:$G$7") || !strings.Contains(part, `<c:pt idx="3"><c:v>16</c:v></c:pt>`) {
		t.Fatal("incorrect formula cache")
	}
	back, err := ReadXLSX(out.Bytes())
	if err != nil || !reflect.DeepEqual(back.Sheets[0].Charts, chartSheet.Charts) {
		t.Fatal("row-oriented import", err)
	}
	for from, to := range map[string]string{"$D$6:$G$6": "$D$6:$D$9", "$D$7:$G$7": "$D$9:$G$9", "$D$5:$G$5": "$D$5:$F$5"} {
		bad := changeXLSXPart(t, raw, "xl/charts/chart1.xml", from, to)
		_, rep, err := ReadXLSXWithReport(bad)
		if err != nil || len(rep.Losses) != 1 || rep.Losses[0].Code != "binding" {
			t.Fatal(from, rep, err)
		}
	}
}

func TestXLSXRowsScaleAndDateAxis(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("View", false)
	sheet := wb.Sheets[0]
	sheet.Cells = map[string]string{"A1": "Day", "B1": "45000", "C1": "45010", "D1": "45011", "A2": "Sales", "B2": "1", "C2": "2", "D2": "5", "A3": "Fees", "B3": "2", "C3": "4", "D3": "6"}
	hi := 10.0
	sheet.Charts = []Chart{{ID: "rows", Schema: ChartSchema, Type: "line", Range: "A1:D3", Orientation: "rows", Spacing: "elapsed", Headers: "first", Scale: &ChartScale{Max: &hi, Grid: "off"}}}
	var out bytes.Buffer
	if err := WriteXLSX(&out, wb); err != nil {
		t.Fatal(err)
	}
	part := xlsxParts(t, out.Bytes())["xl/charts/chart1.xml"]
	if !strings.Contains(part, `<c:cat><c:numRef><c:f>View!$B$1:$D$1</c:f>`) {
		t.Fatal("elapsed row reference")
	}
	if _, err := ReadXLSX(out.Bytes()); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	sheet.Charts[0].Scale = nil
	sheet.Charts[0].Stacking = "percent"
	sheet.Cells["D3"] = "-8"
	if _, err := WriteXLSXWithReport(&out, wb); err != nil {
		t.Fatal(err)
	}
	_, r, err := ReadXLSXWithReport(out.Bytes())
	if err != nil || len(r.Losses) != 1 || r.Losses[0].Code != "signed_percent" {
		t.Fatal(r, err)
	}
}

func TestXLSXRowExtents(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("History", false)
	sheet := wb.Sheets[0]
	sheet.Cells = map[string]string{"A1": "9", "A50000": "8", "XFD50000": "11"}
	for _, ref := range []string{"A1", "A50000:XFD50000"} {
		sheet.Charts = []Chart{{ID: "extent", Schema: ChartSchema, Type: "line", Range: ref, Orientation: "rows", Headers: "none"}}
		var out bytes.Buffer
		if err := WriteXLSX(&out, wb); err != nil {
			t.Fatal(err)
		}
		back, err := ReadXLSX(out.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		c := back.Sheets[0].Charts[0]
		if c.Orientation != "rows" || c.Range != ref {
			t.Fatal(c)
		}
	}
}
