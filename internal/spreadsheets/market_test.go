package spreadsheets

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestMarketReferences(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("testdata/market_reference.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name, Category       string
		FirstRow             int
		Labels, CategoryGaps []string
		Columns              []struct {
			Column string
			Values []*float64
			Gaps   []string
		}
		Market   MarketOptions
		Expected MarketProfile
		Included []int
	}
	if err = json.Unmarshal(raw, &cases); err != nil || len(cases) != 2 {
		t.Fatal(err)
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			wb := NewWorkbook("Overview", false)
			sheet, err := wb.AddSheet("މާލެ", true, -1)
			if err != nil {
				t.Fatal(err)
			}
			var refs []string
			bind := func(col string) {
				refs = append(refs, fmt.Sprintf("%s%d:%s%d", col, tc.FirstRow, col, tc.FirstRow+len(tc.Labels)-1))
			}
			bind(tc.Category)
			for i, v := range tc.Labels {
				sheet.Cells[tc.Category+strconv.Itoa(tc.FirstRow+i)] = v
			}
			for _, col := range tc.Columns {
				bind(col.Column)
				for i, v := range col.Values {
					ref := col.Column + strconv.Itoa(tc.FirstRow+i)
					if v != nil {
						sheet.Cells[ref] = strconv.FormatFloat(*v, 'g', -1, 64)
					} else if col.Gaps[i] == "error" {
						sheet.Cells[ref] = "=1/0"
					} else if col.Gaps[i] == "text" {
						sheet.Cells[ref] = "N/A"
					}
				}
			}
			c := Chart{Schema: ChartSchema, ID: "market", Type: "stock", Range: strings.Join(refs, ","), SourceSheet: sheet.Name, Headers: "none", Market: &tc.Market}
			p, err := PreviewChart(wb, wb.Sheets[0], c)
			if err != nil {
				t.Fatal(err)
			}
			if p.Market == nil || *p.Market != tc.Expected || !slices.Equal(p.categoryGaps, tc.CategoryGaps) {
				t.Fatal(p.Market, p.categoryGaps)
			}
			rows, _, err := p.marketRows(c)
			if err != nil {
				t.Fatal(err)
			}
			var included []int
			for i, row := range rows {
				if row.gap == "" {
					included = append(included, i)
				}
			}
			if !slices.Equal(included, tc.Included) {
				t.Fatal(included)
			}
			page, err := p.Page(t.Context(), 0, 0, p.Rows)
			if err != nil || page.FirstRow != tc.FirstRow || !slices.Equal(page.Labels, tc.Labels) {
				t.Fatal(page, err)
			}
			svg, err := ChartSVG(c, p)
			if err != nil {
				t.Fatal(err)
			}
			for _, d := range p.Diagnostics {
				if !strings.Contains(string(svg), d.Ref+" "+d.Reason) {
					t.Fatal("missing location", d)
				}
			}
			if p.Market.Missing != 0 && len(p.Diagnostics) != 3 {
				t.Fatal(p.Diagnostics)
			}
		})
	}
}

func marketExample(mode string, n int) (*Workbook, Chart) {
	wb := NewWorkbook("Prices", true)
	s := wb.Sheets[0]
	m := &MarketOptions{High: "D", Low: "E", Close: "F", Candles: strings.Contains(mode, "candles")}
	fields := []string{"A1:A", "D1:F"}
	if strings.HasPrefix(mode, "v") {
		m.Volume = "B"
		fields[0] = "A1:B"
	}
	if strings.Contains(mode, "o") || m.Candles {
		m.Open = "C"
		fields[1] = "C1:F"
	}
	for i := range fields {
		fields[i] += strconv.Itoa(n + 1)
	}
	c := Chart{Schema: ChartSchema, ID: "market", Title: "Daily range & close", Type: "stock", Range: strings.Join(fields, ","), Headers: "first", Market: m}
	for i, name := range []string{"Session", "Volume", "Open", "High", "Low", "Close"} {
		s.Cells[ColumnName(i)+"1"] = name
	}
	for i := range n {
		base := 10 + i%5
		for col, v := range []string{fmt.Sprintf("Day %d", i+1), strconv.Itoa(300 * i), strconv.Itoa(base), strconv.Itoa(base + 3), strconv.Itoa(base - 2), strconv.Itoa(base + 1 - i%3)} {
			s.Cells[ColumnName(col)+strconv.Itoa(i+2)] = v
		}
	}
	return wb, c
}

