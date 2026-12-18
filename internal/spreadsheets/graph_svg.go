package spreadsheets

import (
	stdcmp "cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"edzet/internal/spreadsheets/graphlayout"
)

func graphDisplayLabel(node graphlayout.Node) string {
	if strings.TrimSpace(node.Label) != "" {
		return node.Label
	}
	return node.ID
}

func graphNumber(v float64) string {
	return strconv.FormatFloat(v, 'g', -1, 64)
}

func graphSignedNumber(v float64) string {
	if v > 0 {
		return "+" + graphNumber(v)
	}
	return graphNumber(v)
}

func (s *chartSVG) graph(c Chart, p *ChartPreview) error {
	if p == nil || p.graph == nil || p.Graph == nil {
		return fmt.Errorf("preview this graph chart before exporting")
	}
	switch {
	case p.graph.network != nil:
		return s.networkGraph(c, p)
	case p.graph.flow != nil:
		return s.flowGraph(c, p)
	case p.graph.chord != nil:
		return s.chordGraph(c, p)
	default:
		return fmt.Errorf("graph preview is incomplete")
	}
}

func (s *chartSVG) networkGraph(c Chart, p *ChartPreview) error {
	scene := p.graph.network
	const (
		ox   = 220.0
		oy   = 112.0
		size = 400.0
	)
	px := func(u float64) float64 { return ox + u*size }
	py := func(v float64) float64 { return oy + v*size }

	if p.graph.directed {
		s.add(`<defs><marker id="graph-arrow" viewBox="0 0 10 10" refX="15" refY="5" markerWidth="6" markerHeight="6" orient="auto-start-reverse"><path d="M0 1 L10 5 L0 9 Z" fill="#52687b"/></marker></defs>`)
	}
	s.add(`<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" rx="8" fill="#f8fafc" stroke="#dce3e7"/>`, ox-14, oy-10, size+28, size+20)

	posByID := make(map[string]graphlayout.Position, len(scene.Nodes))
	maxDegree := 1
	for _, node := range scene.Nodes {
		posByID[node.ID] = node
		if node.Degree > maxDegree {
			maxDegree = node.Degree
		}
	}
	maxWeight := 0.0
	for _, edge := range scene.Edges {
		if edge.Weight > maxWeight {
			maxWeight = edge.Weight
		}
	}

	s.add(`<g fill="none">`)
	for _, edge := range scene.Edges {
		if s.err != nil {
			return s.err
		}
		src, ok1 := posByID[edge.Source]
		dst, ok2 := posByID[edge.Target]
		if !ok1 || !ok2 {
			continue
		}
		strokeWidth := 1.5
		if maxWeight > 0 && edge.Weight > 0 {
			strokeWidth = 1.1 + 3.2*math.Sqrt(edge.Weight/maxWeight)
		}
		dash := ""
		stroke := "#60748a"
		if edge.Weight == 0 {
			strokeWidth = 1.0
			dash = ` stroke-dasharray="4 3"`
			stroke = "#8a9baa"
		}
		marker := ""
		if p.graph.directed {
			marker = ` marker-end="url(#graph-arrow)"`
		}
		arrow := "—"
		if p.graph.directed {
			arrow = "→"
		}
		caption := fmt.Sprintf("%s · %s %s %s · weight %s", edge.Ref, edge.Source, arrow, edge.Target, graphNumber(edge.Weight))
		s.add(`<path d="M%.3f %.3f C%.3f %.3f %.3f %.3f %.3f %.3f" stroke="%s" stroke-width="%.2f" stroke-opacity="0.72"%s%s><title>%s</title></path>`,
			px(src.X), py(src.Y),
			px(edge.Control1.X), py(edge.Control1.Y),
			px(edge.Control2.X), py(edge.Control2.Y),
			px(dst.X), py(dst.Y),
			stroke, strokeWidth, dash, marker, svgText(caption))
	}
	s.add(`</g>`)

	// Choose which nodes get inline text captions to keep dense graphs readable.
	showLabel := make([]bool, len(scene.Nodes))
	if len(scene.Nodes) <= 48 {
		for i := range showLabel {
			showLabel[i] = true
		}
	} else {
		order := make([]int, len(scene.Nodes))
		for i := range order {
			order[i] = i
		}
		slices.SortStableFunc(order, func(a, b int) int {
			return stdcmp.Compare(scene.Nodes[b].Degree, scene.Nodes[a].Degree)
		})
		for _, idx := range order[:min(24, len(order))] {
			showLabel[idx] = true
		}
	}

	s.add(`<g>`)
	for i, node := range scene.Nodes {
		if s.err != nil {
			return s.err
		}
		cx, cy := px(node.X), py(node.Y)
		radius := 5.5
		if node.Degree > 0 {
			radius = 5.5 + 6.5*math.Sqrt(float64(node.Degree)/float64(maxDegree))
		}
		color := c.ThemeColor(i)
		display := graphDisplayLabel(node.Node)
		caption := fmt.Sprintf("%s · %s · in %s · out %s · degree %d", node.Ref, display, graphNumber(node.In), graphNumber(node.Out), node.Degree)
		if node.Degree == 0 {
			caption += " · isolated"
			s.add(`<circle cx="%.3f" cy="%.3f" r="%.2f" fill="none" stroke="%s" stroke-width="1.2" stroke-dasharray="3 2"/>`, cx, cy, radius+3.0, color)
			s.add(`<circle cx="%.3f" cy="%.3f" r="%.2f" fill="white" stroke="%s" stroke-width="2"><title>%s</title></circle>`, cx, cy, radius, color, svgText(caption))
		} else {
			s.add(`<circle cx="%.3f" cy="%.3f" r="%.2f" fill="%s" stroke="white" stroke-width="1.5"><title>%s</title></circle>`, cx, cy, radius, color, svgText(caption))
		}
		if showLabel[i] {
			anchor := "middle"
			lx, ly := cx, cy+radius+14
			if cy > oy+size-20 {
				ly = cy - radius - 6
			}
			s.add(`<text x="%.3f" y="%.3f" text-anchor="%s" font-size="11" fill="#263644" unicode-bidi="plaintext"><tspan unicode-bidi="isolate">%s</tspan></text>`, lx, ly, anchor, svgLabel(display, node.ID, 16))
		}
	}
	s.add(`</g>`)

	meta := fmt.Sprintf("Network layout: %s · seed %d", scene.Options.Mode, scene.Options.Seed)
	if scene.Options.Mode == graphlayout.Force {
		meta += fmt.Sprintf(" · %d iterations", scene.Options.Iterations)
	}
	if p.graph.directed {
		meta += " · directed"
	}
	if p.Graph.IsolatedCount > 0 {
		meta += fmt.Sprintf(" · %d isolated (dashed ring)", p.Graph.IsolatedCount)
	}
	s.add(`<text x="420" y="544" text-anchor="middle" font-size="12" fill="#485969">%s</text>`, svgText(meta))
	return s.err
}

