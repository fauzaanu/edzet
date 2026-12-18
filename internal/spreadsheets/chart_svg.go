package spreadsheets

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Local, script-free SVG. Only numbers and fixed palette entries are written
// into attributes. Workbook strings always pass through XML text escaping.
const maxChartSVGBytes = 8 << 20

var chartPalette = [...]string{"#2f6fb0", "#d07a2c", "#3f8f5a", "#b5475c", "#7a5bb5", "#2e8c8c", "#9a7b2f", "#5a6b7d"}

type chartSVG struct {
	bytes.Buffer
	hideMarkers bool
	chart       Chart
	points      map[Cell]string
	err         error
}

func (s *chartSVG) add(format string, args ...any) {
	if s.err != nil {
		return
	}
	fmt.Fprintf(&s.Buffer, format, args...)
	if s.Len() > maxChartSVGBytes {
		s.err = fmt.Errorf("SVG exceeds %d MiB, select a smaller range or shorten labels", maxChartSVGBytes>>20)
	}
}

func stripInvalidXMLRunes(v string) string {
	clean := true
	for _, r := range v {
		if (r < 0x20 && r != '\t' && r != '\n' && r != '\r') || r == 0xFFFE || r == 0xFFFF {
			clean = false
			break
		}
	}
	if clean {
		return v
	}
	var out strings.Builder
	out.Grow(len(v))
	for _, r := range v {
		if (r < 0x20 && r != '\t' && r != '\n' && r != '\r') || r == 0xFFFE || r == 0xFFFF {
			continue
		}
		out.WriteRune(r)
	}
	return out.String()
}

func svgText(v string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(stripInvalidXMLRunes(v)))
	return b.String()
}

// Use a source reference for oversized labels instead of slicing through a
// combining sequence. The full label remains in the accessible title.
func svgLabel(label, ref string, limit int) string {
	if strings.TrimSpace(label) == "" {
		return svgText(ref)
	}
	if utf8.RuneCountInString(label) > limit {
		return "<title>" + svgText(label) + "</title>" + svgText(ref) + "…"
	}
	return svgText(label)
}

func chartExclusions(p *ChartPreview) string {
	if p.Map != nil {
		var parts []string
		if p.Map.DuplicateCount > 0 {
			parts = append(parts, fmt.Sprintf("%d duplicate", p.Map.DuplicateCount))
		}
		if p.Map.UnmatchedRowCount > 0 {
			parts = append(parts, fmt.Sprintf("%d unmatched rows", p.Map.UnmatchedRowCount))
		}
		if p.Map.UnmatchedFeatureCount > 0 {
			parts = append(parts, fmt.Sprintf("%d unmatched features", p.Map.UnmatchedFeatureCount))
		}
		if p.Map.MissingRowCount > 0 {
			parts = append(parts, fmt.Sprintf("%d missing keys", p.Map.MissingRowCount))
		}
		if p.Map.MissingValueCount > 0 {
			parts = append(parts, fmt.Sprintf("%d missing values", p.Map.MissingValueCount))
		}
		if p.Map.ZeroValueCount > 0 {
			parts = append(parts, fmt.Sprintf("%d zero values", p.Map.ZeroValueCount))
		}
		if len(parts) == 0 {
			return "All map records matched"
		}
		return "Map status · " + strings.Join(parts, " · ")
	}
	if p.Market != nil {
		if p.Market.Missing == 0 {
			return "All observations included"
		}
		return fmt.Sprintf("Incomplete observations excluded · %d", p.Market.Missing)
	}
	var parts []string
	for _, reason := range []struct{ key, name string }{
		{"blank", "blank"}, {"formulaEmpty", "empty formula"}, {"text", "text"}, {"boolean", "boolean"}, {"error", "error"}, {"unusedSeries", "outside first series"},
	} {
		if count := p.Excluded[reason.key]; count > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", count, reason.name))
		}
	}
	if len(parts) == 0 {
		return "All values included"
	}
	return "Excluded · " + strings.Join(parts, " · ")
}

