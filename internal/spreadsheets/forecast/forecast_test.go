package forecast

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"testing"
)

func spec(m Model) Spec { return Spec{Calendar{Day, RejectDuplicates, Carry}, m, 2, 3, 1, 2} }

func ExampleRun() {
	s := Spec{Calendar: Calendar{Day, RejectDuplicates, RejectGaps},
		Model: Model{Method: SeasonalNaive, Season: 2}, Horizon: 2, Origins: 3, Step: 1, Lags: 2}
	r, err := Run(context.Background(), daily(2, 8, 2, 8, 2, 8, 2, 8), s)
	if err != nil {
		panic(err)
	}
	for i, v := range r.Future {
		score := r.Scores[i]
		fmt.Println(v.Time.Format("2006-01-02"), v.Model.Estimate, score.Model.MAE, score.Naive.MAE)
	}
	// Output:
	// 2024-01-09 2 0 6
	// 2024-01-10 8 0 0
}

func TestRolling(t *testing.T) {
	s := spec(Model{Method: Naive})
	in := daily(1, 2, 3, 4, 5, 6, 7, 8)
	r, err := Run(t.Context(), in, s)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Trials) != 6 || r.Trials[0].TrainSize != 4 || r.Trials[5].TrainSize != 6 || r.Future[0].Time.Day() != 9 || r.ResidualCorrelation != nil {
		t.Fatal(r)
	}
	for i, v := range r.Scores {
		if v.Count != 3 || v.Skipped != 0 || v.BeatsNaiveMAE || v.Model != v.Naive || v.Model.MAE != float64(i+1) || v.Model.Coverage95 != 1 || v.Model.Coverage80 != float64(1-i) {
			t.Fatal(v)
		}
		near(t, v.Model.RMSE, float64(i+1))
	}
	in[5].Missing = true
	r, err = Run(t.Context(), in, s)
	if err != nil || r.Scores[0].Skipped != 1 || r.Scores[1].Skipped != 1 || r.Trials[4].Model.Estimate != 5 {
		t.Fatal(r, err)
	}
	in[4].Missing = true
	in[6].Missing = true
	if r, err = Run(t.Context(), in, s); err == nil || len(r.Future) > 0 {
		t.Fatal("scored carried targets")
	}
}

func TestNoLeakage(t *testing.T) {
	for _, m := range []Model{{Method: ARIMA, P: 1, D: 1, Q: 1}, {Method: Smoothing, Alpha: .4}, {Method: SeasonalNaive, Season: 3}} {
		in := daily(2, 5, 1, 7, 4, 8, 3, 9, 7, 8, 8, 5, 6, 3, 4, 2, 1, 5, 7, 11, 7, 8, 7, 6)
		s := spec(m)
		a, err := Run(t.Context(), in, s)
		if err != nil {
			t.Fatal(m, err)
		}
		in[20].Value += 1
		b, err := Run(t.Context(), in, s)
		if err != nil {
			t.Fatal(m, err)
		}
		if !reflect.DeepEqual(a.Trials[:2], b.Trials[:2]) || a.Scores[0] == b.Scores[0] {
			t.Fatal("held-out change must affect scores only at first origin")
		}
		if _, err = json.Marshal(b); err != nil {
			t.Fatal(err)
		}
	}
}

func TestInvalidRuns(t *testing.T) {
	s := spec(Model{Method: Naive})
	for _, n := range []int{0, 1, MaxPeriods + 1} {
		if _, err := Estimate(n, s); err == nil {
			t.Fatal(n)
		}
	}
	for _, field := range []*int{&s.Step, &s.Origins, &s.Horizon, &s.Lags} {
		old := *field
		for _, v := range []int{0, -1, math.MaxInt} {
			*field = v
			if _, err := Estimate(20, s); err == nil {
				t.Fatal(v)
			}
		}
		*field = old
	}
	s.Origins = MaxOrigins
	if _, err := Estimate(MaxPeriods, s); err == nil {
		t.Fatal("unbounded passes")
	}
	s = spec(Model{Method: ARIMA, P: 1})
	in := daily(2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 1, 4, 5, 8)
	if r, err := Run(t.Context(), in, s); err == nil || len(r.Future) != 0 {
		t.Fatal("singular first prefix")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if r, err := Run(ctx, in, s); !errors.Is(err, context.Canceled) || len(r.Future) > 0 {
		t.Fatal(r, err)
	}
}

func BenchmarkRun(b *testing.B) {
	for _, m := range []Model{{Method: Naive}, {Method: Smoothing, Alpha: .4}, {Method: ARIMA, P: 1, D: 1, Q: 1}} {
		b.Run(string(m.Method), func(b *testing.B) {
			in := daily(make([]float64, 10000)...)
			var z uint32 = 321
			for i := range in {
				z = 1664525*z + 1013904223
				in[i].Value = float64(z) / 4294967296
			}
			s := spec(m)
			s.Horizon = 12
			s.Origins = 8
			s.Step = 12
			s.Lags = 24
			b.ReportAllocs()
			for b.Loop() {
				if _, err := Run(b.Context(), in, s); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestFailuresAndWarnings(t *testing.T) {
	s := spec(Model{Method: Naive})
	for _, in := range [][]Observation{daily(1, 2, 3, 4, 5, math.MaxFloat64, -math.MaxFloat64), daily(1, 2, 3, 4, 5, 6, math.NaN())} {
		if r, err := Run(t.Context(), in, s); err == nil || r.Engine != "" {
			t.Fatal(r, err)
		}
	}
	in := daily(8, 8, 8, 8, 8, 8, 8, 8)
	r, err := Run(t.Context(), in, s)
	if err != nil || len(r.Warnings) < 3 || r.ResidualCorrelation != nil || r.Fit.Sigma != 0 {
		t.Fatal(r, err)
	}
	s.Step = 2
	s.Origins = 2
	r, err = Run(t.Context(), in, s)
	if err != nil || r.Trials[2].TrainSize != 6 {
		t.Fatal(r, err)
	}
}

func FuzzRun(f *testing.F) {
	f.Add([]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}, 1, 0, 1)
	f.Fuzz(func(t *testing.T, data []byte, p, d, q int) {
		if len(data) > 512 {
			return
		}
		x := make([]float64, len(data))
		for i, v := range data {
			x[i] = float64(v)
		}
		s := spec(Model{Method: ARIMA, P: p, D: d, Q: q})
		r, err := Run(t.Context(), daily(x...), s)
		if err != nil {
			if !reflect.DeepEqual(r, Result{}) {
				t.Fatal("partial fit")
			}
			return
		}
		if _, err := json.Marshal(r); err != nil {
			t.Fatal(err)
		}
	})
}
