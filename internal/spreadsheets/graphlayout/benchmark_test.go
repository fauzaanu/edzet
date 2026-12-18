package graphlayout

import (
	"encoding/json"
	"fmt"
	"testing"
)

func fullGraph() Graph {
	var g Graph
	for i := range MaxNodes {
		g.Nodes = append(g.Nodes, Node{ID: fmt.Sprintf("n%03d", i)})
	}
	half := MaxNodes / 2
	for i := range MaxEdges {
		g.Edges = append(g.Edges, Edge{fmt.Sprintf("e%04d", i), g.Nodes[i%half].ID, g.Nodes[half+(i+i/half)%half].ID, float64(i%7 + 1), "D2"})
	}
	return g
}

func TestLimits(t *testing.T) {
	g := fullGraph()
	n, err := Network(t.Context(), g, Options{Iterations: MaxIterations})
	if err != nil {
		t.Fatal(err)
	}
	s, err := Sankey(t.Context(), g)
	if err != nil {
		t.Fatal(err)
	}
	c, err := Chord(t.Context(), g, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, scene := range []any{n, s, c} {
		data, err := json.Marshal(scene)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%T %d bytes", scene, len(data))
	}
	if len(n.Edges) != MaxEdges || len(s.Links) != MaxEdges || len(c.Links) != MaxEdges {
		t.Fatal("truncated")
	}
}

func BenchmarkLayouts(b *testing.B) {
	g := fullGraph()
	for _, mode := range []Mode{Force, Radial, Packed} {
		b.Run(string(mode), func(b *testing.B) {
			for b.Loop() {
				if _, err := Network(b.Context(), g, Options{Mode: mode}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
	b.Run("Sankey", func(b *testing.B) {
		for b.Loop() {
			if _, err := Sankey(b.Context(), g); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("Chord", func(b *testing.B) {
		for b.Loop() {
			if _, err := Chord(b.Context(), g, true); err != nil {
				b.Fatal(err)
			}
		}
	})
	rows := make([]Path, 1024)
	for i := range rows {
		rows[i] = Path{ID: fmt.Sprint(i), Weight: 1, Stages: make([]Node, 5)}
		for j := range rows[i].Stages {
			rows[i].Stages[j].ID = fmt.Sprint((i + j) % 96)
		}
	}
	b.Run("Alluvial", func(b *testing.B) {
		for b.Loop() {
			if _, err := Alluvial(b.Context(), rows); err != nil {
				b.Fatal(err)
			}
		}
	})
}
