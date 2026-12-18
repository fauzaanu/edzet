package spreadsheets

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"edzet/internal/spreadsheets/geomaps"
)

const (
	mapFrameX = 60.0
	mapFrameY = 104.0
	mapFrameW = 720.0
	mapFrameH = 420.0
)

var (
	mapSeqClassic = [...]string{"#dbeafe", "#93c5fd", "#3b82f6", "#1d4ed8", "#1e3a8a"}
	mapSeqOcean   = [...]string{"#d9f2f0", "#7cd4cf", "#2aa6a1", "#0f7673", "#0b4b4a"}
	mapSeqEmber   = [...]string{"#fde8d8", "#f6b286", "#e0703c", "#b8402a", "#7a1f16"}
	mapDiverging  = [...]string{"#b8402a", "#e4967e", "#f4f1ea", "#82b4dc", "#2053a6"}
)

func mapRamp(theme string) [5]string {
	switch theme {
	case "ocean":
		return mapSeqOcean
	case "ember":
		return mapSeqEmber
	default:
		return mapSeqClassic
	}
}

func mapContinuousColor(theme string, val, lo, hi float64) string {
	ramp := mapRamp(theme)
	if math.IsNaN(val) || math.IsInf(val, 0) || math.IsNaN(lo) || math.IsNaN(hi) || hi <= lo {
		return ramp[2]
	}
	t := max(0.0, min(1.0, (val-lo)/(hi-lo)))
	if math.IsNaN(t) || math.IsInf(t, 0) {
		return ramp[2]
	}
	idx := int(math.Floor(t * float64(len(ramp)-1)))
	if idx < 0 {
		idx = 0
	} else if idx >= len(ramp) {
		idx = len(ramp) - 1
	}
	return ramp[idx]
}

func mapDivergingColor(val, lo, hi float64) string {
	if math.IsNaN(val) || math.IsInf(val, 0) || math.IsNaN(lo) || math.IsNaN(hi) {
		return mapDiverging[2]
	}
	span := max(math.Abs(lo), math.Abs(hi))
	if span == 0 || math.IsNaN(span) || math.IsInf(span, 0) || val == 0 {
		return mapDiverging[2]
	}
	t := max(-1.0, min(1.0, val/span))
	norm := (t + 1.0) / 2.0
	if math.IsNaN(norm) || math.IsInf(norm, 0) {
		return mapDiverging[2]
	}
	idx := int(math.Floor(norm * float64(len(mapDiverging)-1)))
	if idx < 0 {
		idx = 0
	} else if idx >= len(mapDiverging) {
		idx = len(mapDiverging) - 1
	}
	return mapDiverging[idx]
}

func mapDisplayLabel(mark MapRegionMark) string {
	if strings.TrimSpace(mark.Label) != "" {
		return mark.Label
	}
	if strings.TrimSpace(mark.Name) != "" {
		return mark.Name
	}
	return mark.ID
}

func mapNumber(v float64) string {
	return strconv.FormatFloat(v, 'g', -1, 64)
}

