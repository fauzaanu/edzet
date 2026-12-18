package spreadsheets

import (
	"math"
	"unicode/utf8"
)

func cloneAxisOption[T any](v *T) *T {
	if v == nil {
		return nil
	}
	value := *v
	return &value
}

func (c *ChartScale) Clone() *ChartScale {
	if c == nil {
		return nil
	}
	s := *c
	s.Min = cloneAxisOption(c.Min)
	s.Max = cloneAxisOption(c.Max)
	s.Crossing = cloneAxisOption(c.Crossing)
	s.Decimals = cloneAxisOption(c.Decimals)
	return &s
}

// Do not change the tick geometry when long labels need extra room.
func (s *chartSVG) valueAxis(axis *ResolvedChartScale, position func(float64) float64, horizontal bool, right int) {
	line := func(pos float64, color string) {
		if horizontal {
			s.add(`<path d="M%.4f 110V376" stroke="%s"/>`, pos, color)
		} else {
			s.add(`<path d="M100 %.4f H%d" stroke="%s"/>`, pos, right, color)
		}
	}
	previous := math.Inf(-1)
	for i, tick := range axis.Ticks {
		pos := position(tick)
		if axis.Grid {
			line(pos, "#dce3e7")
		}
		label := axis.Labels[i]
		x, y, anchor, space, gap := 91., pos+4, "end", 84, 18.
		if horizontal {
			x, y, anchor, space, gap = pos, 397, "middle", 96, 102
		}
		if math.Abs(pos-previous) < gap {
			continue
		}
		previous = pos
		size := ""
		if utf8.RuneCountInString(label)*8 > space {
			size = ` textLength="84" lengthAdjust="spacingAndGlyphs"`
		}
		s.add(`<text x="%.4f" y="%.4f" text-anchor="%s" font-size="12"%s>%s</text>`, x, y, anchor, size, svgText(label))
	}
	line(position(axis.Crossing), "#63788b")
}
