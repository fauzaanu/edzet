package distributionstats

import (
	"cmp"
	"math"
	"slices"
)

type Estimate struct {
	Value  *float64
	Status string
}

func unavailable(reason string) Estimate { return Estimate{Status: reason} }
func number(v float64) Estimate {
	if !finite(v) {
		return unavailable("overflow")
	}
	return Estimate{&v, "ok"}
}
func scaled(v float64, e int) Estimate {
	x := math.Ldexp(v, e)
	if x == 0 && v != 0 {
		return unavailable("underflow")
	}
	return number(x)
}

type Summary struct {
	Field string
	Population
	Sum, Mean, Min, Max, VarianceSample, VariancePopulation Estimate
	Q1, Median, Q3, IQR, MAD, LowerWhisker, UpperWhisker    Estimate
	Percentiles                                             []Estimate
	Constant                                                bool
}

// Compensate the rounding error in each addition, including cancellation.
type accumulator struct{ sum, residual float64 }

func (a *accumulator) add(v float64) {
	s := a.sum + v
	if math.Abs(v) > math.Abs(a.sum) {
		a.residual += (v - s) + a.sum
	} else {
		a.residual += (a.sum - s) + v
	}
	a.sum = s
}
func (a accumulator) value() float64 { return a.sum + a.residual }

type moments struct {
	ex, ey          int
	sum, xx, xy, yy float64
}

// Scale the two margins independently and center on an observed point
// before calculating their means to preserve small differences at large offsets.
func measure(data []observation, n float64) moments {
	var ax, ay float64
	for _, v := range data {
		ax = max(ax, math.Abs(v.x))
		ay = max(ay, math.Abs(v.y))
	}
	_, ex := math.Frexp(ax)
	_, ey := math.Frexp(ay)
	x0, y0 := math.Ldexp(data[0].x, -ex), math.Ldexp(data[0].y, -ey)
	var sum, dx, dy, xx, xy, yy accumulator
	for _, v := range data {
		x, y, w := math.Ldexp(v.x, -ex), math.Ldexp(v.y, -ey), float64(v.w)
		sum.add(x * w)
		dx.add((x - x0) * w)
		dy.add((y - y0) * w)
	}
	mx, my := dx.value()/n, dy.value()/n
	for _, v := range data {
		x, y, w := math.Ldexp(v.x, -ex)-x0-mx, math.Ldexp(v.y, -ey)-y0-my, float64(v.w)
		xx.add(x * x * w)
		xy.add(x * y * w)
		yy.add(y * y * w)
	}
	return moments{ex, ey, sum.value(), xx.value(), xy.value(), yy.value()}
}

func sortX(data []observation) {
	slices.SortFunc(data, func(a, b observation) int { return cmp.Compare(a.x, b.x) })
}

// Use cumulative frequencies for binary searches over the replicated ranks.
func quantiles(data []observation, n int64) func(float64) float64 {
	sortX(data)
	var end int64
	for i, v := range data {
		end += v.w
		data[i].w = end
	}
	at := func(rank int64) float64 {
		i, _ := slices.BinarySearchFunc(data, rank+1, func(v observation, k int64) int { return cmp.Compare(v.w, k) })
		return data[i].x
	}
	return func(p float64) float64 {
		pos := p * float64(n-1)
		lo := int64(pos)
		a := at(lo)
		f := pos - float64(lo)
		if f == 0 {
			return a
		}
		b := at(lo + 1)
		if a == b {
			return a
		}
		if math.Signbit(a) != math.Signbit(b) {
			return (1-f)*a + f*b
		}
		return a + (b-a)*f
	}
}

func summarize(field string, pop Population, data []observation, probs []float64) Summary {
	s := Summary{Field: field, Population: pop, Percentiles: make([]Estimate, len(probs))}
	missing := unavailable("insufficient")
	s.VarianceSample = missing
	if pop.Frequency == 0 {
		for _, v := range []*Estimate{&s.Sum, &s.Mean, &s.Min, &s.Max, &s.VariancePopulation, &s.Q1, &s.Median, &s.Q3, &s.IQR, &s.MAD, &s.LowerWhisker, &s.UpperWhisker} {
			*v = missing
		}
		for i := range probs {
			s.Percentiles[i] = missing
		}
		return s
	}
	n := float64(pop.Frequency)
	m := measure(data, n)
	s.Sum = scaled(m.sum, m.ex)
	s.Mean = scaled(m.sum/n, m.ex)
	s.VariancePopulation = scaled(m.xx/n, 2*m.ex)
	if n > 1 {
		s.VarianceSample = scaled(m.xx/(n-1), 2*m.ex)
	}
	q := quantiles(data, pop.Frequency)
	lo, mid, hi := q(.25), q(.5), q(.75)
	s.Q1, s.Median, s.Q3 = number(lo), number(mid), number(hi)
	s.IQR = number(hi - lo)
	s.Min, s.Max = number(data[0].x), number(data[len(data)-1].x)
	s.Constant = data[0].x == data[len(data)-1].x
	for i, p := range probs {
		s.Percentiles[i] = number(q(p))
	}
	spread := 1.5 * (hi - lo)
	first := true
	var upper float64
	var last int64
	for i, v := range data {
		if v.x >= lo-spread && v.x <= hi+spread {
			if first {
				s.LowerWhisker = number(v.x)
				first = false
			}
			upper = v.x
		}
		// Restore individual weights before sorting the absolute deviations.
		data[i] = observation{x: math.Abs(v.x - mid), w: v.w - last}
		last = v.w
	}
	s.UpperWhisker = number(upper)
	s.MAD = number(1.4826 * quantiles(data, pop.Frequency)(.5))
	return s
}