func (s *chartSVG) geoMap(c Chart, p *ChartPreview) error {
	if p == nil || p.geoMap == nil || p.Map == nil {
		return fmt.Errorf("preview this map chart before exporting")
	}
	scene := p.geoMap
	ms := p.Map

	// Fit the scene's projected [0, view.Width] x [0, view.Height] inside the
	// fixed 720x420 SVG map frame while preserving exact aspect ratio.
	vw := float64(max(1, scene.view.Width))
	vh := float64(max(1, scene.view.Height))
	scale := min(mapFrameW/vw, mapFrameH/vh)
	offX := mapFrameX + (mapFrameW-vw*scale)/2
	offY := mapFrameY + (mapFrameH-vh*scale)/2
	tx := func(x float64) float64 { return offX + x*scale }
	ty := func(y float64) float64 { return offY + y*scale }

	s.add(`<defs><clipPath id="map-clip"><rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" rx="6"/></clipPath>`, mapFrameX, mapFrameY, mapFrameW, mapFrameH)
	if ms.Kind == "arcmap" && ms.Directed {
		s.add(`<marker id="map-arc-arrow" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="6" markerHeight="6" orient="auto-start-reverse"><path d="M0 1 L10 5 L0 9 Z" fill="#1d4ed8"/></marker>`)
	}
	s.add(`</defs>`)

	// Ocean/canvas backdrop + subtle graticule grid.
	s.add(`<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" rx="6" fill="#f2f6fa" stroke="#cbd6e2" stroke-width="1"/>`, mapFrameX, mapFrameY, mapFrameW, mapFrameH)
	s.add(`<g clip-path="url(#map-clip)">`)
	for i := 1; i < 6; i++ {
		gx := mapFrameX + mapFrameW*float64(i)/6.0
		s.add(`<line x1="%.2f" y1="%.1f" x2="%.2f" y2="%.1f" stroke="#dde6f0" stroke-width="0.7" stroke-dasharray="3 3"/>`, gx, mapFrameY, gx, mapFrameY+mapFrameH)
	}
	for i := 1; i < 4; i++ {
		gy := mapFrameY + mapFrameH*float64(i)/4.0
		s.add(`<line x1="%.1f" y1="%.2f" x2="%.1f" y2="%.2f" stroke="#dde6f0" stroke-width="0.7" stroke-dasharray="3 3"/>`, mapFrameX, gy, mapFrameX+mapFrameW, gy)
	}

	catIndex := map[string]int{}
	for i, cat := range ms.Categories {
		catIndex[cat] = i
	}
	lo, hi := 0.0, 0.0
	if ms.ValueMin != nil && ms.ValueMax != nil {
		lo, hi = *ms.ValueMin, *ms.ValueMax
	}

	switch ms.Kind {
	case "geomap":
		s.renderGeoMapMarks(c, ms, scene.marks, catIndex, lo, hi, tx, ty, false)
	case "markermap":
		s.renderGeoMapMarks(c, ms, scene.marks, catIndex, lo, hi, tx, ty, true)
		s.renderMarkerClusters(c, ms, scene.clusters, catIndex, lo, hi, tx, ty)
	case "arcmap":
		s.renderGeoMapMarks(c, ms, scene.marks, catIndex, lo, hi, tx, ty, true)
		s.renderMapArcs(c, ms, scene.arcs, catIndex, tx, ty)
	}
	s.add(`</g>`)

	// Scale / map legend strip below map frame.
	s.renderMapLegend(c, ms, lo, hi)

	// Mandatory attribution and dataset version footer.
	credit := ms.Attribution
	if credit == "" {
		credit = fmt.Sprintf("%s · %s", ms.Source, ms.License)
	}
	footer := fmt.Sprintf("Attribution: %s · Dataset v%s · %s (zoom %.1f, center %.2f°, %.2f°)",
		credit, ms.DatasetVersion, ms.Projection, ms.Zoom, ms.CenterLon, ms.CenterLat)
	s.add(`<text x="420" y="592" text-anchor="middle" font-size="11" fill="#485969" unicode-bidi="plaintext"><tspan unicode-bidi="isolate">%s</tspan></text>`, svgText(footer))
	return s.err
}

