package pivotengine

import (
	"context"
	"fmt"
	"math"
	"slices"
)

type cell struct{ group, column path }
type population struct {
	stat
	ids []int
}
type bucket struct {
	key     cell
	fields  []population
	targets []*bucket
	size    int
}

func prepare(s Spec, d Source) ([]field, error) {
	if d.Rows < 1 || d.Rows > maxRows || d.RowIDs == nil && (d.FirstRow < 1 || d.FirstRow > math.MaxInt-d.Rows+1) || d.RowIDs != nil && len(d.RowIDs) != d.Rows {
		return nil, fmt.Errorf("pivot requires 1–%d rows and valid source IDs", maxRows)
	}
	keys := slices.Concat(s.Groups, s.Columns, s.Values)
	fields := make([]field, 0, len(s.Values)+len(s.Calculations))
	for _, k := range s.Values {
		fields = append(fields, field{name: k, left: d.Fields[k]})
	}
	for _, c := range s.Calculations {
		keys = append(keys, c.Left, c.Right)
		fields = append(fields, field{c.Name, c.Op, d.Fields[c.Left], d.Fields[c.Right]})
	}
	for _, k := range keys {
		col := d.Fields[k]
		if col.Len != d.Rows || col.At == nil {
			return nil, fmt.Errorf("pivot field %s must span the source", k)
		}
	}
	return fields, nil
}

// Plan only observed crossings. Each leaf caches its ordered prefix pairs.
// Counting their sizes first lets all drill lists share one allocation.
func plan(ctx context.Context, s Spec, d Source, r ranking, limit, width int) ([]*bucket, []uint16, int, error) {
	columns := newAxis(s.Columns, s, d)
	order := order{}
	cells := map[cell]int{}
	var buckets []*bucket
	ids := make([]uint16, d.Rows)
	refs := 0
	for i, j := range r.ids {
		if i%256 == 0 && ctx.Err() != nil {
			return nil, nil, 0, ctx.Err()
		}
		c, err := columns.key(i, d.id(i))
		if err != nil {
			return nil, nil, 0, err
		}
		g := r.entries[j].key
		key := cell{g, c}
		index, ok := cells[key]
		if !ok {
			order.record(c)
			index = len(buckets)
			rd, cd := g.depth(), c.depth()
			rmin, cmin := rd, cd
			if s.Totals {
				rmin, cmin = 0, 0
			}
			for x := rd; x >= rmin; x-- {
				for y := cd; y >= cmin; y-- {
					k := cell{g.prefix(x), c.prefix(y)}
					n, exists := cells[k]
					if !exists {
						n = len(buckets)
						if n >= limit {
							return nil, nil, 0, sizeError()
						}
						cells[k] = n
						buckets = append(buckets, &bucket{key: k, fields: make([]population, width)})
					}
					leaf := buckets[index]
					leaf.targets = append(leaf.targets, buckets[n])
				}
			}
		}
		ids[i] = uint16(index)
		for _, target := range buckets[index].targets {
			target.size++
		}
		refs += len(buckets[index].targets) * width
		if refs > maxReferences {
			return nil, nil, 0, fmt.Errorf("pivot exceeds %d drill references, reduce fields, subtotals or source rows", maxReferences)
		}
	}
	sorted := slices.Clone(buckets)
	slices.SortFunc(sorted, func(a, b *bucket) int {
		if a.key.group != b.key.group {
			return r.order.compare(a.key.group, b.key.group)
		}
		return order.compare(a.key.column, b.key.column)
	})
	// Rewrite the leaf lookup to display order once per bucket.
	for i, b := range sorted {
		cells[b.key] = i
	}
	remap := make([]uint16, len(buckets))
	for i, b := range buckets {
		remap[i] = uint16(cells[b.key])
	}
	for i, id := range ids {
		if i%1024 == 0 && ctx.Err() != nil {
			return nil, nil, 0, ctx.Err()
		}
		ids[i] = remap[id]
	}
	return sorted, ids, refs, nil
}

