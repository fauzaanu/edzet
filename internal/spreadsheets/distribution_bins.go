package spreadsheets

import (
	"context"
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
)

func distributionNumber(v float64) string { return strconv.FormatFloat(v, 'g', -1, 64) }

// Interior cut points are right-closed. The first finite lower edge
// includes the observed minimum unless a separate underflow bin owns it.
func distributionBins(ctx context.Context, points []distributionPoint, o DistributionOptions, pareto bool) ([]DistributionBin, [][]Cell, bool, error) {
	type bucket struct {
		bin  DistributionBin
		refs []Cell
	}
	var buckets []bucket
	var cuts []float64
	add := func(lo, hi *float64, closed bool) {
		b := DistributionBin{Lower: lo, Upper: hi}
		switch {
		case lo == nil:
			b.Label = "≤ " + distributionNumber(*hi)
		case hi == nil:
			b.Label = "> " + distributionNumber(*lo)
		case *lo == *hi:
			b.Label = distributionNumber(*lo)
		default:
			bracket := "("
			if closed {
				bracket = "["
			}
			b.Label = bracket + distributionNumber(*lo) + ", " + distributionNumber(*hi) + "]"
		}
		if hi != nil {
			cuts = append(cuts, *hi)
		}
		buckets = append(buckets, bucket{bin: b})
	}
	collapsed := false
	if len(o.Edges) > 0 {
		var last *float64
		for _, x := range o.Edges {
			add(last, &x, false)
			last = &x
		}
		add(last, nil, false)
	} else {
		lo, hi := math.Inf(1), math.Inf(-1)
		var values []float64
		n := 0
		for _, pt := range points {
			v := pt.value
			if o.Underflow != nil && v <= *o.Underflow || o.Overflow != nil && v > *o.Overflow {
				continue
			}
			n++
			lo = min(lo, v)
			hi = max(hi, v)
			if o.Binning == "frequency" {
				values = append(values, v)
			}
		}
		if o.Underflow != nil {
			lo = *o.Underflow
			add(nil, &lo, false)
		}
		if o.Overflow != nil {
			hi = *o.Overflow
		}
		if lo <= hi {
			bins := o.Bins
			if bins == 0 {
				bins = 1 + int(math.Ceil(math.Log2(float64(max(1, n)))))
			}
			first := o.Underflow == nil
			last := lo
			cut := func(x float64) {
				a, b := last, x
				add(&a, &b, first)
				first = false
				last = x
			}
			switch {
			case lo == hi:
				collapsed = bins > 1
			case o.Width > 0:
				for i := 1; ; i++ {
					if i > 100 {
						return nil, nil, false, fmt.Errorf("histogram exceeds 100 bins, increase the width")
					}
					// Match the independent browser renderer's binary64
					// rounding, including products that overflow before the offset.
					x := float64(float64(i)*o.Width) + lo
					if math.IsInf(x, 0) {
						x = (float64((float64(i)/2)*o.Width) + lo/2) * 2
					}
					if x >= hi {
						break
					}
					if x <= last {
						return nil, nil, false, fmt.Errorf("histogram width is too small at this magnitude")
					}
					cut(x)
				}
			case o.Binning == "frequency":
				slices.Sort(values)
				for i := 1; i < bins && n > 0; i++ {
					x := values[(i*n+bins-1)/bins-1]
					if x < hi && (x > last || first && x == last) {
						cut(x)
					} else {
						collapsed = true
					}
				}
			default:
				for i := 1; i < bins; i++ {
					t := float64(i) / float64(bins)
					x := float64((hi-lo)*t) + lo
					if math.IsInf(hi-lo, 0) {
						x = float64(lo*(1-t)) + float64(hi*t)
					}
					if x <= last || x >= hi {
						collapsed = true
						continue
					}
					cut(x)
				}
			}
			cut(hi)
		}
		if o.Overflow != nil {
			add(&hi, nil, false)
		}
	}
	// A final finite upper endpoint bounds the last bin and is not an
	// interior cut. Unbounded tails have no such endpoint.
	if len(cuts) == len(buckets) {
		cuts = cuts[:len(cuts)-1]
	}
	for i, pt := range points {
		if i%256 == 0 && ctx.Err() != nil {
			return nil, nil, false, ctx.Err()
		}
		idx := sort.SearchFloat64s(cuts, pt.value)
		buckets[idx].refs = append(buckets[idx].refs, pt.cell)
	}
	if pareto {
		slices.SortStableFunc(buckets, func(a, b bucket) int { return len(b.refs) - len(a.refs) })
	}
	result := make([]DistributionBin, len(buckets))
	refs := make([][]Cell, len(buckets))
	count := 0
	for i, b := range buckets {
		b.bin.Count = len(b.refs)
		count += b.bin.Count
		b.bin.Share = float64(b.bin.Count) / float64(len(points))
		b.bin.Cumulative = float64(count) / float64(len(points))
		result[i], refs[i] = b.bin, b.refs
	}
	return result, refs, collapsed, nil
}
