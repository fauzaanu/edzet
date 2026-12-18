package graphlayout

import (
	"math"
	"testing"
)

func TestChord(t *testing.T) {
	// Seven units, fourteen endpoints. A has five, B seven, C two and D none.
	unit := (2*math.Pi - .12) / 14
	for _, directed := range []bool{true, false} {
		scene, err := Chord(t.Context(), sample(), directed)
		if err != nil {
			t.Fatal(err)
		}
		for i, w := range []float64{5, 7, 2, 0} {
			arc := scene.Nodes[i].Arc
			if !closeTo(arc.End-arc.Start, w*unit) {
				t.Fatal(scene)
			}
		}
		for i, w := range []float64{4, 1, 2} {
			r := scene.Links[i]
			if !closeTo(r.From.End-r.From.Start, w*unit) || !closeTo(r.To.End-r.To.Start, w*unit) {
				t.Fatal(r)
			}
		}
		if (scene.Links[1].From.Start < scene.Links[0].To.Start) != directed {
			t.Fatal(scene)
		}
	}
}

func TestLoopsAndPrecision(t *testing.T) {
	g := Graph{[]Node{{ID: "a"}}, []Edge{{"loop", "a", "a", math.MaxFloat64, "C1"}}}
	s, err := Chord(t.Context(), g, true)
	if err != nil || s.Links[0].From.End != s.Links[0].To.Start || !closeTo(s.Nodes[0].Arc.End, 2*math.Pi-.03) {
		t.Fatal(s, err)
	}
	if _, err := Sankey(t.Context(), g); err == nil {
		t.Fatal("self cycle")
	}
	g.Edges = append(g.Edges, Edge{"tiny", "a", "a", math.SmallestNonzeroFloat64, "C2"})
	if _, err := Chord(t.Context(), g, true); err == nil {
		t.Fatal("invisible positive weight")
	}
	g.Edges[0].Weight = 0
	g.Edges[1].Weight = 0
	if _, err := Chord(t.Context(), g, false); err == nil {
		t.Fatal("zero total")
	}
}
