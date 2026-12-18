package graphlayout

import (
	"context"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func sample() Graph {
	return Graph{[]Node{{"b", "މާލެ", "A2"}, {"a", "North", "A3"}, {"c", "North", "A4"}, {"d", "Island", "A5"}}, []Edge{
		{"ba", "b", "a", 1, "D3"}, {"ab", "a", "b", 4, "D2"}, {"bc", "b", "c", 2, "D4"},
	}}
}
func TestNetwork(t *testing.T) {
	for _, mode := range []Mode{Force, Radial, Packed} {
		g := sample()
		opts := Options{Mode: mode, Seed: 17}
		a, err := Network(t.Context(), g, opts)
		if err != nil {
			t.Fatal(err)
		}
		if len(a.Nodes) != 4 || a.Nodes[3].Degree != 0 || a.Nodes[3].Ref != "A5" || a.Nodes[1].In != 4 || a.Nodes[1].Out != 3 || a.Edges[0].Ref != "D2" {
			t.Fatal(a)
		}
		seen := map[Point]bool{}
		for _, p := range a.Nodes {
			if seen[p.Point] || !(p.X > 0 && p.X < 1 && p.Y > 0 && p.Y < 1) {
				t.Fatal(p)
			}
			seen[p.Point] = true
		}
		slices.Reverse(g.Nodes)
		slices.Reverse(g.Edges)
		b, err := Network(t.Context(), g, opts)
		if err != nil || !reflect.DeepEqual(a, b) {
			t.Fatal(mode, err, b)
		}
		opts.Seed++
		c, err := Network(t.Context(), g, opts)
		if err != nil || reflect.DeepEqual(a.Nodes, c.Nodes) {
			t.Fatal(mode, err)
		}
	}
}
func TestValidation(t *testing.T) {
	for name, change := range map[string]func(*Graph){
		"empty":          func(g *Graph) { g.Nodes = nil },
		"duplicate node": func(g *Graph) { g.Nodes[0] = g.Nodes[1] },
		"duplicate edge": func(g *Graph) { g.Edges[0] = g.Edges[1] },
		"missing":        func(g *Graph) { g.Edges[0].Target = "x" },
		"blank":          func(g *Graph) { g.Nodes[3].ID = " " },
		"label":          func(g *Graph) { g.Nodes[3].Label = strings.Repeat("x", MaxLabelBytes+1) },
		"negative":       func(g *Graph) { g.Edges[1].Weight = -1 },
		"nan":            func(g *Graph) { g.Edges[1].Weight = math.NaN() },
		"inf":            func(g *Graph) { g.Edges[1].Weight = math.Inf(1) },
		"overflow":       func(g *Graph) { g.Edges[1].Weight = math.MaxFloat64; g.Edges[0].Weight = math.MaxFloat64 },
		"nodes":          func(g *Graph) { g.Nodes = make([]Node, MaxNodes+1) },
		"edges":          func(g *Graph) { g.Edges = make([]Edge, MaxEdges+1) },
	} {
		g := sample()
		change(&g)
		if _, err := Network(t.Context(), g, Options{}); err == nil {
			t.Error(name)
		}
	}
	for _, opts := range []Options{{Mode: "invalid"}, {Iterations: -1}, {Iterations: MaxIterations + 1}, {Mode: Packed, Iterations: 1}} {
		if _, err := Network(t.Context(), sample(), opts); err == nil {
			t.Error(opts)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Network(ctx, sample(), Options{}); err != context.Canceled {
		t.Fatal(err)
	}
}

func TestRouting(t *testing.T) {
	g := sample()
	a, err := Network(t.Context(), g, Options{})
	if err != nil {
		t.Fatal(err)
	}
	g.Edges = append(g.Edges, Edge{"loop", "a", "a", 8, "D5"}, Edge{"zero", "a", "b", 0, "D6"})
	b, err := Network(t.Context(), g, Options{})
	if err != nil {
		t.Fatal(err)
	}
	for i, p := range a.Nodes {
		if p.Point != b.Nodes[i].Point {
			t.Fatal("zero weight or self loop moved nodes")
		}
	}
	if b.Edges[0].Control1 == b.Edges[1].Control2 || b.Edges[3].Control1 == b.Edges[3].Control2 {
		t.Fatal(b)
	}
	g.Edges[0].Weight = 10
	c, err := Network(t.Context(), g, Options{})
	if err != nil || b.Nodes[0].Point == c.Nodes[0].Point {
		t.Fatal("weight ignored", err)
	}
}
