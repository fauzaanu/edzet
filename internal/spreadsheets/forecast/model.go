package forecast

import (
	"context"
	"fmt"
	"math"
)

type Method string

const (
	Naive         Method = "naive"
	SeasonalNaive Method = "seasonalNaive"
	Smoothing     Method = "smoothing"
	ARIMA         Method = "arima"
)

type Model struct {
	Method Method  `json:"method"`
	Season int     `json:"season,omitempty"`
	Alpha  float64 `json:"alpha,omitempty"`
	P      int     `json:"p,omitempty"`
	D      int     `json:"d,omitempty"`
	Q      int     `json:"q,omitempty"`
}

func (m Model) minimum() (int, error) {
	if m.Method != ARIMA && (m.P != 0 || m.D != 0 || m.Q != 0) || m.Method != Smoothing && m.Alpha != 0 || m.Method != SeasonalNaive && m.Season != 0 {
		return 0, fmt.Errorf("remove parameters unrelated to %q", m.Method)
	}
	switch m.Method {
	case Naive:
		return 3, nil
	case SeasonalNaive:
		if m.Season >= 2 && m.Season <= MaxPeriods/2 {
			return 2 * m.Season, nil
		}
		return 0, fmt.Errorf("seasonal naive requires season length 2..%d", MaxPeriods/2)
	case Smoothing:
		if m.Alpha > 0 && m.Alpha <= 1 {
			return 3, nil
		}
		return 0, fmt.Errorf("supply smoothing alpha in (0,1]")
	}
	if m.Method == ARIMA && m.P >= 0 && m.P <= 1 && m.D >= 0 && m.D <= 1 && m.Q >= 0 && m.Q <= 1 {
		return 8 + m.D + m.P + m.Q, nil
	}
	return 0, fmt.Errorf("select naive, seasonalNaive, smoothing or ARIMA with each order 0 or 1")
}

type Fit struct {
	Mean          float64   `json:"mean"`
	Phi           float64   `json:"phi"`
	Theta         float64   `json:"theta"`
	Sigma         float64   `json:"sigma"`
	Evaluations   int       `json:"evaluations"`
	ResidualStart int       `json:"residualStart"`
	Residuals     []float64 `json:"residuals"`
}

type Band struct {
	Estimate float64 `json:"estimate"`
	Lower80  float64 `json:"lower80"`
	Upper80  float64 `json:"upper80"`
	Lower95  float64 `json:"lower95"`
	Upper95  float64 `json:"upper95"`
}

func fit(ctx context.Context, x []float64, m Model, h int) (Fit, []Band, error) {
	n := len(x)
	f := Fit{ResidualStart: 1}
	pred := make([]Band, h)
	var level float64
	switch m.Method {
	case SeasonalNaive, Naive:
		f.ResidualStart = max(1, m.Season)
		for i := range pred {
			pred[i].Estimate = x[n-f.ResidualStart+i%f.ResidualStart]
		}
	case Smoothing:
		level = x[0]
	case ARIMA:
		var err error
		f, err = arma(ctx, x, m, pred)
		if err != nil {
			return Fit{}, nil, err
		}
	}
	if m.Method != ARIMA {
		f.Residuals = make([]float64, n-f.ResidualStart)
		for i := f.ResidualStart; i < n; i++ {
			if m.Method != Smoothing {
				level = x[i-f.ResidualStart]
			}
			e := x[i] - level
			f.Residuals[i-f.ResidualStart] = e
			if m.Method == Smoothing {
				level += m.Alpha * e
			}
		}
		if m.Method == Smoothing {
			for i := range pred {
				pred[i].Estimate = level
			}
		}
	}
	df := len(f.Residuals) - m.P - m.Q
	if m.Method == ARIMA && m.D == 0 {
		df--
	}
	var norm float64
	for _, e := range f.Residuals {
		norm = math.Hypot(norm, e)
	}
	f.Sigma = norm / math.Sqrt(float64(df))
	if !finite(f.Sigma) {
		return Fit{}, nil, fmt.Errorf("residual overflow, rescale values")
	}
	// Accumulate squared impulse responses for independent innovations.
	var variance, integral float64
	psi := 1.0
	for i := range pred {
		switch m.Method {
		case Naive, SeasonalNaive:
			variance = float64(1 + i/f.ResidualStart)
		case Smoothing:
			variance = 1 + float64(i)*m.Alpha*m.Alpha
		case ARIMA:
			if i == 1 {
				psi = f.Phi + f.Theta
			} else if i > 1 {
				psi *= f.Phi
			}
			integral = psi + float64(m.D)*integral
			variance += integral * integral
		}
		sd := f.Sigma * math.Sqrt(variance)
		v := pred[i].Estimate
		pred[i] = Band{v, v - 1.2815515655446004*sd, v + 1.2815515655446004*sd, v - 1.959963984540054*sd, v + 1.959963984540054*sd}
		if !finite(pred[i].Lower95) || !finite(pred[i].Upper95) {
			return Fit{}, nil, fmt.Errorf("forecast overflow, rescale values")
		}
	}
	return f, pred, ctx.Err()
}

