package spreadsheets

import (
	compare "cmp"
	"context"
	"fmt"
	"slices"
)

const pivotOther = "(Other)"

func pivotSizeError() error {
	return fmt.Errorf("pivot exceeds %d results, use fewer fields, groups or measures or a smaller top selection", pivotResultLimit)
}

type pivotOrder map[pivotPath]int

func (o pivotOrder) record(path pivotPath) {
	for n := 1; n <= len(path.labels()); n++ {
		key := path.prefix(n)
		if _, ok := o[key]; !ok {
			o[key] = len(o)
		}
	}
}

// Parent totals follow their children. Within each branch the requested
// order is determined by the first leaf encountered in that branch.
func (o pivotOrder) compare(a, b pivotPath) int {
	for i := range a {
		if a[i] == b[i] {
			continue
		}
		if a[i] == "" {
			return 1
		}
		if b[i] == "" {
			return -1
		}
		return compare.Compare(o[a.prefix(i+1)], o[b.prefix(i+1)])
	}
	return 0
}

type pivotRank struct {
	key   pivotPath
	stat  pivotStat
	score float64
	valid bool
	index int
}

func rankPivotRows(ctx context.Context, s AnalysisSpec, d *analysisData, first pivotField, limit int) ([]*pivotRank, pivotOrder, error) {
	lookup := map[pivotPath]*pivotRank{}
	list := []*pivotRank{}
	rows := make([]*pivotRank, d.rows)
	for i := range rows {
		if i%256 == 0 && ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		path, err := pivotDimension(d, s.Groups, s.DateBins, i)
		if err != nil {
			return nil, nil, err
		}
		entry := lookup[path]
		if entry == nil {
			if len(list) >= limit && (s.Top == 0 || s.Top >= limit) {
				return nil, nil, pivotSizeError()
			}
			entry = &pivotRank{key: path, index: i}
			lookup[path] = entry
			list = append(list, entry)
		}
		if s.Top > 0 || s.Sort != "source" {
			v, reason := first.number(i)
			entry.stat.add(v, reason == "", 0)
		}
		rows[i] = entry
	}
	order := pivotOrder{}
	if s.Top > 0 || s.Sort != "source" {
		for _, e := range list {
			score, status := e.stat.estimate(s.Measures[0])
			if status == "overflow" {
				return nil, nil, fmt.Errorf("pivot ranking overflows, choose a different first measure")
			}
			e.score, e.valid = score, status == "ok"
		}
		byScore := func(a, b *pivotRank) int {
			if a.valid != b.valid {
				if a.valid {
					return -1
				}
				return 1
			}
			if a.score == b.score {
				return compare.Compare(a.index, b.index)
			}
			if s.Sort == "ascending" && s.Top == 0 {
				return compare.Compare(a.score, b.score)
			}
			return compare.Compare(b.score, a.score)
		}
		slices.SortFunc(list, byScore)
	}
	keep := len(list)
	if s.Top > 0 {
		keep = min(keep, s.Top)
		if s.Sort != "descending" {
			slices.SortFunc(list[:keep], func(a, b *pivotRank) int {
				if s.Sort == "ascending" {
					if a.valid != b.valid {
						if a.valid {
							return -1
						}
						return 1
					}
					if a.score != b.score {
						return compare.Compare(a.score, b.score)
					}
				}
				return compare.Compare(a.index, b.index)
			})
		}
	}
	for _, e := range list[:keep] {
		order.record(e.key)
	}
	// Fold discarded leaves under their deepest retained ancestor. A typed
	// source label can never collide with the reserved residual member.
	for _, e := range list[keep:] {
		depth := len(s.Groups) - 1
		for depth > 0 {
			if _, ok := order[e.key.prefix(depth)]; ok {
				break
			}
			depth--
		}
		e.key = e.key.prefix(depth)
		e.key[depth] = pivotOther
		order.record(e.key)
	}
	return rows, order, ctx.Err()
}
