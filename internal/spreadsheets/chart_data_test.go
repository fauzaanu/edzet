package spreadsheets

import (
	"encoding/json"
	"maps"
	"os"
	"strings"
	"testing"
)

func TestPreviewChartMixed(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("testdata/chart_mixed.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Range    string
		Cells    map[string]string
		Expected ChartPreview
	}
	if err = json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	wb := NewWorkbook("Data", true)
	sheet := wb.Sheets[0]
	sheet.Cells = fixture.Cells
	for _, kind := range []string{"column", "bar", "line"} {
		chart := Chart{ID: "c", Type: kind, Range: fixture.Range}
		p, err := PreviewChart(wb, sheet, chart)
		if err != nil {
			t.Fatal(err)
		}
		want := fixture.Expected
		if p.Header != want.Header || p.Rows != want.Rows || p.Series != want.Series || p.Included != want.Included || !maps.Equal(p.Excluded, want.Excluded) || *p.Min != *want.Min || *p.Max != *want.Max {
			t.Fatalf("%s: %+v", kind, p)
		}
		if p.labels[201] != "އައްޑޫ" || p.columns[13].values[201] != 90000 || p.columns[12].values[200] != 10 {
			t.Fatal("missing tail")
		}
		if p.columns[0].values[0] != 0 || p.columns[0].gaps[0] != "" || p.columns[0].gaps[1] != "blank" {
			t.Fatal("zero and blank conflated")
		}
		encoded, err := json.Marshal(p)
		if err != nil || strings.Contains(string(encoded), "އައްޑޫ") || strings.Contains(string(encoded), "n/a") || len(p.Diagnostics) > 16 {
			t.Fatalf("preview payload %s: %v", encoded, err)
		}
	}
}

func TestPreviewChartHeaderAndFingerprint(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("Data", false)
	sheet := wb.Sheets[0]
	sheet.Cells = map[string]string{"C3": "Jan", "D3": "missing", "E3": "10", "C4": "Feb", "D4": "=H1", "E4": "8", "H1": "3"}
	chart := Chart{ID: "c", Type: "line", Range: "C3:E4"}
	preview := func() *ChartPreview {
		t.Helper()
		p, err := PreviewChart(wb, sheet, chart)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	a := preview()
	if a.Header || a.Rows != 2 || a.Included != 3 || a.Excluded["text"] != 1 || a.Diagnostics[0].Ref != "D3" {
		t.Fatal(a)
	}
	chart.Headers = "first"
	b := preview()
	if !b.Header || b.Rows != 1 || b.Fingerprint != a.Fingerprint {
		t.Fatal(b)
	}
	sheet.Cells["H1"] = "4"
	if preview().Fingerprint == a.Fingerprint {
		t.Fatal("precedent did not invalidate source fingerprint")
	}
	chart.Headers = "none"
	sheet.Cells["E3"] = "March"
	if preview().Header {
		t.Fatal("explicit no header ignored")
	}
}

func TestPreviewChartPie(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("Data", false)
	sheet := wb.Sheets[0]
	chart := Chart{ID: "c", Type: "pie", Range: "A1:C3"}
	sheet.Cells = map[string]string{"B1": "Amount", "C1": "Other", "B2": "-1", "C2": "99", "B3": "2"}
	if _, err := PreviewChart(wb, sheet, chart); err == nil || !strings.Contains(err.Error(), "B2") {
		t.Fatalf("negative weight: %v", err)
	}
	sheet.Cells["B2"] = "0"
	p, err := PreviewChart(wb, sheet, chart)
	if err != nil || *p.Denominator != 2 || p.Included != 2 || p.Excluded["unusedSeries"] != 2 || len(p.Warnings) == 0 {
		t.Fatalf("%+v %v", p, err)
	}
	sheet.Cells["B3"] = "0"
	p, err = PreviewChart(wb, sheet, chart)
	if err != nil || *p.Denominator != 0 || !strings.Contains(strings.Join(p.Warnings, " "), "zero") {
		t.Fatalf("%+v %v", p, err)
	}
}

func TestPreviewChartRefusesOversizedRanges(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("Data", false)
	for _, ref := range []string{"A1:XFD1048576", "A1:A100001", "A1:IX1", "bad"} {
		if _, err := PreviewChart(wb, wb.Sheets[0], Chart{ID: "c", Type: "column", Range: ref}); err == nil {
			t.Errorf("accepted %s", ref)
		}
	}
}

func BenchmarkPreviewChart(b *testing.B) {
	for _, size := range []struct{ rows, cols int }{{203, 15}, {10000, 4}} {
		wb := NewWorkbook("Data", false)
		s := wb.Sheets[0]
		for row := range size.rows {
			for col := range size.cols {
				s.Cells[Cell{row, col}.String()] = "123"
			}
		}
		c := Chart{ID: "c", Type: "line", Range: "A1:" + Cell{size.rows - 1, size.cols - 1}.String()}
		b.Run(c.Range, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := PreviewChart(wb, s, c); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