// arma minimizes conditional squared errors on centered levels or uncentered
// differences. Condition on the first p values, with zero presample errors.
func arma(ctx context.Context, x []float64, m Model, pred []Band) (Fit, error) {
	f := Fit{ResidualStart: m.D + m.P}
	var z []float64
	if m.D == 1 {
		z = make([]float64, len(x)-1)
		for i := range z {
			z[i] = x[i+1] - x[i]
		}
	} else {
		var err error
		z, f.Mean, err = center(x)
		if err != nil {
			return Fit{}, err
		}
	}
	var scale float64
	for _, v := range z {
		scale = math.Max(scale, math.Abs(v))
	}
	if !finite(scale) || scale == 0 && m.P+m.Q > 0 {
		return Fit{}, fmt.Errorf("unidentifiable ARIMA, check variation and scale after differencing")
	}
	if scale == 0 {
		scale = 1
	}
	for i := range z {
		z[i] /= scale
	}
	// For fixed theta, e[t] = a[t] - phi*b[t]. Profile out phi
	// by scalar regression and evaluate SSE directly to avoid cancellation.
	objective := func(theta float64) (float64, float64, float64, error) {
		if err := ctx.Err(); err != nil {
			return 0, 0, 0, err
		}
		f.Evaluations++
		var a, b, ab, bb, phi float64
		if m.P == 1 {
			for i := 1; i < len(z); i++ {
				a = z[i] - theta*a
				b = z[i-1] - theta*b
				ab += a * b
				bb += b * b
			}
			if bb == 0 {
				return 0, 0, 0, fmt.Errorf("no AR predictor variation")
			}
			phi = math.Max(-.999, math.Min(.999, ab/bb))
		}
		var s, e, de, grad float64
		for i := m.P; i < len(z); i++ {
			de = -e - theta*de
			e = z[i] - theta*e
			if m.P == 1 {
				e -= phi * z[i-1]
			}
			s += e * e
			grad += e * de
		}
		return s, phi, grad, nil
	}
	if m.Q == 1 {
		theta, err := minimize(objective)
		if err != nil {
			return Fit{}, err
		}
		f.Theta = theta
	}
	s, phi, _, err := objective(f.Theta)
	if err != nil {
		return Fit{}, err
	}
	f.Phi = phi
	if math.Abs(phi) >= .998999 || math.Abs(f.Theta) >= .998999 {
		return Fit{}, fmt.Errorf("ARIMA optimum at stationarity or invertibility bound, reconsider orders")
	}
	if m.P*m.Q == 1 && math.Abs(phi+f.Theta) < 1e-5 {
		return Fit{}, fmt.Errorf("AR and MA terms cancel, reduce orders")
	}
	if m.Q == 1 && s < 1e-24 {
		return Fit{}, fmt.Errorf("insufficient innovations to estimate MA term")
	}
	var e float64
	f.Residuals = make([]float64, len(z)-m.P)
	for i := m.P; i < len(z); i++ {
		e = z[i] - f.Theta*e
		if m.P == 1 {
			e -= phi * z[i-1]
		}
		f.Residuals[i-m.P] = scale * e
	}
	last := z[len(z)-1]
	base := f.Mean
	if m.D == 1 {
		base = x[len(x)-1]
	}
	for i := range pred {
		last = phi*last + f.Theta*e
		e = 0
		pred[i].Estimate = base + scale*last
		if m.D == 1 {
			base = pred[i].Estimate
		}
	}
	return f, nil
}

// Search the best coarse grid cell and its neighbors. This is a bounded
// approximate CSS fit with no global optimality guarantee.
func minimize(fn func(float64) (float64, float64, float64, error)) (float64, error) {
	const step = 0.999 / 32
	best := math.Inf(1)
	var k int
	for i := -32; i <= 32; i++ {
		s, _, _, err := fn(float64(i) * step)
		if err != nil {
			return 0, err
		}
		if s < best {
			best, k = s, i
		}
	}
	lo, hi := float64(max(-32, k-1))*step, float64(min(32, k+1))*step
	// At the profiled minimum, the derivative through phi vanishes.
	for hi-lo > 1e-13 {
		mid := (lo + hi) / 2
		_, _, grad, err := fn(mid)
		if err != nil {
			return 0, err
		}
		if grad > 0 {
			hi = mid
		} else {
			lo = mid
		}
	}
	theta := (lo + hi) / 2
	value, _, grad, err := fn(theta)
	if err != nil {
		return 0, err
	}
	if value > best+1e-12*math.Max(1, best) || math.Abs(grad) > 1e-6*math.Max(1, value) {
		return 0, fmt.Errorf("MA search failed to locate an interior minimum, reconsider orders")
	}
	return theta, nil
}