func TestMarketVariants(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"hlc", "ohlc", "vhlc", "vohlc", "candles", "vcandles"} {
		t.Run(mode, func(t *testing.T) {
			wb, c := marketExample(mode, 8)
			s := wb.Sheets[0]
			s.Cells["A2"] = "<script>& މާލެ"
			s.Cells["D3"] = "=C3+3"
			s.Charts = []Chart{c}
			clone := wb.Clone()
			clone.Sheets[0].Charts[0].Market.High = "Z"
			if c.Market.High != "D" {
				t.Fatal("clone leaked")
			}
			raw, err := json.Marshal(c)
			if err != nil {
				t.Fatal(err)
			}
			var back Chart
			if err = json.Unmarshal(raw, &back); err != nil || *back.Market != *c.Market {
				t.Fatal(err)
			}
			p, err := PreviewChart(wb, s, c)
			if err != nil {
				t.Fatal(err)
			}
			if p.Market.Count != 8 || p.Market.Min != 8 || p.Market.Max != 17 {
				t.Fatal(p.Market)
			}
			svg, err := ChartSVG(c, p)
			if err != nil {
				t.Fatal(err)
			}
			if err = xml.Unmarshal(svg, new(struct{})); err != nil {
				t.Fatal(err)
			}
			out := string(svg)
			if strings.Contains(out, "<script>") || !strings.Contains(out, "&lt;script&gt;") || !strings.Contains(out, "high D3 = 14") || strings.Contains(out, ">Volume<") != (c.Market.Volume != "") || strings.Contains(out, "Candles ·") != c.Market.Candles {
				t.Fatal("wrong SVG roles or escaping")
			}
			c.Market.High, c.Market.Low = c.Market.Low, c.Market.High
			if _, err = ChartSVG(c, p); err == nil {
				t.Fatal("reused stale role assignments")
			}
		})
	}
}

func TestMarketInvalid(t *testing.T) {
	t.Parallel()
	for _, edit := range []func(*Chart){
		func(c *Chart) { c.Market = nil }, func(c *Chart) { c.Market.Close = "" }, func(c *Chart) { c.Market.Low = "d" }, func(c *Chart) { c.Market.High = "E" }, func(c *Chart) { c.Market.High = "A" }, func(c *Chart) { c.Market.High = "G" }, func(c *Chart) { c.Market.Volume = "" }, func(c *Chart) { c.Market.Open = "" }, func(c *Chart) { c.Type = "line" }, func(c *Chart) { c.Orientation = "rows" },
	} {
		_, c := marketExample("vcandles", 2)
		edit(&c)
		if ValidateChart(c) == nil {
			t.Fatal(c.Market)
		}
	}
	for _, tc := range []struct{ ref, value, missing string }{{"B2", "-1", "A2"}, {"D2", "7", "F2"}, {"C2", "7", "D2"}, {"F2", "14", "E2"}, {"F2", "6", "B2"}, {"C2", "15", "F2"}} {
		wb, c := marketExample("vcandles", 2)
		s := wb.Sheets[0]
		s.Cells[tc.ref] = tc.value
		delete(s.Cells, tc.missing)
		if _, err := PreviewChart(wb, s, c); err == nil || !strings.Contains(err.Error(), tc.ref) {
			t.Fatal(tc, err)
		}
	}
}

func TestMarketGapsAndLimits(t *testing.T) {
	t.Parallel()
	wb, c := marketExample("hlc", 4)
	s := wb.Sheets[0]
	s.Cells["A2"] = "=1/0"
	s.Cells["A3"] = `=""`
	delete(s.Cells, "A4")
	s.Cells["D5"] = "?"
	p, err := PreviewChart(wb, s, c)
	if err != nil {
		t.Fatal(err)
	}
	if p.Market.Count != 0 || p.Market.Missing != 4 || len(p.Diagnostics) != 4 {
		t.Fatal(p.Market, p.Diagnostics)
	}
	if _, err = ChartSVG(c, p); err == nil {
		t.Fatal("exported empty chart")
	}
	for _, n := range []int{512, 513} {
		wb, c := marketExample("vcandles", n)
		p, err := PreviewChart(wb, wb.Sheets[0], c)
		if n == 513 {
			if err == nil {
				t.Fatal("accepted 513")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if _, err = ChartSVG(c, p); err != nil {
			t.Fatal(err)
		}
	}
}

func TestMarketFlatAndExtreme(t *testing.T) {
	t.Parallel()
	for _, v := range []string{"0", "-1", "1.7976931348623157e308", "5e-324"} {
		wb, c := marketExample("vcandles", 2)
		s := wb.Sheets[0]
		for _, i := range []string{"2", "3"} {
			for _, col := range []string{"C", "D", "E", "F"} {
				s.Cells[col+i] = v
			}
			s.Cells["B"+i] = "0"
		}
		if strings.HasSuffix(v, "308") {
			s.Cells["E2"] = "-" + v
		}
		p, err := PreviewChart(wb, s, c)
		if err != nil {
			t.Fatal(err)
		}
		svg, err := ChartSVG(c, p)
		if err != nil || strings.Contains(string(svg), "NaN") || strings.Contains(string(svg), "Inf") {
			t.Fatal(v, err)
		}
	}
}
