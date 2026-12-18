package spreadsheets

// Equal dates share a coordinate without changing the source row order.
func (p *ChartPreview) categoryX(i int, origin, band float64) float64 {
	if p.elapsed == nil {
		return origin + (float64(i)+.5)*band
	}
	width := float64(p.Rows) * band
	first, last := p.elapsed[0], p.elapsed[p.Rows-1]
	if first == last {
		return origin + width/2
	}
	return origin + 16 + (width-32)*(p.elapsed[i]-first)/(last-first)
}

func (s *chartSVG) dateLabels(p *ChartPreview, x func(int) float64, y int) {
	last := -100.0
	for i, date := range p.elapsed {
		center := min(x(i), 785)
		if center-last < 100 {
			continue
		}
		last = center
		s.add(`<text x="%.4f" y="%d" text-anchor="middle"><title>%s</title>%s</text>`, center, y, svgText(p.labels[i]), SerialDate(date))
	}
}

// A hidden marker must never erase the only evidence of an isolated value.
func (s *chartSVG) markerVisible(c chartColumn, i int) bool {
	return !s.hideMarkers || (i == 0 || c.gaps[i-1] != "") && (i+1 == len(c.gaps) || c.gaps[i+1] != "")
}