// Include exact locations in the exclusion tooltip without embedding any
// excluded values. Adjacent gaps of the same kind form one A1 range.
func exclusionLocations(p *ChartPreview) string {
	var refs strings.Builder
	if p.Map != nil {
		for _, d := range p.Map.Diagnostics {
			if len(d.Refs) > 0 {
				fmt.Fprintf(&refs, "%s %s (%s). ", d.Code, d.ID, strings.Join(d.Refs, ","))
			} else {
				fmt.Fprintf(&refs, "%s %s. ", d.Code, d.ID)
			}
		}
		for _, d := range p.Diagnostics {
			fmt.Fprintf(&refs, "%s %s. ", d.Reason, d.Ref)
		}
		return refs.String()
	}
	if p.Graph != nil || p.Hierarchy != nil {
		for _, d := range p.Diagnostics {
			fmt.Fprintf(&refs, "%s %s. ", d.Reason, d.Ref)
		}
		return refs.String()
	}
	write := func(reason string, start, end Cell) {
		fmt.Fprintf(&refs, "%s %s. ", reason, Range{start, end}.String())
	}
	for i, reason := range p.categoryGaps {
		if reason != "" {
			cell := p.sourceCell(p.firstRow+i, p.categoryColumn)
			write(reason, cell, cell)
		}
	}
	for series, c := range p.columns {
		columnAt := func(i int) int {
			if p.xy != nil {
				return p.xy.layers[series].gapColumns[i]
			}
			return c.col
		}
		for i := 0; i < len(c.gaps); {
			if c.gaps[i] == "" {
				i++
				continue
			}
			j := i + 1
			for j < len(c.gaps) && c.gaps[j] == c.gaps[i] && columnAt(i) == columnAt(j) {
				j++
			}
			write(c.gaps[i], p.sourceCell(p.firstRow+i, columnAt(i)), p.sourceCell(p.firstRow+j-1, columnAt(i)))
			i = j
		}
	}
	if p.Excluded["unusedSeries"] > 0 {
		for _, f := range p.Fields {
			if f.Role == "unused" {
				col := ColumnIndex(f.Column)
				if p.Orientation == "rows" {
					row, _ := strconv.Atoi(f.Column)
					col = row - 1
				}
				write("unusedSeries", p.sourceCell(p.firstRow, col), p.sourceCell(p.firstRow+p.Rows-1, col))
			}
		}
	}
	return refs.String()
}

