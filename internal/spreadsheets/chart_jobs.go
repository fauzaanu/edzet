package spreadsheets

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// Reserve framing space below the desktop bridge's 256 KiB page budget.
const MaxChartPageBytes = 248 << 10
const maxPageRows = 2048

// ChartPage uses a zero-based offset for paging and a one-based sheet row for
// drill-through. With orientation rows, FirstRow is the one-based source
// column and each field ID is the decimal source row. A nil NextOffset ends the range.
type ChartPage struct {
	Orientation string            `json:"orientation,omitempty"`
	Elapsed     []float64         `json:"elapsed,omitempty"`
	Sequence    int               `json:"sequence"`
	Offset      int               `json:"offset"`
	NextOffset  *int              `json:"nextOffset,omitempty"`
	FirstRow    int               `json:"firstRow"`
	Labels      []string          `json:"labels"`
	Columns     []ChartPageColumn `json:"columns"`
}

// Values always carry original observations, including on percent stacks.
// Missing marks use null in each vector. Gaps carries the exclusion reason.
type ChartPageColumn struct {
	Column     string     `json:"column"`
	Values     []*float64 `json:"values"`
	Gaps       []string   `json:"gaps"`
	XColumn    string     `json:"xColumn,omitempty"`
	X          []*float64 `json:"x,omitempty"`
	SizeColumn string     `json:"sizeColumn,omitempty"`
	Size       []*float64 `json:"size,omitempty"`
	Base       []*float64 `json:"base,omitempty"`
	End        []*float64 `json:"end,omitempty"`
}

// CacheBytes is an admission estimate for a retained preview, independent of
// its source workbook. Charge shared XY vectors again and allow aggregate
// metadata overhead per field. String lengths are in bytes, not runes.
func (p *ChartPreview) CacheBytes() int64 {
	n := int64(8192 + len(p.elapsed)*8 + len(p.Fields)*2048 + len(p.labels)*16)
	for _, s := range p.labels {
		n += int64(len(s))
	}
	for _, c := range p.columns {
		n += int64(len(c.name) + len(c.values)*8 + len(c.gaps)*16)
	}
	n += int64(len(p.categoryGaps) * 16)
	n += int64(len(p.Stages) * 160)
	n += p.graph.cacheBytes()
	n += p.hierarchy.cacheBytes()
	n += p.geoMap.cacheBytes()
	if p.distribution != nil {
		for _, refs := range p.distribution.refs {
			n += int64(256 + cap(refs)*16)
		}
		for _, pts := range p.distribution.outliers {
			n += int64(256 + cap(pts)*24)
		}
	}
	if p.xy != nil {
		for _, layer := range p.xy.layers {
			n += int64(8 * (len(layer.x) + len(layer.size)))
		}
	}
	if p.plot != nil {
		for _, c := range p.plot.columns {
			n += int64(8 * (len(c.base) + len(c.end)))
		}
	}
	return n
}

// Page returns an independent copy. Keeping a small page cannot pin the
// workbook's body or an entire series after a handle is released.
func (p *ChartPreview) Page(ctx context.Context, sequence, offset, limit int) (ChartPage, error) {
	if err := ctx.Err(); err != nil {
		return ChartPage{}, err
	}
	if sequence < 0 || offset < 0 || offset > p.Rows || limit < 1 || len(p.columns) == 0 {
		return ChartPage{}, fmt.Errorf("expected a nonnegative sequence, a valid chart row offset and a positive page size")
	}
	// Bound scratch space even for many columns and large, escaped labels.
	end := offset + min(limit, maxPageRows, 8192/len(p.columns), p.Rows-offset)
	remaining := MaxChartPageBytes
	for i := offset; i < end; i++ {
		label := p.labels[i]
		if len(label) > remaining {
			end = i
			break
		}
		remaining -= len(label)
	}
	for {
		if end == offset && offset < p.Rows {
			if p.Orientation == "rows" {
				return ChartPage{}, fmt.Errorf("column %s exceeds the chart page limit, shorten its label", p.observationID(p.firstRow+offset))
			}
			return ChartPage{}, fmt.Errorf("row %d exceeds the chart page limit, shorten its label", p.firstRow+offset+1)
		}
		if err := ctx.Err(); err != nil {
			return ChartPage{}, err
		}
		page := ChartPage{Orientation: p.Orientation, Sequence: sequence, Offset: offset, FirstRow: p.firstRow + offset + 1, Labels: make([]string, end-offset), Columns: make([]ChartPageColumn, len(p.columns))}
		if p.elapsed != nil {
			page.Elapsed = slices.Clone(p.elapsed[offset:end])
		}
		if end < p.Rows {
			next := end
			page.NextOffset = &next
		}
		// One page-local string buffer avoids retaining the input and allocating
		// a separate backing string for every category.
		var labels strings.Builder
		labels.Grow(MaxChartPageBytes - remaining)
		for i := range page.Labels {
			start := labels.Len()
			labels.WriteString(p.labels[offset+i])
			page.Labels[i] = labels.String()[start:]
		}
		for i, c := range p.columns {
			if err := ctx.Err(); err != nil {
				return ChartPage{}, err
			}
			gaps := slices.Clone(c.gaps[offset:end])
			vector := func(series []float64) []*float64 {
				values := slices.Clone(series[offset:end])
				out := make([]*float64, len(values))
				for j := range values {
					if gaps[j] == "" {
						out[j] = &values[j]
					}
				}
				return out
			}
			col := ChartPageColumn{Column: p.fieldID(c.col), Values: vector(c.values), Gaps: gaps}
			if p.xy != nil {
				layer := p.xy.layers[i]
				col.XColumn, col.X = layer.style.XColumn, vector(layer.x)
				if layer.size != nil {
					col.SizeColumn, col.Size = layer.style.SizeColumn, vector(layer.size)
				}
			}
			if p.plot != nil {
				plot := p.plot.columns[i]
				col.Base, col.End = vector(plot.base), vector(plot.end)
			}
			page.Columns[i] = col
		}
		raw, err := json.Marshal(page)
		if err != nil {
			return ChartPage{}, err
		}
		if err := ctx.Err(); err != nil {
			return ChartPage{}, err
		}
		if len(raw) <= MaxChartPageBytes {
			return page, nil
		}
		end = offset + (end-offset)/2
	}
}
