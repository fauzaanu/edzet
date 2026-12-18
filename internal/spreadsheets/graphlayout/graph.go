// Package graphlayout computes bounded, offline geometry for Edzet charts.
package graphlayout

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	MaxNodes      = 512
	MaxEdges      = 4096
	MaxIDBytes    = 256
	MaxLabelBytes = 1024
)

type Graph struct {
	Nodes []Node `json:"nodes"`
	Edges []Edge `json:"edges"`
}

type Node struct {
	ID    string `json:"id"`
	Label string `json:"label,omitempty"`
	Ref   string `json:"ref,omitempty"`
}

type Edge struct {
	ID     string  `json:"id"`
	Source string  `json:"source"`
	Target string  `json:"target"`
	Weight float64 `json:"weight"`
	Ref    string  `json:"ref,omitempty"`
}

// Vertex keeps directed totals even when the display has no arrows.
type Vertex struct {
	Node
	In     float64 `json:"in"`
	Out    float64 `json:"out"`
	Degree int     `json:"degree"`
}

type graph struct {
	nodes []Vertex
	edges []Edge
	index map[string]int
	total float64
}

func valid(s string, limit int) bool {
	return len(s) <= limit && utf8.ValidString(s) && !strings.ContainsRune(s, 0)
}
func identifier(s string) bool {
	return valid(s, MaxIDBytes) && strings.TrimSpace(s) != ""
}

type sum struct{ value, correction float64 }

func (s *sum) add(v float64) {
	t := s.value + v
	if s.value >= v {
		s.correction += (s.value - t) + v
	} else {
		s.correction += (v - t) + s.value
	}
	s.value = t
}
func (s sum) total() float64 { return s.value + s.correction }

func prepare(ctx context.Context, input Graph) (*graph, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	n := len(input.Nodes)
	if n == 0 || n > MaxNodes || len(input.Edges) > MaxEdges {
		return nil, fmt.Errorf("select 1–%d nodes and at most %d edges", MaxNodes, MaxEdges)
	}
	g := &graph{nodes: make([]Vertex, n), edges: slices.Clone(input.Edges), index: make(map[string]int, n)}
	for i, node := range input.Nodes {
		if !identifier(node.ID) || !valid(node.Label, MaxLabelBytes) || !valid(node.Ref, MaxIDBytes) {
			return nil, fmt.Errorf("nodes[%d]: invalid ID, label or reference", i)
		}
		g.nodes[i].Node = node
	}
	seen := make(map[string]bool, len(g.edges))
	for i, e := range g.edges {
		if !identifier(e.ID) || !identifier(e.Source) || !identifier(e.Target) || !valid(e.Ref, MaxIDBytes) {
			return nil, fmt.Errorf("edges[%d]: invalid ID, endpoint or reference", i)
		}
		if seen[e.ID] {
			return nil, fmt.Errorf("edges[%d] %q: duplicate edge %q", i, e.Ref, e.ID)
		}
		seen[e.ID] = true
		if e.Weight < 0 || math.IsNaN(e.Weight) || math.IsInf(e.Weight, 0) {
			return nil, fmt.Errorf("edge %q at %q: expected finite nonnegative weight", e.ID, e.Ref)
		}
	}
	slices.SortFunc(g.nodes, func(a, b Vertex) int { return strings.Compare(a.ID, b.ID) })
	slices.SortFunc(g.edges, func(a, b Edge) int { return strings.Compare(a.ID, b.ID) })
	for i, node := range g.nodes {
		if _, ok := g.index[node.ID]; ok {
			return nil, fmt.Errorf("duplicate node %q at %q", node.ID, node.Ref)
		}
		g.index[node.ID] = i
	}
	in, out := make([]sum, n), make([]sum, n)
	var total sum
	for k, e := range g.edges {
		if k%256 == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		i, ok := g.index[e.Source]
		j, found := g.index[e.Target]
		if !ok || !found {
			missing := e.Source
			if ok {
				missing = e.Target
			}
			return nil, fmt.Errorf("edge %q at %q: missing node %q", e.ID, e.Ref, missing)
		}
		total.add(e.Weight)
		if math.IsInf(total.value, 0) || math.IsInf(total.total(), 0) {
			return nil, fmt.Errorf("edge %q at %q: total overflow, rescale weights", e.ID, e.Ref)
		}
		in[j].add(e.Weight)
		out[i].add(e.Weight)
		g.nodes[i].Degree++
		g.nodes[j].Degree++
	}
	for i := range g.nodes {
		g.nodes[i].In = in[i].total()
		g.nodes[i].Out = out[i].total()
	}
	g.total = total.total()
	return g, ctx.Err()
}
