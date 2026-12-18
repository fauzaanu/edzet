package spreadsheets

import (
	"fmt"
	"math"
)

// regressionLogP computes log of the two-sided Student t tail for a finite t
// and positive residual degrees of freedom. Use I_x(df/2,1/2), retaining
// log(x) even when x itself is below the smallest representable probability.
func regressionLogP(t float64, df int) (float64, error) {
	if df < 1 || math.IsInf(t, 0) || math.IsNaN(t) {
		return 0, fmt.Errorf("invalid t statistic or residual degrees of freedom")
	}
	if t == 0 {
		return 0, nil
	}
	a, b := float64(df)/2, .5
	r := math.Abs(t) / math.Sqrt(float64(df))
	var logX, logY float64
	if r > 1 {
		logY = -math.Log1p(1 / r / r)
		logX = logY - 2*math.Log(r)
	} else {
		if r == 0 {
			return 0, nil
		}
		logX = -math.Log1p(r * r)
		logY = logX + 2*math.Log(r)
	}
	ab, _ := math.Lgamma(a + b)
	la, _ := math.Lgamma(a)
	lb, _ := math.Lgamma(b)
	logFront := a*logX + b*logY + (ab - la - lb)
	x := math.Exp(logX)
	// Reflect around the continued fraction's fast convergence region.
	complement := x > (a+1)/(a+b+2)
	if complement {
		a, b = b, a
		x = math.Exp(logY)
	}
	fraction, err := regressionBetaFraction(a, b, x)
	if err != nil {
		return 0, err
	}
	logTail := logFront + math.Log(fraction/a)
	if complement {
		logTail = math.Log1p(-math.Exp(logTail))
	}
	if math.IsNaN(logTail) || math.IsInf(logTail, 0) || logTail > 0 {
		return 0, fmt.Errorf("could not resolve the Student t probability")
	}
	return logTail, nil
}

// Modified Lentz recurrence for the incomplete beta continued fraction.
// Stop only after a converged pair of even and odd updates.
func regressionBetaFraction(a, b, x float64) (float64, error) {
	guard := func(v float64) float64 {
		if math.Abs(v) < 1e-290 {
			return math.Copysign(1e-290, v)
		}
		return v
	}
	c := 1.
	d := 1 / guard(1-(a+b)*x/(a+1))
	h := d
	for k := 1; k <= 256; k++ {
		m := float64(k)
		even := m * (b - m) * x / ((a + 2*m - 1) * (a + 2*m))
		odd := -(a + m) * (a + b + m) * x / ((a + 2*m) * (a + 2*m + 1))
		for _, v := range [...]float64{even, odd} {
			d = 1 / guard(1+v*d)
			c = guard(1 + v/c)
			h *= c * d
		}
		if math.Abs(c*d-1) < 4e-15 {
			return h, nil
		}
	}
	return 0, fmt.Errorf("Student t probability did not converge after 256 iterations")
}

func regressionCritical95(df int) (float64, error) {
	// The largest two-sided 95% critical value is below 12.707 at df=1.
	lo, hi := 0., 13.
	for range 55 {
		mid := (lo + hi) / 2
		lp, err := regressionLogP(mid, df)
		if err != nil {
			return 0, err
		}
		if lp > math.Log(.05) {
			lo = mid
		} else {
			hi = mid
		}
	}
	return (lo + hi) / 2, nil
}
