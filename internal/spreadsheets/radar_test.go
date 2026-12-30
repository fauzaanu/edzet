package spreadsheets

import (
	"encoding/json"
	"encoding/xml"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

type radarCase struct {
	Name   string
	Labels []string
	Series []struct {
		Name                  string
		Values, ExpectedRadii []*float64
	}
	Ticks []float64
}

func radarCases(t *testing.T) []radarCase {
	t.Helper()
	data, err := os.ReadFile("testdata/radar_reference.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []radarCase
	if err := json.Unmarshal(data, &cases); err != nil || len(cases) != 3 {
		t.Fatal(err)
	}
	return cases
}

func (tc radarCase) source() (*Workbook, Chart) {
	wb := NewWorkbook("Data", true)
	cells := wb.Sheets[0].Cells
	for i, label := range tc.Labels {
		cells[Cell{i + 1, 0}.String()] = label
	}
	for j, series := range tc.Series {
		cells[Cell{0, j + 1}.String()] = series.Name
		for i, v := range series.Values {
			if v != nil {
				cells[Cell{i + 1, j + 1}.String()] = strconv.FormatFloat(*v, 'g', -1, 64)
			}
		}
	}
	return wb, Chart{Schema: ChartSchema, ID: "radar", Type: "radar", Range: "A1:" + Cell{len(tc.Labels), len(tc.Series)}.String(), Headers: "first"}
}

func TestRadarReference(t *testing.T) {
	t.Parallel()
	for _, tc := range radarCases(t) {
		t.Run(tc.Name, func(t *testing.T) {
			wb, c := tc.source()
			p, err := PreviewChart(wb, wb.Sheets[0], c)
			if err != nil {
				t.Fatal(err)
			}
			scale := radarScale(p.columns)
			if !slices.Equal(scale.Ticks, tc.Ticks) || !slices.Equal(p.labels, tc.Labels) {
				t.Fatal(scale, p.labels)
			}
			for _, style := range []string{"", "plain", "markers", "filled"} {
				c.Radar = style
				svg, err := ChartSVG(c, p)
				if err != nil {
					t.Fatal(err)
				}
				var drawing struct {
					Circles []struct {
						X     float64 `xml:"cx,attr"`
						Y     float64 `xml:"cy,attr"`
						Fill  string  `xml:"fill,attr"`
						Title string  `xml:"title"`
					} `xml:"circle"`
				}
				if err := xml.Unmarshal(svg, &drawing); err != nil {
					t.Fatal(err)
				}
				marks := drawing.Circles
				for j, series := range tc.Series {
					for i, r := range series.ExpectedRadii {
						ref := Cell{i + 1, j + 1}.String()
						if r == nil {
							if !strings.Contains(string(svg), "blank "+ref) {
								t.Fatal("missing gap", ref)
							}
							continue
						}
						if len(marks) == 0 {
							t.Fatal("missing", ref)
						}
						m := marks[0]
						marks = marks[1:]
						got := math.Hypot(m.X-420, m.Y-261)
						if math.Abs(got-*r) > .001 || !strings.HasPrefix(m.Title, ref+" · "+series.Name+" · "+tc.Labels[i]) {
							t.Fatal(ref, m, got)
						}
						isolated := tc.Name == "gaps" && ref == "B4"
						if (m.Fill != "transparent") != (style == "markers" || isolated) {
							t.Fatal(style, ref, m)
						}
					}
				}
				if len(marks) != 0 {
					t.Fatal("unexpected marks", marks)
				}
				wantFill := style == "filled" && tc.Name != "gaps"
				if strings.Contains(string(svg), `fill="#2f6fb0" fill-opacity`) != wantFill {
					t.Fatal(style, "unexpected fill")
				}
				if tc.Name == "signed overlay" && !strings.Contains(string(svg), `M420.000,243.000 L465.000,261.000 L420.000,333.000 L321.000,261.000 Z`) {
					t.Fatal("spoke order")
				}
			}
		})
	}
}

func TestRadarGaps(t *testing.T) {
	t.Parallel()
	// The seam from D to A stays intact, but neither side of B is joined.
	if path, closed := radarPath([]string{"A", "", "C", "D"}); closed || path != "MC LD LA" {
		t.Fatal(path)
	}
	if path, closed := radarPath([]string{"", "B", "", "D"}); closed || path != "MBMD" {
		t.Fatal(path)
	}
	wb, c := radarCases(t)[1].source()
	c.Radar = "filled"
	wb.Sheets[0].Cells["B3"] = "=1/0"
	wb.Sheets[0].Cells["A2"] = "<&>"
	p, err := PreviewChart(wb, wb.Sheets[0], c)
	if err != nil {
		t.Fatal(err)
	}
	svg, err := ChartSVG(c, p)
	if err != nil || len(p.Warnings) == 0 || !strings.Contains(string(svg), "error B3") || !strings.Contains(string(svg), "&lt;&amp;&gt;") {
		t.Fatal(err, p.Warnings)
	}
}

func TestRadarRejects(t *testing.T) {
	t.Parallel()
	wb, c := radarCases(t)[0].source()
	for _, ref := range []string{"A1:A5", "A1:C3", "A1:C66", "A1:N5"} {
		invalid := c
		invalid.Range = ref
		if _, err := PreviewChart(wb, wb.Sheets[0], invalid); err == nil {
			t.Fatal(ref)
		}
	}
	c.Radar = "unknown"
	if _, err := PreviewChart(wb, wb.Sheets[0], c); err == nil {
		t.Fatal("unsupported style")
	}
	c.Radar = "markers"
	c.Range = "A1:M65"
	p, err := PreviewChart(wb, wb.Sheets[0], c)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ChartSVG(c, p); err != nil {
		t.Fatal(err)
	}
}

func TestRadarDisjointSigned(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("Source", true)
	s := wb.Sheets[0]
	s.Cells = map[string]string{"B4": "Item", "D4": "Cost", "B5": "Y", "B7": "Y", "C6": "99", "D5": "-4", "D6": "=-2", "D7": "=1/0"}
	c := Chart{Schema: ChartSchema, ID: "r", Type: "radar", Range: "B4:B7,D4:D7", Headers: "auto"}
	p, err := PreviewChart(wb, s, c)
	if err != nil {
		t.Fatal(err)
	}
	if !p.Header || p.Included != 2 || p.Excluded["error"] != 1 {
		t.Fatal(p)
	}
	scale := radarScale(p.columns)
	if !slices.Equal(scale.Ticks, []float64{-4, -2, 0, 2, 4}) {
		t.Fatal(scale)
	}
	svg, err := ChartSVG(c, p)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"D5 · Cost · Y · -4", "D6 · Cost ·  · -2", ">B6</text>", "error D7"} {
		if !strings.Contains(string(svg), want) {
			t.Fatal(want)
		}
	}
}

func TestRadarExtremeScale(t *testing.T) {
	t.Parallel()
	scale := radarScale([]chartColumn{{values: []float64{-math.MaxFloat64, math.MaxFloat64}, gaps: []string{"", ""}}})
	for i, v := range scale.Ticks {
		if math.Abs(scale.Position(v)-float64(i)/4) > 1e-12 || math.IsNaN(scale.Position(v)) {
			t.Fatal(i, v)
		}
	}
}