func (s *chartSVG) renderGeoMapMarks(
	c Chart,
	ms *MapSummary,
	marks []MapRegionMark,
	catIndex map[string]int,
	lo, hi float64,
	tx, ty func(float64) float64,
	asBasemap bool,
) {
	labeled := map[int]bool{}
	labelBudget := 28
	if asBasemap {
		labelBudget = 0
	}

	s.add(`<g>`)
	for _, mk := range marks {
		if s.err != nil {
			return
		}
		display := mapDisplayLabel(mk)
		fill := "#e8edf2"
		stroke := "#8d9ead"
		strokeW := 0.9
		dash := ""
		statusNote := "no data"

		if asBasemap {
			fill = "#e9eef3"
			stroke = "#c2ceda"
			strokeW = 0.8
			statusNote = "basemap"
		} else if mk.Row < 0 {
			fill = "#e8edf2"
			stroke = "#9aa8b6"
			dash = ` stroke-dasharray="3 2"`
			statusNote = "unmatched"
		} else if ms.ScaleMode == "categorical" || (mk.Category != "" && !mk.HasValue) {
			if mk.Category != "" {
				idx := catIndex[mk.Category]
				fill = c.ThemeColor(idx)
				stroke = "#2d3f50"
				statusNote = mk.Category
			} else {
				fill = "#e8edf2"
				stroke = "#9aa8b6"
				dash = ` stroke-dasharray="3 2"`
				statusNote = "missing"
			}
		} else if mk.HasValue && mk.Value != nil {
			if ms.ScaleMode == "diverging" {
				fill = mapDivergingColor(*mk.Value, lo, hi)
			} else {
				fill = mapContinuousColor(c.Theme, *mk.Value, lo, hi)
			}
			stroke = "#334155"
			strokeW = 1.0
			statusNote = mapNumber(*mk.Value)
		} else if c.Map != nil && c.Map.Value == "" && c.Map.Category == "" {
			// Geometry-only preview without a value column.
			fill = "#cde2f5"
			stroke = "#476582"
			statusNote = "matched"
		} else {
			fill = "#e8edf2"
			stroke = "#9aa8b6"
			dash = ` stroke-dasharray="3 2"`
			statusNote = "missing"
		}

		caption := fmt.Sprintf("%s (%s) · %s", display, mk.ID, statusNote)
		if mk.Ref != "" {
			caption = mk.Ref + " · " + caption
		}
		if mk.Tiny {
			caption += " · tiny polygon (<1px)"
		}

		switch mk.Kind {
		case "Polygon":
			var d strings.Builder
			for _, ring := range mk.Paths {
				if len(ring) < 2 {
					continue
				}
				fmt.Fprintf(&d, "M%.3f %.3f", tx(ring[0].X), ty(ring[0].Y))
				for _, pt := range ring[1:] {
					fmt.Fprintf(&d, " L%.3f %.3f", tx(pt.X), ty(pt.Y))
				}
				d.WriteString(" Z ")
			}
			if d.Len() > 0 {
				s.add(`<path d="%s" fill="%s" fill-rule="evenodd" stroke="%s" stroke-width="%.2f"%s><title>%s</title></path>`,
					strings.TrimSpace(d.String()), fill, stroke, strokeW, dash, svgText(caption))
			}
			if mk.Tiny && mk.Locator != nil && !asBasemap {
				lx, ly := tx(mk.Locator.X), ty(mk.Locator.Y)
				s.add(`<circle cx="%.3f" cy="%.3f" r="6.0" fill="none" stroke="#c2410c" stroke-width="1.3" stroke-dasharray="2 2"/>`, lx, ly)
				s.add(`<circle cx="%.3f" cy="%.3f" r="2.6" fill="%s" stroke="#263644" stroke-width="0.9"><title>%s</title></circle>`, lx, ly, fill, svgText(caption))
			}
		case "LineString":
			for _, seg := range mk.Paths {
				if len(seg) < 2 {
					continue
				}
				var d strings.Builder
				fmt.Fprintf(&d, "M%.3f %.3f", tx(seg[0].X), ty(seg[0].Y))
				for _, pt := range seg[1:] {
					fmt.Fprintf(&d, " L%.3f %.3f", tx(pt.X), ty(pt.Y))
				}
				s.add(`<path d="%s" fill="none" stroke="%s" stroke-width="1.8"%s><title>%s</title></path>`,
					d.String(), stroke, dash, svgText(caption))
			}
		case "Point":
			if len(mk.Paths) > 0 && len(mk.Paths[0]) > 0 {
				pt := mk.Paths[0][0]
				s.add(`<circle cx="%.3f" cy="%.3f" r="4.0" fill="%s" stroke="%s" stroke-width="1.1"><title>%s</title></circle>`,
					tx(pt.X), ty(pt.Y), fill, stroke, svgText(caption))
			}
		}

		// Place one isolated bidi-safe label per feature when room allows.
		if labelBudget > 0 && !labeled[mk.Feature] && len(mk.Paths) > 0 && len(mk.Paths[0]) > 0 {
			lx, ly := markLabelPosition(mk, tx, ty)
			if lx >= mapFrameX+12 && lx <= mapFrameX+mapFrameW-12 && ly >= mapFrameY+14 && ly <= mapFrameY+mapFrameH-8 {
				labeled[mk.Feature] = true
				labelBudget--
				s.add(`<text x="%.3f" y="%.3f" text-anchor="middle" font-size="10.5" fill="#1e293b" unicode-bidi="plaintext"><tspan unicode-bidi="isolate">%s</tspan></text>`,
					lx, ly, svgLabel(display, mk.ID, 18))
			}
		}
	}
	s.add(`</g>`)
}

