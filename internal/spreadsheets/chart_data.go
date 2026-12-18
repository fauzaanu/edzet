package spreadsheets

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"hash"
	"math"
	"strconv"
	"strings"
)

// Bound rectangular work before allocating. Never shorten an explicit range to
// the used extent, including one ending at the last legal row or column.
const (
	MaxChartCells       = 100000
	MaxChartSeries      = 256
	maxChartDiagnostics = 16
)

// ChartPreview is a bounded profile for tools. Its unexported drawing inputs
// stay local to this revision and are never serialized with the workbook.
type ChartPreview struct {
	Hierarchy      *HierarchySummary `json:"hierarchy,omitempty"`
	hierarchy      *hierarchySceneData
	Map            *MapSummary    `json:"map,omitempty"`
	geoMap         *mapSceneData
	Graph          *GraphSummary  `json:"graph,omitempty"`
	graph          *graphSceneData
	Market         *MarketProfile `json:"market,omitempty"`
	categoryColumn int
	categoryGaps   []string
	Stages         []Stage              `json:"stages,omitempty"`
	Distribution   *DistributionProfile `json:"distribution,omitempty"`
	distribution   *distributionData
	SeedRange      string              `json:"seedRange,omitempty"`
	Orientation    string              `json:"orientation,omitempty"`
	SourceSheet    string              `json:"sourceSheet,omitempty"`
	Scale          *ResolvedChartScale `json:"scale,omitempty"`
	Axes           *ChartAxes          `json:"axes,omitempty"`
	Range          string              `json:"range"`
	Fingerprint    string              `json:"fingerprint"`
	Summary        string              `json:"summary"`
	Rows           int                 `json:"rows"`
	Series         int                 `json:"series"`
	Header         bool                `json:"header"`
	Cells          int                 `json:"cells"`
	Included       int                 `json:"included"`
	Excluded       map[string]int      `json:"excluded"`
	Min            *float64            `json:"min,omitempty"`
	Max            *float64            `json:"max,omitempty"`
	Denominator    *float64            `json:"denominator,omitempty"`
	Fields         []ChartField        `json:"fields"`
	Diagnostics    []ChartDiagnostic   `json:"diagnostics,omitempty"`
	Warnings       []string            `json:"warnings,omitempty"`

	xy       *xyPlot
	plot     *stackPlot
	labels   []string
	columns  []chartColumn
	firstRow int
	kind     string
	stacking string
	elapsed  []float64
	headers  string
}

type ChartField struct {
	Column   string         `json:"column"`
	Role     string         `json:"role"`
	Distinct int            `json:"distinct"`
	Types    map[string]int `json:"types"`
}

type ChartDiagnostic struct {
	Ref    string `json:"ref"`
	Reason string `json:"reason"`
	Error  string `json:"error,omitempty"`
}

type chartColumn struct {
	name   string
	col    int
	values []float64
	gaps   []string
}

// Include both the formula and its resolved value so changes in precedents
// outside the selected range also invalidate previews. Prefix strings by byte
// length to distinguish arbitrary cell text from the next cell.
func chartHashText(h hash.Hash, s string) {
	var size [8]byte
	binary.LittleEndian.PutUint64(size[:], uint64(len(s)))
	h.Write(size[:])
	if s != "" {
		h.Write([]byte(s))
	}
}

func chartValueType(raw string, v Value) string {
	switch v.Kind {
	case KindNumber:
		return "number"
	case KindEmpty:
		return "blank"
	case KindBool:
		return "boolean"
	case KindError:
		return "error"
	default:
		if v.Text == "" && IsFormula(raw) {
			return "formulaEmpty"
		}
		return "text"
	}
}

func (p *ChartPreview) include(value float64) {
	if p.Included == 0 {
		p.Min, p.Max = new(float64), new(float64)
		*p.Min, *p.Max = value, value
	}
	*p.Min = min(*p.Min, value)
	*p.Max = max(*p.Max, value)
	p.Included++
}

