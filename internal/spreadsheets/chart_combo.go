package spreadsheets

import (
	"fmt"
	"math"
	"regexp"
)

// ChartSeries is keyed by the source column so changing one mark leaves
// other units, labels and colors untouched.
type ChartSeries struct {
	XColumn     string  `json:"xColumn,omitempty" yaml:"xColumn,omitempty"`
	SizeColumn  string  `json:"sizeColumn,omitempty" yaml:"sizeColumn,omitempty"`
	HideMarkers bool    `json:"hideMarkers,omitempty" yaml:"hideMarkers,omitempty"`
	Column      string  `json:"column" yaml:"column"`
	Mark        string  `json:"mark,omitempty" yaml:"mark,omitempty"`
	Axis        string  `json:"axis,omitempty" yaml:"axis,omitempty"`
	Color       string  `json:"color,omitempty" yaml:"color,omitempty"`
	Trend       bool    `json:"trend,omitempty" yaml:"trend,omitempty"`
	Error       float64 `json:"error,omitempty" yaml:"error,omitempty"`
}

var chartHex = regexp.MustCompile("^#[a-fA-F0-9]{6}$")

func validateSeries(c Chart, r Range) error {
	if xyChart(c.Type) {
		_, err := xyBindings(c, r)
		return err
	}
	if c.Type != "combo" && (len(c.Series) > 0 || c.PrimaryTitle != "" || c.SecondaryTitle != "") {
		return fmt.Errorf("series and axis settings require a combo chart")
	}
	var areas [2]int
	seen := map[string]bool{}
	for i, s := range c.Series {
		if s.XColumn != "" || s.SizeColumn != "" || s.HideMarkers {
			return fmt.Errorf("XY options require scatter or bubble charts")
		}
		idx := ColumnIndex(s.Column)
		if idx < r.Start.Col || idx > r.End.Col || (r.Cols() > 1 && idx == r.Start.Col) || ColumnName(idx) != s.Column || seen[s.Column] {
			return fmt.Errorf("series[%d].column must name a unique value column in %s", i, c.Range)
		}
		seen[s.Column] = true
		switch s.Mark {
		case "", "column", "line", "area":
		default:
			return fmt.Errorf("series[%d].mark must be column, line or area", i)
		}
		switch s.Axis {
		case "", "primary", "secondary":
		default:
			return fmt.Errorf("series[%d].axis must be primary or secondary", i)
		}
		if c.Stacking == "stacked" && s.Mark == "area" {
			if s.Error != 0 || s.Trend {
				return fmt.Errorf("column %s: stacked areas cannot use trends or error bars", s.Column)
			}
			if s.Axis == "secondary" {
				areas[1]++
			} else {
				areas[0]++
			}
		}
		if s.Color != "" && !chartHex.MatchString(s.Color) {
			return fmt.Errorf("series[%d].color must be #RRGGBB", i)
		}
		if s.Error < 0 || math.IsInf(s.Error, 0) || math.IsNaN(s.Error) {
			return fmt.Errorf("series[%d].error must be finite and nonnegative", i)
		}
	}
	if c.Type == "combo" && c.Stacking == "stacked" && max(areas[0], areas[1]) < 2 {
		return fmt.Errorf("stacked combo requires at least two area series on the same axis")
	}
	return nil
}

// LinearOverlay records the observation count and fitted endpoints. Start
// and End are zero-based indexes in the original categories, including gaps.
type LinearOverlay struct {
	Count int     `json:"count"`
	Start int     `json:"start"`
	End   int     `json:"end"`
	First float64 `json:"first"`
	Last  float64 `json:"last"`
}

type ChartLayer struct {
	ChartSeries
	Fit *LinearOverlay `json:"fit,omitempty"`
}

type ChartAxes struct {
	Primary   []float64    `json:"primary,omitempty"`
	Secondary []float64    `json:"secondary,omitempty"`
	Layers    []ChartLayer `json:"layers"`
}