func markLabelPosition(mk MapRegionMark, tx, ty func(float64) float64) (float64, float64) {
	if mk.Tiny && mk.Locator != nil {
		return tx(mk.Locator.X), ty(mk.Locator.Y) - 10
	}
	pts := mk.Paths[0]
	minX, maxX := pts[0].X, pts[0].X
	minY, maxY := pts[0].Y, pts[0].Y
	for _, p := range pts[1:] {
		minX, maxX = min(minX, p.X), max(maxX, p.X)
		minY, maxY = min(minY, p.Y), max(maxY, p.Y)
	}
	return tx((minX + maxX) / 2), ty((minY+maxY)/2) + 3
}

func (s *chartSVG) renderMarkerClusters(
	c Chart,
	ms *MapSummary,
	clusters []MapMarkerCluster,
	catIndex map[string]int,
	lo, hi float64,
	tx, ty func(float64) float64,
) {
	maxSize := 0.0
	for _, cl := range clusters {
		if cl.Size != nil && *cl.Size > maxSize {
			maxSize = *cl.Size
		}
	}
	showLabels := len(clusters) <= 28

	s.add(`<g>`)
	for i, cl := range clusters {
		if s.err != nil {
			return
		}
		cx, cy := tx(cl.X), ty(cl.Y)
		fill := c.ThemeColor(0)
		if cl.Category != "" && cl.Category != "mixed" {
			fill = c.ThemeColor(catIndex[cl.Category])
		} else if cl.HasValue && cl.Value != nil && ms.ValueMin != nil && ms.ValueMax != nil {
			if ms.ScaleMode == "diverging" {
				fill = mapDivergingColor(*cl.Value, lo, hi)
			} else {
				fill = mapContinuousColor(c.Theme, *cl.Value, lo, hi)
			}
		} else if cl.Category == "mixed" {
			fill = c.ThemeColor(i % len(chartPalette))
		}

		refText := strings.Join(cl.Refs, ", ")
		valText := "no value"
		if cl.HasValue && cl.Value != nil {
			valText = mapNumber(*cl.Value)
		}
		caption := fmt.Sprintf("%s · count %d · %s · (%.3f, %.3f) · refs %s", cl.Label, cl.Count, valText, cl.Lat, cl.Lon, refText)

		if cl.Count > 1 {
			r := 9.0 + min(11.0, 3.2*math.Log2(float64(cl.Count)))
			s.add(`<circle cx="%.3f" cy="%.3f" r="%.2f" fill="%s" fill-opacity="0.22"/>`, cx, cy, r+4.0, fill)
			s.add(`<circle cx="%.3f" cy="%.3f" r="%.2f" fill="%s" stroke="white" stroke-width="1.6"><title>%s</title></circle>`, cx, cy, r, fill, svgText(caption))
			s.add(`<text x="%.3f" y="%.3f" text-anchor="middle" font-size="10.5" font-weight="700" fill="white">%d</text>`, cx, cy+3.8, cl.Count)
			if showLabels {
				s.add(`<text x="%.3f" y="%.3f" text-anchor="middle" font-size="10" fill="#1e293b" unicode-bidi="plaintext"><tspan unicode-bidi="isolate">%s</tspan></text>`,
					cx, cy+r+12, svgLabel(cl.Label, cl.ID, 16))
			}
		} else {
			r := 5.2
			if cl.Size != nil && maxSize > 0 && *cl.Size > 0 {
				r = 4.0 + 10.0*math.Sqrt(*cl.Size/maxSize)
			}
			s.add(`<circle cx="%.3f" cy="%.3f" r="%.2f" fill="%s" stroke="white" stroke-width="1.4"><title>%s</title></circle>`, cx, cy, r, fill, svgText(caption))
			if showLabels {
				s.add(`<text x="%.3f" y="%.3f" text-anchor="middle" font-size="10" fill="#1e293b" unicode-bidi="plaintext"><tspan unicode-bidi="isolate">%s</tspan></text>`,
					cx, cy+r+11, svgLabel(cl.Label, cl.ID, 16))
			}
		}
	}
	s.add(`</g>`)
}