// PreviewChart uses one evaluator per snapshot for all formula dependencies.
// Avoid building a second map of every literal and blank in a sparse range.
func PreviewChart(wb *Workbook, sheet *Sheet, chart Chart) (*ChartPreview, error) {
	return PreviewChartContext(context.Background(), wb, sheet, chart)
}

// PreviewChartContext allows desktop jobs to cancel between extraction chunks.
// Only a complete profile is returned.
func PreviewChartContext(ctx context.Context, wb *Workbook, sheet *Sheet, chart Chart) (*ChartPreview, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := ValidateChart(chart); err != nil {
		return nil, err
	}
	if wb == nil || sheet == nil {
		return nil, fmt.Errorf("chart needs a workbook and sheet")
	}
	actual, index := wb.Sheet(sheet.Name)
	if actual != sheet {
		return nil, fmt.Errorf("chart sheet does not belong to this workbook")
	}
	if chart.SourceSheet != "" {
		sheet, index = wb.Sheet(chart.SourceSheet)
		if sheet == nil {
			return nil, fmt.Errorf("chart.sourceSheet: no sheet named %q, reconnect this chart", chart.SourceSheet)
		}
	}
	r, columns, ref, err := chart.chartLayout()
	if err != nil {
		return nil, err
	}
	n := max(1, len(columns)-1)
	if DistributionChart(chart.Type) {
		n = len(columns)
	}
	if n > MaxChartSeries || r.Rows() > MaxChartCells/len(columns) {
		return nil, fmt.Errorf("chart.range: select a smaller rectangle with at most %d cells and %d value series", MaxChartCells, MaxChartSeries)
	}
	var seed string
	if chart.Extend {
		seed = ref
		r, ref, err = extendChartRange(ctx, sheet, r, columns, chart.Orientation == "rows")
		if err != nil {
			return nil, err
		}
	}
	if GraphChart(chart.Type) {
		return previewGraphChart(ctx, wb, sheet, index, chart, r, columns, ref, seed)
	}
	if HierarchyChart(chart.Type) {
		return previewHierarchyChart(ctx, wb, sheet, index, chart, r, columns, ref, seed)
	}
	if MapChart(chart.Type) {
		return previewMapChart(ctx, wb, sheet, index, chart, r, columns, ref, seed)
	}
	p := &ChartPreview{SeedRange: seed, Range: ref, Series: n, Cells: r.Rows() * len(columns),
		kind: chart.Type, stacking: chart.Stacking, headers: chart.Headers, Excluded: map[string]int{}}
	if chart.Orientation == "rows" {
		p.Orientation = "rows"
	}
	eval := NewEvaluator(wb)
	read := func(cell Cell) (string, Value) {
		raw := sheet.Cells[cell.String()]
		if IsFormula(raw) {
			return raw, eval.Value(index, cell)
		}
		return raw, ParseInput(raw)
	}
	startAt := len(columns) - n
	if xyChart(chart.Type) {
		startAt = 0
	}
	first := r.Start.Row
	header := chart.Headers == "first"
	if (chart.Headers == "" || chart.Headers == "auto") && r.Rows() > 1 {
		header = true
		for _, col := range columns[startAt:] {
			_, v := read(p.sourceCell(first, col))
			if v.Kind != KindText || strings.TrimSpace(v.Text) == "" {
				header = false
				break
			}
		}
	}
	if header {
		first++
	}
	p.Header, p.firstRow, p.Rows = header, first, r.End.Row-first+1
	if chart.SourceSheet != "" {
		p.SourceSheet = sheet.Name
	}
	p.labels = make([]string, p.Rows)
	if chart.Type == "stock" {
		p.categoryColumn = columns[0]
		p.categoryGaps = make([]string, p.Rows)
	}
	if chart.Spacing == "elapsed" {
		p.elapsed = make([]float64, p.Rows)
	}
	if len(columns) == 1 || DistributionChart(chart.Type) {
		for i := range p.labels {
			p.labels[i] = strconv.Itoa(i + 1)
		}
	}
	if chart.Type == "pie" || chart.Type == "doughnut" {
		p.Denominator = new(float64)
	}
	h := sha256.New()
	chartHashText(h, sheet.Name)
	chartHashText(h, p.Range)
	if p.Orientation == "rows" {
		chartHashText(h, "rows")
	}
	var correction float64
	for position, col := range columns {
		field := ChartField{Column: p.fieldID(col), Role: "value", Types: map[string]int{}}
		switch {
		case position < startAt:
			field.Role = "category"
		case (chart.Type == "pie" || chart.Type == "doughnut") && position > startAt:
			field.Role = "unused"
		}
		var series chartColumn
		if field.Role == "value" {
			series = chartColumn{col: col, name: fmt.Sprintf("Series %d", position-startAt+1), values: make([]float64, p.Rows), gaps: make([]string, p.Rows)}
		}
		distinct := make(map[Value]struct{})
		for row := r.Start.Row; row <= r.End.Row; row++ {
			if (row-r.Start.Row)%256 == 0 {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
			}
			cell := p.sourceCell(row, col)
			raw, v := read(cell)
			chartHashText(h, raw)
			if IsFormula(raw) {
				h.Write([]byte{byte(v.Kind)})
				if v.Kind == KindNumber {
					var b [8]byte
					binary.LittleEndian.PutUint64(b[:], math.Float64bits(v.Num))
					h.Write(b[:])
				} else {
					chartHashText(h, v.String())
				}
			}
			if row < first {
				if field.Role == "value" && strings.TrimSpace(v.String()) != "" {
					series.name = v.String()
				}
				continue
			}
			kind := chartValueType(raw, v)
			field.Types[kind]++
			if kind != "error" && kind != "blank" && kind != "formulaEmpty" {
				distinct[v] = struct{}{}
			}
			i := row - first
			if field.Role == "category" {
				p.labels[i] = v.String()
				if chart.Type == "stock" && (kind == "blank" || kind == "formulaEmpty" || kind == "error") {
					p.categoryGaps[i] = kind
				}
				if p.elapsed != nil {
					if kind != "number" || !(v.Num >= 61 && v.Num < 2958466) {
						return nil, fmt.Errorf("%s: elapsed spacing requires a date from 1900-03-01 through 9999-12-31", cell)
					}
					if i > 0 && v.Num < p.elapsed[i-1] {
						return nil, fmt.Errorf("%s: elapsed dates must be in ascending order, ties are allowed", cell)
					}
					p.elapsed[i] = v.Num
					p.labels[i] = SerialDate(v.Num)
					if math.Trunc(v.Num) != v.Num {
						p.labels[i] += " (" + v.String() + ")"
					}
				}
				continue
			}
			if field.Role == "unused" {
				kind = "unusedSeries"
			}
			if kind != "number" {
				p.Excluded[kind]++
				if field.Role == "value" {
					series.gaps[i] = kind
				}
				if len(p.Diagnostics) < maxChartDiagnostics {
					d := ChartDiagnostic{Ref: cell.String(), Reason: kind}
					if kind == "error" {
						d.Error = v.Text
					}
					p.Diagnostics = append(p.Diagnostics, d)
				}
				continue
			}
			if math.IsNaN(v.Num) || math.IsInf(v.Num, 0) {
				return nil, fmt.Errorf("%s: expected a finite chart value", cell)
			}
			if p.Denominator != nil {
				if v.Num < 0 {
					return nil, fmt.Errorf("%s: pie weights must be non-negative", cell)
				}
				// Compensated sum keeps small weights when one category dominates.
				y := v.Num - correction
				sum := *p.Denominator + y
				if math.IsInf(sum, 0) {
					return nil, fmt.Errorf("%s: pie total is too large, rescale the weights", cell)
				}
				correction = (sum - *p.Denominator) - y
				*p.Denominator = sum
			}
			series.values[i] = v.Num
			p.include(v.Num)
		}
		field.Distinct = len(distinct)
		p.Fields = append(p.Fields, field)
		if field.Role == "value" {
			p.columns = append(p.columns, series)
		}
	}
	p.Fingerprint = hex.EncodeToString(h.Sum(nil))
	if chart.Type == "stock" {
		if err := p.prepareMarket(chart); err != nil {
			return nil, err
		}
	}
	if chart.Type == "radar" {
		if err := p.prepareRadar(chart); err != nil {
			return nil, err
		}
	}
	if StageChart(chart.Type) {
		if err := p.prepareStages(chart); err != nil {
			return nil, err
		}
	}
	if DistributionChart(chart.Type) && p.Included > 0 {
		if err := p.prepareDistribution(ctx, chart); err != nil {
			return nil, err
		}
	}
	if xyChart(chart.Type) {
		if err := p.prepareXY(chart, r); err != nil {
			return nil, err
		}
	}
	rowUnit, valueUnit := "rows", "values"
	if p.Rows == 1 {
		rowUnit = "row"
	}
	if p.Orientation == "rows" {
		rowUnit = "columns"
		if p.Rows == 1 {
			rowUnit = "column"
		}
	}
	if p.Rows*p.Series == 1 {
		valueUnit = "value"
	}
	scope := p.Range
	if len(scope) > 32 {
		scope = fmt.Sprintf("%d selected columns", len(columns))
	}
	p.Summary = fmt.Sprintf("%s · %d %s · %d of %d %s included", scope, p.Rows, rowUnit, p.Included, p.Rows*p.Series, valueUnit)
	if xyChart(chart.Type) {
		p.Summary = fmt.Sprintf("%s · %d rows · %d of %d points included", p.Range, p.Rows, p.Included, p.Rows*p.Series)
	}
	if p.Market != nil {
		p.Summary = fmt.Sprintf("%s · %d of %d complete observations", scope, p.Market.Count, p.Rows)
	}
	if p.Header && p.Orientation == "rows" {
		p.Summary += " · first column is a header"
	} else if p.Header {
		p.Summary += " · first row is a header"
	}
	if p.Included == 0 {
		p.Warnings = append(p.Warnings, "No numeric values to display.")
	}
	if p.Rows*p.Series-p.Included > len(p.Diagnostics) {
		p.Warnings = append(p.Warnings, fmt.Sprintf("First %d exclusions shown. Counts cover the full range.", maxChartDiagnostics))
	}
	if p.Denominator != nil {
		p.Summary += " · total " + strconv.FormatFloat(*p.Denominator, 'g', -1, 64)
		if n > 1 {
			p.Warnings = append(p.Warnings, "Pie uses only the first value series.")
		}
		if *p.Denominator == 0 {
			p.Warnings = append(p.Warnings, "Pie total is zero. No slices to display.")
		}
	}
	if n := len(chart.Points) - len(chart.PointColors(p)); n > 0 {
		p.Warnings = append(p.Warnings, fmt.Sprintf("%d point colors suspended because category labels are missing or duplicated.", n))
	}
	if chart.Scale != nil && p.Included > 0 {
		p.Scale, err = chart.Scale.Resolve(chart.Type, chart.Stacking, p)
		if err != nil {
			return nil, err
		}
		if p.Scale.Min > 0 || p.Scale.Max < 0 {
			p.Warnings = append(p.Warnings, "The value axis excludes zero. Compare changes using the axis labels.")
		}
	}
	if chart.Type != "combo" && (chart.Stacking == "stacked" || chart.Stacking == "percent" || chart.Type == "horizontal" || chart.Type == "area" || chart.Type == "step") {
		if err := p.prepareStacks(chart.Stacking); err != nil {
			return nil, err
		}
	}
	if chart.Type == "combo" {
		if err := p.prepareCombo(chart); err != nil {
			return nil, err
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return p, nil
}

// ProfileOnly drops per-row rendering inputs before retaining profiles across
// a batch. The returned summary shares read-only aggregate slices and maps.
func (p *ChartPreview) ProfileOnly() *ChartPreview {
	if p == nil {
		return nil
	}
	out := *p
	out.hierarchy = nil
	out.geoMap = nil
	out.graph = nil
	out.distribution = nil
	out.xy = nil
	out.plot = nil
	out.labels = nil
	out.categoryGaps = nil
	out.elapsed = nil
	out.columns = nil
	return &out
}
