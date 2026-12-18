package spreadsheets

import (
	"fmt"
	"strconv"
	"strings"
)

func (s *chartSVG) radar(c Chart, p *ChartPreview) error {
	resolved := *p
	resolved.Warnings = nil
	if err := resolved.prepareRadar(c); err != nil {
		return err
	}
	_, columns, _, err := c.chartLayout()
	if err != nil {
		return err
	}
	scale := radarScale(p.columns)
	s.add(`<text x="30" y="195" font-weight="600">Ring values</text>`)
	for i, tick := range scale.Ticks {
		color := "#cad4de"
		if tick == 0 {
			color = "#52687b"
		}
		var points strings.Builder
		for j := range p.Rows {
			x, y := radarPoint(j, p.Rows, 18+27*float64(i))
			fmt.Fprintf(&points, "%.3f,%.3f ", x, y)
		}
		y := 215 + (4-i)*22
		s.add(`<polygon points="%s" fill="none" stroke="%s"/><path d="M30 %d h20" stroke="%s" stroke-width="2"/><text x="58" y="%d">%s</text>`, points.String(), color, y, color, y+4, strconv.FormatFloat(tick, 'g', 6, 64))
	}
	for i, label := range p.labels {
		x, y := radarPoint(i, p.Rows, 126)
		ref := p.sourceCell(p.firstRow+i, columns[0]).String()
		s.add(`<path d="M420 261 L%.3f %.3f" stroke="#d4dce3"><title>%s · %s</title></path>`, x, y, ref, svgText(label))
	}
	// Sample captions evenly for dense charts. Every spoke keeps its title.
	count := min(8, p.Rows)
	for j := range count {
		i := j * p.Rows / count
		// Leave extra horizontal room for script combining marks and wide captions.
		x, _ := radarPoint(i, p.Rows, 202)
		_, y := radarPoint(i, p.Rows, 155)
		ref := p.sourceCell(p.firstRow+i, columns[0]).String()
		s.add(`<text x="%.3f" y="%.3f" text-anchor="middle" unicode-bidi="plaintext">%s</text>`, x, y+4, svgLabel(p.labels[i], ref, 14))
	}
	for index, col := range p.columns {
		color := c.ThemeColor(index)
		if index >= len(chartPalette) {
			// The shared theme palettes contain eight entries.
			extra := [...]string{"#87482d", "#723379", "#286041", "#22406a"}
			color = extra[(index-len(chartPalette))%len(extra)]
		}
		points := make([]string, p.Rows)
		for i, v := range col.values {
			if col.gaps[i] == "" {
				x, y := radarPoint(i, p.Rows, 18+108*scale.Position(v))
				points[i] = fmt.Sprintf("%.3f,%.3f", x, y)
			}
		}
		path, complete := radarPath(points)
		fill := "none"
		if complete && c.Radar == "filled" {
			fill = color
		}
		if path != "" {
			s.add(`<path d="%s" fill="%s" fill-opacity="0.18" stroke="%s" stroke-width="2" stroke-linejoin="round"><title>%s</title></path>`, path, fill, color, svgText(col.name))
		}
		for i, point := range points {
			if point == "" {
				continue
			}
			ref := p.sourceCell(p.firstRow+i, col.col).String()
			x, y, _ := strings.Cut(point, ",")
			marker := "transparent"
			if c.Radar == "markers" || points[(i+p.Rows-1)%p.Rows] == "" && points[(i+1)%p.Rows] == "" {
				marker = color
			}
			s.add(`<circle cx="%s" cy="%s" r="3.5" fill="%s"><title>%s · %s · %s · %s</title></circle>`, x, y, marker, ref, svgText(col.name), svgText(p.labels[i]), strconv.FormatFloat(col.values[i], 'g', -1, 64))
		}
		ref := p.fieldID(col.col)
		s.legend(index, col.name, ref, ref, color)
	}
	return s.err
}