func (s *chartSVG) renderMapArcs(
	c Chart,
	ms *MapSummary,
	arcs []MapArc,
	catIndex map[string]int,
	tx, ty func(float64) float64,
) {
	maxW := 0.0
	for _, a := range arcs {
		if a.Weight > maxW {
			maxW = a.Weight
		}
	}

	s.add(`<g fill="none">`)
	for i, a := range arcs {
		if s.err != nil {
			return
		}
		stroke := c.ThemeColor(0)
		if a.Category != "" {
			stroke = c.ThemeColor(catIndex[a.Category])
		} else if len(arcs) <= 8 {
			stroke = c.ThemeColor(i)
		}
		strokeW := 1.8
		if maxW > 0 && a.Weight > 0 {
			strokeW = 1.2 + 3.4*math.Sqrt(a.Weight/maxW)
		}
		dash := ""
		if a.Weight == 0 {
			strokeW = 1.1
			dash = ` stroke-dasharray="4 3"`
		}
		arrow := "—"
		if a.Directed {
			arrow = "→"
		}
		caption := fmt.Sprintf("%s · %s %s %s · weight %s", a.Ref, a.From, arrow, a.To, mapNumber(a.Weight))
		if a.Label != "" {
			caption = a.Label + " · " + caption
		}
		if a.SelfLink {
			caption += " · self-link"
			if a.Anchor != nil {
				ax, ay := tx(a.Anchor.X), ty(a.Anchor.Y)
				s.add(`<path d="M%.3f %.3f C%.3f %.3f %.3f %.3f %.3f %.3f" stroke="%s" stroke-width="%.2f" stroke-opacity="0.85"%s><title>%s</title></path>`,
					ax, ay, ax-16, ay-22, ax+16, ay-22, ax+0.5, ay, stroke, strokeW, dash, svgText(caption))
				s.add(`<circle cx="%.3f" cy="%.3f" r="3" fill="%s" stroke="white" stroke-width="1"/>`, ax, ay, stroke)
			}
			continue
		}
		if a.DatelineSplit {
			caption += " · dateline split"
		}
		for segIdx, seg := range a.Segments {
			if len(seg) < 2 {
				continue
			}
			var d strings.Builder
			fmt.Fprintf(&d, "M%.3f %.3f", tx(seg[0].X), ty(seg[0].Y))
			for _, pt := range seg[1:] {
				fmt.Fprintf(&d, " L%.3f %.3f", tx(pt.X), ty(pt.Y))
			}
			marker := ""
			if a.Directed && segIdx == len(a.Segments)-1 {
				marker = ` marker-end="url(#map-arc-arrow)"`
			}
			s.add(`<path d="%s" stroke="%s" stroke-width="%.2f" stroke-opacity="0.82" stroke-linecap="round"%s%s><title>%s</title></path>`,
				d.String(), stroke, strokeW, dash, marker, svgText(caption))
		}
		// Render endpoint dots for origin and destination.
		if len(a.Segments) > 0 {
			firstSeg := a.Segments[0]
			lastSeg := a.Segments[len(a.Segments)-1]
			if len(firstSeg) > 0 {
				p0 := firstSeg[0]
				s.add(`<circle cx="%.3f" cy="%.3f" r="2.8" fill="white" stroke="%s" stroke-width="1.4"/>`, tx(p0.X), ty(p0.Y), stroke)
			}
			if len(lastSeg) > 0 {
				p1 := lastSeg[len(lastSeg)-1]
				s.add(`<circle cx="%.3f" cy="%.3f" r="3.2" fill="%s" stroke="white" stroke-width="1"/>`, tx(p1.X), ty(p1.Y), stroke)
			}
		}
	}
	s.add(`</g>`)
}

