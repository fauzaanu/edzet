// Package regressionfit fits spreadsheet models to complete, source-identified rows.
package regressionfit

import (
	"context"
	"errors"
	"fmt"
	"math"
)

type Family string

const (
	Linear   Family = "linear"
	Binomial Family = "binomial"
	Poisson  Family = "poisson"
)

// Field is numeric or a factor. Levels[0] is the reference level.
type Field struct {
	Name           string
	Values         []float64
	Labels, Levels []string
}

type Interaction struct{ Left, Right string }

type Data struct {
	Rows         []int
	Y, Offset    []float64
	Fields       []Field
	Interactions []Interaction
}

type Options struct {
	Family        Family
	MaxIterations int
}

type RankError struct {
	Rank, Columns int
	Term          string
}

func (e *RankError) Error() string {
	return fmt.Sprintf("rank %d of %d: remove redundant or constant term %q", e.Rank, e.Columns, e.Term)
}

const (
	maxRows  = 100000
	maxTerms = 64
	maxCells = 1500000
)

// Workspace estimates temporary and output storage, excluding caller inputs.
// Terms includes the intercept and all expanded columns.
func Workspace(rows, terms int) (int64, error) {
	if rows < 2 || rows > maxRows || terms < 1 || terms > maxTerms || rows*terms > maxCells {
		return 0, errors.New("reduce model to 2–100000 observations, 1–64 terms and 1500000 design cells")
	}
	if rows <= terms {
		return 0, errors.New("need more observations than coefficients")
	}
	return int64(16*rows*terms + 384*rows + 128*terms*terms + 1<<20), nil
}

type term struct {
	name  string
	a, b  int
	level string
}
type design struct {
	n, p             int
	terms            []term
	x, center, scale []float64
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func prepare(ctx context.Context, d Data, f Family) (*design, error) {
	n := len(d.Rows)
	if _, err := Workspace(n, 1); err != nil {
		return nil, err
	}
	if len(d.Y) != n || (d.Offset != nil && len(d.Offset) != n) || len(d.Fields) >= maxTerms || len(d.Interactions) >= maxTerms {
		return nil, errors.New("check response, offset and model dimensions")
	}
	terms := []term{{name: "(Intercept)"}}
	indices := map[string][]int{}
	for i, c := range d.Fields {
		if c.Name == "" || len(c.Name) > 128 || indices[c.Name] != nil {
			return nil, errors.New("supply distinct field names of 1–128 bytes")
		}
		if c.Values != nil {
			if len(c.Values) != n || c.Labels != nil || c.Levels != nil {
				return nil, fmt.Errorf("invalid numeric field %q", c.Name)
			}
			indices[c.Name] = []int{len(terms)}
			terms = append(terms, term{name: c.Name, a: i})
			continue
		}
		if len(c.Labels) != n || len(c.Levels) < 2 || len(c.Levels) > maxTerms {
			return nil, fmt.Errorf("declare reference and levels for %q", c.Name)
		}
		seen := map[string]bool{}
		for j, l := range c.Levels {
			if l == "" || len(l) > 128 || seen[l] {
				return nil, fmt.Errorf("invalid or duplicate level for %q", c.Name)
			}
			seen[l] = true
			if j > 0 {
				indices[c.Name] = append(indices[c.Name], len(terms))
				terms = append(terms, term{name: c.Name + "[" + l + "]", a: i, level: l})
			}
		}
		if len(terms) > maxTerms {
			return nil, errors.New("reduce expanded factor terms")
		}
		for j, l := range c.Labels {
			if j%1024 == 0 && ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if len(l) > 128 || !seen[l] {
				return nil, fmt.Errorf("unknown level in %q at row %d", c.Name, d.Rows[j])
			}
		}
	}
	main := len(terms)
	pairs := map[[2]int]bool{}
	for _, pair := range d.Interactions {
		left, right := indices[pair.Left], indices[pair.Right]
		if left == nil || right == nil || pair.Left == pair.Right {
			return nil, errors.New("interaction requires two distinct declared fields")
		}
		for _, a := range left {
			for _, b := range right {
				key := [2]int{min(a, b), max(a, b)}
				if pairs[key] || len(terms) >= maxTerms {
					return nil, errors.New("duplicate interaction or too many expanded terms")
				}
				pairs[key] = true
				terms = append(terms, term{name: terms[a].name + ":" + terms[b].name, a: a, b: b})
			}
		}
	}
	p := len(terms)
	if _, err := Workspace(n, p); err != nil {
		return nil, err
	}
	names := map[string]bool{}
	for _, t := range terms {
		if names[t.name] {
			return nil, fmt.Errorf("ambiguous coefficient name %q", t.name)
		}
		names[t.name] = true
	}
	ids := make(map[int]bool, n)
	for i, id := range d.Rows {
		if i%1024 == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if id <= 0 || ids[id] {
			return nil, fmt.Errorf("invalid or duplicate source row %d", id)
		}
		ids[id] = true
		y := d.Y[i]
		if !finite(y) || (d.Offset != nil && !finite(d.Offset[i])) || (f == Binomial && y != 0 && y != 1) || (f == Poisson && (y < 0 || y != math.Trunc(y) || y > 1<<53)) {
			return nil, fmt.Errorf("invalid %s response or offset at row %d", f, id)
		}
	}
	m := &design{n: n, p: p, terms: terms, x: make([]float64, n*p), center: make([]float64, p), scale: make([]float64, p)}
	for j, t := range terms {
		for i, id := range d.Rows {
			if i%2048 == 0 && ctx.Err() != nil {
				return nil, ctx.Err()
			}
			v := 1.
			if j >= main {
				v = m.x[t.a*n+i] * m.x[t.b*n+i]
			} else if j > 0 {
				c := d.Fields[t.a]
				if c.Values != nil {
					v = c.Values[i]
				} else if c.Labels[i] != t.level {
					v = 0
				}
			}
			if !finite(v) {
				return nil, fmt.Errorf("nonfinite %q at row %d", t.name, id)
			}
			m.x[j*n+i] = v
		}
	}
	m.scale[0] = 1
	for j := 1; j < p; j++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		col := m.x[j*n : (j+1)*n]
		m.center[j] = average(col)
		for i := range col {
			col[i] -= m.center[j]
			m.scale[j] = max(m.scale[j], math.Abs(col[i]))
		}
		if !finite(m.scale[j]) {
			return nil, errors.New("rescale extreme predictor values")
		}
		if m.scale[j] > 0 {
			for i := range col {
				col[i] /= m.scale[j]
			}
		}
	}
	return m, nil
}

func average(x []float64) float64 {
	var sum, c float64
	for _, v := range x {
		y := (v - x[0]) - c
		t := sum + y
		c = (t - sum) - y
		sum = t
	}
	return x[0] + sum/float64(len(x))
}
