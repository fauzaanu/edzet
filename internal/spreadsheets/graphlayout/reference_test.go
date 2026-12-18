package graphlayout

import (
	"encoding/json"
	"math"
	"os"
	"reflect"
	"slices"
	"testing"
)

// Hand ledger: 12 received, 9 dispatched, 3 unexplained. The busiest
// flow column has 12 units. Chords divide the available circle into 42 ends.
func TestReference(t *testing.T) {
	var ref struct {
		Graph                               Graph
		Difference, Heights, EndpointCounts map[string]float64
	}
	data, err := os.ReadFile("testdata/transfer.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &ref); err != nil {
		t.Fatal(err)
	}
	g := ref.Graph
	flow, err := Sankey(t.Context(), g)
	if err != nil {
		t.Fatal(err)
	}
	chord, err := Chord(t.Context(), g, true)
	if err != nil {
		t.Fatal(err)
	}
	for i, b := range flow.Nodes {
		if b.Difference != ref.Difference[b.ID] || b.Imbalanced != (b.ID == "hub") || !closeTo(b.Span.End-b.Span.Start, ref.Heights[b.ID]) {
			t.Fatal(b)
		}
		a := chord.Nodes[i].Arc
		if !closeTo(a.End-a.Start, (2*math.Pi-.12)*ref.EndpointCounts[b.ID]/42) {
			t.Fatal(a)
		}
	}
	for _, r := range flow.Links {
		if !closeTo(r.From.End-r.From.Start, r.Weight/12) || !closeTo(r.To.End-r.To.Start, r.Weight/12) {
			t.Fatal(r)
		}
	}
	slices.Reverse(g.Nodes)
	slices.Reverse(g.Edges)
	f, err := Sankey(t.Context(), g)
	if err != nil || !reflect.DeepEqual(f, flow) {
		t.Fatal("flow replay", err)
	}
	c, err := Chord(t.Context(), g, true)
	if err != nil || !reflect.DeepEqual(c, chord) {
		t.Fatal("chord replay", err)
	}
}