func (s *chartSVG) renderMapLegend(c Chart, ms *MapSummary, lo, hi float64) {
	y := 548.0
	if ms.ScaleMode == "categorical" && len(ms.Categories) > 0 {
		shown := slices.Clone(ms.Categories)
		if len(shown) > 6 {
			shown = shown[:6]
		}
		x := 64.0
		for i, cat := range shown {
			color := c.ThemeColor(i)
			s.add(`<rect x="%.1f" y="%.1f" width="11" height="11" rx="2" fill="%s"/>`, x, y-10, color)
			s.add(`<text x="%.1f" y="%.1f" font-size="11" fill="#263644" unicode-bidi="plaintext"><tspan unicode-bidi="isolate">%s</tspan></text>`, x+15, y, svgLabel(cat, fmt.Sprintf("C%d", i+1), 12))
			x += 116
		}
		return
	}

	if ms.ValueMin != nil && ms.ValueMax != nil {
		var ramp [5]string
		if ms.ScaleMode == "diverging" {
			ramp = mapDiverging
		} else {
			ramp = mapRamp(c.Theme)
		}
		x0 := 64.0
		s.add(`<text x="%.1f" y="%.1f" font-size="11" fill="#485969">%s</text>`, x0, y, svgText(mapNumber(lo)))
		swX := x0 + 54
		for _, hexColor := range ramp {
			s.add(`<rect x="%.1f" y="%.1f" width="24" height="10" fill="%s" stroke="#cbd6e2" stroke-width="0.6"/>`, swX, y-9, hexColor)
			swX += 24
		}
		s.add(`<text x="%.1f" y="%.1f" font-size="11" fill="#485969">%s</text>`, swX+8, y, svgText(mapNumber(hi)))

		// Explicit Zero vs No data key swatches.
		infoX := swX + 86
		if ms.Kind == "geomap" {
			s.add(`<rect x="%.1f" y="%.1f" width="11" height="11" rx="2" fill="#e8edf2" stroke="#9aa8b6" stroke-dasharray="3 2"/>`, infoX, y-10)
			s.add(`<text x="%.1f" y="%.1f" font-size="11" fill="#485969">No data / unmatched</text>`, infoX+16, y)
			if ms.TinyPolygonCount > 0 {
				tx := infoX + 150
				s.add(`<circle cx="%.1f" cy="%.1f" r="5" fill="none" stroke="#c2410c" stroke-width="1.2" stroke-dasharray="2 2"/><circle cx="%.1f" cy="%.1f" r="2" fill="#263644"/>`, tx, y-4, tx, y-4)
				s.add(`<text x="%.1f" y="%.1f" font-size="11" fill="#485969">Tiny (&lt;1px) locator</text>`, tx+10, y)
			}
		} else if ms.Kind == "arcmap" {
			note := fmt.Sprintf("Arcs: %d", ms.ArcCount)
			if ms.DatelineSplitCount > 0 {
				note += fmt.Sprintf(" · %d dateline-split", ms.DatelineSplitCount)
			}
			if ms.SelfLinkCount > 0 {
				note += fmt.Sprintf(" · %d self-link loops", ms.SelfLinkCount)
			}
			s.add(`<text x="%.1f" y="%.1f" font-size="11" fill="#485969">%s</text>`, infoX, y, svgText(note))
		} else if ms.Kind == "markermap" {
			note := fmt.Sprintf("%d markers · %d clusters", ms.MarkerCount, ms.MarkerClusterCount)
			s.add(`<text x="%.1f" y="%.1f" font-size="11" fill="#485969">%s</text>`, infoX, y, svgText(note))
		}
		return
	}

	// Geometry-only / unweighted legend.
	note := fmt.Sprintf("Offline %s · %d features", ms.Kind, ms.FeatureCount)
	if ms.Kind == "markermap" {
		note = fmt.Sprintf("%d markers in %d clusters", ms.MarkerCount, ms.MarkerClusterCount)
	} else if ms.Kind == "arcmap" {
		note = fmt.Sprintf("%d arcs", ms.ArcCount)
	}
	s.add(`<text x="420" y="%.1f" text-anchor="middle" font-size="11" fill="#485969">%s</text>`, y, svgText(note))
}

// Keep unused geomaps import guard satisfied even if helper signatures evolve.
var _ = geomaps.Point{}
