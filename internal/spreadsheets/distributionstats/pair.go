package distributionstats

import (
	"cmp"
	"context"
	"math"
	"slices"
)

type Pair struct {
	X, Y string
	Population
	CovarianceSample, CovariancePopulation, Pearson, Spearman, Kendall Estimate
	ConstantX, ConstantY                                               bool
	UntiedX, UntiedY, Concordant, Discordant                           int64
}

func correlation(m moments) Estimate {
	return number(max(-1, min(1, m.xy/(math.Sqrt(m.xx)*math.Sqrt(m.yy)))))
}

func associate(ctx context.Context, x, y string, pop Population, data []observation) (Pair, error) {
	p := Pair{X: x, Y: y, Population: pop}
	if pop.Frequency < 2 {
		na := unavailable("insufficient")
		p.CovarianceSample, p.Pearson, p.Spearman, p.Kendall = na, na, na, na
		p.CovariancePopulation = na
		if pop.Frequency == 1 {
			p.CovariancePopulation = number(0)
		}
		return p, nil
	}
	n := float64(pop.Frequency)
	m := measure(data, n)
	p.CovarianceSample = scaled(m.xy/(n-1), m.ex+m.ey)
	p.CovariancePopulation = scaled(m.xy/n, m.ex+m.ey)
	p.ConstantX, p.ConstantY = m.xx == 0, m.yy == 0
	if err := ctx.Err(); err != nil {
		return Pair{}, err
	}
	if err := p.rank(ctx, data); err != nil {
		return Pair{}, err
	}
	if p.ConstantX || p.ConstantY {
		na := unavailable("constant")
		p.Pearson, p.Spearman, p.Kendall = na, na, na
		return p, nil
	}
	p.Pearson = correlation(m)
	p.Spearman = correlation(measure(data, n))
	p.Kendall = number(float64(p.Concordant-p.Discordant) / math.Sqrt(float64(p.UntiedX)*float64(p.UntiedY)))
	return p, nil
}

// rank replaces both coordinates with frequency midranks. The tree is
// indexed by distinct Y values, so its size is independent of replication.
func (p *Pair) rank(ctx context.Context, data []observation) error {
	slices.SortFunc(data, func(a, b observation) int { return cmp.Compare(a.y, b.y) })
	mid := []float64{0}
	var before int64
	for i := 0; i < len(data); {
		if err := ctx.Err(); err != nil {
			return err
		}
		j := i
		var mass int64
		for j < len(data) && data[j].y == data[i].y {
			mass += data[j].w
			j++
		}
		for k := i; k < j; k++ {
			data[k].y = float64(len(mid))
		}
		mid = append(mid, float64(before)+float64(mass+1)/2)
		p.UntiedY += before * mass
		before += mass
		i = j
	}
	sortX(data)
	tree := make([]int64, len(mid))
	prefix := func(i int) int64 {
		var s int64
		for ; i > 0; i -= i & -i {
			s += tree[i]
		}
		return s
	}
	before = 0
	for i := 0; i < len(data); {
		if err := ctx.Err(); err != nil {
			return err
		}
		j := i
		var mass int64
		// Delay inserts until the whole X tie block has queried the tree.
		for j < len(data) && data[j].x == data[i].x {
			v := data[j]
			r := int(v.y)
			p.Concordant += v.w * prefix(r-1)
			p.Discordant += v.w * (before - prefix(r))
			mass += v.w
			j++
		}
		for k := i; k < j; k++ {
			v := &data[k]
			r := int(v.y)
			for t := r; t < len(tree); t += t & -t {
				tree[t] += v.w
			}
			v.x = float64(before) + float64(mass+1)/2
			v.y = mid[r]
		}
		p.UntiedX += before * mass
		before += mass
		i = j
	}
	return nil
}
