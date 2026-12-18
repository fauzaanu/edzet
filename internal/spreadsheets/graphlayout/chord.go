package graphlayout

import (
	"context"
	"fmt"
	"math"
)

type Sector struct {
	Vertex
	Arc Span `json:"arc"`
}

type ChordScene struct {
	Directed bool     `json:"directed"`
	Nodes    []Sector `json:"nodes"`
	Links    []Ribbon `json:"links"`
}

// Chord assigns one equal-width arc to each end of every edge. Directed
// layouts put outgoing arcs first. Undirected layouts use edge ID order at
// both ends and retain original endpoint roles for inspection.
func Chord(ctx context.Context, input Graph, directed bool) (ChordScene, error) {
	g, err := prepare(ctx, input)
	if err != nil {
		return ChordScene{}, err
	}
	if g.total == 0 {
		return ChordScene{}, fmt.Errorf("chord needs positive total weight")
	}
	n := len(g.nodes)
	sectors := make([]Sector, n)
	cursor := make([]float64, n)
	links := make([]Ribbon, len(g.edges))
	gap := min(.03, math.Pi/(2*float64(n)))
	half := (2*math.Pi - float64(n)*gap) / 2
	angle := 0.0
	for i, v := range g.nodes {
		cursor[i] = angle
		// Divide separately to avoid overflow at a high-weight self-loop.
		sectors[i] = Sector{v, take(&angle, (v.In/g.total+v.Out/g.total)*half)}
		angle += gap
	}
	for k, e := range g.edges {
		if k%256 == 0 && ctx.Err() != nil {
			return ChordScene{}, ctx.Err()
		}
		w := e.Weight / g.total * half
		links[k] = Ribbon{Edge: e, From: take(&cursor[g.index[e.Source]], w)}
		if !directed {
			links[k].To = take(&cursor[g.index[e.Target]], w)
		}
	}
	for k, e := range g.edges {
		if k%256 == 0 && ctx.Err() != nil {
			return ChordScene{}, ctx.Err()
		}
		w := e.Weight / g.total * half
		if directed {
			links[k].To = take(&cursor[g.index[e.Target]], w)
		}
		if err := links[k].check(w); err != nil {
			return ChordScene{}, err
		}
	}
	return ChordScene{directed, sectors, links}, nil
}
