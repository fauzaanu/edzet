package spreadsheets

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"math"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func previewValues(t *testing.T, kind string, o DistributionOptions, values []float64) (Chart, *ChartPreview) {
	t.Helper()
	wb := NewWorkbook("Data", false)
	sheet := wb.Sheets[0]
	for i, v := range values {
		sheet.Cells[Cell{i, 0}.String()] = distributionNumber(v)
	}
	c := Chart{Schema: ChartSchema, ID: "sample", Type: kind, Range: "A1:A" + strconv.Itoa(len(values)), Headers: "none", Distribution: &o}
	p, err := PreviewChart(wb, sheet, c)
	if err != nil || p.Distribution == nil {
		t.Fatalf("%s %+v: %v", kind, o, err)
	}
	return c, p
}
func checkDistributionSVG(t *testing.T, c Chart, p *ChartPreview) string {
	t.Helper()
	raw, err := ChartSVG(c, p)
	if err != nil {
		t.Fatal(err)
	}
	var root struct{ XMLName xml.Name }
	if err := xml.Unmarshal(raw, &root); err != nil || root.XMLName.Local != "svg" {
		t.Fatal("invalid SVG", err)
	}
	svg := string(raw)
	if strings.Contains(svg, "NaN") || strings.Contains(svg, "+Inf") || strings.Contains(svg, "-Inf") || strings.Contains(svg, "<script") {
		t.Fatal("unsafe SVG")
	}
	return svg
}

func TestDistributionReference(t *testing.T) {
	t.Parallel()
	var fixture struct {
		Histograms []struct {
			Values  []float64
			Options DistributionOptions
			Pareto  bool
			Counts  []int
			Indices [][]int
		}
		Boxes []struct {
			Values    []float64
			Quartiles string
			Expected  DistributionBox
			Indices   []int
		}
	}
	raw, err := os.ReadFile("testdata/distribution_reference.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Histograms) != 12 || len(fixture.Boxes) != 14 {
		t.Fatal("incomplete oracle")
	}
	for _, test := range fixture.Histograms {
		kind := "histogram"
		if test.Pareto {
			kind = "pareto"
		}
		c, p := previewValues(t, kind, test.Options, test.Values)
		bins := p.Distribution.Bins
		if len(bins) != len(test.Counts) {
			t.Fatalf("got %v want %v", bins, test.Counts)
		}
		total := 0
		for i, b := range bins {
			total += b.Count
			refs, n, err := p.DistributionRefs(i, 0, 200)
			if err != nil || n != test.Counts[i] || b.Count != n || b.Share != float64(n)/float64(len(test.Values)) || b.Cumulative != float64(total)/float64(len(test.Values)) {
				t.Fatal(test, b, err)
			}
			for j, index := range test.Indices[i] {
				if refs[j] != (Cell{index, 0}).String() {
					t.Fatal(test, refs)
				}
			}
		}
		if total != len(test.Values) || bins[len(bins)-1].Cumulative != 1 {
			t.Fatal(test)
		}
		checkDistributionSVG(t, c, p)
	}
	for _, test := range fixture.Boxes {
		c, p := previewValues(t, "box", DistributionOptions{Quartiles: test.Quartiles}, test.Values)
		got := p.Distribution.Boxes[0]
		if got != test.Expected {
			t.Fatalf("got %+v want %+v", got, test.Expected)
		}
		var indices []int
		for _, v := range p.distribution.outliers[0] {
			indices = append(indices, v.cell.Row)
		}
		slices.Sort(indices)
		if !slices.Equal(indices, test.Indices) {
			t.Fatal(test, indices)
		}
		checkDistributionSVG(t, c, p)
	}
}

func TestDistributionScaleAndLimits(t *testing.T) {
	t.Parallel()
	c, p := previewValues(t, "histogram", DistributionOptions{Bins: 2}, []float64{-math.MaxFloat64, 0, math.MaxFloat64})
	if p.Distribution.Bins[0].Count != 2 || *p.Distribution.Bins[0].Upper != 0 {
		t.Fatal(p.Distribution)
	}
	checkDistributionSVG(t, c, p)
	c, p = previewValues(t, "histogram", DistributionOptions{Width: math.MaxFloat64}, []float64{-math.MaxFloat64, 0, math.MaxFloat64})
	if len(p.Distribution.Bins) != 2 || p.Distribution.Bins[1].Count != 1 {
		t.Fatal(p.Distribution)
	}
	c, p = previewValues(t, "box", DistributionOptions{ShowMean: true}, []float64{-math.MaxFloat64, 0, math.MaxFloat64})
	if p.Distribution.Boxes[0].Mean != 0 {
		t.Fatal(p.Distribution)
	}
	checkDistributionSVG(t, c, p)
	c, p = previewValues(t, "box", DistributionOptions{}, []float64{math.MaxFloat64, math.MaxFloat64})
	checkDistributionSVG(t, c, p)
	c, p = previewValues(t, "histogram", DistributionOptions{Bins: 100}, []float64{1, math.Nextafter(1, 2)})
	if len(p.Warnings) == 0 || p.Distribution.Bins[0].Count != 2 {
		t.Fatal(p.Distribution)
	}
	for _, o := range []DistributionOptions{{Width: math.SmallestNonzeroFloat64}, {Width: .001}} {
		c.Distribution = &o
		_, base := previewValues(t, "histogram", DistributionOptions{}, []float64{1, 2})
		if err := base.prepareDistribution(context.Background(), c); err == nil {
			t.Fatal("accepted impossible bin width", o)
		}
	}
}

