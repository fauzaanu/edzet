package spreadsheets

import (
	"bytes"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestXLSXIndependentValueScales(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("testdata/xlsx_scale.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	wb, err := ReadXLSX(raw)
	if err != nil {
		t.Fatal(err)
	}
	sheet := wb.Sheets[0]
	if len(sheet.Charts) != 4 {
		t.Fatal(sheet.Charts)
	}
	for i, want := range []struct {
		mark, format, grid string
		lo, hi, cross, log float64
		decimals           int
	}{
		{"line", "scientific", "on", 1, 1000, 10, 10, 3},
		{"column", "currency", "off", -1, 10, 0, 0, 2},
		{"horizontal", "number", "on", -10, 10, 0, 0, 0},
		{"area", "percent", "off", 0, 10, 0, 0, 1},
	} {
		c := sheet.Charts[i]
		s := c.Scale
		if c.Type != want.mark || s == nil || s.Min == nil || s.Max == nil || s.Crossing == nil || s.Decimals == nil ||
			*s.Min != want.lo || *s.Max != want.hi || *s.Crossing != want.cross || s.LogBase != want.log ||
			*s.Decimals != want.decimals || s.Format != want.format || s.Grid != want.grid {
			t.Fatalf("chart %d: %+v", i, s)
		}
	}
	sheet.Cells["B3"] = "7"
	var out bytes.Buffer
	if err := WriteXLSX(&out, wb); err != nil {
		t.Fatal(err)
	}
	back, err := ReadXLSX(out.Bytes())
	if err != nil || !reflect.DeepEqual(back.Sheets[0].Charts, sheet.Charts) {
		t.Fatal("native scales changed", err)
	}
	for _, bad := range []string{"0", "-1", "1001", "=B4*200"} {
		sheet.Cells["B3"] = bad
		if err := WriteXLSX(io.Discard, wb); err == nil || !strings.Contains(err.Error(), "B3") {
			t.Fatalf("clipping %q, %v", bad, err)
		}
	}
}

func TestXLSXScaleDefenses(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("testdata/xlsx_scale.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ from, to, code string }{
		{`<c:min val="1"/>`, `<c:min val="3"/>`, "axis_scale"},
		{`<c:min val="1"/>`, `<c:min val="NaN"/>`, "property"},
		{`<c:logBase val="10"/>`, `<c:logBase val="1"/>`, "property"},
		{`<c:crossAx val="50010002"/>`, `<c:crossAx val="99999"/>`, "property"},
		{`<c:crossesAt val="10"/>`, `<c:crossesAt val="1001"/>`, "property"},
		{`formatCode="0.000E+00"`, `formatCode="0.00_);(0.00)"`, "property"},
		{`<c:majorGridlines/>`, `<c:minorGridlines/>`, "property"},
	} {
		changed := changeXLSXPart(t, raw, "xl/charts/chart1.xml", tc.from, tc.to)
		wb, report, err := ReadXLSXWithReport(changed)
		if err != nil || len(report.Losses) != 1 || report.Losses[0].Code != tc.code || len(wb.Sheets[0].Charts) != 4 {
			t.Fatal(tc, report, err)
		}
		if tc.code == "axis_scale" && wb.Sheets[0].Charts[0].Scale != nil {
			t.Fatal("clipping scale survived")
		}
		if _, err := ReadXLSX(changed); err == nil {
			t.Fatal("silent scale conversion", tc)
		}
	}
	changed := changeXLSXPart(t, raw, "xl/worksheets/sheet1.xml", `<c r="B3"><v>4</v></c>`, `<c r="B3"><f>B2*2</f><v>4</v></c>`)
	wb, report, err := ReadXLSXWithReport(changed)
	if err != nil || len(report.Losses) != 4 || report.Losses[0].Code != "unchecked_scale" || wb.Sheets[0].Cells["B3"] != "=B2*2" {
		t.Fatal(report, err)
	}
}

func TestXLSXScaleNumberFormats(t *testing.T) {
	t.Parallel()
	for _, format := range []string{"number", "currency", "scientific", "percent"} {
		for decimals := 0; decimals <= 6; decimals++ {
			s := ChartScale{Format: format, Decimals: &decimals}
			var a xlsxValueAxis
			a.Format.Code = chartScaleCode(&s)
			var got ChartScale
			losses := map[string]bool{}
			a.bindFormat(&got, losses)
			if len(losses) > 0 || !reflect.DeepEqual(s, got) {
				t.Fatal(format, decimals, got)
			}
		}
	}
}
