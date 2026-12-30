package spreadsheets

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestStageReferences(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("testdata/stages_reference.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name, Type, Column string
		FirstRow           int
		Values             []*float64
		Gaps, Subtotals    []string
		Expected           []Stage
	}
	if err = json.Unmarshal(raw, &cases); err != nil || len(cases) != 3 {
		t.Fatal(err)
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			wb := NewWorkbook("Data", true)
			s := wb.Sheets[0]
			for i, v := range tc.Values {
				ref := tc.Column + strconv.Itoa(tc.FirstRow+i)
				if v != nil {
					s.Cells[ref] = stageNumber(*v)
					continue
				}
				switch tc.Gaps[i] {
				case "text":
					s.Cells[ref] = "އައްޑޫ"
				case "error":
					s.Cells[ref] = "=1/0"
				}
			}
			c := Chart{Schema: 2, ID: "stages", Type: tc.Type, Range: tc.Expected[0].Ref + ":" + tc.Expected[len(tc.Expected)-1].Ref, Headers: "none", Subtotals: tc.Subtotals}
			p, err := PreviewChart(wb, s, c)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(p.Stages, tc.Expected) {
				got, _ := json.Marshal(p.Stages)
				t.Fatal(string(got))
			}
			page, err := p.Page(t.Context(), 0, 0, len(tc.Values))
			if err != nil || page.FirstRow != tc.FirstRow || !reflect.DeepEqual(page.Columns[0].Values, tc.Values) || !slices.Equal(page.Columns[0].Gaps, tc.Gaps) {
				t.Fatal(page, err)
			}
			svg, err := ChartSVG(c, p)
			if err != nil {
				t.Fatal(err)
			}
			for _, stage := range p.Stages {
				if !strings.Contains(string(svg), stage.Ref+" · ") {
					t.Fatal("missing source", stage.Ref)
				}
			}
		})
	}
}

func stageExample(t *testing.T, kind string) (*Workbook, Chart) {
	t.Helper()
	wb := NewWorkbook("Overview", false)
	s, err := wb.AddSheet("Sales & މާލެ", true, -1)
	if err != nil {
		t.Fatal(err)
	}
	s.Cells = map[string]string{"C4": "Stage", "F4": "Value", "C5": "Opening", "C6": "އިތުރު", "C7": "Subtotal", "C8": "Costs", "C9": "ނެތް", "C10": "Final", "F5": "10", "F6": "7", "F7": "=SUM(F5:F6)", "F8": "-4", "F9": "=1/0", "F10": "13"}
	c := Chart{Schema: 2, ID: "contributions", Type: kind, SourceSheet: s.Name, Range: "C4:C10,F4:F10", Headers: "auto", Theme: "ocean"}
	if kind == "waterfall" {
		c.Title = "Contributions"
		c.Subtotals = []string{"F7", "F10"}
	} else {
		c.Title = "Stage order"
		s.Cells["C5"], s.Cells["C6"], s.Cells["C7"], s.Cells["C8"], s.Cells["C9"], s.Cells["C10"] = "Visits", "Inquiries", "އިތުރު", "Orders", "Pending", "Returns"
		s.Cells["F5"], s.Cells["F6"], s.Cells["F7"], s.Cells["F8"], s.Cells["F10"] = "85", "40", "119", "37", "0"
	}
	return wb, c
}

func TestStageSubtotalReconciliation(t *testing.T) {
	t.Parallel()
	wb, c := stageExample(t, "waterfall")
	owner := wb.Sheets[0]
	owner.Charts = []Chart{c}
	clone := wb.Clone()
	clone.Sheets[0].Charts[0].Subtotals[0] = "F6"
	if c.Subtotals[0] != "F7" {
		t.Fatal("subtotal slice alias")
	}
	body, err := Stored(wb)
	if err != nil {
		t.Fatal(err)
	}
	wb = FromStored(body)
	owner = wb.Sheets[0]
	c = owner.Charts[0]
	p, err := PreviewChart(wb, owner, c)
	if err != nil || !p.Header || p.Stages[5].End != 13 || p.Stages[3].Base != 17 || p.Stages[3].End != 13 || p.Diagnostics[0].Ref != "F9" {
		t.Fatal(p, err)
	}
	p.Stages[5].End = 7000
	data, err := ChartSVG(c, p)
	if err != nil || !strings.Contains(string(data), "Ending balance · 13") || !strings.Contains(string(data), "Sales &amp; މާލެ") {
		t.Fatal(err)
	}
	c.Subtotals = []string{"F6"}
	if _, err = ChartSVG(c, p); err == nil || !strings.Contains(err.Error(), "F6") {
		t.Fatal("edited spec accepted stale stages", err)
	}
	wb.Sheets[1].Cells["F8"] = "-5"
	if _, err = PreviewChart(wb, owner, owner.Charts[0]); err == nil || !strings.Contains(err.Error(), "F10: subtotal 13 does not match the running total 12") {
		t.Fatal(err)
	}
}