func ChartSVG(chart Chart, p *ChartPreview) ([]byte, error) {
	if err := ValidateChart(chart); err != nil {
		return nil, err
	}
	_, _, ref, err := chart.chartLayout()
	if err != nil {
		return nil, err
	}
	if chart.Extend {
		if p == nil || p.SeedRange != ref {
			return nil, fmt.Errorf("preview this chart before exporting")
		}
		ref = p.Range
	}
	if p == nil || chart.Extend != (p.SeedRange != "") || !strings.EqualFold(p.SourceSheet, chart.SourceSheet) || p.kind != chart.Type || p.headers != chart.Headers || p.stacking != chart.Stacking || (p.elapsed != nil) != (chart.Spacing == "elapsed") || p.Range != ref || (p.Orientation == "rows") != (chart.Orientation == "rows") || (!GraphChart(chart.Type) && !MapChart(chart.Type) && !HierarchyChart(chart.Type) && len(p.columns) == 0) || (GraphChart(chart.Type) && !p.matchesGraphOptions(chart)) || (MapChart(chart.Type) && !p.matchesMapOptions(chart)) || (HierarchyChart(chart.Type) && !p.matchesHierarchyOptions(chart)) {
		return nil, fmt.Errorf("preview this chart before exporting")
	}
	if GraphChart(chart.Type) {
		if p.Graph == nil || p.Graph.NodeCount == 0 {
			return nil, fmt.Errorf("graph chart needs at least one node")
		}
	} else if HierarchyChart(chart.Type) {
		if p.Hierarchy == nil || p.Hierarchy.NodeCount == 0 {
			return nil, fmt.Errorf("hierarchy chart needs at least one node")
		}
	} else if MapChart(chart.Type) {
		if p.Map == nil || p.geoMap == nil {
			return nil, fmt.Errorf("preview this map chart before exporting")
		}
	} else if p.Included == 0 {
		return nil, fmt.Errorf("no numeric values, check the range and header setting")
	}
	entries := len(p.columns)
	if chart.Type == "pie" || chart.Type == "doughnut" {
		if p.Denominator == nil || *p.Denominator == 0 {
			return nil, fmt.Errorf("pie total is zero, include a positive value")
		}
		entries = p.Included
		if entries > 1024 {
			return nil, fmt.Errorf("SVG pie legend exceeds 1024 items, select a smaller range")
		}
	}
	title := chart.Title
	if title == "" {
		title = "Column chart"
		for _, item := range ChartCapabilities() {
			if chart.Type == item.Value {
				title = item.Label + " chart"
				break
			}
		}
	}
	// Resolve from the requested style so a reused data preview cannot
	// override the current scale or supply unvalidated SVG labels.
	resolved := *p
	resolved.Scale = nil
	if chart.Scale != nil {
		resolved.Scale, err = chart.Scale.Resolve(chart.Type, chart.Stacking, p)
		if err != nil {
			return nil, err
		}
	}
	p = &resolved
	s := chartSVG{hideMarkers: chart.HideMarkers, chart: chart, points: chart.PointColors(p)}
	height := 460 + ((entries+1)/2)*24
	if GraphChart(chart.Type) {
		height = 560
		if p.Graph != nil && p.Graph.ImbalancedCount > 0 {
			height = 576
		}
	}
	if HierarchyChart(chart.Type) {
		height = 560
	}
	if MapChart(chart.Type) {
		height = 610
	}
	if chart.Type == "funnel" {
		height += 24 * max(0, p.Rows-12)
	}
	exclusions := chartExclusions(p)

	if p.Scale != nil && p.Scale.LogBase != 0 {
		exclusions += " · Logarithmic scale (base " + strconv.FormatFloat(p.Scale.LogBase, 'g', -1, 64) + ")"
	}
	s.add(`<svg xmlns="http://www.w3.org/2000/svg" width="840" height="%d" viewBox="0 0 840 %d" role="img" aria-labelledby="title desc" font-family="system-ui, Faruma, Noto Sans Thaana, sans-serif" font-size="13" fill="#263644"><title id="title">%s</title><desc id="desc">%s %s. %s.</desc><rect width="100%%" height="100%%" fill="white"/>`, height, height, svgText(title), svgText(chart.Description), svgText(p.Summary), svgText(exclusions))
	s.add(`<g text-anchor="middle"><text x="420" y="35" font-size="21" font-weight="600" unicode-bidi="plaintext">%s</text><text x="420" y="60">%s</text><text x="420" y="81" fill="#485969">%s<title>%s</title></text></g>`, svgLabel(title, "Chart", 36), svgText(p.Summary), svgText(exclusions), svgText(exclusionLocations(p)))
	if chart.Type == "pie" || chart.Type == "doughnut" {
		s.pie(p)
		if chart.Type == "doughnut" {
			s.add(`<circle cx="420" cy="248" r="76" fill="white"/><text x="420" y="253" text-anchor="middle" font-weight="600">%s</text>`, strconv.FormatFloat(*p.Denominator, 'g', 8, 64))
		}
	} else if GraphChart(chart.Type) {
		if err := s.graph(chart, p); err != nil {
			return nil, err
		}
	} else if HierarchyChart(chart.Type) {
		if err := s.hierarchy(chart, p); err != nil {
			return nil, err
		}
	} else if MapChart(chart.Type) {
		if err := s.geoMap(chart, p); err != nil {
			return nil, err
		}
	} else if chart.Type == "radar" {
		if err := s.radar(chart, p); err != nil {
			return nil, err
		}
	} else if chart.Type == "stock" {
		if err := s.market(chart, p); err != nil {
			return nil, err
		}
	} else if StageChart(chart.Type) {
		if err := s.stages(chart, p); err != nil {
			return nil, err
		}
	} else if DistributionChart(chart.Type) {
		if err := s.distribution(chart, p); err != nil {
			return nil, err
		}
	} else if xyChart(chart.Type) {
		s.xy(chart, p)
	} else if chart.Type == "combo" {
		// Only validated overrides from the requested spec can reach SVG attributes.
		resolved := *p
		resolved.Warnings = nil
		if err := resolved.prepareCombo(chart); err != nil {
			return nil, err
		}
		s.combo(chart, &resolved)
	} else {
		if p.plot != nil {
			s.stacks(p)
		} else {
			s.cartesian(p)
		}
	}
	if p.SourceSheet != "" {
		sheet := svgText(p.SourceSheet)
		width := ""
		if utf8.RuneCountInString(p.SourceSheet) > 64 {
			width = ` textLength="640" lengthAdjust="spacingAndGlyphs"`
		}
		s.add(`<text x="26" y="%d" font-size="12" fill="#485969">Source sheet</text><text x="124" y="%d" font-size="12" unicode-bidi="plaintext"%s>%s</text>`, height-8, height-8, width, sheet)
	}
	s.add("</svg>")
	if s.err != nil {
		return nil, s.err
	}
	return s.Bytes(), nil
}