func TestDistributionProjectionAndInputs(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("Overview", false)
	data := NewSheet("O'Brien", false)
	wb.Sheets = append(wb.Sheets, data)
	data.Cells = map[string]string{"C2": "<script>", "D2": "omit", "E2": "Fees", "C3": "1", "E3": "0", "C4": "=C3+4", "D4": "999123", "C5": "TRUE", "E5": "#N/A", "C6": "text", "E6": "3"}
	c := Chart{ID: "box", Schema: ChartSchema, Type: "box", Range: "C2:C3,E2:E3", SourceSheet: data.Name, Headers: "first", Extend: true, Distribution: &DistributionOptions{MeanLine: true}}
	p, err := PreviewChart(wb, wb.Sheets[0], c)
	if err != nil {
		t.Fatal(err)
	}
	if p.Included != 4 || p.Rows != 4 || p.Series != 2 || p.Distribution.Boxes[0].Median != 3 || p.Distribution.Boxes[1].Missing != 2 {
		t.Fatal(p)
	}
	refs, n, err := p.DistributionRefs(1, 0, 2)
	if err != nil || n != 2 || !reflect.DeepEqual(refs, []string{"E3", "E6"}) {
		t.Fatal(refs, n, err)
	}
	if _, _, err := p.ProfileOnly().DistributionRefs(0, 0, 2); err == nil {
		t.Fatal("retained raw provenance")
	}
	if _, _, err := p.DistributionRefs(0, 0, 201); err == nil {
		t.Fatal("unbounded page")
	}
	public, err := json.Marshal(p)
	if err != nil || strings.Contains(string(public), "999123") {
		t.Fatal("profile leaked unselected data", err)
	}
	svg := checkDistributionSVG(t, c, p)
	if !strings.Contains(svg, "C3:C4") || strings.Contains(svg, "999123") || !strings.Contains(svg, "stroke-dasharray") {
		t.Fatal("missing provenance or unsafe export")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := p.prepareDistribution(ctx, c); !errors.Is(err, context.Canceled) {
		t.Fatal("no cancellation")
	}
}
func TestDistributionInvalidOptions(t *testing.T) {
	t.Parallel()
	u, v := 2.0, 1.0
	for _, o := range []DistributionOptions{{Bins: 101}, {Bins: -1}, {Width: -2}, {Width: math.Inf(1)}, {Edges: []float64{1, 1}}, {Edges: []float64{math.NaN()}}, {Edges: []float64{1}, Width: 1}, {Bins: 3, Width: 1}, {Binning: "frequency", Width: 1}, {Underflow: &u, Overflow: &v}, {ShowMean: true}, {Binning: "fake"}} {
		c := Chart{Schema: ChartSchema, ID: "x", Type: "histogram", Range: "A1:A20", Distribution: &o}
		if err := ValidateChart(c); err == nil {
			t.Fatal(o)
		}
	}
	for _, c := range []Chart{{Type: "box", Range: "A1:AG2"}, {Type: "histogram", Range: "A1:B2"}, {Type: "box", Range: "A1:A3", Distribution: &DistributionOptions{Quartiles: "fake"}}, {Type: "line", Range: "A1:A3", Distribution: &DistributionOptions{Bins: 1}}} {
		if err := c.validateDistribution(); err == nil {
			t.Fatal(c)
		}
	}
}

func TestDistributionFullPopulation(t *testing.T) {
	t.Parallel()
	values := make([]float64, MaxChartCells)
	for i := range values {
		values[i] = float64(i % 100)
	}
	c, p := previewValues(t, "pareto", DistributionOptions{Bins: 100}, values)
	total := 0
	for i, b := range p.Distribution.Bins {
		refs, n, err := p.DistributionRefs(i, b.Count-1, 1)
		if err != nil || len(refs) != 1 || n != 1000 {
			t.Fatal(i, b, err)
		}
		total += b.Count
	}
	if total != len(values) {
		t.Fatal(total)
	}
	if got := fmt.Sprint(p.Distribution.Bins[99].Cumulative); got != "1" {
		t.Fatal(got)
	}
	svg := checkDistributionSVG(t, c, p)
	if !strings.Contains(svg, "A100000") {
		t.Fatal("last observation missing")
	}
}

func TestDistributionOutlierDrillAndRefresh(t *testing.T) {
	t.Parallel()
	values := []float64{50, 1, 2, 3, 4, 5, 6}
	c, p := previewValues(t, "box", DistributionOptions{Quartiles: "inclusive"}, values)
	if got := p.Distribution.Boxes[0]; got.Low != 1 || got.High != 6 || got.Q1 != 2.5 || got.Median != 4 || got.Q3 != 5.5 || got.Outliers != 1 {
		t.Fatal(got)
	}
	refs, n, err := p.DistributionOutlierRefs(0, 0, 10)
	if err != nil || n != 1 || !slices.Equal(refs, []string{"A1"}) {
		t.Fatal(refs, n, err)
	}
	if _, _, err := p.ProfileOnly().DistributionOutlierRefs(0, 0, 10); err == nil {
		t.Fatal("outliers leaked into retained profile")
	}
	c.Distribution.Quartiles = "exclusive"
	c.Distribution.HideOutliers = true
	svg := checkDistributionSVG(t, c, p)
	if !strings.Contains(svg, "Q1 2 · median 4 · Q3 6") || strings.Contains(svg, "<circle") || !strings.Contains(svg, "outlier markers hidden") {
		t.Fatal("reused stale box statistics or outlier style")
	}
	edges := []float64{1, 3}
	v := 2.0
	o := &DistributionOptions{Underflow: &v, Edges: edges}
	clone := o.Clone()
	*clone.Underflow = 3
	clone.Edges[0] = 0
	if v != 2 || edges[0] != 1 {
		t.Fatal("clone aliases the saved recipe")
	}
}
