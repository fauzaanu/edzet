package spreadsheets

import (
	"context"
	"fmt"
	"math"
	"slices"
)

func (o *DistributionOptions) Clone() *DistributionOptions {
	if o == nil {
		return nil
	}
	clone := *o
	clone.Edges = slices.Clone(o.Edges)
	if o.Underflow != nil {
		v := *o.Underflow
		clone.Underflow = &v
	}
	if o.Overflow != nil {
		v := *o.Overflow
		clone.Overflow = &v
	}
	return &clone
}

func (c Chart) validateDistribution() error {
	if c.Type != "histogram" && c.Type != "pareto" && c.Type != "box" {
		if c.Distribution != nil {
			return fmt.Errorf("distribution settings require histogram, Pareto or box charts")
		}
		return nil
	}
	_, fields, _, err := c.chartLayout()
	if err != nil {
		return err
	}
	if c.Type == "box" {
		if len(fields) > 32 {
			return fmt.Errorf("box charts support up to 32 fields")
		}
	} else if len(fields) != 1 {
		return fmt.Errorf("%s needs one numeric field", c.Type)
	}
	o := c.Distribution
	if o == nil {
		return nil
	}
	if c.Type == "box" {
		if o.Bins != 0 || o.Width != 0 || len(o.Edges) != 0 || o.Underflow != nil || o.Overflow != nil || o.Binning != "" {
			return fmt.Errorf("box charts cannot use histogram bins")
		}
		if o.Quartiles != "" && o.Quartiles != "inclusive" && o.Quartiles != "exclusive" {
			return fmt.Errorf("choose inclusive or exclusive box quartiles")
		}
		return nil
	}
	if o.Quartiles != "" || o.HideOutliers || o.ShowMean || o.MeanLine {
		return fmt.Errorf("quartile, outlier and mean settings require a box chart")
	}
	if o.Binning != "" && o.Binning != "width" && o.Binning != "frequency" {
		return fmt.Errorf("binning must be width or frequency")
	}
	if o.Width < 0 || math.IsNaN(o.Width) || math.IsInf(o.Width, 0) {
		return fmt.Errorf("histogram width must be positive and finite or zero for automatic")
	}
	if o.Bins < 0 || o.Bins > 100 || len(o.Edges) >= 100 {
		return fmt.Errorf("choose at most 100 bins or 99 cut points")
	}
	if len(o.Edges) > 0 && (o.Bins != 0 || o.Width != 0 || o.Underflow != nil || o.Overflow != nil || o.Binning == "frequency") {
		return fmt.Errorf("explicit cut points cannot combine with other bin rules")
	}
	if o.Width != 0 && (o.Bins != 0 || o.Binning == "frequency") {
		return fmt.Errorf("fixed width cannot combine with a bin count or frequency binning")
	}
	for i, v := range o.Edges {
		if math.IsNaN(v) || math.IsInf(v, 0) || i > 0 && v <= o.Edges[i-1] {
			return fmt.Errorf("histogram cut points must be finite and strictly increasing")
		}
	}
	for _, v := range []*float64{o.Underflow, o.Overflow} {
		if v != nil && (math.IsNaN(*v) || math.IsInf(*v, 0)) {
			return fmt.Errorf("histogram cutoffs must be finite")
		}
	}
	if o.Underflow != nil && o.Overflow != nil && *o.Underflow >= *o.Overflow {
		return fmt.Errorf("underflow must be smaller than overflow")
	}
	return nil
}

