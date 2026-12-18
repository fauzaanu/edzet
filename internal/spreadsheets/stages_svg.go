package spreadsheets

import (
	"fmt"
	"strconv"
)

// Rebuild from the evaluated source vectors so a stale subtotal declaration
// or edited public profile cannot change the drawing.
func (s *chartSVG) stages(c Chart, p *ChartPreview) error {
	resolved := *p
	if err := resolved.prepareStages(c); err != nil {
		return err
	}
	if len(resolved.Stages) == 0 {
		return fmt.Errorf("select at least one stage")
	}
	if c.Type == "waterfall" {
		s.waterfall(c, &resolved)
	} else {
		s.funnel(c, &resolved)
	}
	return s.err
}

func stageCaption(stage Stage, label string) string {
	caption := stage.Ref + " · " + label + " · "
	if stage.Kind == "gap" {
		return svgText(caption + "missing (" + stage.Gap + ")")
	}
	if stage.Kind == "stage" {
		return svgText(caption + stageNumber(*stage.Value))
	}
	return svgText(caption + stage.Kind + " " + stageNumber(*stage.Value) + " · " + stageNumber(stage.Base) + " → " + stageNumber(stage.End))
}

func (s *chartSVG) waterfall(c Chart, p *ChartPreview) {
	var lo, hi float64
	for _, stage := range p.Stages {
		lo = min(lo, stage.End)
		hi = max(hi, stage.End)
	}
	ticks := chartTicks(lo, hi)
	scale := ResolvedChartScale{Min: min(lo, ticks[0]), Max: max(hi, ticks[len(ticks)-1])}
	y := func(v float64) float64 { return 366 - 238*scale.Position(v) }
	for _, tick := range ticks {
		color := "#dce3e7"
		if tick == 0 {
			color = "#63788b"
		}
		s.add(`<path d="M105 %.4f H814" stroke="%s"/><text x="96" y="%.4f" text-anchor="end" font-size="12">%s</text>`, y(tick), color, y(tick)+4, strconv.FormatFloat(tick, 'g', 6, 64))
	}
	last := p.Stages[len(p.Stages)-1]
	s.add(`<text x="105" y="106" font-weight="600">Running total</text><text x="813" y="106" text-anchor="end" font-weight="600">Ending balance · %s</text>`, stageNumber(last.End))
	band := 709 / float64(p.Rows)
	width := min(100, band*.68)
	labelStep := (p.Rows + 7) / 8
	for i, stage := range p.Stages {
		mid := 105 + (float64(i)+.5)*band
		left := mid - width/2
		tip := stageCaption(stage, p.labels[i])
		if i%labelStep == 0 {
			s.add(`<text x="%.3f" y="399" text-anchor="middle" font-size="12" unicode-bidi="plaintext">%s</text>`, max(133, min(778, mid)), svgLabel(p.labels[i], stage.Ref, 9))
		}
		if stage.Kind == "gap" {
			yGap := y(stage.End)
			r := min(4., band*.32)
			s.add(`<path d="M%.3f %.3f l%.3f %.3f m0 %.3f l%.3f %.3f" stroke="#63788b" stroke-width="1.8"><title>%s</title></path>`, mid-r, yGap-r, 2*r, 2*r, -2*r, -2*r, 2*r, tip)
			continue
		}
		if i > 0 && p.Stages[i-1].Kind != "gap" {
			level := y(p.Stages[i-1].End)
			s.add(`<path d="M%.3f %.3f H%.3f" stroke="#63788b" stroke-dasharray="3 2"/>`, mid-band+width/2, level, left)
		}
		tint := 0
		if stage.Kind == "gain" {
			tint = 2
		} else if stage.Kind == "loss" {
			tint = 3
		}
		top, bottom := min(y(stage.Base), y(stage.End)), max(y(stage.Base), y(stage.End))
		if top == bottom {
			s.add(`<path d="M%.3f %.4f h%.3f" stroke="%s" stroke-width="2"><title>%s</title></path>`, left, top, width, c.ThemeColor(tint), tip)
		} else {
			s.add(`<rect x="%.3f" y="%.4f" width="%.3f" height="%.4f" fill="%s"><title>%s</title></rect>`, left, top, width, bottom-top, c.ThemeColor(tint), tip)
		}
		value := stageNumber(*stage.Value)
		if stage.Kind == "gain" {
			value = "+" + value
		}
		if stage.Kind == "subtotal" {
			value = "=" + value
		}
		if band >= 56 && float64(len(value)*8+8) < band {
			s.add(`<text x="%.3f" y="%.3f" text-anchor="middle" font-weight="600">%s</text>`, mid, top-5, value)
		}
	}
	for j, item := range []struct {
		label string
		index int
	}{{"Start or subtotal", 0}, {"Gain (+)", 2}, {"Loss (−)", 3}} {
		x := 105 + 165*j
		s.add(`<rect x="%d" y="431" width="12" height="12" rx="2" fill="%s"/><text x="%d" y="442">%s</text>`, x, c.ThemeColor(item.index), x+19, item.label)
	}
	if p.Included < p.Rows {
		s.add(`<text x="610" y="442">× Missing · kept level</text>`)
	}
}

func (s *chartSVG) funnel(c Chart, p *ChartPreview) {
	maximum := 0.
	for _, stage := range p.Stages {
		maximum = max(maximum, stage.End)
	}
	s.add(`<text x="26" y="111" font-weight="600">Stage</text><text x="440" y="111" text-anchor="middle" font-weight="600">Relative to largest stage</text><text x="814" y="111" text-anchor="end" font-weight="600">Value</text>`)
	band := min(58., (294.+float64(max(0, p.Rows-12))*24)/float64(p.Rows))
	for i, stage := range p.Stages {
		y := 126 + (float64(i)+.5)*band
		label := p.labels[i]
		if len(p.Fields) == 1 {
			label = stage.Ref
		}
		tip := stageCaption(stage, label)
		s.add(`<text x="26" y="%.3f" fill="#485969">%d</text><text x="62" y="%.3f" unicode-bidi="plaintext">%s</text>`, y+4, i+1, y+4, svgLabel(label, stage.Ref, 16))
		value := "Missing"
		if stage.Kind == "gap" {
			s.add(`<path d="M220 %.3f H660" stroke="#63788b" stroke-dasharray="3 4"><title>%s</title></path>`, y, tip)
		} else {
			value = stageNumber(*stage.Value)
			if stage.End == 0 {
				s.add(`<path d="M440 %.3f v%.3f" stroke="%s" stroke-width="2"><title>%s</title></path>`, y-band*.33, band*.66, c.ThemeColor(0), tip)
			} else {
				width := 440 * (stage.End / maximum)
				if width < 1 {
					// Distinguish a subpixel positive stage from an actual zero.
					s.add(`<circle cx="440" cy="%.3f" r="2.5" fill="%s"><title>%s</title></circle>`, y, c.ThemeColor(0), tip)
				} else {
					s.add(`<rect x="%.4f" y="%.3f" width="%.4f" height="%.3f" rx="2" fill="%s"><title>%s</title></rect>`, 440-width/2, y-band*.39, width, band*.78, c.ThemeColor(0), tip)
				}
			}
		}
		if len(value) > 17 {
			value = strconv.FormatFloat(stage.End, 'g', 8, 64)
		}
		s.add(`<text x="814" y="%.3f" text-anchor="end">%s</text>`, y+4, value)
	}
}
