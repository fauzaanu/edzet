package spreadsheets

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Recompute from the private preview vectors. A caller may have edited the
// chart options or supplied a modified public profile since the preview.
func (s *chartSVG) distribution(c Chart, p *ChartPreview) error {
	q := *p
	q.Warnings = nil
	if err := q.prepareDistribution(context.Background(), c); err != nil {
		return err
	}
	if c.Type == "box" {
		s.drawBoxes(c, &q)
	} else {
		s.drawBins(c, &q)
	}
	return s.err
}

func distributionLocations(refs []Cell) string {
	var b strings.Builder
	for i := 0; i < len(refs); {
		j := i
		for j+1 < len(refs) && refs[j+1].Row == refs[j].Row+1 && refs[j+1].Col == refs[i].Col {
			j++
		}
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(Range{refs[i], refs[j]}.String())
		i = j + 1
	}
	return b.String()
}

func (s *chartSVG) drawBins(c Chart, p *ChartPreview) {
	bins := p.Distribution.Bins
	pareto := c.Type == "pareto"
	color := c.ThemeColor(0)
	line := c.ThemeColor(1)
	hi := 0
	for _, bin := range bins {
		hi = max(hi, bin.Count)
	}
	const left, top, bottom = 74., 125., 367.
	right := 805.
	if pareto {
		right = 769
	}
	step := max(1, (hi+3)/4)
	h := (bottom - top) / 4
	for i := 0; i <= 4; i++ {
		y := bottom - float64(i)*h
		s.add(`<path d="M74 %.2f H%.2f" stroke="#dce3e7"/><text x="65" y="%.2f" text-anchor="end">%d</text>`, y, right, y+4, i*step)
		if pareto {
			s.add(`<text x="778" y="%.2f" fill="%s">%d%%</text>`, y+4, line, i*25)
		}
	}
	s.add(`<text x="74" y="108" font-weight="600">Count</text>`)
	if pareto {
		s.add(`<text x="769" y="108" text-anchor="end" fill="%s" font-weight="600">Cumulative share</text>`, line)
	}
	band := (right - left) / float64(len(bins))
	var curve strings.Builder
	for i, b := range bins {
		x := left + float64(i)*band
		mid := x + band/2
		y := bottom - float64(b.Count)*h/float64(step)
		gap := min(1., band*.1)
		if pareto {
			gap = band * .14
		}
		caption := fmt.Sprintf("%s · %d of %d (%.3g%%)", b.Label, b.Count, p.Included, 100*b.Share)
		if pareto {
			caption += fmt.Sprintf(" · %.4g%% cumulative", 100*b.Cumulative)
		}
		if b.Count > 0 {
			caption += " · " + distributionLocations(p.distribution.refs[i])
		}
		s.add(`<rect x="%.3f" y="%.3f" width="%.3f" height="%.3f" fill="%s"><title>%s</title></rect>`, x+gap/2, y, band-gap, bottom-y, color, svgText(caption))
		if len(bins) <= 16 {
			s.add(`<text x="%.2f" y="%.2f" text-anchor="middle" font-size="12">%d</text>`, mid, y-6, b.Count)
		}
		if pareto {
			op := "L"
			if i == 0 {
				op = "M"
			}
			fmt.Fprintf(&curve, "%s%.3f %.3f", op, mid, bottom-(bottom-top)*b.Cumulative)
		}
	}
	if pareto {
		s.add(`<path d="%s" fill="none" stroke="white" stroke-width="5"/><path d="%s" fill="none" stroke="%s" stroke-width="2.5"/>`, curve.String(), curve.String(), line)
		for i, b := range bins {
			s.add(`<circle cx="%.3f" cy="%.3f" r="3.5" fill="%s" stroke="white"><title>%.5g%% cumulative</title></circle>`, left+(float64(i)+.5)*band, bottom-(bottom-top)*b.Cumulative, line, 100*b.Cumulative)
		}
	}
	num := len(bins)
	if num > 8 {
		num = 5
	}
	for j := 0; j < num; j++ {
		i := int(math.Round(float64(j*(len(bins)-1)) / float64(max(1, num-1))))
		x := max(78., min(right-26, left+band*(float64(i)+.5)))
		label := bins[i].axisLabel(i)
		s.add(`<text x="%.2f" y="389" text-anchor="middle" font-size="12">%s<title>%s</title></text>`, x, svgText(label), svgText(bins[i].Label))
	}
	rule := "Numeric intervals"
	if p.Distribution.Binning == "frequency" {
		rule = "Equal-frequency bins, ties kept together"
	}
	if pareto {
		rule = "Intervals ordered by count"
	}
	s.add(`<text x="420" y="421" text-anchor="middle" fill="#485969">%s · upper endpoints included · bar height shows count</text>`, rule)
	s.legend(0, p.columns[0].name, p.fieldID(p.columns[0].col), fmt.Sprintf("%d bins · n = %d", len(bins), p.Included), color)
}

// Preserve exact cut points in the title while fitting a compact numeric
// interval on the axis. Never print distinct endpoints as the same value.
func (b DistributionBin) axisLabel(i int) string {
	if len([]rune(b.Label)) <= 12 {
		return b.Label
	}
	if b.Lower == nil {
		return fmt.Sprintf("≤ %.4g", *b.Upper)
	}
	if b.Upper == nil {
		return fmt.Sprintf("> %.4g", *b.Lower)
	}
	if *b.Lower == *b.Upper {
		return fmt.Sprintf("%.4g", *b.Lower)
	}
	a, z := fmt.Sprintf("%.3g", *b.Lower), fmt.Sprintf("%.3g", *b.Upper)
	if a == z || len(a)+len(z) > 10 {
		return fmt.Sprintf("Bin %d", i+1)
	}
	return b.Label[:1] + a + ", " + z + "]"
}

