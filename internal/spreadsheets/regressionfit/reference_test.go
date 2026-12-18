package regressionfit

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"testing"
)

func fixture(name string, long []float64) (Data, Options) {
	x := []float64{-4, -3, -2, -1, 0, 1, 2, 3, 4, 5, 6, 7}
	z := []float64{1, 4, 0, 2, 5, 3, 6, 1, 3, 2, 0, 4}
	d := Data{Fields: []Field{{Name: "x", Values: x}, {Name: "z", Values: z}}}
	o := Options{}
	switch name {
	case "linear":
		d.Fields[1] = Field{Name: "g", Levels: []string{"B", "A"}, Labels: []string{"A", "B", "A", "B", "A", "B", "A", "B", "A", "B", "A", "B"}}
		d.Interactions = []Interaction{{"x", "g"}}
		d.Y = []float64{1, 5, 2, 4, 4, 6, 3, 7, 8, 9, 8, 12}
	case "binary":
		o.Family = Binomial
		d.Y = []float64{0, 1, 0, 0, 1, 1, 0, 1, 0, 1, 1, 0}
	case "counts":
		o.Family = Poisson
		d.Y = []float64{0, 1, 2, 1, 5, 2, 3, 1, 6, 7, 4, 3}
		for _, v := range z {
			d.Offset = append(d.Offset, math.Log(v+1))
		}
	case "long":
		d.Fields = nil
		for j, n := range []string{"GNP.deflator", "GNP", "Unemployed", "Armed.Forces", "Population", "Year"} {
			d.Fields = append(d.Fields, Field{Name: n, Values: long[j*16 : (j+1)*16]})
		}
		d.Y = long[96:]
	}
	for i := range d.Y {
		d.Rows = append(d.Rows, i*2+3)
	}
	return d, o
}

func TestR460(t *testing.T) {
	data, err := os.ReadFile("testdata/reference.json")
	if err != nil {
		t.Fatal(err)
	}
	var ref map[string][]float64
	if err = json.Unmarshal(data, &ref); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"linear", "binary", "counts", "long"} {
		t.Run(name, func(t *testing.T) {
			d, o := fixture(name, ref["longData"])
			r, err := Fit(context.Background(), d, o)
			if err != nil {
				t.Fatal(err)
			}
			if r.Rank != len(d.Fields)+1+len(d.Interactions) || r.ResidualDF != len(d.Y)-r.Rank || len(r.Diagnostics) != len(d.Rows) {
				t.Fatal("invalid dimensions")
			}
			if name == "linear" && r.Coefficients[3].Term != "x:g[A]" {
				t.Fatal(r.Coefficients)
			}
			var got []float64
			for k := range 4 {
				for _, c := range r.Coefficients {
					got = append(got, []float64{c.Estimate, c.SE, c.Confidence95.Lower, c.Confidence95.Upper}[k])
				}
			}
			for k := range 9 {
				for i, z := range r.Diagnostics {
					if z.Row != d.Rows[i] || z.Influence == nil {
						t.Fatal(z)
					}
					v := []float64{z.Fitted, z.Residual, z.Leverage, z.Influence.Standardized, z.Influence.Cook, z.Mean95.Lower, z.Mean95.Upper}
					if r.Family == Linear {
						v = append(v, z.Prediction95.Lower, z.Prediction95.Upper)
					} else if z.Prediction95 != nil {
						t.Fatal("GLM prediction interval")
					}
					if k < len(v) {
						got = append(got, v[k])
					}
				}
			}
			got = append(got, r.Deviance)
			if len(got) != len(ref[name]) {
				t.Fatal(len(got), len(ref[name]))
			}
			for i, v := range got {
				want := ref[name][i]
				if !finite(v) || math.Abs(v-want) > 1e-12+1e-9*math.Abs(want) {
					t.Errorf("index %d got %.14g want %.14g", i, v, want)
				}
			}
		})
	}
}
