package spreadsheets

import (
	"math"
	"strconv"
	"strings"
)

func xyFraction(ticks []float64, v float64) float64 {
	if len(ticks) == 0 {
		return 0
	}
	lo, hi := ticks[0], ticks[len(ticks)-1]
	scale := math.Max(-lo, hi)
	if scale == 0 || hi == lo {
		return 0.5
	}
	denom := hi/scale - lo/scale
	if denom == 0 || math.IsNaN(denom) || math.IsInf(denom, 0) {
		return 0.5
	}
	return (v/scale - lo/scale) / denom
}

func bubbleRadius(size, maximum float64) float64 {
	if maximum == 0 {
		return 0
	}
	return 18 * math.Sqrt(size/maximum)
}

func (s *chartSVG) xy(chart Chart, p *ChartPreview) {
	x := func(v float64) float64 { return 120 + 660*xyFraction(p.Axes.Secondary, v) }
	y := func(v float64) float64 { return 350 - 215*xyFraction(p.Axes.Primary, v) }
	for _, tick := range p.Axes.Primary {
		s.add(`<path d="M100 %.4fH800" stroke="#dce3e7"/><text x="92" y="%.4f" text-anchor="end">%s</text>`, y(tick), y(tick)+4, strconv.FormatFloat(tick, 'g', 6, 64))
	}
	for _, tick := range p.Axes.Secondary {
		s.add(`<path d="M%.4f 115V370" stroke="#dce3e7"/><text x="%.4f" y="387" text-anchor="middle">%s</text>`, x(tick), x(tick), strconv.FormatFloat(tick, 'g', 6, 64))
	}
	s.add(`<text x="100" y="108" font-weight="600" unicode-bidi="plaintext">%s</text><text x="450" y="408" text-anchor="middle" font-weight="600" unicode-bidi="plaintext">%s</text>`, svgLabel(chart.PrimaryTitle, "Y", 36), svgLabel(chart.SecondaryTitle, "X", 36))
	if chart.Type == "bubble" {
		s.add(`<text x="450" y="428" text-anchor="middle">Circle area represents size · zero sizes have no area</text>`)
	}
	for j, l := range p.xy.layers {
		c := p.columns[j]
		color := l.style.Color
		if color == "" {
			color = chart.ThemeColor(j)
		}
		binding := "X " + l.style.XColumn + " · Y " + l.style.Column
		if l.size != nil {
			binding += " · size " + l.style.SizeColumn
		}
		lx, ly := 26+j%2*410, 453+j/2*24
		s.add(`<rect x="%d" y="%d" width="12" height="12" fill="%s"/><text x="%d" y="%d" unicode-bidi="plaintext">%s</text><text x="%d" y="%d" text-anchor="end">%s</text>`, lx, ly-11, color, lx+20, ly, svgLabel(c.name, l.style.Column, 15), lx+375, ly, svgText(binding))
		for i, v := range c.values {
			if s.err != nil {
				return
			}
			if c.gaps[i] != "" {
				continue
			}
			px, py := x(l.x[i]), y(v)
			radius := 3.5
			row := strconv.Itoa(p.firstRow + i + 1)
			label := []string{l.style.XColumn + row + " = " + strconv.FormatFloat(l.x[i], 'g', -1, 64), l.style.Column + row + " = " + strconv.FormatFloat(v, 'g', -1, 64)}
			if l.size != nil {
				radius = bubbleRadius(l.size[i], p.xy.maxSize)
				label = append(label, l.style.SizeColumn+row+" = "+strconv.FormatFloat(l.size[i], 'g', -1, 64))
			}
			line := l.style.Mark == "straight" || l.style.Mark == "smooth"
			previous := i > 0 && c.gaps[i-1] == ""
			if line && previous {
				x0, y0 := x(l.x[i-1]), y(c.values[i-1])
				if l.style.Mark == "smooth" {
					mid := (x0 + px) / 2
					s.add(`<path d="M%.4f %.4fC%.4f %.4f %.4f %.4f %.4f %.4f" stroke-width="2" stroke="%s" fill="none"/>`, x0, y0, mid, y0, mid, py, px, py, color)
				} else {
					s.add(`<path d="M%.4f %.4fL%.4f %.4f" stroke-width="2" stroke="%s"/>`, x0, y0, px, py, color)
				}
			}
			// Preserve isolated observations even when connected markers are hidden.
			if !l.style.HideMarkers || (!previous && (i+1 == p.Rows || c.gaps[i+1] != "")) {
				s.add(`<circle cx="%.4f" cy="%.4f" r="%.5f" fill="%s" fill-opacity=".76"><title>%s</title></circle>`, px, py, radius, color, svgText(strings.Join(label, " · ")))
			}
		}
	}
}
