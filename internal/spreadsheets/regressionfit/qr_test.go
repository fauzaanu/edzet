package regressionfit

import (
	"context"
	"errors"
	"math"
	"testing"
)

func near(t *testing.T, got, want float64) {
	t.Helper()
	if !finite(got) || math.Abs(got-want) > 1e-12+1e-9*math.Abs(want) {
		t.Fatalf("got %.17g want %.17g", got, want)
	}
}

func TestPivotAndRank(t *testing.T) {
	m := design{n: 4, p: 2, x: []float64{1, 1, 1, 1, 0, 2, 4, 6}, terms: make([]term, 2)}
	w := []float64{1, 1, 1, 1}
	b, r, err := m.solve(context.Background(), make([]float64, 8), []float64{2, 5, 8, 11}, w)
	if err != nil {
		t.Fatal(err)
	}
	near(t, b[0], 2)
	near(t, b[1], 1.5)
	near(t, r[0]*r[0]+r[1]*r[1], .7)
	near(t, r[0]*r[2]+r[1]*r[3], -.15)
	m.x[4] = 2
	m.x[6] = 2
	m.x[7] = 2
	_, _, err = m.solve(context.Background(), make([]float64, 8), make([]float64, 4), w)
	var rank *RankError
	if !errors.As(err, &rank) || rank.Rank != 1 {
		t.Fatal(err)
	}
}