func TestStageInvalidDataAndBindings(t *testing.T) {
	t.Parallel()
	wb, c := stageExample(t, "waterfall")
	for _, refs := range [][]string{{"F5"}, {"F9"}, {"F4"}, {"C7"}, {"F7", "F7"}, {"F12"}, {"f7"}, {"$F$7"}} {
		c.Subtotals = refs
		if _, err := PreviewChart(wb, wb.Sheets[0], c); err == nil {
			t.Fatal("accepted invalid subtotal", refs)
		}
	}
	c.Subtotals = nil
	for _, modify := range []func(*Chart){
		func(c *Chart) { c.Range = "C4:F10" },
		func(c *Chart) { c.Range = "F4:F133"; c.Headers = "none" },
		func(c *Chart) { c.Orientation = "rows" },
		func(c *Chart) { c.Type = "funnel"; c.Subtotals = []string{"F7"} },
	} {
		bad := c
		modify(&bad)
		if _, err := PreviewChart(wb, wb.Sheets[0], bad); err == nil {
			t.Fatal("accepted", bad)
		}
	}
	c.Type = "funnel"
	if _, err := PreviewChart(wb, wb.Sheets[0], c); err == nil || !strings.Contains(err.Error(), "F8:") {
		t.Fatal(err)
	}
	c.Type = "waterfall"
	wb.Sheets[1].Cells["F5"], wb.Sheets[1].Cells["F6"] = "1e308", "1e308"
	if _, err := PreviewChart(wb, wb.Sheets[0], c); err == nil || !strings.Contains(err.Error(), "F6:") {
		t.Fatal(err)
	}
}

func TestStageTotalsAndSVG(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		kind     string
		values   []string
		subtotal bool
	}{
		{"waterfall", []string{"1e16", "1", "-1e16", "1"}, true},
		{"waterfall", []string{"0.1", "0.2", "0.3"}, true},
		{"waterfall", []string{"", "0", "0", "0"}, false},
		{"funnel", []string{"0", "0", "0"}, false},
		{"funnel", []string{"0", "1e308", "1"}, false},
		{"funnel", make([]string, 128), false},
	} {
		wb := NewWorkbook("Data", false)
		s := wb.Sheets[0]
		for i, value := range tc.values {
			if len(tc.values) == 128 {
				value = strconv.Itoa(i)
			}
			s.Cells[Cell{i, 1}.String()] = value
			s.Cells[Cell{i, 0}.String()] = "<script>"
		}
		c := Chart{Schema: 2, ID: "stages", Type: tc.kind, Range: fmt.Sprintf("A1:B%d", len(tc.values)), Headers: "none"}
		if tc.subtotal {
			c.Subtotals = []string{fmt.Sprintf("B%d", len(tc.values))}
		}
		p, err := PreviewChart(wb, s, c)
		if err != nil {
			t.Fatal(tc, err)
		}
		svg, err := ChartSVG(c, p)
		if err != nil || strings.Contains(string(svg), "NaN") || strings.Contains(string(svg), "Inf") || strings.Contains(string(svg), "<script>") {
			t.Fatal(tc, err)
		}
		if err = xml.Unmarshal(svg, new(struct{})); err != nil {
			t.Fatal(err)
		}
		if p.Rows == 128 && (!strings.Contains(string(svg), `height="3268"`) || !strings.Contains(string(svg), "B128 ·")) {
			t.Fatal("tail clipped")
		}
	}
}
