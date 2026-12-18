package graphlayout_test

import (
	"context"
	"fmt"

	"edzet/internal/spreadsheets/graphlayout"
)

func ExampleNetwork() {
	g := graphlayout.Graph{
		Nodes: []graphlayout.Node{{ID: "a"}, {ID: "b"}, {ID: "c"}},
		Edges: []graphlayout.Edge{{ID: "e", Source: "a", Target: "b", Weight: 2, Ref: "D2"}},
	}
	s, err := graphlayout.Network(context.Background(), g, graphlayout.Options{Seed: 17})
	if err != nil {
		panic(err)
	}
	fmt.Println(s.Options.Mode, s.Nodes[2].ID, s.Nodes[2].Degree, s.Edges[0].Ref)
	// Output: force c 0 D2
}

func ExampleAlluvial() {
	s, err := graphlayout.Alluvial(context.Background(), []graphlayout.Path{
		{ID: "r2", Ref: "D2", Weight: 3, Stages: []graphlayout.Node{{ID: "north"}, {ID: "dock"}, {ID: "south"}}},
	})
	if err != nil {
		panic(err)
	}
	fmt.Println(s.Nodes[1].ID, s.Nodes[1].Difference, s.Links[1].Ref)
	// Output: 01:dock 0 D2
}