func (s *chartSVG) flowGraph(c Chart, p *ChartPreview) error {
	scene := p.graph.flow
	const (
		left   = 112.0
		right  = 728.0
		top    = 134.0
		bottom = 498.0
		barW   = 16.0
	)
	bx := func(normX float64) float64 { return left + normX*(right-left-barW) }
	by := func(normY float64) float64 { return top + normY*(bottom-top) }

	blockByID := make(map[string]graphlayout.Block, len(scene.Nodes))
	stageX := map[int]float64{}
	maxStage := 0
	for _, b := range scene.Nodes {
		blockByID[b.ID] = b
		stageX[b.Stage] = b.X
		if b.Stage > maxStage {
			maxStage = b.Stage
		}
	}

	// Stage column headers.
	for st := 0; st <= maxStage; st++ {
		normX, ok := stageX[st]
		if !ok {
			continue
		}
		header := fmt.Sprintf("Stage %d", st+1)
		if st < len(p.graph.stageNames) && strings.TrimSpace(p.graph.stageNames[st]) != "" {
			header = p.graph.stageNames[st]
		}
		s.add(`<text x="%.3f" y="114" text-anchor="middle" font-size="12" font-weight="600" fill="#485969" unicode-bidi="plaintext"><tspan unicode-bidi="isolate">%s</tspan></text>`,
			bx(normX)+barW/2, svgLabel(header, fmt.Sprintf("S%d", st+1), 16))
	}

	// Render ribbons behind blocks.
	s.add(`<g>`)
	for _, link := range scene.Links {
		if s.err != nil {
			return s.err
		}
		src, ok1 := blockByID[link.Source]
		dst, ok2 := blockByID[link.Target]
		if !ok1 || !ok2 {
			continue
		}
		x0 := bx(src.X) + barW
		x1 := bx(dst.X)
		mx := (x0 + x1) / 2
		y0a, y0b := by(link.From.Start), by(link.From.End)
		y1a, y1b := by(link.To.Start), by(link.To.End)
		color := c.ThemeColor(src.Stage)
		caption := fmt.Sprintf("%s · %s → %s · weight %s", link.Ref, graphDisplayLabel(src.Node), graphDisplayLabel(dst.Node), graphNumber(link.Weight))
		if link.Weight == 0 {
			s.add(`<path d="M%.3f %.3f C%.3f %.3f %.3f %.3f %.3f %.3f" fill="none" stroke="#8a9baa" stroke-width="1.2" stroke-dasharray="4 3"><title>%s</title></path>`,
				x0, y0a, mx, y0a, mx, y1a, x1, y1a, svgText(caption))
			continue
		}
		s.add(`<path d="M%.3f %.3f C%.3f %.3f %.3f %.3f %.3f %.3f L%.3f %.3f C%.3f %.3f %.3f %.3f %.3f %.3f Z" fill="%s" fill-opacity="0.42"><title>%s</title></path>`,
			x0, y0a, mx, y0a, mx, y1a, x1, y1a,
			x1, y1b, mx, y1b, mx, y0b, x0, y0b,
			color, svgText(caption))
	}
	s.add(`</g>`)

	// Render stage blocks and imbalance indicators.
	dense := len(scene.Nodes) > 48
	s.add(`<g>`)
	for _, b := range scene.Nodes {
		if s.err != nil {
			return s.err
		}
		x := bx(b.X)
		y := by(b.Span.Start)
		rawH := by(b.Span.End) - y
		h := max(2.0, rawH)
		color := c.ThemeColor(b.Stage)
		display := graphDisplayLabel(b.Node)
		caption := fmt.Sprintf("%s · %s · in %s · out %s · diff %s", b.Ref, display, graphNumber(b.In), graphNumber(b.Out), graphSignedNumber(b.Difference))
		stroke := "white"
		strokeW := 1.0
		if b.Imbalanced {
			caption += fmt.Sprintf(" · IMBALANCED (in − out = %s)", graphSignedNumber(b.Difference))
			stroke = "#b83b2a"
			strokeW = 2.5
		}
		s.add(`<rect x="%.3f" y="%.3f" width="%.1f" height="%.3f" rx="2" fill="%s" stroke="%s" stroke-width="%.1f"><title>%s</title></rect>`,
			x, y, barW, h, color, stroke, strokeW, svgText(caption))

		midY := y + h/2
		if b.Imbalanced {
			// Visible warning badge and exact incoming - outgoing difference callout.
			bxBadge := x + barW/2
			byBadge := max(top+6, y-7)
			s.add(`<polygon points="%.3f,%.3f %.3f,%.3f %.3f,%.3f" fill="#b83b2a"><title>%s</title></polygon>`,
				bxBadge, byBadge-5, bxBadge-5, byBadge+4, bxBadge+5, byBadge+4, svgText(caption))
			s.add(`<text x="%.3f" y="%.3f" text-anchor="middle" font-size="10" font-weight="700" fill="#b83b2a">Δ %s</text>`,
				bxBadge, max(top+1, byBadge-7), svgText(graphSignedNumber(b.Difference)))
		}
		if !dense || rawH >= 12 || b.Imbalanced {
			anchor := "start"
			lx := x + barW + 7
			if b.Stage == 0 {
				anchor = "end"
				lx = x - 7
			} else if b.Stage == maxStage && maxStage > 0 {
				anchor = "start"
				lx = x + barW + 7
			}
			s.add(`<text x="%.3f" y="%.3f" text-anchor="%s" font-size="11" fill="#263644" unicode-bidi="plaintext"><tspan unicode-bidi="isolate">%s</tspan></text>`,
				lx, midY+4, anchor, svgLabel(display, b.ID, 15))
		}
	}
	s.add(`</g>`)

	if p.Graph.ImbalancedCount > 0 {
		noun := "internal nodes are imbalanced"
		if p.Graph.ImbalancedCount == 1 {
			noun = "internal node is imbalanced"
		}
		banner := fmt.Sprintf("Warning: %d %s (Δ = in − out shown; no synthetic balancing links added)", p.Graph.ImbalancedCount, noun)
		s.add(`<rect x="88" y="514" width="664" height="24" rx="4" fill="#fff4e6" stroke="#b83b2a" stroke-width="1"/><text x="420" y="530" text-anchor="middle" font-size="11" font-weight="600" fill="#8f2b1e">%s</text>`, svgText(banner))
	} else {
		kindLabel := "Graph"
		if len(p.Graph.Kind) > 0 {
			kindLabel = strings.ToUpper(p.Graph.Kind[:1]) + p.Graph.Kind[1:]
		}
		footer := fmt.Sprintf("%s flow · %d stages · balanced internal nodes", kindLabel, p.Graph.StageCount)
		s.add(`<text x="420" y="536" text-anchor="middle" font-size="12" fill="#485969">%s</text>`, svgText(footer))
	}
	return s.err
}

