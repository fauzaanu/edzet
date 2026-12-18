package graphlayout

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

const MaxStages = 64

// Path is one weighted observation across consecutive stage columns.
type Path struct {
	ID     string  `json:"id"`
	Ref    string  `json:"ref,omitempty"`
	Stages []Node  `json:"stages"`
	Weight float64 `json:"weight"`
}

// Alluvial scopes category IDs to their column. Each row keeps one ribbon
// per transition, in the same stacking order at every intermediate block.
func Alluvial(ctx context.Context, rows []Path) (FlowScene, error) {
	if err := ctx.Err(); err != nil {
		return FlowScene{}, err
	}
	if len(rows) == 0 {
		return FlowScene{}, fmt.Errorf("select at least one path")
	}
	stages := len(rows[0].Stages)
	if stages < 2 || stages > MaxStages || len(rows) > MaxEdges/(stages-1) {
		return FlowScene{}, fmt.Errorf("select 2–%d stages and at most %d transitions", MaxStages, MaxEdges)
	}
	for i, r := range rows {
		if len(r.Stages) != stages || !identifier(r.ID) || len(r.ID) > MaxIDBytes-3 || !valid(r.Ref, MaxIDBytes) {
			return FlowScene{}, fmt.Errorf("paths[%d]: check row ID, reference and stage count", i)
		}
	}
	rows = slices.Clone(rows)
	slices.SortFunc(rows, func(a, b Path) int { return strings.Compare(a.ID, b.ID) })
	var input Graph
	categories := map[string]string{}
	for i, r := range rows {
		if err := ctx.Err(); err != nil {
			return FlowScene{}, err
		}
		if i > 0 && rows[i-1].ID == r.ID {
			return FlowScene{}, fmt.Errorf("duplicate row %q at %q", r.ID, r.Ref)
		}
		previous := ""
		for s, node := range r.Stages {
			if !identifier(node.ID) || len(node.ID) > MaxIDBytes-3 || !valid(node.Label, MaxLabelBytes) || !valid(node.Ref, MaxIDBytes) {
				return FlowScene{}, fmt.Errorf("path %q at %q: invalid stage %d", r.ID, r.Ref, s)
			}
			if node.Label == "" {
				node.Label = node.ID
			}
			node.ID = fmt.Sprintf("%02d:%s", s, node.ID)
			if label, ok := categories[node.ID]; !ok {
				if len(categories) >= MaxNodes {
					return FlowScene{}, fmt.Errorf("select at most %d stage categories", MaxNodes)
				}
				categories[node.ID] = node.Label
				input.Nodes = append(input.Nodes, node)
			} else if label != node.Label {
				return FlowScene{}, fmt.Errorf("path %q at %q: conflicting label for %q", r.ID, r.Ref, node.ID)
			}
			if s > 0 {
				input.Edges = append(input.Edges, Edge{fmt.Sprintf("%02d:%s", s-1, r.ID), previous, node.ID, r.Weight, r.Ref})
			}
			previous = node.ID
		}
	}
	return Sankey(ctx, input)
}
