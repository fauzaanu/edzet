package spreadsheets

import (
	"bytes"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestXLSXIndependentDisjointSources(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("testdata/xlsx_disjoint.xlsx")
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
	for i, want := range []string{"A1:A3,C1:D3", "A1:A3,C1:D3", "A1:A3,C1:C3", "A1:A3,C1:C3"} {
		if sheet.Charts[i].Range != want {
			t.Fatal(sheet.Charts[i])
		}
	}
	sheet.Charts = append(sheet.Charts, Chart{ID: "combo", Schema: ChartSchema, Type: "combo", Range: "A1:A3,C1:D3", Headers: "first", Series: []ChartSeries{{Column: "C", Mark: "column", Axis: "primary"}, {Column: "D", Mark: "line", Axis: "secondary"}}})
	var out bytes.Buffer
	if err := WriteXLSX(&out, wb); err != nil {
		t.Fatal(err)
	}
	for path, part := range xlsxParts(t, out.Bytes()) {
		if strings.HasPrefix(path, "xl/charts/") && (strings.Contains(part, "123456789") || strings.Contains(part, "$B$")) {
			t.Fatalf("excluded column in %s", path)
		}
	}
	back, err := ReadXLSX(out.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	for i, c := range back.Sheets[0].Charts {
		want := sheet.Charts[i]
		if c.Range != want.Range || c.Type != want.Type || !reflect.DeepEqual(c.Series, want.Series) {
			t.Fatalf("lost bindings %+v", c)
		}
	}
}
