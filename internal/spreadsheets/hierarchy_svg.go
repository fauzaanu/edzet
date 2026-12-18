package spreadsheets

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

func hierarchyNumber(v float64) string {
	return strconv.FormatFloat(v, 'g', -1, 64)
}

func (s *chartSVG) hierarchy(c Chart, p *ChartPreview) error {
	if p == nil || p.hierarchy == nil || p.Hierarchy == nil {
		return fmt.Errorf("preview this hierarchy chart before exporting")
	}
	switch p.hierarchy.kind {
	case "treemap":
		return s.treemapHierarchy(c, p)
	case "sunburst":
		return s.sunburstHierarchy(c, p)
	default:
		return fmt.Errorf("unsupported hierarchy chart %q", p.hierarchy.kind)
	}
}

func hierarchyBranchColorIndex(nodes []HierarchyNode) map[string]int {
	branchIdx := map[string]int{}
	next := 0
	for _, n := range nodes {
		var key string
		if n.Depth == 0 {
			key = n.ID
		} else if len(n.Path) > 0 {
			// Pick the top-level branch within the active view.
			targetPos := len(n.Path) - 1 - n.Depth
			if targetPos >= 0 && targetPos < len(n.Path) {
				key = n.Path[targetPos]
			} else {
				key = n.Path[0]
			}
		} else {
			key = n.ID
		}
		if _, ok := branchIdx[key]; !ok {
			branchIdx[key] = next
			next++
		}
		branchIdx[n.ID] = branchIdx[key]
	}
	return branchIdx
}

func (s *chartSVG) treemapHierarchy(c Chart, p *ChartPreview) error {
	nodes := p.hierarchy.nodes
	const (
		ox = 48.0
		oy = 104.0
		pw = 744.0
		ph = 412.0
	)
	s.add(`<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" rx="6" fill="#f8fafc" stroke="#dce3e7"/>`, ox, oy, pw, ph)
	branchColor := hierarchyBranchColorIndex(nodes)

	// Render internal containers first (subtle fills + crisp outlines), then leaves on top.
	s.add(`<g>`)
	for _, n := range nodes {
		if s.err != nil {
			return s.err
		}
		if n.W <= 0 || n.H <= 0 {
			continue
		}
		x := ox + n.X*pw
		y := oy + n.Y*ph
		w := n.W * pw
		h := n.H * ph
		color := c.ThemeColor(branchColor[n.ID])
		pct := strconv.FormatFloat(n.Share*100, 'f', 1, 64) + "%"
		caption := fmt.Sprintf("%s · %s · %s (%s) · path %s", n.Ref, n.Label, hierarchyNumber(n.Value), pct, strings.Join(n.Path, " / "))
		if !n.Leaf {
			opacity := math.Max(0.08, 0.22-0.03*float64(n.Depth))
			s.add(`<rect x="%.3f" y="%.3f" width="%.3f" height="%.3f" fill="%s" fill-opacity="%.2f" stroke="%s" stroke-width="1.4"><title>%s</title></rect>`,
				x, y, w, h, color, opacity, color, svgText(caption))
			continue
		}
		fillOpacity := math.Max(0.55, 0.88-0.06*float64(n.Depth))
		s.add(`<rect x="%.3f" y="%.3f" width="%.3f" height="%.3f" fill="%s" fill-opacity="%.2f" stroke="white" stroke-width="1.2"><title>%s</title></rect>`,
			x, y, w, h, color, fillOpacity, svgText(caption))
		if w >= 56 && h >= 24 {
			limit := max(4, int((w-12)/7.5))
			s.add(`<text x="%.3f" y="%.3f" font-size="11" font-weight="600" fill="white" unicode-bidi="plaintext"><tspan unicode-bidi="isolate">%s</tspan></text>`,
				x+6, y+15, svgLabel(n.Label, n.ID, limit))
			if h >= 38 {
				s.add(`<text x="%.3f" y="%.3f" font-size="10" fill="white" fill-opacity="0.92">%s (%s)</text>`,
					x+6, y+29, svgText(hierarchyNumber(n.Value)), svgText(pct))
			}
		}
	}
	s.add(`</g>`)

	meta := fmt.Sprintf("Treemap · sort %s · max depth %d", p.Hierarchy.Sort, p.Hierarchy.MaxDepth)
	if len(p.Hierarchy.DrillPath) > 0 {
		meta += " · drill " + strings.Join(p.Hierarchy.DrillPath, " / ")
	}
	if p.Hierarchy.ZeroCount > 0 {
		meta += fmt.Sprintf(" · %d zero-value", p.Hierarchy.ZeroCount)
	}
	s.add(`<text x="420" y="540" text-anchor="middle" font-size="12" fill="#485969" unicode-bidi="plaintext"><tspan unicode-bidi="isolate">%s</tspan></text>`, svgText(meta))
	return s.err
}

