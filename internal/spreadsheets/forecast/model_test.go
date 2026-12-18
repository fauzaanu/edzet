package forecast

import (
	"math"
	"testing"
)

func TestConditionalFit(t *testing.T) {
	// Independent Decimal Newton solution from testdata/reference.py.
	x := []float64{2, 5, 1, 7, 4, 8, 3, 9, 7, 8, 8, 5, 6, 3, 4, 2, 1, 5, 7, 11}
	f, b, err := fit(t.Context(), x, Model{Method: ARIMA, P: 1, D: 1, Q: 1}, 3)
	if err != nil {
		t.Fatal(err)
	}
	near(t, f.Phi, -0.8464466516774207)
	near(t, f.Theta, 0.41985731790295037)
	near(t, f.Sigma, math.Sqrt(106.20898311061064/16))
	near(t, f.Residuals[17], 4.159330408709155)
	near(t, b[0].Estimate, 9.360538702963125)
	near(t, b[1].Estimate, b[0].Estimate+f.Phi*(b[0].Estimate-11))
	near(t, b[1].Upper95-b[1].Estimate, 1.959963984540054*f.Sigma*math.Hypot(1, 1+f.Phi+f.Theta))
}
func TestModelPredictions(t *testing.T) {
	x := []float64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}
	for _, tc := range []struct {
		m             Model
		first, second float64
	}{
		{Model{Method: Naive}, 10, 10},
		{Model{Method: SeasonalNaive, Season: 2}, 9, 10},
		{Model{Method: Smoothing, Alpha: .5}, 9 + 1./512, 9 + 1./512},
		{Model{Method: ARIMA}, 5.5, 5.5},
		{Model{Method: ARIMA, D: 1}, 10, 10},
	} {
		_, b, err := fit(t.Context(), x, tc.m, 2)
		if err != nil {
			t.Fatal(err)
		}
		near(t, b[0].Estimate, tc.first)
		near(t, b[1].Estimate, tc.second)
	}
	for _, m := range []Model{{Method: ARIMA, P: 2}, {Method: ARIMA, Q: -1}, {Method: Smoothing}, {Method: Naive, Alpha: 1}, {Method: SeasonalNaive, Season: 1}, {}} {
		if _, err := m.minimum(); err == nil {
			t.Fatal(m)
		}
	}
	for _, m := range []Model{{Method: ARIMA, P: 1}, {Method: ARIMA, Q: 1}} {
		if _, _, err := fit(t.Context(), make([]float64, 20), m, 1); err == nil {
			t.Fatal(m)
		}
	}
}