func (s *chartSVG) legend(index int, label, ref, value, color string) {
	x, y := 26+index%2*410, 453+index/2*24
	s.add(`<rect x="%d" y="%d" width="12" height="12" rx="2" fill="%s"/><text x="%d" y="%d" unicode-bidi="plaintext">%s</text><text x="%d" y="%d" text-anchor="end">%s</text>`, x, y-11, color, x+20, y, svgLabel(label, ref, 17), x+375, y, svgText(value))
}

func (s *chartSVG) pie(p *ChartPreview) {
	c := p.columns[0]
	s.add(`<text x="420" y="419" text-anchor="middle" unicode-bidi="plaintext">%s</text>`, svgLabel(c.name, p.fieldID(c.col), 48))
	angle := -math.Pi / 2
	index := 0
	for i, v := range c.values {
		if c.gaps[i] != "" {
			continue
		}
		ref := p.sourceCell(p.firstRow+i, c.col).String()
		value := strconv.FormatFloat(v, 'g', -1, 64)
		color := s.pointColor(p.sourceCell(p.firstRow+i, c.col), s.chart.ThemeColor(index))
		s.legend(index, p.labels[i], ref, value, color)
		if v > 0 {
			sweep := v / *p.Denominator * 2 * math.Pi
			end := angle + sweep
			caption := svgText(ref + " · " + p.labels[i] + " · " + value)
			if sweep >= 2*math.Pi {
				s.add(`<circle cx="420" cy="248" r="143" fill="%s"><title>%s</title></circle>`, color, caption)
			} else {
				large := 0
				if sweep > math.Pi {
					large = 1
				}
				s.add(`<path d="M420 248 L%.8f %.8f A143 143 0 %d 1 %.8f %.8f Z" fill="%s"><title>%s</title></path>`, 420+143*math.Cos(angle), 248+143*math.Sin(angle), large, 420+143*math.Cos(end), 248+143*math.Sin(end), color, caption)
			}
			angle = end
		}
		index++
	}
}

// Use the live grid's decimal step sequence. Extreme finite ranges can
// overflow the span or underflow the step, so fall back to the endpoints.
func chartTicks(lo, hi float64) []float64 {
	if lo == hi {
		if lo == 0 {
			hi = 1
		} else {
			delta := max(1.0, math.Abs(lo)*0.1)
			if math.IsInf(lo-delta, 0) || math.IsInf(hi+delta, 0) {
				return []float64{lo, hi}
			}
			lo, hi = lo-delta, hi+delta
		}
	}
	if lo > hi {
		lo, hi = hi, lo
	}
	raw := (hi - lo) / 5
	if !(raw > 0) || math.IsNaN(raw) || math.IsInf(raw, 0) {
		return []float64{lo, hi}
	}
	magnitude := math.Pow(10, math.Floor(math.Log10(raw)))
	for _, factor := range []float64{1, 2, 2.5, 5, 10} {
		step := factor * magnitude
		if step < raw || step == 0 || math.IsInf(step, 0) {
			continue
		}
		low, high := int(math.Floor(lo/step)), int(math.Ceil(hi/step))
		if math.IsInf(float64(high-low)*step, 0) {
			break
		}
		ticks := make([]float64, 0, high-low+1)
		for i := low; i <= high; i++ {
			ticks = append(ticks, float64(i)*step)
		}
		return ticks
	}
	return []float64{lo, hi}
}

