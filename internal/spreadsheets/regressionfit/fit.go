package regressionfit

import (
	"context"
	"errors"
	"math"
	"sort"
)

type Interval struct{ Lower, Upper float64 }
type Coefficient struct {
	Term         string
	Estimate, SE float64
	Confidence95 Interval
}

type Diagnostic struct {
	Row                        int
	Fitted, Residual, Leverage float64
	Mean95                     Interval
	Prediction95               *Interval
	Influence                  *Influence
}

type Influence struct {
	Standardized, Cook, ScaleLocation, QQNormal float64
}

type Result struct {
	Family                        Family
	Rank, ResidualDF, Iterations  int
	Coefficients                  []Coefficient
	Diagnostics                   []Diagnostic
	Deviance, Pearson, Dispersion float64
	RSquared                      *float64
	Warnings                      []string
}

type solution struct {
	beta, root, weight []float64
	shift              float64
	iterations         int
}

func offset(d Data, i int) float64 {
	if d.Offset != nil {
		return d.Offset[i]
	}
	return 0
}

// Fit uses an intercept and retains every supplied row. Errors never return a partial model.
func Fit(ctx context.Context, d Data, o Options) (*Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if o.Family == "" {
		o.Family = Linear
	}
	if o.Family != Linear && o.Family != Binomial && o.Family != Poisson {
		return nil, errors.New("choose linear, binomial or poisson")
	}
	if o.MaxIterations < 0 || o.MaxIterations > 100 {
		return nil, errors.New("iteration limit must be 1–100 or zero for default")
	}
	if o.MaxIterations == 0 {
		o.MaxIterations = 50
	}
	m, err := prepare(ctx, d, o.Family)
	if err != nil {
		return nil, err
	}
	a, rhs, w := make([]float64, len(m.x)), make([]float64, m.n), make([]float64, m.n)
	s := solution{weight: w}
	if o.Family == Linear {
		for i, y := range d.Y {
			rhs[i] = y - offset(d, i)
			w[i] = 1
		}
		s.shift = average(rhs)
		for i := range rhs {
			rhs[i] -= s.shift
		}
		s.beta, s.root, err = m.solve(ctx, a, rhs, w)
	} else {
		s, err = m.irls(ctx, d, o, a, rhs, w)
	}
	if err != nil {
		return nil, err
	}
	return m.report(ctx, d, o.Family, s)
}

func (m *design) dot(i int, b []float64) float64 {
	v := 0.
	for j, x := range b {
		v += m.x[j*m.n+i] * x
	}
	return v
}

