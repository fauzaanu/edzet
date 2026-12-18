package regressionfit

import (
	"context"
	"errors"
	"math"
)

var (
	ErrSeparation  = errors.New("possible separation or boundary fit: inspect outcomes and predictor levels")
	ErrConvergence = errors.New("model failed to converge: inspect scaling, separation and iteration limit")
)

func poissonDeviance(y, mu float64) float64 {
	if y == 0 {
		return 2 * mu
	}
	x := (y - mu) / mu
	if math.Abs(x) < 1e-3 {
		// (1+x)log(1+x)-x, avoiding cancellation near the fitted mean.
		return mu * x * x * (1 + x*(-1./3+x*(1./6+x*(-.1+x/15))))
	}
	return max(0., 2*(y*math.Log(y/mu)-(y-mu)))
}

func (m *design) irls(ctx context.Context, d Data, o Options, a, rhs, w []float64) (solution, error) {
	beta, trial := make([]float64, m.p), make([]float64, m.p)
	mean := average(d.Y)
	if mean <= 0 || (o.Family == Binomial && mean >= 1) {
		return solution{}, ErrSeparation
	}
	if o.Family == Binomial {
		beta[0] = math.Log(mean / (1 - mean))
	} else {
		beta[0] = math.Log(mean)
	}
	if d.Offset != nil {
		beta[0] -= average(d.Offset)
	}
	// Weighted least squares on the score increment. Each accepted step
	// decreases deviance up to floating-point roundoff.
	evaluate := func(b []float64) (float64, error) {
		dev := 0.
		for i, y := range d.Y {
			if i%256 == 0 && ctx.Err() != nil {
				return 0, ctx.Err()
			}
			eta := m.dot(i, b) + offset(d, i)
			mu := inverse(o.Family, eta)
			if !finite(mu) || mu <= 0 {
				return 0, errRange
			}
			if o.Family == Binomial {
				if mu >= 1 {
					return 0, ErrSeparation
				}
				w[i] = math.Sqrt(mu * (1 - mu))
				if y == 1 {
					dev -= 2 * math.Log(mu)
				} else {
					dev -= 2 * math.Log1p(-mu)
				}
			} else {
				w[i] = math.Sqrt(mu)
				dev += poissonDeviance(y, mu)
			}
			rhs[i] = (y - mu) / w[i]
		}
		if !finite(dev) {
			return 0, errRange
		}
		return dev, nil
	}
	dev, err := evaluate(beta)
	if err != nil {
		return solution{}, err
	}
	for it := 1; it <= o.MaxIterations; it++ {
		step, root, err := m.solve(ctx, a, rhs, w)
		if err != nil {
			return solution{}, err
		}
		change := 0.
		for _, v := range step {
			change = max(change, math.Abs(v))
		}
		if change < 1e-10 {
			return solution{beta: beta, root: root, weight: w, iterations: it}, nil
		}
		accepted := false
		for fraction := 1.; fraction >= 0x1p-24; fraction /= 2 {
			for j := range trial {
				trial[j] = beta[j] + fraction*step[j]
			}
			next, e := evaluate(trial)
			if ctx.Err() != nil {
				return solution{}, ctx.Err()
			}
			if e == nil && next <= dev+1e-13*(1+dev) {
				beta, trial = trial, beta
				dev = next
				accepted = true
				break
			}
		}
		if !accepted {
			if o.Family == Binomial {
				return solution{}, ErrSeparation
			}
			return solution{}, ErrConvergence
		}
	}
	if o.MaxIterations >= 30 {
		for _, v := range w {
			if v < 1e-6 {
				return solution{}, errors.Join(ErrConvergence, ErrSeparation)
			}
		}
	}
	return solution{}, ErrConvergence
}