func (p *ChartPreview) prepareDistribution(ctx context.Context, c Chart) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := c.validateDistribution(); err != nil {
		return err
	}
	o := DistributionOptions{}
	if c.Distribution != nil {
		o = *c.Distribution
	}
	profile := &DistributionProfile{}
	work := &distributionData{}
	var warnings []string
	if c.Type == "box" {
		profile.Quartiles = o.Quartiles
		if profile.Quartiles == "" {
			profile.Quartiles = "inclusive"
		}
	} else {
		if len(p.columns) != 1 {
			return fmt.Errorf("histograms and Pareto charts require one numeric field")
		}
		profile.Binning = o.Binning
		if profile.Binning == "" {
			profile.Binning = "width"
		}
		if len(o.Edges) > 0 {
			profile.Binning = "edges"
		}
	}
	for _, col := range p.columns {
		points := make([]distributionPoint, 0, len(col.values))
		for i, v := range col.values {
			if i%256 == 0 && ctx.Err() != nil {
				return ctx.Err()
			}
			if col.gaps[i] != "" {
				continue
			}
			if math.IsNaN(v) || math.IsInf(v, 0) {
				return fmt.Errorf("distribution inputs must be finite")
			}
			points = append(points, distributionPoint{v, p.sourceCell(p.firstRow+i, col.col)})
		}
		if c.Type == "box" {
			box := DistributionBox{Column: p.fieldID(col.col), Count: len(points), Missing: len(col.values) - len(points)}
			refs := make([]Cell, len(points))
			for i, v := range points {
				refs[i] = v.cell
			}
			work.refs = append(work.refs, refs)
			outliers := box.summarize(points, profile.Quartiles)
			if box.Count == 0 {
				warnings = append(warnings, fmt.Sprintf("%s has no numeric values and no box.", box.Column))
			}
			if box.Count == 1 {
				warnings = append(warnings, fmt.Sprintf("%s contains one value. Its box collapses to that observation.", box.Column))
			}
			profile.Boxes = append(profile.Boxes, box)
			work.outliers = append(work.outliers, outliers)
		} else if len(points) > 0 {
			bins, refs, collapsed, err := distributionBins(ctx, points, o, c.Type == "pareto")
			if err != nil {
				return err
			}
			profile.Bins, work.refs = bins, refs
			if collapsed {
				warnings = append(warnings, "Tied values share a bin. Fewer distinct intervals are available.")
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	p.Distribution, p.distribution = profile, work
	p.Warnings = append(p.Warnings, warnings...)
	return nil
}

// DistributionRefs pages source-order observations for a rendered bin
// or box. References belong to SourceSheet when set.
func (p *ChartPreview) DistributionRefs(index, offset, limit int) ([]string, int, error) {
	if p == nil || p.distribution == nil || index < 0 || index >= len(p.distribution.refs) {
		return nil, 0, fmt.Errorf("preview the requested distribution first")
	}
	cells := p.distribution.refs[index]
	if offset < 0 || offset > len(cells) || limit < 1 || limit > 200 {
		return nil, 0, fmt.Errorf("choose a valid observation offset and 1 to 200 cells")
	}
	refs := make([]string, 0, min(limit, len(cells)-offset))
	for _, cell := range cells[offset:min(offset+limit, len(cells))] {
		refs = append(refs, cell.String())
	}
	return refs, len(cells), nil
}

func distributionMedian(points []distributionPoint) float64 {
	n := len(points)
	if n%2 != 0 {
		return points[n/2].value
	}
	a, b := points[n/2-1].value, points[n/2].value
	if math.IsInf(a+b, 0) {
		return a/2 + b/2
	}
	return (a + b) / 2
}

func (b *DistributionBox) summarize(points []distributionPoint, convention string) []distributionPoint {
	n := len(points)
	if n == 0 {
		return nil
	}
	slices.SortStableFunc(points, func(a, b distributionPoint) int {
		if a.value < b.value {
			return -1
		}
		if a.value > b.value {
			return 1
		}
		return 0
	})
	b.Min, b.Max = points[0].value, points[n-1].value
	b.Median = distributionMedian(points)
	half := n / 2
	if convention == "inclusive" || n == 1 {
		half = (n + 1) / 2
	}
	b.Q1, b.Q3 = distributionMedian(points[:half]), distributionMedian(points[n-half:])
	_, e := math.Frexp(max(math.Abs(b.Min), math.Abs(b.Max)))
	exp := max(e-1000, 0)
	var sum statsSum
	// Power-of-two scaling also prevents overflow in the IQR fences.
	lo, hi := math.Ldexp(b.Q1, -exp), math.Ldexp(b.Q3, -exp)
	width := (hi - lo) * 1.5
	b.Low, b.High = b.Max, b.Min
	var outliers []distributionPoint
	for _, pt := range points {
		x := math.Ldexp(pt.value, -exp)
		sum.add(x)
		if x < lo-width || x > hi+width {
			outliers = append(outliers, pt)
			continue
		}
		b.Low = min(b.Low, pt.value)
		b.High = max(b.High, pt.value)
	}
	b.Mean = math.Ldexp(sum.total()/float64(n), exp)
	b.Outliers = len(outliers)
	return outliers
}

// DistributionOutlierRefs returns only whisker exceptions for one box,
// ordered by numeric value and then by their source position.
func (p *ChartPreview) DistributionOutlierRefs(index, offset, limit int) ([]string, int, error) {
	if p == nil || p.distribution == nil || index < 0 || index >= len(p.distribution.outliers) {
		return nil, 0, fmt.Errorf("preview the requested box first")
	}
	points := p.distribution.outliers[index]
	if offset < 0 || offset > len(points) || limit < 1 || limit > 200 {
		return nil, 0, fmt.Errorf("choose a valid outlier offset and 1 to 200 cells")
	}
	refs := make([]string, 0, min(limit, len(points)-offset))
	for _, pt := range points[offset:min(offset+limit, len(points))] {
		refs = append(refs, pt.cell.String())
	}
	return refs, len(points), nil
}
