// Package distributionstats evaluates grouped distributions on offline snapshots.
package distributionstats

import (
	"context"
	"fmt"
	"math"
	"slices"
	"unicode/utf8"
)

type Row struct {
	ID                int
	Group             string
	Values            []*float64
	Weight            *float64
	RowKey, ColumnKey *string
}

type Options struct {
	Fields                     []string
	Probabilities              []float64
	Frequency, Pairs, CrossTab bool
}

type Report struct {
	Options                           Options
	Quantile, Whiskers, WeightMeaning string
	Groups                            []Group
}

type Group struct {
	Key       string
	Rows      int
	Summaries []Summary
	Pairs     []Pair
	Table     *Table
}

// Population partitions physical rows. Missing values take precedence over
// zero weight. Frequency counts included units after replication.
type Population struct {
	Included, Missing, ZeroWeight []int
	Frequency                     int64
}

type observation struct {
	x, y float64
	w    int64
}

func (p *Population) include(r Row, weighted, complete bool) int64 {
	if !complete || weighted && r.Weight == nil {
		p.Missing = append(p.Missing, r.ID)
		return 0
	}
	w := int64(1)
	if weighted {
		w = int64(*r.Weight)
	}
	if w == 0 {
		p.ZeroWeight = append(p.ZeroWeight, r.ID)
		return 0
	}
	p.Included = append(p.Included, r.ID)
	p.Frequency += w
	return w
}

func validLabel(s string) bool { return len(s) <= 256 && utf8.ValidString(s) }
func finite(x float64) bool    { return !math.IsNaN(x) && !math.IsInf(x, 0) }

// Analyze keeps group and source IDs in encounter order. It never returns
// a partial report on error. The caller owns the immutable input snapshot.
func Analyze(ctx context.Context, rows []Row, o Options) (Report, error) {
	if err := ctx.Err(); err != nil {
		return Report{}, err
	}
	n := len(o.Fields)
	if n > 16 || n == 0 && !o.CrossTab || o.Pairs && n < 2 || len(rows) > 100000/max(1, n) || len(o.Probabilities) > 32 {
		return Report{}, fmt.Errorf("select up to 16 fields, 100000 numeric cells and 32 probabilities; pairs require two fields and empty fields require a cross-tab")
	}
	for i, name := range o.Fields {
		if name == "" || !validLabel(name) || slices.Contains(o.Fields[:i], name) {
			return Report{}, fmt.Errorf("use distinct nonempty field names up to 256 UTF-8 bytes")
		}
	}
	for _, p := range o.Probabilities {
		if !(p >= 0 && p <= 1) {
			return Report{}, fmt.Errorf("probabilities must be in [0,1]")
		}
	}
	o.Fields = slices.Clone(o.Fields)
	o.Probabilities = slices.Clone(o.Probabilities)
	result := Report{Options: o, Quantile: "type7", Whiskers: "tukey-1.5-iqr", WeightMeaning: "unit"}
	if o.Frequency {
		result.WeightMeaning = "frequency"
	}
	type bucket struct {
		indices []int
		total   int64
	}
	groups := map[string]*bucket{}
	ids := map[int]bool{}
	blocks := n
	if o.CrossTab {
		blocks++
	}
	if o.Pairs {
		blocks += n * (n - 1) / 2
	}
	for i, r := range rows {
		if i%256 == 0 {
			if err := ctx.Err(); err != nil {
				return Report{}, err
			}
		}
		if r.ID < 1 || ids[r.ID] || !validLabel(r.Group) || len(r.Values) != n {
			return Report{}, fmt.Errorf("row %d: check unique positive ID, group label and field count", i+1)
		}
		ids[r.ID] = true
		if o.CrossTab && (r.RowKey != nil && !validLabel(*r.RowKey) || r.ColumnKey != nil && !validLabel(*r.ColumnKey)) {
			return Report{}, fmt.Errorf("row ID %d: category exceeds 256 bytes or is invalid UTF-8", r.ID)
		}
		for j, v := range r.Values {
			if v != nil && !finite(*v) {
				return Report{}, fmt.Errorf("row ID %d field %d: nonfinite value", r.ID, j+1)
			}
		}
		b := groups[r.Group]
		if b == nil {
			if (len(groups)+1)*blocks > 2048 {
				return Report{}, fmt.Errorf("reduce groups or fields to at most 2048 result blocks")
			}
			b = &bucket{}
			groups[r.Group] = b
			result.Groups = append(result.Groups, Group{Key: r.Group})
		}
		if !o.Frequency && r.Weight != nil {
			return Report{}, fmt.Errorf("row ID %d: select frequency mode to use weights", r.ID)
		}
		if r.Weight != nil {
			w := *r.Weight
			if !(w >= 0 && w <= float64(1_000_000_000-b.total) && math.Trunc(w) == w) {
				return Report{}, fmt.Errorf("row ID %d: use nonnegative integer frequencies totaling at most one billion per group", r.ID)
			}
			b.total += int64(w)
		}
		b.indices = append(b.indices, i)
	}
	remainingCells := 4096
	for i := range result.Groups {
		g := &result.Groups[i]
		indices := groups[g.Key].indices
		g.Rows = len(indices)
		if o.CrossTab {
			table, err := tabulate(ctx, rows, indices, o.Frequency, remainingCells)
			if err != nil {
				return Report{}, err
			}
			g.Table = table
			remainingCells -= len(table.Cells)
		}
		if n == 0 {
			continue
		}
		obs := make([]observation, 0, len(indices))
		for j, x := range o.Fields {
			end := j + 1
			if o.Pairs {
				end = n
			}
			for k := j; k < end; k++ {
				pop := Population{Included: make([]int, 0, len(indices))}
				obs = obs[:0]
				for pos, index := range indices {
					if pos%512 == 0 {
						if err := ctx.Err(); err != nil {
							return Report{}, err
						}
					}
					r := rows[index]
					a, b := r.Values[j], r.Values[k]
					if w := pop.include(r, o.Frequency, a != nil && b != nil); w > 0 {
						obs = append(obs, observation{*a, *b, w})
					}
				}
				if j == k {
					g.Summaries = append(g.Summaries, summarize(x, pop, obs, o.Probabilities))
				} else {
					pair, err := associate(ctx, x, o.Fields[k], pop, obs)
					if err != nil {
						return Report{}, err
					}
					g.Pairs = append(g.Pairs, pair)
				}
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return Report{}, err
	}
	return result, nil
}