func (s *chartSVG) chordGraph(c Chart, p *ChartPreview) error {
	scene := p.graph.chord
	const (
		cx  = 420.0
		cy  = 318.0
		rO  = 164.0
		rI  = 148.0
		rIn = 145.0
	)
	pt := func(rad, theta float64) (float64, float64) {
		sin, cos := math.Sincos(theta)
		return cx + rad*sin, cy - rad*cos
	}
	lerpCenter := func(x, y, t float64) (float64, float64) {
		return x + (cx-x)*t, y + (cy-y)*t
	}

	sectorIndex := make(map[string]int, len(scene.Nodes))
	for i, sec := range scene.Nodes {
		sectorIndex[sec.ID] = i
	}

	// Render ribbons inside the ring first.
	s.add(`<g>`)
	for _, link := range scene.Links {
		if s.err != nil {
			return s.err
		}
		srcIdx := sectorIndex[link.Source]
		color := c.ThemeColor(srcIdx)
		arrow := "↔"
		if scene.Directed {
			arrow = "→"
		}
		caption := fmt.Sprintf("%s · %s %s %s · weight %s", link.Ref, link.Source, arrow, link.Target, graphNumber(link.Weight))
		if link.Weight == 0 {
			sx, sy := pt(rIn, link.From.Start)
			tx, ty := pt(rIn, link.To.Start)
			s.add(`<path d="M%.3f %.3f Q%.3f %.3f %.3f %.3f" fill="none" stroke="#8a9baa" stroke-width="1" stroke-dasharray="4 3"><title>%s</title></path>`,
				sx, sy, cx, cy, tx, ty, svgText(caption))
			continue
		}
		sa1, sa2 := link.From.Start, link.From.End
		ta1, ta2 := link.To.Start, link.To.End
		rTarget := rIn
		if scene.Directed {
			rTarget = rIn - 7.0
		}
		sx1, sy1 := pt(rIn, sa1)
		sx2, sy2 := pt(rIn, sa2)
		tx1, ty1 := pt(rTarget, ta1)
		tx2, ty2 := pt(rTarget, ta2)
		c1x, c1y := lerpCenter(sx2, sy2, 0.68)
		c2x, c2y := lerpCenter(tx1, ty1, 0.68)
		c3x, c3y := lerpCenter(tx2, ty2, 0.68)
		c4x, c4y := lerpCenter(sx1, sy1, 0.68)
		largeSrc := 0
		if sa2-sa1 > math.Pi {
			largeSrc = 1
		}
		largeDst := 0
		if ta2-ta1 > math.Pi {
			largeDst = 1
		}
		s.add(`<path d="M%.3f %.3f A%.1f %.1f 0 %d 1 %.3f %.3f C%.3f %.3f %.3f %.3f %.3f %.3f A%.1f %.1f 0 %d 1 %.3f %.3f C%.3f %.3f %.3f %.3f %.3f %.3f Z" fill="%s" fill-opacity="0.44" stroke="%s" stroke-opacity="0.65" stroke-width="0.6"><title>%s</title></path>`,
			sx1, sy1, rIn, rIn, largeSrc, sx2, sy2,
			c1x, c1y, c2x, c2y, tx1, ty1,
			rTarget, rTarget, largeDst, tx2, ty2,
			c3x, c3y, c4x, c4y, sx1, sy1,
			color, color, svgText(caption))
		if scene.Directed {
			midT := (ta1 + ta2) / 2
			tipX, tipY := pt(rIn, midT)
			base1X, base1Y := pt(rTarget-1.5, ta1+(ta2-ta1)*0.25)
			base2X, base2Y := pt(rTarget-1.5, ta1+(ta2-ta1)*0.75)
			s.add(`<polygon points="%.3f,%.3f %.3f,%.3f %.3f,%.3f" fill="%s" fill-opacity="0.82"/>`,
				tipX, tipY, base1X, base1Y, base2X, base2Y, color)
		}
	}
	s.add(`</g>`)

	// Choose visible radial labels for dense chords.
	showLabel := make([]bool, len(scene.Nodes))
	if len(scene.Nodes) <= 32 {
		for i := range showLabel {
			showLabel[i] = true
		}
	} else {
		order := make([]int, len(scene.Nodes))
		for i := range order {
			order[i] = i
		}
		slices.SortStableFunc(order, func(a, b int) int {
			return stdcmp.Compare(scene.Nodes[b].In+scene.Nodes[b].Out, scene.Nodes[a].In+scene.Nodes[a].Out)
		})
		for _, idx := range order[:min(24, len(order))] {
			showLabel[idx] = true
		}
	}

	// Render outer circular sectors.
	s.add(`<g>`)
	for i, sec := range scene.Nodes {
		if s.err != nil {
			return s.err
		}
		color := c.ThemeColor(i)
		display := graphDisplayLabel(sec.Node)
		caption := fmt.Sprintf("%s · %s · in %s · out %s · degree %d", sec.Ref, display, graphNumber(sec.In), graphNumber(sec.Out), sec.Degree)
		span := sec.Arc.End - sec.Arc.Start
		if span >= 2*math.Pi-1e-9 {
			s.add(`<circle cx="%.1f" cy="%.1f" r="%.1f" fill="none" stroke="%s" stroke-width="%.1f"><title>%s</title></circle>`,
				cx, cy, (rO+rI)/2, color, rO-rI, svgText(caption))
		} else if span > 0 {
			ox1, oy1 := pt(rO, sec.Arc.Start)
			ox2, oy2 := pt(rO, sec.Arc.End)
			ix2, iy2 := pt(rI, sec.Arc.End)
			ix1, iy1 := pt(rI, sec.Arc.Start)
			large := 0
			if span > math.Pi {
				large = 1
			}
			s.add(`<path d="M%.3f %.3f A%.1f %.1f 0 %d 1 %.3f %.3f L%.3f %.3f A%.1f %.1f 0 %d 0 %.3f %.3f Z" fill="%s"><title>%s</title></path>`,
				ox1, oy1, rO, rO, large, ox2, oy2,
				ix2, iy2, rI, rI, large, ix1, iy1,
				color, svgText(caption))
		} else {
			tx, ty := pt((rO+rI)/2, sec.Arc.Start)
			s.add(`<circle cx="%.3f" cy="%.3f" r="3.5" fill="white" stroke="%s" stroke-width="2"><title>%s</title></circle>`,
				tx, ty, color, svgText(caption))
		}
		if showLabel[i] {
			mid := (sec.Arc.Start + sec.Arc.End) / 2
			lx, ly := pt(rO+16, mid)
			sinMid := math.Sin(mid)
			anchor := "middle"
			if sinMid > 0.15 {
				anchor = "start"
			} else if sinMid < -0.15 {
				anchor = "end"
			}
			s.add(`<text x="%.3f" y="%.3f" text-anchor="%s" font-size="11" fill="#263644" unicode-bidi="plaintext"><tspan unicode-bidi="isolate">%s</tspan></text>`,
				lx, ly+4, anchor, svgLabel(display, sec.ID, 15))
		}
	}
	s.add(`</g>`)

	mode := "Undirected chord · clockwise from top"
	if scene.Directed {
		mode = "Directed chord · clockwise from top · tapered tips point to targets"
	}
	if p.Graph.IsolatedCount > 0 {
		mode += fmt.Sprintf(" · %d isolated", p.Graph.IsolatedCount)
	}
	s.add(`<text x="420" y="544" text-anchor="middle" font-size="12" fill="#485969">%s</text>`, svgText(mode))
	return s.err
}
