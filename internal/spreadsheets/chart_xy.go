package spreadsheets

import (
	"fmt"
	"strings"
)

func xyChart(kind string) bool { return kind == "scatter" || kind == "bubble" }

// XY bindings select disjoint source columns within the same row window.
// Omitted bindings share the first X column. A bubble also needs a size role.
func xyBindings(c Chart, r Range) ([]ChartSeries, error) {
	if r.Cols() > MaxChartSeries+1 {
		return nil, fmt.Errorf("select at most %d XY columns", MaxChartSeries+1)
	}
	if r.Cols() < 2 || c.Type == "bubble" && r.Cols() < 3 {
		return nil, fmt.Errorf("chart.range: select numeric X, Y and (for bubbles) size columns")
	}
	if len(c.Series) == 0 {
		if c.Type == "bubble" && r.Cols() != 3 {
			return nil, fmt.Errorf("assign bubble X, Y and size columns explicitly for wider ranges")
		}
		out := make([]ChartSeries, 0, r.Cols()-1)
		for col := r.Start.Col + 1; col <= r.End.Col; col++ {
			layer := ChartSeries{Column: ColumnName(col), XColumn: ColumnName(r.Start.Col)}
			if c.Type == "bubble" {
				layer.SizeColumn = ColumnName(col + 1)
				col++
			}
			out = append(out, layer)
		}
		return out, nil
	}
	if len(c.Series) > MaxChartSeries {
		return nil, fmt.Errorf("too many XY series")
	}
	valid := func(name string) bool {
		i := ColumnIndex(name)
		return i >= r.Start.Col && i <= r.End.Col && ColumnName(i) == name
	}
	seen := map[string]bool{}
	for i, s := range c.Series {
		if !valid(s.Column) || !valid(s.XColumn) || s.Column == s.XColumn || seen[s.Column] {
			return nil, fmt.Errorf("series[%d]: choose distinct X and Y columns and a unique Y", i)
		}
		seen[s.Column] = true
		if c.Type == "bubble" {
			if !valid(s.SizeColumn) || s.SizeColumn == s.Column || s.SizeColumn == s.XColumn {
				return nil, fmt.Errorf("series[%d].sizeColumn must be a separate size field", i)
			}
		} else if s.SizeColumn != "" {
			return nil, fmt.Errorf("only bubble charts use sizeColumn")
		}
		if s.Mark != "" && s.Mark != "points" && s.Mark != "straight" && s.Mark != "smooth" {
			return nil, fmt.Errorf("series[%d].mark must be points, straight or smooth", i)
		}
		if s.HideMarkers && (s.Mark == "" || s.Mark == "points" || c.Type == "bubble") {
			return nil, fmt.Errorf("series[%d]: markers are required for points and bubbles", i)
		}
		if s.Axis != "" || s.Trend || s.Error != 0 || s.Color != "" && !chartHex.MatchString(s.Color) {
			return nil, fmt.Errorf("series[%d]: unsupported XY options or invalid color", i)
		}
	}
	return c.Series, nil
}

type xyLayer struct {
	style      ChartSeries
	gapColumns []int
	x, size    []float64
}
type xyPlot struct {
	layers  []xyLayer
	maxSize float64
}

func (p *ChartPreview) prepareXY(c Chart, r Range) error {
	bindings, err := xyBindings(c, r)
	if err != nil {
		return err
	}
	raw := p.columns
	column := func(name string) chartColumn { return raw[ColumnIndex(name)-r.Start.Col] }
	p.columns = nil
	p.xy = &xyPlot{}
	p.Axes = &ChartAxes{}
	p.Excluded = map[string]int{}
	p.Diagnostics = nil
	p.Min, p.Max = nil, nil
	p.Included = 0
	p.Series = len(bindings)
	var xlo, xhi float64
	hasX := false
	roles := map[string]string{}
	for _, s := range bindings {
		x, y := column(s.XColumn), column(s.Column)
		roles[s.XColumn] = "x"
		roles[s.Column] = "y"
		layer := xyLayer{style: s, x: x.values, gapColumns: make([]int, p.Rows)}
		inputs := []chartColumn{x, y}
		if s.SizeColumn != "" {
			size := column(s.SizeColumn)
			inputs = append(inputs, size)
			layer.size = size.values
			roles[s.SizeColumn] = "size"
		}
		y.gaps = make([]string, p.Rows)
		for i := 0; i < p.Rows; i++ {
			if layer.size != nil && layer.size[i] < 0 {
				return fmt.Errorf("%s%d: bubble size must be nonnegative", s.SizeColumn, p.firstRow+i+1)
			}
			for _, input := range inputs {
				if reason := input.gaps[i]; reason != "" {
					y.gaps[i] = reason
					layer.gapColumns[i] = input.col
					p.Excluded[reason]++
					if len(p.Diagnostics) < maxChartDiagnostics {
						p.Diagnostics = append(p.Diagnostics, ChartDiagnostic{Ref: Cell{p.firstRow + i, input.col}.String(), Reason: reason})
					}
					break
				}
			}
			if y.gaps[i] != "" {
				continue
			}
			if !hasX {
				xlo, xhi, hasX = x.values[i], x.values[i], true
			} else {
				xlo, xhi = min(xlo, x.values[i]), max(xhi, x.values[i])
			}
			p.include(y.values[i])
			if layer.size != nil {
				p.xy.maxSize = max(p.xy.maxSize, layer.size[i])
			}
		}
		p.Axes.Layers = append(p.Axes.Layers, ChartLayer{ChartSeries: s})
		p.xy.layers = append(p.xy.layers, layer)
		p.columns = append(p.columns, y)
	}
	var unused []string
	for i, f := range p.Fields {
		role := roles[f.Column]
		if role == "" {
			role = "unused"
			unused = append(unused, f.Column)
		}
		p.Fields[i].Role = role
	}
	if len(unused) > 0 {
		p.Warnings = append(p.Warnings, "Unbound columns: "+strings.Join(unused, ", "))
	}
	if p.Min != nil {
		p.Axes.Primary = chartTicks(min(0, *p.Min), max(0, *p.Max))
		p.Axes.Secondary = chartTicks(xlo, xhi)
	}
	return nil
}
