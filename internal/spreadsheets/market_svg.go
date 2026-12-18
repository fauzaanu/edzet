package spreadsheets

import (
	"fmt"
	"math"
	"strconv"
)

func (s *chartSVG) market(c Chart, p *ChartPreview) error {
	rows, profile, err := p.marketRows(c)
	if err != nil {
		return err
	}
	if profile.Count == 0 {
		return fmt.Errorf("stock charts need at least one complete observation")
	}
	m := c.Market
	const left, right, top = 108., 792., 142.
	bottom := 427.
	legend := "High to low · Right tick shows close"
	if m.Candles {
		legend = "Candles · Hollow for a rise · Filled for a fall · Line for no change"
	} else if m.Open != "" {
		legend = "High to low · Left tick shows open · Right tick shows close"
	}
	s.add(`<text x="420" y="109" text-anchor="middle" font-weight="600">%s</text><text x="20" y="122" font-weight="600">Price</text>`, legend)
	if m.Volume != "" {
		bottom = 313
		s.add(`<text x="20" y="350" font-weight="600">Volume</text><path d="M108 427 H792" stroke="#8094a8"/><text x="96" y="431" text-anchor="end">0</text>`)
		if profile.MaxVolume > 0 {
			s.add(`<text x="96" y="371" text-anchor="end" font-size="11">%s</text><path d="M108 367 H792" stroke="#dae2e9"/>`, strconv.FormatFloat(profile.MaxVolume, 'g', 6, 64))
		}
	}
	axis := ResolvedChartScale{Min: profile.Min, Max: profile.Max}
	priceY := func(v float64) float64 {
		if profile.Min == profile.Max {
			return (top + bottom) / 2
		}
		return bottom - (bottom-top)*axis.Position(v)
	}
	ticks := []float64{profile.Min}
	if profile.Min != profile.Max {
		ticks = axis.boundedTicks()
	}
	exact := false
	for i := 1; i < len(ticks); i++ {
		if strconv.FormatFloat(ticks[i], 'g', 6, 64) == strconv.FormatFloat(ticks[i-1], 'g', 6, 64) {
			exact = true
			break
		}
	}
	for _, tick := range ticks {
		y := priceY(tick)
		label := strconv.FormatFloat(tick, 'g', 6, 64)
		width := ""
		if exact {
			label = strconv.FormatFloat(tick, 'g', -1, 64)
			if len(label) > 13 {
				width = ` textLength="89" lengthAdjust="spacingAndGlyphs"`
			}
		}
		s.add(`<path d="M108 %.3f H792" stroke="#dae2e9"/><text x="96" y="%.3f" font-size="11" text-anchor="end"%s>%s</text>`, y, y+4, width, label)
	}
	band := (right - left) / float64(len(rows))
	half := min(19., band*.32)
	stroke := min(2., band*.27)
	labelStep := (len(rows) + 6) / 7
	for i, r := range rows {
		x := left + band*(float64(i)+.5)
		suffix := strconv.Itoa(p.firstRow + i + 1)
		category := ColumnName(p.categoryColumn) + suffix
		if i%labelStep == 0 {
			s.add(`<text x="%.3f" y="454" text-anchor="middle" unicode-bidi="plaintext" font-size="12">%s</text>`, x, svgLabel(p.labels[i], category, 7))
		}
		caption := category + " · " + p.labels[i]
		if r.gap != "" {
			size := min(4., band*.34)
			s.add(`<path d="M%.3f %.3f l%.3f 8 m0 -8 l%.3f 8" stroke="#60748a" stroke-width="%.3f"><title>%s</title></path>`, x-size, bottom+7, 2*size, -2*size, min(1.6, band*.4), svgText(caption+" · missing "+r.gap))
			continue
		}
		add := func(role, ref string, value float64) {
			if ref != "" {
				caption += " · " + role + " " + ref + suffix + " = " + strconv.FormatFloat(value, 'g', -1, 64)
			}
		}
		add("open", m.Open, r.open)
		add("high", m.High, r.high)
		add("low", m.Low, r.low)
		add("close", m.Close, r.close)
		add("volume", m.Volume, r.volume)
		color := c.ThemeColor(0)
		if m.Open != "" && r.close < r.open {
			color = c.ThemeColor(1)
		}
		s.add(`<g><title>%s</title><path d="M%.3f %.3f V%.3f" stroke="%s" stroke-width="%.3f"/>`, svgText(caption), x, priceY(r.high), priceY(r.low), color, stroke)
		cy := priceY(r.close)
		switch {
		case m.Candles:
			oy := priceY(r.open)
			fill := "white"
			if r.close < r.open {
				fill = color
			}
			if oy == cy {
				s.add(`<path d="M%.3f %.3f H%.3f" stroke="%s" stroke-width="%.3f"/>`, x-half, cy, x+half, color, stroke)
			} else {
				s.add(`<rect x="%.3f" y="%.3f" width="%.3f" height="%.3f" fill="%s" stroke="%s" stroke-width="%.3f"/>`, x-half, min(oy, cy), 2*half, math.Abs(oy-cy), fill, color, stroke)
			}
		default:
			if m.Open != "" {
				s.add(`<path d="M%.3f %.3f H%.3f" stroke="%s" stroke-width="%.3f"/>`, x-half, priceY(r.open), x, color, stroke)
			}
			s.add(`<path d="M%.3f %.3f H%.3f" stroke="%s" stroke-width="%.3f"/>`, x, cy, x+half, color, stroke)
		}
		if m.Volume != "" && profile.MaxVolume > 0 {
			h := r.volume / profile.MaxVolume * 60
			s.add(`<rect x="%.3f" y="%.3f" width="%.3f" height="%.3f" fill="%s"/>`, x-half, 427-h, 2*half, h, c.ThemeColor(2))
		}
		s.add("</g>")
	}
	if profile.Missing > 0 {
		s.add(`<text x="420" y="479" text-anchor="middle" fill="#485969">× Incomplete observation</text>`)
	}
	return s.err
}
