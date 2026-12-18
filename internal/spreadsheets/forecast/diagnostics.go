package forecast

import (
	"context"
	"fmt"
	"math"
)

type Correlation struct {
	ACF  []float64 `json:"acf"`
	PACF []float64 `json:"pacf"`
}

// center subtracts a nearby reference before estimating the mean.
func center(x []float64) ([]float64, float64, error) {
	y := make([]float64, len(x))
	var avg float64
	for i, v := range x {
		y[i] = v - x[0]
		avg += (y[i] - avg) / float64(i+1)
	}
	if !finite(avg) || !finite(avg+x[0]) {
		return nil, 0, fmt.Errorf("nonfinite input or overflow, rescale series")
	}
	for i := range y {
		y[i] -= avg
	}
	return y, avg + x[0], nil
}

// Correlate returns biased sample ACF and Durbin-Levinson PACF, including lag zero.
func Correlate(ctx context.Context, x []float64, lag int) (Correlation, error) {
	if err := ctx.Err(); err != nil {
		return Correlation{}, err
	}
	if lag < 1 || lag > MaxLag || lag >= len(x) || len(x) > MaxPeriods {
		return Correlation{}, fmt.Errorf("require 1..%d lags below sample length and at most %d periods", MaxLag, MaxPeriods)
	}
	y, _, err := center(x)
	if err != nil {
		return Correlation{}, err
	}
	var scale float64
	for _, v := range y {
		scale = math.Max(scale, math.Abs(v))
	}
	if scale == 0 {
		return Correlation{}, fmt.Errorf("correlation undefined for constant series")
	}
	for i := range y {
		y[i] /= scale
	}
	a, p := make([]float64, lag+1), make([]float64, lag+1)
	for k := range a {
		if err := ctx.Err(); err != nil {
			return Correlation{}, err
		}
		for i := k; i < len(y); i++ {
			a[k] += y[i] * y[i-k]
		}
	}
	for i := lag; i >= 0; i-- {
		a[i] /= a[0]
	}
	p[0] = 1
	phi, tmp := make([]float64, lag+1), make([]float64, lag+1)
	variance := 1.0
	for k := 1; k <= lag; k++ {
		v := a[k]
		for j := 1; j < k; j++ {
			v -= phi[j] * a[k-j]
		}
		p[k] = v / variance
		if !finite(p[k]) || math.Abs(p[k]) >= 1 {
			return Correlation{}, fmt.Errorf("singular PACF at lag %d, reduce lag", k)
		}
		for j := 1; j < k; j++ {
			tmp[j] = phi[j] - p[k]*phi[k-j]
		}
		tmp[k] = p[k]
		phi, tmp = tmp, phi
		variance *= 1 - p[k]*p[k]
	}
	return Correlation{a, p}, nil
}

type Components struct {
	Offset    int       `json:"offset"`
	Trend     []float64 `json:"trend"`
	Seasonal  []float64 `json:"seasonal"`
	Remainder []float64 `json:"remainder"`
}

// Decompose is retrospective only. Trend and remainder begin at Offset.
// Seasonal holds one zero-sum cycle aligned with x[0].
func Decompose(ctx context.Context, x []float64, season int) (Components, error) {
	if err := ctx.Err(); err != nil {
		return Components{}, err
	}
	if season < 2 || season > len(x)/2 || len(x) > MaxPeriods {
		return Components{}, fmt.Errorf("provide two or more full seasons of length >=2 within %d periods", MaxPeriods)
	}
	y, mean, err := center(x)
	if err != nil {
		return Components{}, err
	}
	half := season / 2
	n := len(x) - 2*half
	c := Components{half, make([]float64, n), make([]float64, season), make([]float64, n)}
	counts := make([]int, season)
	var sum float64
	for _, v := range y[:season] {
		sum += v
	}
	for i := range n {
		if err := ctx.Err(); err != nil {
			return Components{}, err
		}
		v := sum
		if season%2 == 0 {
			v += (y[i+season] - y[i]) / 2
		}
		trend := v / float64(season)
		c.Trend[i] = mean + trend
		j := i + half
		c.Remainder[i] = y[j] - trend
		c.Seasonal[j%season] += c.Remainder[i]
		counts[j%season]++
		if i+1 < n {
			sum += y[i+season] - y[i]
		}
	}
	var offset float64
	for i := range c.Seasonal {
		c.Seasonal[i] /= float64(counts[i])
		offset += c.Seasonal[i] / float64(season)
	}
	for i := range c.Seasonal {
		c.Seasonal[i] -= offset
	}
	for i := range c.Remainder {
		c.Remainder[i] -= c.Seasonal[(i+half)%season]
		if !finite(c.Remainder[i]) || !finite(c.Trend[i]) {
			return Components{}, fmt.Errorf("decomposition overflow, rescale input")
		}
	}
	return c, nil
}