func (s *chartSVG) sunburstHierarchy(c Chart, p *ChartPreview) error {
	nodes := p.hierarchy.nodes
	const (
		cx   = 420.0
		cy   = 312.0
		maxR = 196.0
	)
	pt := func(rad, theta float64) (float64, float64) {
		sin, cos := math.Sincos(theta)
		return cx + rad*sin, cy - rad*cos
	}
	branchColor := hierarchyBranchColorIndex(nodes)

	s.add(`<g>`)
	for _, n := range nodes {
		if s.err != nil {
			return s.err
		}
		span := n.EndAngle - n.StartAngle
		if span <= 0 || n.OuterR <= n.InnerR {
			continue
		}
		rI := n.InnerR * maxR
		rO := n.OuterR * maxR
		color := c.ThemeColor(branchColor[n.ID])
		fillOpacity := math.Max(0.45, 0.90-0.10*float64(n.Depth))
		pct := strconv.FormatFloat(n.Share*100, 'f', 1, 64) + "%"
		caption := fmt.Sprintf("%s · %s · %s (%s) · path %s", n.Ref, n.Label, hierarchyNumber(n.Value), pct, strings.Join(n.Path, " / "))
		if span >= 2*math.Pi-1e-9 {
			s.add(`<circle cx="%.1f" cy="%.1f" r="%.3f" fill="none" stroke="%s" stroke-opacity="%.2f" stroke-width="%.3f"><title>%s</title></circle>`,
				cx, cy, (rO+rI)/2, color, fillOpacity, rO-rI, svgText(caption))
		} else {
			ox1, oy1 := pt(rO, n.StartAngle)
			ox2, oy2 := pt(rO, n.EndAngle)
			ix2, iy2 := pt(rI, n.EndAngle)
			ix1, iy1 := pt(rI, n.StartAngle)
			large := 0
			if span > math.Pi {
				large = 1
			}
			s.add(`<path d="M%.3f %.3f A%.3f %.3f 0 %d 1 %.3f %.3f L%.3f %.3f A%.3f %.3f 0 %d 0 %.3f %.3f Z" fill="%s" fill-opacity="%.2f" stroke="white" stroke-width="1.2"><title>%s</title></path>`,
				ox1, oy1, rO, rO, large, ox2, oy2,
				ix2, iy2, rI, rI, large, ix1, iy1,
				color, fillOpacity, svgText(caption))
		}
		midR := (rI + rO) / 2
		arcLen := span * midR
		if arcLen >= 42 && (rO-rI) >= 18 {
			midA := (n.StartAngle + n.EndAngle) / 2
			lx, ly := pt(midR, midA)
			limit := max(3, int((arcLen-10)/7.5))
			s.add(`<text x="%.3f" y="%.3f" text-anchor="middle" font-size="10" font-weight="600" fill="white" unicode-bidi="plaintext"><tspan unicode-bidi="isolate">%s</tspan></text>`,
				lx, ly+3.5, svgLabel(n.Label, n.ID, limit))
		}
	}
	s.add(`</g>`)

	// Center total callout inside the inner sunburst hole.
	s.add(`<circle cx="%.1f" cy="%.1f" r="%.2f" fill="white" stroke="#dce3e7" stroke-width="1"/>`, cx, cy, 0.175*maxR)
	s.add(`<text x="%.1f" y="%.1f" text-anchor="middle" font-size="12" font-weight="600" fill="#263644">%s</text>`, cx, cy+4, svgText(hierarchyNumber(p.Hierarchy.TotalValue)))

	meta := fmt.Sprintf("Sunburst · clockwise from top · sort %s · max depth %d", p.Hierarchy.Sort, p.Hierarchy.MaxDepth)
	if len(p.Hierarchy.DrillPath) > 0 {
		meta += " · drill " + strings.Join(p.Hierarchy.DrillPath, " / ")
	}
	if p.Hierarchy.ZeroCount > 0 {
		meta += fmt.Sprintf(" · %d zero-value", p.Hierarchy.ZeroCount)
	}
	s.add(`<text x="420" y="540" text-anchor="middle" font-size="12" fill="#485969" unicode-bidi="plaintext"><tspan unicode-bidi="isolate">%s</tspan></text>`, svgText(meta))
	return s.err
}
