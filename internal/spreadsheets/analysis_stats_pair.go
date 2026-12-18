package spreadsheets

import (
	stdcmp "cmp"
	"context"
	"math"
	"slices"
)

func statsPair(ctx context.Context, out *[]AnalysisRow, d *analysisData, g statsGroup, field, other string) error {
	rows := make([]int, 0, len(g.indices))
	x, y := make([]float64, 0, len(g.indices)), make([]float64, 0, len(g.indices))
	for j, i := range g.indices {
		if j%512 == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		a, b := d.fields[field][i], d.fields[other][i]
		if !statsNumber(a) || !statsNumber(b) {
			continue
		}
		x = append(x, a.Num)
		y = append(y, b.Num)
		rows = append(rows, d.firstRow+i)
	}
	n := len(rows)
	block := statsBlock{AnalysisRow{Group: g.labels, Field: field, Other: other, Count: n, Missing: len(g.indices) - n, sourceRows: rows}, out}
	if n < 2 {
		for _, name := range []string{"covariance", "pearson", "spearman", "kendall"} {
			block.emit(name, 0, "insufficient")
		}
		return nil
	}
	cov, exp, r, constant := statsMoments(x, y)
	block.scaled("covariance", cov, exp)
	if constant {
		for _, name := range []string{"pearson", "spearman", "kendall"} {
			block.emit(name, 0, "constant")
		}
		return nil
	}
	block.emit("pearson", r, "ok")
	if err := ctx.Err(); err != nil {
		return err
	}
	xOrder, xRanks, untiedX := statsRanks(x)
	if err := ctx.Err(); err != nil {
		return err
	}
	_, yRanks, untiedY := statsRanks(y)
	if err := ctx.Err(); err != nil {
		return err
	}
	_, _, spearman, _ := statsMoments(xRanks, yRanks)
	block.emit("spearman", spearman, "ok")
	tau, err := statsKendall(ctx, xOrder, xRanks, yRanks, untiedX, untiedY)
	if err != nil {
		return err
	}
	block.emit("kendall", tau, "ok")
	return nil
}

// Compute the sample covariance as mantissa × 2^exponent. Normalizing
// each margin separately keeps correlation finite even if covariance is
// outside the float64 range. The reduction order always follows source rows.
func statsMoments(x, y []float64) (float64, int, float64, bool) {
	center := func(values []float64) (int, float64, float64) {
		var largest float64
		for _, v := range values {
			largest = max(largest, math.Abs(v))
		}
		_, exp := math.Frexp(largest)
		origin := math.Ldexp(values[0], -exp)
		var sum statsSum
		for _, v := range values {
			sum.add(math.Ldexp(v, -exp) - origin)
		}
		return exp, origin, sum.total() / float64(len(values))
	}
	xe, x0, dx := center(x)
	ye, y0, dy := center(y)
	var xx, xy, yy statsSum
	for i := range x {
		a := math.Ldexp(x[i], -xe) - x0 - dx
		b := math.Ldexp(y[i], -ye) - y0 - dy
		xx.add(a * a)
		yy.add(b * b)
		xy.add(a * b)
	}
	if xx.total() == 0 || yy.total() == 0 {
		return 0, 0, 0, true
	}
	r := xy.total() / (math.Sqrt(xx.total()) * math.Sqrt(yy.total()))
	return xy.total() / float64(len(x)-1), xe + ye, min(1, max(-1, r)), false
}

// Midranks match R rank(ties.method="average"). The number of unordered
// pairs distinct on this margin is also the tie correction for tau-b.
func statsRanks(v []float64) ([]int, []float64, int64) {
	order := make([]int, len(v))
	for i := range order {
		order[i] = i
	}
	slices.SortFunc(order, func(i, j int) int { return stdcmp.Compare(v[i], v[j]) })
	ranks := make([]float64, len(v))
	var untied int64
	for lo := 0; lo < len(v); {
		hi := lo + 1
		for hi < len(v) && v[order[hi]] == v[order[lo]] {
			hi++
		}
		for _, i := range order[lo:hi] {
			ranks[i] = float64(lo+1+hi) / 2
		}
		untied += int64(lo) * int64(hi-lo)
		lo = hi
	}
	return order, ranks, untied
}

// A Fenwick tree over Y ranks counts strictly smaller and greater observations
// from earlier X groups. Delayed updates exclude every tie on either axis.
// Truncating positive midranks preserves ordering between distinct tie blocks.
func statsKendall(ctx context.Context, order []int, xRanks, yRanks []float64, untiedX, untiedY int64) (float64, error) {
	tree := make([]int, len(order)+1)
	prefix := func(i int) int {
		n := 0
		for ; i > 0; i -= i & -i {
			n += tree[i]
		}
		return n
	}
	var score int64
	for lo := 0; lo < len(order); {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		hi := lo + 1
		for hi < len(order) && xRanks[order[hi]] == xRanks[order[lo]] {
			hi++
		}
		for _, i := range order[lo:hi] {
			r := int(yRanks[i])
			score += int64(prefix(r-1) - (lo - prefix(r)))
		}
		for _, i := range order[lo:hi] {
			for r := int(yRanks[i]); r < len(tree); r += r & -r {
				tree[r]++
			}
		}
		lo = hi
	}
	return float64(score) / math.Sqrt(float64(untiedX)*float64(untiedY)), nil
}
