package pivotengine

import (
	"math/rand/v2"
	"slices"
	"testing"
)

// Cross-check every subtotal against the disjoint leaf populations. Integer
// inputs let us check additive conservation exactly through arbitrary folding.
func TestReconcile(t *testing.T) {
	rng := rand.New(rand.NewPCG(144, 2))
	for trial := 0; trial < 60; trial++ {
		n := 10 + rng.IntN(100)
		cols := make([][]Value, 5)
		for i := range cols {
			cols[i] = make([]Value, n)
			for j := range n {
				if i < 4 {
					cols[i][j] = num(float64(rng.IntN(4)))
				} else if rng.IntN(5) != 0 {
					cols[i][j] = num(float64(rng.IntN(99) - 49))
				}
			}
		}
		d := source(cols...)
		s := Spec{Groups: []string{"A", "B"}, Columns: []string{"C", "D"}, Values: []string{"E"}, Top: trial % 9, Sort: []string{"ascending", "descending", "source"}[trial%3], Totals: true}
		rows := run(t, s, d).Rows
		var leaves []Row
		for _, r := range rows {
			if len(r.Column) == 2 && (len(r.Group) == 2 || len(r.Group) == 1 && r.Group[0] == Other) {
				leaves = append(leaves, r)
			}
		}
		for _, r := range rows {
			var ids []int
			missing := 0
			sum := 0.0
			for _, l := range leaves {
				if len(l.Group) < len(r.Group) || !slices.Equal(r.Group, l.Group[:len(r.Group)]) || !slices.Equal(r.Column, l.Column[:len(r.Column)]) {
					continue
				}
				ids = append(ids, l.SourceRows()...)
				missing += l.Missing
				if l.Estimate != nil {
					sum += *l.Estimate
				}
			}
			slices.Sort(ids)
			if !slices.Equal(ids, r.SourceRows()) || r.Count != len(ids) || r.Missing != missing || (len(ids) == 0) != (r.Estimate == nil) || r.Estimate != nil && *r.Estimate != sum {
				t.Fatalf("trial %d failed reconciliation: %+v", trial, r)
			}
		}
		grand := rows[len(rows)-1]
		var expected []int
		for i, v := range cols[4] {
			if v.Kind == Number {
				expected = append(expected, i+2)
			}
		}
		if len(grand.Group)+len(grand.Column) != 0 || !slices.Equal(expected, grand.SourceRows()) || grand.Count+grand.Missing != n {
			t.Fatal(trial, grand)
		}
	}
}
