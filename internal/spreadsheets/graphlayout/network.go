package graphlayout

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
)

type Mode string

const (
	Force         Mode = "force"
	Radial        Mode = "radial"
	Packed        Mode = "packed"
	MaxIterations      = 200
)

type Options struct {
	Mode       Mode   `json:"mode"`
	Seed       uint32 `json:"seed"`
	Iterations int    `json:"iterations"`
}

type Point struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}
type Position struct {
	Vertex
	Point
}
type NetworkScene struct {
	Options Options    `json:"options"`
	Nodes   []Position `json:"nodes"`
	Edges   []Curve    `json:"edges"`
}

// Network returns centers in the unit square and links keyed by endpoint ID.
func Network(ctx context.Context, input Graph, opts Options) (NetworkScene, error) {
	if opts.Mode == "" {
		opts.Mode = Force
	}
	switch opts.Mode {
	case Force:
		if opts.Iterations == 0 {
			opts.Iterations = 64
		}
		if opts.Iterations < 1 || opts.Iterations > MaxIterations {
			return NetworkScene{}, fmt.Errorf("choose 1–%d force iterations", MaxIterations)
		}
	case Radial, Packed:
		if opts.Iterations != 0 {
			return NetworkScene{}, fmt.Errorf("iterations require force mode")
		}
	default:
		return NetworkScene{}, fmt.Errorf("unknown network mode")
	}
	g, err := prepare(ctx, input)
	if err != nil {
		return NetworkScene{}, err
	}
	n := len(g.nodes)
	nodes := make([]Position, n)
	for i, v := range g.nodes {
		nodes[i].Vertex = v
	}
	rng := rand.New(rand.NewPCG(uint64(opts.Seed), 1))
	if n == 1 {
		nodes[0].Point = Point{.5, .5}
	} else if opts.Mode == Force {
		for i := range nodes {
			nodes[i].Point = Point{.1 + .8*rng.Float64(), .1 + .8*rng.Float64()}
		}
		if err := g.relax(ctx, nodes, opts.Iterations); err != nil {
			return NetworkScene{}, err
		}
	} else {
		rings(nodes, opts.Mode, rng.Float64())
	}
	if err := ctx.Err(); err != nil {
		return NetworkScene{}, err
	}
	edges := g.route(nodes)
	if err := ctx.Err(); err != nil {
		return NetworkScene{}, err
	}
	return NetworkScene{opts, nodes, edges}, nil
}

// Pack higher-degree vertices into inner rings with roughly equal spacing.
func rings(nodes []Position, mode Mode, rotation float64) {
	order := make([]int, len(nodes))
	for i := range order {
		order[i] = i
	}
	levels := 1
	if mode == Packed {
		slices.SortStableFunc(order, func(i, j int) int { return cmp.Compare(nodes[j].Degree, nodes[i].Degree) })
		nodes[order[0]].Point = Point{.5, .5}
		order = order[1:]
		for 3*levels*(levels+1) < len(order) {
			levels++
		}
	}
	for level := 1; level <= levels; level++ {
		count := len(order)
		if mode == Packed {
			count = min(count, 6*level)
		}
		radius := .44 * float64(level) / float64(levels)
		for j, i := range order[:count] {
			angle := 2 * math.Pi * (rotation + float64(j)/float64(count))
			nodes[i].Point = Point{.5 + radius*math.Cos(angle), .5 + radius*math.Sin(angle)}
		}
		order = order[count:]
	}
}

// Fixed cooling schedule and canonical reduction order make replay independent
// of input order. A weak pull to center keeps disconnected components in view.
func (g *graph) relax(ctx context.Context, nodes []Position, steps int) error {
	delta := make([]Point, len(nodes))
	k := .65 / math.Sqrt(float64(len(nodes)))
	type spring struct {
		i, j     int
		strength float64
	}
	springs := make([]spring, 0, len(g.edges))
	var active sum
	for _, e := range g.edges {
		if e.Weight > 0 && e.Source != e.Target {
			active.add(e.Weight)
			springs = append(springs, spring{g.index[e.Source], g.index[e.Target], e.Weight})
		}
	}
	for i, s := range springs {
		springs[i].strength = math.Sqrt(s.strength) / math.Sqrt(active.total()) * math.Sqrt(float64(len(springs)))
	}
	for step := range steps {
		for i, p := range nodes {
			delta[i] = Point{(.5 - p.X) * .35, (.5 - p.Y) * .35}
		}
		for i, p := range nodes {
			if i%64 == 0 && ctx.Err() != nil {
				return ctx.Err()
			}
			for j, q := range nodes[:i] {
				x, y := p.X-q.X, p.Y-q.Y
				if x == 0 && y == 0 {
					x = 1e-6
				}
				f := k * k / (x*x + y*y + 1e-10)
				delta[i].X += f * x
				delta[i].Y += f * y
				delta[j].X -= f * x
				delta[j].Y -= f * y
			}
		}
		for _, s := range springs {
			x, y := nodes[s.j].X-nodes[s.i].X, nodes[s.j].Y-nodes[s.i].Y
			f := s.strength * math.Sqrt(x*x+y*y) / k
			delta[s.i].X += f * x
			delta[s.i].Y += f * y
			delta[s.j].X -= f * x
			delta[s.j].Y -= f * y
		}
		temp := .08 * float64(steps-step) / float64(steps)
		for i, d := range delta {
			scale := temp / max(temp, math.Sqrt(d.X*d.X+d.Y*d.Y))
			nodes[i].X += scale * d.X
			nodes[i].Y += scale * d.Y
		}
	}
	// Uniformly fit the bounding box, avoiding point collisions from clipping.
	var extent float64
	for _, p := range nodes {
		extent = max(extent, math.Abs(p.X-.5), math.Abs(p.Y-.5))
	}
	if extent > 0 {
		for i, p := range nodes {
			nodes[i].Point = Point{.5 + .44*(p.X-.5)/extent, .5 + .44*(p.Y-.5)/extent}
		}
	}
	return ctx.Err()
}

// Curve is a cubic Bezier from the source center to the target center.
type Curve struct {
	Edge
	Control1 Point `json:"control1"`
	Control2 Point `json:"control2"`
}

// Separate parallel and reciprocal edges along a common normal. Keep all
// control points in the margin reserved by the node placement algorithms.
func (g *graph) route(nodes []Position) []Curve {
	type pair struct{ a, b int }
	key := func(e Edge) pair {
		a, b := g.index[e.Source], g.index[e.Target]
		return pair{min(a, b), max(a, b)}
	}
	counts := make(map[pair]int)
	for _, e := range g.edges {
		counts[key(e)]++
	}
	used := make(map[pair]int)
	curves := make([]Curve, len(g.edges))
	for i, e := range g.edges {
		k := key(e)
		rank, n := used[k], counts[k]
		used[k]++
		a, b := nodes[k.a], nodes[k.b]
		if k.a == k.b {
			r := .025 + .03*float64(rank+1)/float64(n)
			curves[i] = Curve{e, Point{a.X - r, a.Y - r}, Point{a.X + r, a.Y - r}}
			continue
		}
		dx, dy := b.X-a.X, b.Y-a.Y
		offset := (float64(rank) - float64(n-1)/2) * min(.04, .11/float64(n))
		scale := offset / max(1e-12, math.Hypot(dx, dy))
		p := Point{a.X + dx/3 - dy*scale, a.Y + dy/3 + dx*scale}
		q := Point{b.X - dx/3 - dy*scale, b.Y - dy/3 + dx*scale}
		if e.Source != a.ID {
			p, q = q, p
		}
		curves[i] = Curve{e, p, q}
	}
	return curves
}
