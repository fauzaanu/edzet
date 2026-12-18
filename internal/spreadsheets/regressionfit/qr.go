package regressionfit

import (
	"context"
	"errors"
	"math"
)

var errRange = errors.New("numerical range exceeded, rescale inputs")

// solve factors sqrt(W)X using column-pivoted Householder QR. It returns
// the solution and P R^-1, a square root of the unscaled covariance.
func (m *design) solve(ctx context.Context, a, rhs, weight []float64) ([]float64, []float64, error) {
	n, p := m.n, m.p
	perm := make([]int, p)
	for j := range p {
		perm[j] = j
		for i, w := range weight {
			a[j*n+i] = m.x[j*n+i] * w
		}
	}
	var tol float64
	for k := range p {
		pivot, best := k, 0.
		for j := k; j < p; j++ {
			if err := ctx.Err(); err != nil {
				return nil, nil, err
			}
			norm := 0.
			for _, v := range a[j*n+k : (j+1)*n] {
				norm += v * v
			}
			if norm > best {
				best = norm
				pivot = j
			}
		}
		norm := math.Sqrt(best)
		if !finite(norm) {
			return nil, nil, errRange
		}
		if k == 0 {
			tol = norm * float64(n) * 0x1p-52
		}
		if norm <= tol {
			return nil, nil, &RankError{k, p, m.terms[perm[pivot]].name}
		}
		if pivot != k {
			perm[k], perm[pivot] = perm[pivot], perm[k]
			for i := range n {
				a[k*n+i], a[pivot*n+i] = a[pivot*n+i], a[k*n+i]
			}
		}
		v := a[k*n+k : (k+1)*n]
		diagonal := -math.Copysign(norm, v[0])
		v[0] -= diagonal
		tau := -v[0] / diagonal
		for i := 1; i < len(v); i++ {
			v[i] /= v[0]
		}
		v[0] = 1
		reflect := func(y []float64) {
			dot := 0.
			for i, x := range v {
				dot += x * y[i]
			}
			for i, x := range v {
				y[i] -= (tau * dot) * x
			}
		}
		reflect(rhs[k:])
		for j := k + 1; j < p; j++ {
			reflect(a[j*n+k : (j+1)*n])
		}
		v[0] = diagonal
	}
	beta, root := make([]float64, p), make([]float64, p*p)
	for k := p - 1; k >= 0; k-- {
		row := perm[k]
		beta[row] = rhs[k]
		root[row*p+k] = 1
		for j := k + 1; j < p; j++ {
			r := a[j*n+k]
			beta[row] -= r * beta[perm[j]]
			for l := j; l < p; l++ {
				root[row*p+l] -= r * root[perm[j]*p+l]
			}
		}
		beta[row] /= a[k*n+k]
		if !finite(beta[row]) {
			return nil, nil, errRange
		}
		for l := k; l < p; l++ {
			root[row*p+l] /= a[k*n+k]
		}
	}
	return beta, root, nil
}
