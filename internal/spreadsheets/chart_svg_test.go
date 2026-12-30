package spreadsheets

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"io"
	"os"
	"strconv"
	"strings"
	"testing"
)

func testSVG(t *testing.T, chart Chart, cells map[string]string) []byte {
	t.Helper()
	wb := NewWorkbook("Data", true)
	wb.Sheets[0].Cells = cells
	p, err := PreviewChart(wb, wb.Sheets[0], chart)
	if err != nil {
		t.Fatal(err)
	}
	data, err := ChartSVG(chart, p)
	if err != nil {
		t.Fatal(err)
	}
	decoder := xml.NewDecoder(bytes.NewReader(data))
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if tag, ok := token.(xml.StartElement); ok {
			switch tag.Name.Local {
			case "svg", "title", "desc", "rect", "circle", "path", "text", "g":
			default:
				t.Errorf("unexpected element %s", tag.Name.Local)
			}
			for _, attr := range tag.Attr {
				if strings.HasPrefix(attr.Name.Local, "on") || attr.Name.Local == "href" || strings.Contains(attr.Value, "url(") {
					t.Errorf("unsafe attribute %v", attr)
				}
			}
		}
	}
	return data
}

func TestChartSVGLineGapsAndEscaping(t *testing.T) {
	t.Parallel()
	cells := map[string]string{
		"A1": "Month", "B1": "އަދަދު", "A2": "<script>", "B2": "1", "A3": "Jan", "B3": "=1/0", "A4": "Feb", "B4": "0", "A5": "Mar", "B5": "-5",
	}
	chart := Chart{ID: "c", Type: "line", Range: "A1:B5", Title: "<image onerror='x'> & " + string(rune(0)), Description: "</desc><script>bad()</script>"}
	data := string(testSVG(t, chart, cells))
	if strings.Count(data, "<circle ") != 3 || strings.Count(data, `stroke-width="2"`) != 1 {
		t.Errorf("line joined across gap: %s", data)
	}
	for _, want := range []string{"1 error", "3 of 4", "އަދަދު", "&lt;script&gt;", "B4 · Feb · 0"} {
		if !strings.Contains(data, want) {
			t.Errorf("missing %s", want)
		}
	}
}

func TestChartSVGPieAllCategories(t *testing.T) {
	t.Parallel()
	cells := map[string]string{"B1": "Amount", "C1": "Private"}
	for i := 2; i <= 16; i++ {
		num := strconv.Itoa(i)
		cells["A"+num] = "Group " + num
		cells["B"+num] = num
		cells["C"+num] = "hidden"
	}
	chart := Chart{ID: "c", Type: "pie", Range: "A1:C16"}
	data := string(testSVG(t, chart, cells))
	if strings.Count(data, "<path ") != 15 || !strings.Contains(data, "Group 16") || !strings.Contains(data, "total 135") || !strings.Contains(data, "15 outside first series") || strings.Contains(data, "hidden") || strings.Contains(data, "Private") {
		t.Fatal(data)
	}
	chart.Range = "A1:B2"
	if !bytes.Contains(testSVG(t, chart, cells), []byte("<circle ")) {
		t.Fatal("full-circle pie missing")
	}
}

func TestChartSVGRefusals(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("Data", false)
	s := wb.Sheets[0]
	c := Chart{ID: "c", Type: "pie", Range: "A1:B3"}
	for _, raw := range []string{"", "0", "2"} {
		s.Cells["B2"] = raw
		p, err := PreviewChart(wb, s, c)
		if err != nil {
			t.Fatal(err)
		}
		if raw != "2" {
			if _, err = ChartSVG(c, p); err == nil {
				t.Fatal("expected an empty pie refusal")
			}
		}
		if _, err = ChartSVG(c, p.ProfileOnly()); err == nil {
			t.Fatal("rendered a profile without data")
		}
	}
}

func TestChartSVGFiniteCoordinates(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"column", "line"} {
		chart := Chart{ID: "c", Type: kind, Range: "A1:A2"}
		data := string(testSVG(t, chart, map[string]string{"A1": "-1.7e308", "A2": "1.7e308"}))
		if strings.Contains(data, "NaN") || strings.Contains(data, "Inf") {
			t.Fatal(data)
		}
	}
}

func TestChartSVGDenseSpike(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("testdata/chart_mixed.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cells map[string]string
		Range string
	}
	if err = json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	data := string(testSVG(t, Chart{ID: "c", Type: "column", Range: fixture.Range}, fixture.Cells))
	for _, want := range []string{"O203 · 90000", "error E2.", "blank B3:B201.", "formulaEmpty F2.", "އައްޑޫ", "2817 blank"} {
		if !strings.Contains(data, want) {
			t.Errorf("missing %s", want)
		}
	}
}

func TestChartSVGOutputLimits(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("Data", false)
	s := wb.Sheets[0]
	c := Chart{ID: "c", Type: "pie", Range: "A1:A1025"}
	for i := 1; i <= 1025; i++ {
		s.Cells["A"+strconv.Itoa(i)] = "1"
	}
	p, err := PreviewChart(wb, s, c)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = ChartSVG(c, p); err == nil || !strings.Contains(err.Error(), "1024") {
		t.Fatalf("legend limit: %v", err)
	}
	c.Type = "column"
	c.Range = "A1:IV2"
	s.Cells["A1"] = strings.Repeat("&", MaxCellText)
	for i := 1; i < 256; i++ {
		s.Cells[Cell{0, i}.String()] = "1"
	}
	p, err = PreviewChart(wb, s, c)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = ChartSVG(c, p); err == nil || !strings.Contains(err.Error(), "MiB") {
		t.Fatalf("bytes limit: %v", err)
	}
}
