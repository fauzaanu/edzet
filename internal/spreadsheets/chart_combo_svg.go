package spreadsheets

import (
	"fmt"
	"math"
	"strconv"
)

func (s *chartSVG) combo(chart Chart, p *ChartPreview) {
	const left, right, top, bottom = 100., 740., 128., 376.
	axes := p.Axes
	ticks := [2][]float64{axes.Primary, axes.Secondary}
	titles := [2]string{chart.PrimaryTitle, chart.SecondaryTitle}
	y := func(a int, v float64) float64 {
		ts := ticks[a]
		if len(ts) == 0 {
			return bottom
		}
		lo, hi := ts[0], ts[len(ts)-1]
		unit := math.Max(-lo, hi)
		if unit == 0 || hi == lo {
			return bottom
		}
		denom := hi/unit - lo/unit
		if denom == 0 || math.IsNaN(denom) || math.IsInf(denom, 0) {
			return bottom
		}
		return bottom - (bottom-top)*(v/unit-lo/unit)/denom
	}
	for a, ts := range ticks {
		if len(ts) == 0 {
			continue
		}
		labelX, titleX, anchor, side := left-8, left, "end", "Left"
		if a == 1 {
			labelX, titleX, anchor, side = right+8, right, "start", "Right"
		}
		title := titles[a]
		if title == "" {
			title = side + " axis"
		}
		s.add(`<text x="%.0f" y="109" text-anchor="%s" font-weight="600" unicode-bidi="plaintext">%s</text>`, titleX, []string{"start", "end"}[a], svgLabel(title, side, 24))
		for _, v := range ts {
			py := y(a, v)
			if a == 0 || len(axes.Primary) == 0 {
				s.add(`<path d="M100 %.4fH740" stroke="#dce3e7"/>`, py)
			}
			s.add(`<text x="%.1f" y="%.4f" text-anchor="%s" font-size="12">%s</text>`, labelX, py+4, anchor, strconv.FormatFloat(v, 'g', 6, 64))
		}
	}
	band := (right - left) / float64(p.Rows)
	x := func(i int) float64 { return left + band*(float64(i)+0.5) }
	for j := 0; j < min(7, p.Rows); j++ {
		i := int(math.Round(float64(j*(p.Rows-1)) / float64(max(1, min(7, p.Rows)-1))))
		s.add(`<text x="%.4f" y="397" text-anchor="middle" unicode-bidi="plaintext">%s</text>`, x(i), svgLabel(p.labels[i], strconv.Itoa(p.firstRow+i+1), 8))
	}
	if len(axes.Primary) > 0 && len(axes.Secondary) > 0 {
		s.add(`<text x="420" y="420" text-anchor="middle">Independent scales · read each series against its labeled axis</text>`)
	}
	bars := 0
	for j, l := range axes.Layers {
		if l.Mark == "column" {
			bars++
		}
		side := "Left"
		if l.Axis == "secondary" {
			side = "Right"
		}
		key := side + " · " + l.Mark
		if p.plot != nil && l.Mark == "area" {
			key += " · stacked"
		}
		if l.Trend {
			key += " · fit"
		}
		if l.Error > 0 {
			key += " ±" + strconv.FormatFloat(l.Error, 'g', 4, 64)
		}
		lx, ly := 26+j%2*410, 453+j/2*24
		s.add(`<rect x="%d" y="%d" width="12" height="12" fill="%s"/><text x="%d" y="%d" unicode-bidi="plaintext">%s</text><text x="%d" y="%d" text-anchor="end">%s</text>`, lx, ly-11, l.Color, lx+20, ly, svgLabel(p.columns[j].name, l.Column, 15), lx+375, ly, svgText(key))
	}
	width := band * 0.75 / float64(max(1, bars))
	slot := 0
	order := []string{"column", "area", "line"}
	if p.plot != nil {
		order[0], order[1] = order[1], order[0]
	}
	for _, mark := range order {
		for j, l := range axes.Layers {
			if l.Mark != mark {
				continue
			}
			a := 0
			if l.Axis == "secondary" {
				a = 1
			}
			c := p.columns[j]
			values := c.values
			baseline := func(i int) float64 { return 0 }
			if p.plot != nil && mark == "area" {
				values = p.plot.columns[j].end
				baseline = func(i int) float64 { return p.plot.columns[j].base[i] }
			}
			offset := 0.
			if mark == "column" {
				offset = width*(float64(slot)+0.5) - band*0.375
				slot++
			}
			zero := y(a, 0)
			for i, v := range c.values {
				if s.err != nil {
					return
				}
				if c.gaps[i] != "" {
					continue
				}
				px, py := x(i)+offset, y(a, values[i])
				caption := svgText(fmt.Sprintf("%s · %s · %s", Cell{p.firstRow + i, c.col}, p.labels[i], strconv.FormatFloat(v, 'g', -1, 64)))
				if mark == "column" {
					s.add(`<rect x="%.5f" y="%.5f" width="%.5f" height="%.5f" fill="%s"><title>%s</title></rect>`, px-width/2, min(py, zero), width, math.Abs(py-zero), l.Color, caption)
				} else {
					if i > 0 && c.gaps[i-1] == "" {
						prev := y(a, values[i-1])
						if mark == "area" {
							s.add(`<path d="M%.4f %.4fV%.4fL%.4f %.4fV%.4fZ" fill="%s" fill-opacity=".24"/>`, x(i-1), y(a, baseline(i-1)), prev, px, py, y(a, baseline(i)), l.Color)
						}
						s.add(`<path d="M%.4f %.4fL%.4f %.4f" fill="none" stroke="%s" stroke-width="2"/>`, x(i-1), prev, px, py, l.Color)
					}
					s.add(`<circle cx="%.4f" cy="%.4f" r="3" fill="%s"><title>%s</title></circle>`, px, py, l.Color, caption)
				}
				if l.Error > 0 {
					low, high := y(a, v-l.Error), y(a, v+l.Error)
					s.add(`<path d="M%.4f %.4fh8m-4 0V%.4fm-4 0h8" stroke="#263644" fill="none"/>`, px-4, low, high)
				}
			}
			if f := l.Fit; f != nil {
				s.add(`<path d="M%.4f %.4fL%.4f %.4f" stroke="%s" stroke-width="2" stroke-dasharray="6 4"><title>Linear fit · %d observations</title></path>`, x(f.Start)+offset, y(a, f.First), x(f.End)+offset, y(a, f.Last), l.Color, f.Count)
			}
		}
	}
}
