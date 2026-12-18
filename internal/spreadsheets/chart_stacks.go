package spreadsheets

import (
	"fmt"
	"math"
	"strconv"
)

// Keep geometry separate from raw observations. Percentages normalize each
// side of zero independently. An all-zero category stays at the baseline.
type stackColumn struct{ base, end []float64 }
type stackPlot struct {
	columns   []stackColumn
	low, high float64
	mode      string
}

const percentStackNote = "Positive and negative totals each represent 100% of their side. Zero totals stay at zero."

func (p *ChartPreview) prepareStacks(mode string) error {
	plot := &stackPlot{mode: mode}
	for _, c := range p.columns {
		column := stackColumn{base: make([]float64, p.Rows), end: c.values}
		if mode == "stacked" || mode == "percent" {
			column.end = make([]float64, p.Rows)
		}
		plot.columns = append(plot.columns, column)
	}
	for row := 0; row < p.Rows; row++ {
		var totals [2]float64
		if mode == "stacked" || mode == "percent" {
			for j, c := range p.columns {
				if c.gaps[row] != "" {
					continue
				}
				side := 0
				v := c.values[row]
				if v < 0 {
					side = 1
				}
				plot.columns[j].base[row] = totals[side]
				totals[side] += v
				if math.IsInf(totals[side], 0) {
					return fmt.Errorf("%s: stack total exceeds the numeric range. Rescale the values", p.sourceCell(p.firstRow+row, c.col))
				}
				plot.columns[j].end[row] = totals[side]
			}
		}
		for j, c := range p.columns {
			if c.gaps[row] != "" {
				continue
			}
			col := plot.columns[j]
			if mode == "percent" {
				total := totals[0]
				if c.values[row] < 0 {
					total = -totals[1]
				}
				if total != 0 {
					col.base[row] = col.base[row] / total * 100
					col.end[row] = col.end[row] / total * 100
				}
			}
			plot.low = min(plot.low, col.end[row])
			plot.high = max(plot.high, col.end[row])
		}
	}
	if mode == "percent" {
		p.Warnings = append(p.Warnings, percentStackNote)
	}
	p.plot = plot
	return nil
}

func (s *chartSVG) stacks(p *ChartPreview) {
	plot := p.plot
	horizontal := p.kind == "horizontal"
	grouped := plot.mode == "" || plot.mode == "grouped"
	ticks := chartTicks(plot.low, plot.high)
	lo, hi := ticks[0], ticks[len(ticks)-1]
	unit := math.Max(-lo, hi)
	scale := func(v float64) float64 {
		f := (v/unit - lo/unit) / (hi/unit - lo/unit)
		if horizontal {
			return 120 + 665*f
		}
		return 376 - 266*f
	}
	band := 700 / float64(p.Rows)
	origin := 100.
	if horizontal {
		band = 266 / float64(p.Rows)
		origin = 110
	}
	category := func(i int) float64 { return p.categoryX(i, origin, band) }
	if p.Scale != nil {
		scale = func(v float64) float64 {
			if horizontal {
				return 120 + 665*p.Scale.Position(v)
			}
			return 376 - 266*p.Scale.Position(v)
		}
		s.valueAxis(p.Scale, scale, horizontal, 800)
	} else {
		for _, tick := range ticks {
			label := strconv.FormatFloat(tick, 'g', 6, 64)
			if plot.mode == "percent" {
				label += "%"
			}
			v := scale(tick)
			color := "#dce3e7"
			if tick == 0 {
				color = "#63788b"
			}
			if horizontal {
				s.add(`<path d="M%.4f 110V376" stroke="%s"/><text x="%.4f" y="397" text-anchor="middle">%s</text>`, v, color, v, label)
			} else {
				s.add(`<path d="M100 %.4fH800" stroke="%s"/><text x="90" y="%.4f" text-anchor="end">%s</text>`, v, color, v+4, label)
			}
		}
	}
	if p.elapsed != nil {
		s.dateLabels(p, category, 397)
	} else {
		count := min(p.Rows, 7)
		for i := 0; i < count; i++ {
			row := int(math.Round(float64(i*(p.Rows-1)) / float64(max(1, count-1))))
			label := svgLabel(p.labels[row], p.observationID(row+p.firstRow), 8)
			if horizontal {
				s.add(`<text x="107" y="%.4f" text-anchor="end" unicode-bidi="plaintext">%s</text>`, category(row)+4, label)
			} else {
				s.add(`<text x="%.4f" y="397" text-anchor="middle" unicode-bidi="plaintext">%s</text>`, min(category(row), 785), label)
			}
		}
	}
	if plot.mode == "percent" {
		s.add(`<text x="420" y="420" text-anchor="middle">%s</text>`, svgText(percentStackNote))
	}
	width := band * 0.76
	if grouped {
		width /= float64(len(p.columns))
	}
	for j, c := range p.columns {
		baseColor := s.chart.ThemeColor(j)
		s.legend(j, c.name, p.fieldID(c.col), "", baseColor)
		col := plot.columns[j]
		offset := -0.38 * band
		if grouped {
			offset += float64(j) * width
		}
		for i, v := range c.values {
			if s.err != nil {
				return
			}
			if c.gaps[i] != "" {
				continue
			}
			color := s.pointColor(p.sourceCell(p.firstRow+i, c.col), baseColor)
			x := category(i)
			base, end := scale(col.base[i]), scale(col.end[i])
			desc := p.sourceCell(p.firstRow+i, c.col).String() + " · " + p.labels[i] + " · " + strconv.FormatFloat(v, 'g', -1, 64)
			if plot.mode == "percent" {
				desc += " · " + strconv.FormatFloat(col.end[i]-col.base[i], 'g', 6, 64) + "%"
			}
			if p.kind == "column" || horizontal {
				a, b, w, h := x+offset, min(base, end), width, math.Abs(end-base)
				if horizontal {
					a, b, w, h = b, a, h, w
				}
				s.add(`<rect x="%.5f" y="%.5f" width="%.5f" height="%.5f" fill="%s"><title>%s</title></rect>`, a, b, w, h, color, svgText(desc))
				continue
			}
			if i > 0 && c.gaps[i-1] == "" {
				prev := category(i - 1)
				top, low := scale(col.end[i-1]), scale(col.base[i-1])
				switch p.kind {
				case "step":
					s.add(`<path d="M%.4f %.4fH%.4fV%.4fH%.4fZ" fill="%s" fill-opacity=".4"/><path d="M%.4f %.4fH%.4fV%.4f" stroke="%s" stroke-width="2" fill="none"/>`, prev, top, x, low, prev, color, prev, top, x, end, color)
				case "area":
					s.add(`<path d="M%.4f %.4fL%.4f %.4fV%.4fL%.4f %.4fZ" fill="%s" fill-opacity=".4"/>`, prev, top, x, end, base, prev, low, color)
					fallthrough
				case "line":
					s.add(`<path d="M%.4f %.4fL%.4f %.4f" stroke="%s" stroke-width="2"/>`, prev, top, x, end, color)
				}
			}
			if s.markerVisible(c, i) {
				s.add(`<circle cx="%.4f" cy="%.4f" r="3" fill="%s"><title>%s</title></circle>`, x, end, color, svgText(desc))
			}
		}
	}
}