func (s *chartSVG) cartesian(p *ChartPreview) {
	// Normalize before subtracting, including for opposite signs near MaxFloat.
	ticks := chartTicks(min(0, *p.Min), max(0, *p.Max))
	lo, hi := ticks[0], ticks[len(ticks)-1]
	scale := math.Max(-lo, hi)
	y := func(v float64) float64 {
		if scale == 0 || hi == lo {
			return 390
		}
		denom := hi/scale - lo/scale
		if denom == 0 || math.IsNaN(denom) || math.IsInf(denom, 0) {
			return 390
		}
		return 390 - 280*(v/scale-lo/scale)/denom
	}
	if p.Scale != nil {
		y = func(v float64) float64 { return 390 - 280*p.Scale.Position(v) }
		s.valueAxis(p.Scale, y, false, 812)
	} else {
		for _, tick := range ticks {
			s.add(`<path d="M100 %.4f H812" stroke="#dce3e7"/><text x="91" y="%.4f" text-anchor="end" font-size="12">%s</text>`, y(tick), y(tick)+4, strconv.FormatFloat(tick, 'g', 6, 64))
		}
		s.add(`<path d="M100 %.4f H812" stroke="#63788b"/>`, y(0))
	}
	band := 712 / float64(p.Rows)
	x := func(i int) float64 { return p.categoryX(i, 100, band) }
	if p.elapsed != nil {
		s.dateLabels(p, x, 417)
	} else {
		labelCount := min(7, p.Rows)
		for j := 0; j < labelCount; j++ {
			i := int(math.Round(float64(j*(p.Rows-1)) / float64(max(1, labelCount-1))))
			s.add(`<text x="%.4f" y="417" text-anchor="middle" unicode-bidi="plaintext">%s</text>`, min(788, x(i)), svgLabel(p.labels[i], p.observationID(p.firstRow+i), 8))
		}
	}
	bar := band * 0.75 / float64(len(p.columns))
	var callout string
	for j, c := range p.columns {
		baseColor := s.chart.ThemeColor(j)
		s.legend(j, c.name, p.fieldID(c.col), "", baseColor)
		for i, v := range c.values {
			if s.err != nil {
				return
			}
			if c.gaps[i] != "" {
				continue
			}
			ref := p.sourceCell(p.firstRow+i, c.col).String()
			color := s.pointColor(p.sourceCell(p.firstRow+i, c.col), baseColor)
			caption := svgText(ref + " · " + p.labels[i] + " · " + strconv.FormatFloat(v, 'g', -1, 64))
			if p.kind == "line" {
				if i > 0 && c.gaps[i-1] == "" {
					s.add(`<path d="M%.4f %.4f L%.4f %.4f" stroke="%s" stroke-width="2"/>`, x(i-1), y(c.values[i-1]), x(i), y(v), color)
				}
				if s.markerVisible(c, i) {
					s.add(`<circle cx="%.4f" cy="%.4f" r="3" fill="%s"><title>%s</title></circle>`, x(i), y(v), color, caption)
				}
			} else {
				left := x(i) - band*0.375 + float64(j)*bar
				if bar < 1 && callout == "" && math.Abs(v) == math.Max(math.Abs(*p.Max), math.Abs(*p.Min)) && v != 0 {
					// A subpixel column can disappear in a raster preview of the vector.
					cx := left + bar/2
					anchor, tx := "start", cx+9
					if cx > 456 {
						anchor, tx = "end", cx-9
					}
					callout = fmt.Sprintf(`<circle cx="%.4f" cy="%.4f" r="4" fill="%s"/><text x="%.4f" y="%.4f" text-anchor="%s" font-weight="600">%s · %s</text>`, cx, y(v), color, tx, y(v)+4, anchor, ref, strconv.FormatFloat(v, 'g', -1, 64))
				}
				s.add(`<rect x="%.6f" y="%.6f" width="%.6f" height="%.6f" fill="%s"><title>%s</title></rect>`, left, min(y(0), y(v)), bar, math.Abs(y(0)-y(v)), color, caption)
			}
		}
	}
	s.add("%s", callout)
}