func (m *design) report(ctx context.Context, d Data, f Family, s solution) (*Result, error) {
	n, p := m.n, m.p
	r := &Result{Family: f, Rank: p, ResidualDF: n - p, Iterations: s.iterations, Diagnostics: make([]Diagnostic, n), Coefficients: make([]Coefficient, p)}
	critical := 1.959963984540054
	if f == Linear {
		critical = t975(n - p)
	}
	mean := 0.0
	if f == Linear {
		if len(d.Offset) == len(d.Y) {
			for i, y := range d.Y {
				mean += y - d.Offset[i]
			}
			mean /= float64(len(d.Y))
		} else {
			mean = average(d.Y)
		}
	}
	var total, maxDeviation float64
	for i, y := range d.Y {
		if i%128 == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		z := &r.Diagnostics[i]
		z.Row = d.Rows[i]
		delta := m.dot(i, s.beta)
		eta := s.shift + delta + offset(d, i)
		z.Fitted = inverse(f, eta)
		z.Residual = y - z.Fitted
		if f == Linear {
			yAdj := y - offset(d, i)
			z.Residual = (yAdj - s.shift) - delta
			maxDeviation = max(maxDeviation, math.Abs(yAdj-s.shift))
			total += (yAdj - mean) * (yAdj - mean)
		}
		for k := range p {
			v := 0.
			for j := range p {
				v += m.x[j*n+i] * s.root[j*p+k]
			}
			z.Leverage += (v * s.weight[i]) * (v * s.weight[i])
		}
		if !finite(eta) || !finite(z.Leverage) || z.Leverage > 1+1e-7 {
			return nil, errRange
		}
		z.Leverage = min(1., z.Leverage)
		pearson := z.Residual / s.weight[i]
		r.Pearson += pearson * pearson
		switch f {
		case Linear:
			r.Deviance += z.Residual * z.Residual
		case Binomial:
			if y == 1 {
				r.Deviance -= 2 * math.Log(z.Fitted)
			} else {
				r.Deviance -= 2 * math.Log1p(-z.Fitted)
			}
		case Poisson:
			r.Deviance += poissonDeviance(y, z.Fitted)
		}
	}
	if !finite(r.Deviance) || !finite(r.Pearson) || !finite(total) {
		return nil, errRange
	}
	r.Dispersion = r.Pearson / float64(n-p)
	scale := 1.
	if f == Linear {
		scale = math.Sqrt(r.Dispersion)
		if scale <= 1e-14*maxDeviation {
			scale = 0
			r.Warnings = append(r.Warnings, "numerically perfect fit: influence unavailable")
		}
		if total > 0 {
			v := 1 - r.Deviance/total
			if !finite(v) {
				return nil, errRange
			}
			r.RSquared = &v
		} else {
			r.Warnings = append(r.Warnings, "constant response: R squared unavailable")
		}
	} else if r.Dispersion > 1.5 {
		r.Warnings = append(r.Warnings, "possible overdispersion: Pearson statistic per residual degree of freedom exceeds 1.5")
	}
	// Back-transform both beta and the covariance square root, after using
	// the centered coordinates for predictions and leverage.
	centered := append([]float64(nil), s.beta...)
	s.beta[0] += s.shift
	for j := 1; j < p; j++ {
		s.beta[j] /= m.scale[j]
		s.beta[0] -= s.beta[j] * m.center[j]
		for k := range p {
			s.root[j*p+k] /= m.scale[j]
			s.root[k] -= m.center[j] * s.root[j*p+k]
		}
	}
	for j, b := range s.beta {
		se := 0.
		for _, v := range s.root[j*p : (j+1)*p] {
			se = math.Hypot(se, v*scale)
		}
		ci := bounds(Linear, b, critical*se)
		if !ci.valid() {
			return nil, errRange
		}
		r.Coefficients[j] = Coefficient{m.terms[j].name, b, se, ci}
	}
	order := make([]int, 0, n)
	influence := make([]Influence, n)
	var prediction []Interval
	if f == Linear {
		prediction = make([]Interval, n)
	}
	unit := false
	for i := range r.Diagnostics {
		if i%256 == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		z := &r.Diagnostics[i]
		h := z.Leverage
		eta := s.shift + m.dot(i, centered) + offset(d, i)
		if f == Linear {
			eta = z.Fitted
			prediction[i] = bounds(f, eta, critical*scale*math.Sqrt(1+h))
			if !prediction[i].valid() {
				return nil, errRange
			}
			z.Prediction95 = &prediction[i]
		}
		z.Mean95 = bounds(f, eta, critical*scale*math.Sqrt(h)/s.weight[i])
		if !z.Mean95.valid() {
			return nil, errRange
		}
		if 1-h <= 1e-12 {
			unit = true
			continue
		}
		if scale == 0 {
			continue
		}
		u := z.Residual / s.weight[i] / scale / math.Sqrt(1-h)
		cook := u * u * h / (float64(p) * (1 - h))
		if !finite(cook) {
			return nil, errRange
		}
		influence[i] = Influence{Standardized: u, Cook: cook, ScaleLocation: math.Sqrt(math.Abs(u))}
		z.Influence = &influence[i]
		order = append(order, i)
	}
	if unit {
		r.Warnings = append(r.Warnings, "unit leverage: influence unavailable for affected rows")
	}
	sort.SliceStable(order, func(i, j int) bool { return influence[order[i]].Standardized < influence[order[j]].Standardized })
	a := .5
	if len(order) <= 10 {
		a = .375
	}
	for k, i := range order {
		prob := (float64(k+1) - a) / (float64(len(order)+1) - 2*a)
		influence[i].QQNormal = math.Sqrt2 * math.Erfinv(2*prob-1)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return r, nil
}

func bounds(f Family, x, width float64) Interval {
	return Interval{inverse(f, x-width), inverse(f, x+width)}
}
func (i Interval) valid() bool { return finite(i.Lower) && finite(i.Upper) && i.Lower <= i.Upper }

func inverse(f Family, x float64) float64 {
	switch f {
	case Binomial:
		return 1 / (1 + math.Exp(-x))
	case Poisson:
		return math.Exp(x)
	}
	return x
}

// t975 inverts the central probability by integrating cos(theta)^(df-1)
// from zero to atan(t/sqrt(df)) via the two-step reduction formula.
func t975(df int) float64 {
	lo, hi := 0., 13.
	for range 50 {
		mid := (lo + hi) / 2
		angle := math.Atan(mid / math.Sqrt(float64(df)))
		sin, cos := math.Sincos(angle)
		k, mass, term := 1, angle*2/math.Pi, sin*cos*2/math.Pi
		if df%2 == 0 {
			k, mass, term = 2, sin, sin*cos*cos/2
		}
		for ; k < df; k += 2 {
			mass += term
			term *= cos * cos * float64(k+1) / float64(k+2)
		}
		if mass < .95 {
			lo = mid
		} else {
			hi = mid
		}
	}
	return (lo + hi) / 2
}
