package spreadsheets

import (
	"bytes"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestXLSXIndependentXY(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("testdata/xlsx_xy.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	wb, report, err := ReadXLSXWithReport(raw)
	if err != nil || len(report.Losses) > 0 || report.Charts != 2 {
		t.Fatal(report, err)
	}
	sheet := wb.Sheets[0]
	scatter, bubble := sheet.Charts[0], sheet.Charts[1]
	if scatter.Type != "scatter" || scatter.Range != "A1:D4" || scatter.PrimaryTitle != "Sales" || scatter.SecondaryTitle != "Time" || len(scatter.Series) != 2 || scatter.Series[0].Mark != "straight" || scatter.Series[0].HideMarkers || !scatter.Series[1].HideMarkers || scatter.Series[1].Mark != "smooth" || scatter.Series[1].XColumn != "C" || scatter.Series[1].Color != "#145A85" {
		t.Fatalf("scatter %+v", scatter)
	}
	if bubble.Type != "bubble" || bubble.Range != "A1:E4" || len(bubble.Series) != 1 || bubble.Series[0].SizeColumn != "E" {
		t.Fatalf("bubble %+v", bubble)
	}
	sheet.Cells["A3"] = ""
	var out bytes.Buffer
	if err := WriteXLSX(&out, wb); err != nil {
		t.Fatal(err)
	}
	chart := xlsxParts(t, out.Bytes())["xl/charts/chart2.xml"]
	if strings.Contains(chart, `<c:pt idx="1">`) || !strings.Contains(chart, `<c:sizeRepresents val="area"/>`) {
		t.Fatal("missing X needs a matching gap in every role cache")
	}
	back, err := ReadXLSX(out.Bytes())
	if err != nil || !reflect.DeepEqual(back.Sheets[0].Charts, sheet.Charts) {
		t.Fatal("XY round trip", err)
	}
	sheet.Charts[1].Series[0].Mark = "straight"
	report, err = WriteXLSXWithReport(io.Discard, wb)
	if err != nil || len(report.Losses) != 1 || report.Losses[0].Code != "bubble_line" {
		t.Fatal("no bubble line warning", report, err)
	}
}

func TestXLSXScatterMarkerOnly(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("Data", false)
	wb.Sheets[0].Cells = map[string]string{"A1": "1", "A2": "4", "B1": "8", "B2": "2", "C1": "3", "C2": "5"}
	wb.Sheets[0].Charts = []Chart{{ID: "scatter", Schema: ChartSchema, Type: "scatter", Range: "A1:C2", Series: []ChartSeries{{Column: "B", XColumn: "A", Mark: "points", Color: "#A0B1C2"}, {Column: "C", XColumn: "A", Mark: "straight", HideMarkers: true}}}}
	var out bytes.Buffer
	if err := WriteXLSX(&out, wb); err != nil {
		t.Fatal(err)
	}
	back, err := ReadXLSX(out.Bytes())
	if err != nil || !reflect.DeepEqual(back.Sheets[0].Charts[0].Series, wb.Sheets[0].Charts[0].Series) {
		t.Fatal("marker settings lost", err)
	}
}
