package graphlayout

import (
	"math"
	"strings"
	"testing"
)

func closeTo(a, b float64) bool { return math.Abs(a-b) < 1e-12 }

func TestSankey(t *testing.T) {
	g := sample()
	if _, err := Sankey(t.Context(), g); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatal(err)
	}
	g.Edges = g.Edges[1:]
	scene, err := Sankey(t.Context(), g)
	if err != nil {
		t.Fatal(err)
	}
	b := scene.Nodes[1]
	if !b.Imbalanced || b.Difference != 2 || b.X != .5 || scene.Nodes[0].Imbalanced || scene.Nodes[2].Stage != 2 {
		t.Fatal(scene)
	}
	// The first column reserves .025 for the isolated node, leaving .975 for 4 units.
	if !closeTo(b.Span.End, .9875) || !closeTo(scene.Links[1].From.End-b.Span.Start, .4875) {
		t.Fatal(scene)
	}
	g.Edges[0].Weight = 0
	g.Edges[1].Weight = 0
	if _, err := Sankey(t.Context(), g); err == nil {
		t.Fatal("zero total")
	}
}

func TestAlluvial(t *testing.T) {
	rows := []Path{
		{"r2", "D3", []Node{{ID: "x"}, {ID: "x"}, {ID: "y"}}, 3},
		{"r1", "D2", []Node{{ID: "z"}, {ID: "x"}, {ID: "x"}}, 1},
	}
	s, err := Alluvial(t.Context(), rows)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Nodes) != 5 || len(s.Links) != 4 || s.Nodes[2].ID != "01:x" || s.Nodes[2].In != 4 || s.Nodes[2].Difference != 0 {
		t.Fatal(s)
	}
	for i := range 2 {
		if s.Links[i].To != s.Links[i+2].From || s.Links[i].Ref != s.Links[i+2].Ref {
			t.Fatal(s)
		}
	}
	rows[1].Stages[1].Label = "conflict"
	if _, err := Alluvial(t.Context(), rows); err == nil {
		t.Fatal("conflicting labels")
	}
	rows[1].Stages = nil
	if _, err := Alluvial(t.Context(), rows); err == nil {
		t.Fatal("missing stage")
	}
}
