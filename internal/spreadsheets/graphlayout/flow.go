package graphlayout

import (
	"context"
	"fmt"
	"math"
)

// Span is a vertical interval in a flow column or an angular interval in radians.
type Span struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}

type Block struct {
	Vertex
	Stage int     `json:"stage"`
	X     float64 `json:"x"`
	Span  Span    `json:"span"`
	// Difference is incoming minus outgoing weight, including at terminals.
	Difference float64 `json:"difference"`
	Imbalanced bool    `json:"imbalanced"`
}

type Ribbon struct {
	Edge
	From Span `json:"from"`
	To   Span `json:"to"`
}

type FlowScene struct {
	Nodes []Block  `json:"nodes"`
	Links []Ribbon `json:"links"`
}

// Sankey uses longest-path stages. Zero-weight edges still specify topology.
func Sankey(ctx context.Context, input Graph) (FlowScene, error) {
	g, err := prepare(ctx, input)
	if err != nil {
		return FlowScene{}, err
	}
	return g.flow(ctx)
}

func (g *graph) flow(ctx context.Context) (FlowScene, error) {
	n := len(g.nodes)
	blocks := make([]Block, n)
	outgoing := make([][]int, n)
	incoming := make([]int, n)
	for k, e := range g.edges {
		i, j := g.index[e.Source], g.index[e.Target]
		outgoing[i] = append(outgoing[i], k)
		incoming[j]++
	}
	var queue []int
	for i, v := range g.nodes {
		diff := v.In - v.Out
		internal := incoming[i] > 0 && len(outgoing[i]) > 0
		blocks[i] = Block{Vertex: v, Difference: diff, Imbalanced: internal && math.Abs(diff) > 1e-12*max(v.In, v.Out)}
		if incoming[i] == 0 {
			queue = append(queue, i)
		}
	}
	last := 0
	for head := 0; head < len(queue); head++ {
		i := queue[head]
		for _, k := range outgoing[i] {
			j := g.index[g.edges[k].Target]
			blocks[j].Stage = max(blocks[j].Stage, blocks[i].Stage+1)
			last = max(last, blocks[j].Stage)
			incoming[j]--
			if incoming[j] == 0 {
				queue = append(queue, j)
			}
		}
	}
	if len(queue) != n {
		// Follow remaining predecessors until a repeated vertex identifies a cycle.
		pred := make([]int, n)
		start := 0
		for k, e := range g.edges {
			if incoming[g.index[e.Source]] > 0 {
				start = g.index[e.Target]
				pred[start] = k
			}
		}
		for range n {
			start = g.index[g.edges[pred[start]].Source]
		}
		e := g.edges[pred[start]]
		return FlowScene{}, fmt.Errorf("cycle through edge %q at %q: use a chord or network layout", e.ID, e.Ref)
	}
	if g.total == 0 {
		return FlowScene{}, fmt.Errorf("flow needs positive total weight")
	}
	counts := make([]int, last+1)
	heights := make([]sum, last+1)
	for _, b := range blocks {
		counts[b.Stage]++
		heights[b.Stage].add(max(b.In, b.Out) / g.total)
	}
	// Use one global scale so every link has equal thickness at both ends.
	scale := math.Inf(1)
	gap := func(stage int) float64 { return min(.025, .2/float64(counts[stage])) }
	for s, h := range heights {
		if h.total() > 0 {
			scale = min(scale, (1-gap(s)*float64(counts[s]-1))/h.total())
		}
	}
	y := make([]float64, last+1)
	for s, h := range heights {
		y[s] = max(0, (1-h.total()*scale-gap(s)*float64(counts[s]-1))/2)
	}
	from, to := make([]float64, n), make([]float64, n)
	for i, b := range blocks {
		s := b.Stage
		blocks[i].X = float64(s) / float64(max(1, last))
		from[i], to[i] = y[s], y[s]
		blocks[i].Span = take(&y[s], max(b.In, b.Out)/g.total*scale)
		y[s] += gap(s)
	}
	links := make([]Ribbon, len(g.edges))
	for k, e := range g.edges {
		if k%256 == 0 && ctx.Err() != nil {
			return FlowScene{}, ctx.Err()
		}
		w := e.Weight / g.total * scale
		links[k] = Ribbon{e, take(&from[g.index[e.Source]], w), take(&to[g.index[e.Target]], w)}
		if err := links[k].check(w); err != nil {
			return FlowScene{}, err
		}
	}
	return FlowScene{blocks, links}, ctx.Err()
}

func take(cursor *float64, width float64) Span {
	start := *cursor
	*cursor += width
	return Span{start, *cursor}
}

func (r Ribbon) check(width float64) error {
	for _, span := range []Span{r.From, r.To} {
		if r.Weight > 0 && (width == 0 || math.Abs(span.End-span.Start-width) > 1e-8*width) {
			return fmt.Errorf("edge %q at %q: weight range too wide for accurate geometry, split the selection", r.ID, r.Ref)
		}
	}
	return nil
}
