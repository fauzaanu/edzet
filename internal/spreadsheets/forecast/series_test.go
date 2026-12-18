package forecast

import (
	"context"
	"math"
	"testing"
	"time"
)

func daily(x ...float64) []Observation {
	out := make([]Observation, len(x))
	for i, v := range x {
		out[i] = Observation{time.Date(2024, 1, i+1, 0, 0, 0, 0, time.UTC), i + 2, v, false}
	}
	return out
}
func near(t *testing.T, v, w float64) {
	t.Helper()
	if !finite(v) || math.Abs(v-w) > 1e-12+1e-9*math.Abs(w) {
		t.Fatalf("got %.16g want %.16g", v, w)
	}
}

func TestPrepare(t *testing.T) {
	x := daily(0, 4, 8, 0, 7)
	x[1].Time = x[0].Time
	x[3].Missing = true
	c := Calendar{Day, Average, Carry}
	p, err := Prepare(t.Context(), x, c)
	if err != nil || len(p) != 5 || p[0].Value != 2 || len(p[0].Rows) != 2 || !p[1].Imputed || p[1].Value != 2 || p[3].Value != 8 || p[3].MissingRows[0] != 5 {
		t.Fatal(p, err)
	}
	for _, bad := range []Calendar{{Day, RejectDuplicates, Carry}, {Day, Sum, RejectGaps}, {Day, "", Carry}, {Day, Sum, ""}, {"", Sum, Carry}} {
		if _, err := Prepare(t.Context(), x, bad); err == nil {
			t.Fatal(bad)
		}
	}
	for _, bad := range [][]Observation{nil, {x[3]}, daily(math.NaN()), {x[4], x[2]}, daily(math.Inf(1))} {
		if _, err := Prepare(t.Context(), bad, c); err == nil {
			t.Fatal(bad)
		}
	}
	for g, n := range map[Grain]int{Day: 61, Hour: 1441, Month: 3, Quarter: 1, Week: 1, Year: 1} {
		in := daily(3, 61)
		in[1].Time = in[0].Time.AddDate(0, 2, 0)
		if n == 1 {
			in = in[:1]
		}
		p, err := Prepare(t.Context(), in, Calendar{g, Sum, Carry})
		if err != nil || len(p) != n {
			t.Fatal(g, len(p), err)
		}
	}
}

func TestCorrelation(t *testing.T) {
	// Exact rational reference from direct Toeplitz elimination.
	x := []float64{2, 5, 1, 7, 4, 8, 3, 9}
	for i := range x {
		x[i] += 1e14
	}
	c, err := Correlate(t.Context(), x, 4)
	if err != nil {
		t.Fatal(err)
	}
	for i, w := range []float64{1, -1745. / 3768, 1151. / 1884, -553. / 1256, 101. / 314} {
		near(t, c.ACF[i], w)
	}
	for i, w := range []float64{1, -1745. / 3768, 5628911. / 11152799, -1395568253. / 12300993430, -2296874099441. / 13392766122309} {
		near(t, c.PACF[i], w)
	}
	for _, bad := range [][]float64{nil, {1}, {1, 1}, {1, math.NaN()}} {
		if _, err := Correlate(t.Context(), bad, 1); err == nil {
			t.Fatal(bad)
		}
	}
}

func TestDecompose(t *testing.T) {
	for _, s := range [][]float64{{1, -1, 0}, {3, -1, 0, -2}} {
		x := make([]float64, 12)
		for i := range x {
			x[i] = float64(i*2) + s[i%len(s)]
		}
		c, err := Decompose(t.Context(), x, len(s))
		if err != nil {
			t.Fatal(err)
		}
		for i, v := range c.Seasonal {
			near(t, v, s[i])
		}
		for i, v := range c.Trend {
			near(t, v, float64(2*(i+c.Offset)))
			near(t, c.Remainder[i], 0)
		}
	}
	if _, err := Decompose(t.Context(), []float64{1, 2, 3}, 2); err == nil {
		t.Fatal("short series")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Prepare(ctx, nil, Calendar{}); err != context.Canceled {
		t.Fatal(err)
	}
}