// Run computes an exact sparse pivot. An error or cancellation returns no rows.
func Run(ctx context.Context, s Spec, d Source) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	s = s.defaults()
	if err := Validate(s); err != nil {
		return Result{}, err
	}
	fields, err := prepare(s, d)
	if err != nil {
		return Result{}, err
	}
	width := len(fields)
	limit := ResultLimit / (width * len(s.Measures))
	ranks, err := rankRows(ctx, s, d, fields[0], limit)
	if err != nil {
		return Result{}, err
	}
	buckets, ids, refs, err := plan(ctx, s, d, ranks, limit, width)
	if err != nil {
		return Result{}, err
	}
	out := Result{Excluded: map[string]map[string]int{}, Rows: make([]Row, 0, len(buckets)*width*len(s.Measures))}
	grand := make([]stat, width)
	arena := make([]int, refs)
	for _, b := range buckets {
		for j := range b.fields {
			b.fields[j].ids = arena[:0:b.size]
			arena = arena[b.size:]
		}
	}
	for i, index := range ids {
		if i%128 == 0 && ctx.Err() != nil {
			return Result{}, ctx.Err()
		}
		leaf := buckets[index]
		for j, f := range fields {
			x, reason := f.number(i)
			ok := reason == ""
			if !ok {
				if out.Excluded[f.name] == nil {
					out.Excluded[f.name] = map[string]int{}
				}
				out.Excluded[f.name][reason]++
			}
			grand[j].add(x, ok)
			for _, target := range leaf.targets {
				a := &target.fields[j]
				a.add(x, ok)
				if ok {
					a.ids = append(a.ids, d.id(i))
				}
			}
		}
	}
	// Reserve each running list once so all prefixes share storage.
	running := map[path][]population{}
	if s.ShowAs == "running" {
		for _, b := range buckets {
			if !b.key.group.leaf(len(s.Groups)) {
				continue
			}
			col := b.key.column
			if running[col] == nil {
				running[col] = make([]population, width)
			}
			for j, a := range b.fields {
				running[col][j].count += a.count
			}
		}
		for _, list := range running {
			for i := range list {
				list[i] = population{ids: make([]int, 0, list[i].count)}
			}
		}
	}
	for _, b := range buckets {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		group, column := b.key.group.labels(), b.key.column.labels()
		for j, raw := range b.fields {
			a := raw
			if s.ShowAs == "running" && b.key.group.leaf(len(s.Groups)) {
				acc := &running[b.key.column][j]
				acc.merge(raw.stat)
				acc.ids = append(acc.ids, raw.ids...)
				a = *acc
			}
			for _, metric := range s.Measures {
				row := Row{Group: group, Column: column, Field: fields[j].name, Metric: metric, Count: a.count, Missing: a.missing, source: a.ids[:len(a.ids):len(a.ids)]}
				row.display(raw.stat, a.stat, grand[j], s.ShowAs)
				out.Rows = append(out.Rows, row)
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	return out, nil
}

func (r *Row) display(raw, current, grand stat, mode string) {
	x, status := raw.estimate(r.Metric)
	if status == "ok" {
		r.Raw = &x
	}
	r.Status = status
	r.Estimate = r.Raw
	switch mode {
	case "running":
		v, why := current.estimate(r.Metric)
		r.Status = why
		r.Estimate = nil
		if why == "ok" {
			r.Estimate = &v
		}
	case "percent":
		denom, why := grand.estimate(r.Metric)
		if why == "ok" {
			r.Denominator = &denom
		}
		if status != "ok" {
			return
		}
		r.Estimate = nil
		if why != "ok" || denom == 0 {
			r.Status = "undefined_total"
			return
		}
		v := x / denom * 100
		if math.Abs(x) < 1 {
			v = x * 100 / denom
		}
		switch {
		case math.IsInf(v, 0):
			r.Status = "overflow"
		case v == 0 && x != 0:
			r.Status = "underflow"
		default:
			r.Estimate = &v
		}
	}
}
