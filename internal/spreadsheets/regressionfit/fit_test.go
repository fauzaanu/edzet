package regressionfit

import (
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"testing"
)

func ExampleFit() {
	d := Data{Rows: []int{3, 4, 7, 9, 10}, Y: []float64{1, 3, 4, 8, 9},
		Fields: []Field{{Name: "baseline", Values: []float64{0, 1, 2, 3, 4}}}}
	r, err := Fit(context.Background(), d, Options{})
	if err != nil {
		panic(err)
	}
	fmt.Printf("%s %.2f, row %d fitted %.2f\n", r.Coefficients[1].Term, r.Coefficients[1].Estimate, r.Diagnostics[2].Row, r.Diagnostics[2].Fitted)
	// Output: baseline 2.10, row 7 fitted 5.00
}

func TestRefusals(t *testing.T) {
	for name, edit := range map[string]func(*Data){
		"empty":                func(d *Data) { *d = Data{} },
		"missing response":     func(d *Data) { d.Y[3] = math.NaN() },
		"missing predictor":    func(d *Data) { d.Fields[0].Values[1] = math.Inf(1) },
		"duplicate":            func(d *Data) { d.Rows[1] = d.Rows[0] },
		"missing label":        func(d *Data) { d.Fields[1].Labels[1] = "" },
		"unknown level":        func(d *Data) { d.Fields[1].Labels[2] = "C" },
		"duplicate reference":  func(d *Data) { d.Fields[1].Levels[1] = "B" },
		"ambiguous":            func(d *Data) { d.Fields[0].Name = "g[A]" },
		"unknown interaction":  func(d *Data) { d.Interactions[0].Left = "missing" },
		"repeated interaction": func(d *Data) { d.Interactions = append(d.Interactions, Interaction{"g", "x"}) },
		"wrong length":         func(d *Data) { d.Offset = []float64{1} },
		"tiny": func(d *Data) {
			d.Rows = d.Rows[:2]
			d.Y = d.Y[:2]
			d.Fields = d.Fields[:1]
			d.Fields[0].Values = d.Fields[0].Values[:2]
			d.Interactions = nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			d, o := fixture("linear", nil)
			edit(&d)
			if r, err := Fit(t.Context(), d, o); err == nil || r != nil {
				t.Fatalf("invalid fit %v", r)
			}
		})
	}
	for _, dims := range [][2]int{{100000, 100000}, {100000, 16}, {3, 3}, {math.MaxInt, math.MaxInt}} {
		if _, err := Workspace(dims[0], dims[1]); err == nil {
			t.Fatal(dims)
		}
	}
	d, o := fixture("linear", nil)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if r, err := Fit(ctx, d, o); r != nil || !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestConditioning(t *testing.T) {
	d, o := fixture("linear", nil)
	r, err := Fit(t.Context(), d, o)
	if err != nil {
		t.Fatal(err)
	}
	again, err := Fit(t.Context(), d, o)
	if err != nil || !reflect.DeepEqual(r, again) {
		t.Fatal("not reproducible")
	}
	d.Interactions = nil
	before, err := Fit(t.Context(), d, o)
	if err != nil {
		t.Fatal(err)
	}
	for i := range d.Y {
		d.Fields[0].Values[i] += 1e12
		d.Y[i] += 1e12
	}
	after, err := Fit(t.Context(), d, o)
	if err != nil {
		t.Fatal(err)
	}
	near(t, after.Coefficients[1].Estimate, before.Coefficients[1].Estimate)
	near(t, after.Deviance, before.Deviance)
	d, o = fixture("binary", nil)
	copy(d.Fields[1].Values, d.Fields[0].Values)
	d.Fields[1].Values[0] += 1e-15
	for _, family := range []Family{Linear, Binomial, Poisson} {
		var rank *RankError
		if r, err := Fit(t.Context(), d, Options{Family: family}); r != nil || !errors.As(err, &rank) || rank.Rank != 2 {
			t.Fatal(err)
		}
	}
}

func TestInfluence(t *testing.T) {
	d := Data{Rows: []int{2, 4, 6, 9}, Y: []float64{1, 2, 3, 15}, Fields: []Field{{Name: "flag", Values: []float64{0, 0, 0, 1}}}}
	r, err := Fit(t.Context(), d, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Warnings) == 0 || r.Diagnostics[3].Influence != nil || r.Diagnostics[3].Row != 9 {
		t.Fatal(r)
	}
	near(t, r.Diagnostics[3].Leverage, 1)
	near(t, r.Diagnostics[1].Influence.QQNormal, 0)
	for i := range d.Y {
		d.Y[i] = 3
	}
	r, err = Fit(t.Context(), d, Options{})
	if err != nil || r.RSquared != nil || r.Diagnostics[0].Influence != nil {
		t.Fatal(r, err)
	}
}

func TestGLMFailures(t *testing.T) {
	d, o := fixture("binary", nil)
	o.MaxIterations = 1
	if r, err := Fit(t.Context(), d, o); r != nil || !errors.Is(err, ErrConvergence) {
		t.Fatal(err)
	}
	o.MaxIterations = 0
	for i := range d.Y {
		if i < 6 {
			d.Y[i] = 0
		} else {
			d.Y[i] = 1
		}
	}
	if r, err := Fit(t.Context(), d, o); r != nil || !errors.Is(err, ErrSeparation) {
		t.Fatal(err)
	}
	for _, f := range []Family{Binomial, Poisson, "bad"} {
		d.Y[0] = .5
		if r, err := Fit(t.Context(), d, Options{Family: f}); r != nil || err == nil {
			t.Fatal(f)
		}
	}
	d.Fields = nil
	d.Y[0] = 100
	r, err := Fit(t.Context(), d, Options{Family: Poisson})
	if err != nil || r.Dispersion < 1.5 || len(r.Warnings) == 0 {
		t.Fatal(err, r)
	}
}

func BenchmarkFit(b *testing.B) {
	for _, n := range []int{10000, 100000} {
		for _, f := range []Family{Linear, Binomial, Poisson} {
			b.Run(fmt.Sprintf("%s/n%d/p4", f, n), func(b *testing.B) {
				d := Data{Rows: make([]int, n), Y: make([]float64, n)}
				for j := range 3 {
					d.Fields = append(d.Fields, Field{Name: fmt.Sprint(j), Values: make([]float64, n)})
				}
				for i := range n {
					d.Rows[i] = i + 1
					d.Y[i] = float64((i % 7) % 2)
					for j := range 3 {
						d.Fields[j].Values[i] = float64(i % (11 + j))
					}
				}
				size, err := Workspace(n, 4)
				if err != nil {
					b.Fatal(err)
				}
				b.ReportAllocs()
				for b.Loop() {
					if _, err := Fit(b.Context(), d, Options{Family: f}); err != nil {
						b.Fatal(err)
					}
				}
				b.ReportMetric(float64(size), "estimated-B")
			})
		}
	}
}