func (s *chartSVG) drawBoxes(c Chart, p *ChartPreview) {
	o := c.Distribution
	if o == nil {
		o = &DistributionOptions{}
	}
	boxes := p.Distribution.Boxes
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, b := range boxes {
		if b.Count > 0 {
			lo = min(lo, b.Min)
			hi = max(hi, b.Max)
		}
	}
	domain := ResolvedChartScale{Min: lo, Max: hi}
	y := func(v float64) float64 {
		if hi == lo {
			return 242
		}
		return 369 - 254*domain.Position(v)
	}
	for i := 0; i <= 4; i++ {
		if i > 0 && hi == lo {
			break
		}
		t := float64(i) / 4
		value := lo*(1-t) + hi*t
		if !math.IsInf(hi-lo, 0) {
			value = math.FMA(hi-lo, t, lo)
		}
		label := strconv.FormatFloat(value, 'g', 5, 64)
		s.add(`<path d="M100 %.3f H812" stroke="#dce3e7"/><text x="91" y="%.3f" text-anchor="end" font-size="12">%s</text>`, y(value), y(value)+4, label)
	}
	band := 712. / float64(len(boxes))
	width := min(82., band*.58)
	prev := ""
	var means strings.Builder
	for i, b := range boxes {
		color := c.ThemeColor(i)
		x := 100 + band*(float64(i)+.5)
		name := p.columns[i].name
		legendName := name
		if len(boxes) > 12 {
			legendName = b.Column + " · " + name
		}
		count := fmt.Sprintf("n = %d · %d outliers", b.Count, b.Outliers)
		if b.Count == 0 {
			count = "No numeric values"
		}
		s.legend(i, legendName, b.Column, count, color)
		if len(boxes) > 12 {
			s.add(`<text x="%.2f" y="393" font-size="10" text-anchor="middle">%s</text>`, x, b.Column)
		} else {
			s.add(`<text x="%.2f" y="393" text-anchor="middle" unicode-bidi="plaintext">%s</text>`, x, svgLabel(name, b.Column, min(14, int(band/10))))
		}
		if b.Count == 0 {
			s.add(`<text x="%.2f" y="242" font-size="11" text-anchor="middle">—<title>No numeric values</title></text>`, x)
			prev = ""
			continue
		}
		l, r := x-width/2, x+width/2
		title := fmt.Sprintf("%s · n = %d · Q1 %g · median %g · Q3 %g · whiskers %g to %g · mean %g · %d outliers · %s", name, b.Count, b.Q1, b.Median, b.Q3, b.Low, b.High, b.Mean, b.Outliers, distributionLocations(p.distribution.refs[i]))
		s.add(`<g stroke="%s" stroke-width="1.8"><title>%s</title><path d="M%.3f %.3f V%.3f M%.3f %.3f V%.3f M%.3f %.3f H%.3f M%.3f %.3f H%.3f"/>`, color, svgText(title), x, y(b.High), y(b.Q3), x, y(b.Low), y(b.Q1), x-width*.28, y(b.High), x+width*.28, x-width*.28, y(b.Low), x+width*.28)
		s.add(`<rect x="%.3f" y="%.3f" width="%.3f" height="%.3f" fill="%s" fill-opacity=".19"/><path d="M%.3f %.3f H%.3f" stroke-width="3"/></g>`, l, y(b.Q3), width, y(b.Q1)-y(b.Q3), color, l, y(b.Median), r)
		if !o.HideOutliers {
			pts := p.distribution.outliers[i]
			for j := 0; j < len(pts); {
				k := j + 1
				for k < len(pts) && pts[k].value == pts[j].value {
					k++
				}
				var label strings.Builder
				fmt.Fprintf(&label, "%g · %d outliers", pts[j].value, k-j)
				for _, point := range pts[j:k] {
					label.WriteString(" · " + point.cell.String())
				}
				s.add(`<circle cx="%.3f" cy="%.3f" r="3.75" stroke="%s" stroke-width="1.75" fill="white"><title>%s</title></circle>`, x, y(pts[j].value), color, svgText(label.String()))
				j = k
			}
		}
		if o.MeanLine {
			coord := fmt.Sprintf("%.3f %.3f", x, y(b.Mean))
			if prev != "" {
				fmt.Fprintf(&means, "M%s L%s", prev, coord)
			}
			prev = coord
		}
		if o.ShowMean || o.MeanLine {
			s.add(`<path d="M%.3f %.3f l8 8 m0 -8 l-8 8" fill="none" stroke="#182f41" stroke-width="2.5"><title>Mean %g</title></path>`, x-4, y(b.Mean)-4, b.Mean)
		}
	}
	if means.Len() > 0 {
		s.add(`<path d="%s" fill="none" stroke="#182f41" stroke-width="1.8" stroke-dasharray="5 4"/>`, means.String())
	}
	note := "○ outliers"
	if o.HideOutliers {
		note = "outlier markers hidden"
	}
	if o.ShowMean || o.MeanLine {
		note += " · × mean"
	}
	s.add(`<text x="420" y="421" text-anchor="middle" fill="#485969">%s quartiles · 1.5 × IQR whiskers · %s</text>`, p.Distribution.Quartiles, note)
}