func fitChartLine(c chartColumn) *LinearOverlay {
	scale := 0.0
	for _, value := range c.values {
		scale = math.Max(scale, math.Abs(value))
	}
	if scale == 0 {
		scale = 1
	}
	var fit LinearOverlay
	var meanX, meanY, xx, xy float64
	for i, value := range c.values {
		if c.gaps[i] != "" {
			continue
		}
		if fit.Count == 0 {
			fit.Start = i
		}
		fit.End = i
		fit.Count++
		x, y := float64(i), value/scale
		dx := x - meanX
		meanX += dx / float64(fit.Count)
		meanY += (y - meanY) / float64(fit.Count)
		xx += dx * (x - meanX)
		xy += dx * (y - meanY)
	}
	if fit.Count < 2 || xx == 0 {
		return nil
	}
	slope := xy / xx
	fit.First = (meanY + slope*(float64(fit.Start)-meanX)) * scale
	fit.Last = (meanY + slope*(float64(fit.End)-meanX)) * scale
	if math.IsInf(fit.First, 0) || math.IsInf(fit.Last, 0) {
		return nil
	}
	return &fit
}

func (p *ChartPreview) prepareCombo(chart Chart) error {
	overrides := map[string]ChartSeries{}
	for _, series := range chart.Series {
		overrides[series.Column] = series
	}
	p.plot = nil
	if chart.Stacking == "stacked" {
		if err := p.stackComboAreas(overrides); err != nil {
			return err
		}
		p.Warnings = append(p.Warnings, "Areas stack separately above and below zero on each axis. Columns and lines show original values.")
	}
	axes := &ChartAxes{}
	var lo, hi [2]float64
	var used [2]bool
	for i, c := range p.columns {
		name := ColumnName(c.col)
		layer := ChartLayer{ChartSeries: overrides[name]}
		layer.Column = name
		if layer.Mark == "" {
			layer.Mark = "column"
		}
		if layer.Axis == "" {
			layer.Axis = "primary"
		}
		if layer.Color == "" {
			layer.Color = chart.ThemeColor(i)
		}
		a := 0
		if layer.Axis == "secondary" {
			a = 1
		}
		used[a] = true
		for j, v := range c.values {
			if c.gaps[j] != "" {
				continue
			}
			if p.plot != nil {
				v = p.plot.columns[i].end[j]
			}
			low, high := v-layer.Error, v+layer.Error
			if math.IsInf(low, 0) || math.IsInf(high, 0) {
				return fmt.Errorf("%s: reduce the constant error amount", Cell{p.firstRow + j, c.col})
			}
			lo[a], hi[a] = min(lo[a], low), max(hi[a], high)
		}
		if layer.Trend {
			layer.Fit = fitChartLine(c)
			if layer.Fit == nil {
				return fmt.Errorf("column %s: a linear trend requires two numeric values and finite endpoints", name)
			}
			lo[a] = min(lo[a], layer.Fit.First, layer.Fit.Last)
			hi[a] = max(hi[a], layer.Fit.First, layer.Fit.Last)
		}
		axes.Layers = append(axes.Layers, layer)
	}
	if used[0] {
		axes.Primary = chartTicks(lo[0], hi[0])
	}
	if used[1] {
		axes.Secondary = chartTicks(lo[1], hi[1])
	}
	if used[0] && used[1] {
		p.Warnings = append(p.Warnings, "Two independent scales. Compare each series with its own axis.")
	}
	p.Axes = axes
	return nil
}

// Share the ordinary signed stack calculation while preserving original
// series order in chart pages and keeping the two axis populations separate.
func (p *ChartPreview) stackComboAreas(overrides map[string]ChartSeries) error {
	plot := &stackPlot{mode: "stacked", columns: make([]stackColumn, len(p.columns))}
	var groups [2][]int
	for i, c := range p.columns {
		s := overrides[ColumnName(c.col)]
		if s.Mark != "area" {
			plot.columns[i] = stackColumn{base: make([]float64, p.Rows), end: c.values}
			continue
		}
		a := 0
		if s.Axis == "secondary" {
			a = 1
		}
		groups[a] = append(groups[a], i)
	}
	for _, indexes := range groups {
		if len(indexes) == 0 {
			continue
		}
		subset := ChartPreview{Rows: p.Rows, firstRow: p.firstRow}
		for _, i := range indexes {
			subset.columns = append(subset.columns, p.columns[i])
		}
		if err := subset.prepareStacks("stacked"); err != nil {
			return err
		}
		for j, i := range indexes {
			plot.columns[i] = subset.plot.columns[j]
		}
	}
	p.plot = plot
	return nil
}
