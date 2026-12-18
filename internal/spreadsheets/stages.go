package spreadsheets

import (
	"fmt"
	"math"
	"strconv"
)

const MaxChartStages = 128

// Stage links a waterfall contribution or funnel level to its physical value
// cell. A gap has no numeric value. Category labels stay in the paged source.
type Stage struct {
	Ref   string   `json:"ref"`
	Kind  string   `json:"kind"`
	Value *float64 `json:"value,omitempty"`
	Base  float64  `json:"base"`
	End   float64  `json:"end"`
	Gap   string   `json:"gap,omitempty"`
}

func (p *ChartPreview) prepareStages(c Chart) error {
	if c.Type != "waterfall" && c.Type != "funnel" {
		return fmt.Errorf("expected a waterfall or funnel chart")
	}
	if c.Orientation == "rows" || len(p.columns) != 1 {
		return fmt.Errorf("%s needs one value column and an optional category column", c.Type)
	}
	if p.Rows > MaxChartStages {
		return fmt.Errorf("select at most %d stages, including gaps", MaxChartStages)
	}
	if len(c.Subtotals) > 0 && c.Type != "waterfall" {
		return fmt.Errorf("subtotals require a waterfall chart")
	}
	if len(c.Subtotals) > p.Rows {
		return fmt.Errorf("choose at most one subtotal per stage")
	}
	col := p.columns[0]
	subtotals := make(map[int]bool, len(c.Subtotals))
	for _, ref := range c.Subtotals {
		cell, err := ParseCell(ref)
		if err != nil || cell.String() != ref || cell.Col != col.col || cell.Row < p.firstRow || cell.Row >= p.firstRow+p.Rows {
			return fmt.Errorf("subtotal %q must name a value cell in the selected observations", ref)
		}
		if subtotals[cell.Row] {
			return fmt.Errorf("%s: duplicate waterfall subtotal", ref)
		}
		subtotals[cell.Row] = true
	}
	stages := make([]Stage, p.Rows)
	var total statsSum
	started := false
	for i, v := range col.values {
		cell := p.sourceCell(p.firstRow+i, col.col)
		stage := Stage{Ref: cell.String(), Base: total.total(), End: total.total()}
		if col.gaps[i] != "" {
			if subtotals[cell.Row] {
				return fmt.Errorf("%s: waterfall subtotal must be numeric", stage.Ref)
			}
			stage.Kind, stage.Gap = "gap", col.gaps[i]
			stages[i] = stage
			continue
		}
		if math.IsInf(v, 0) || math.IsNaN(v) {
			return fmt.Errorf("%s: stage value must be finite", stage.Ref)
		}
		stage.Value = &v
		switch {
		case c.Type == "funnel":
			if v < 0 {
				return fmt.Errorf("%s: funnel stages must be nonnegative", stage.Ref)
			}
			stage.Kind, stage.End = "stage", v
		case subtotals[cell.Row]:
			if !started {
				return fmt.Errorf("%s: waterfall needs a starting value before a subtotal", stage.Ref)
			}
			want := total.total()
			if math.Abs(v-want) > 1e-12*max(math.Abs(v), math.Abs(want)) {
				return fmt.Errorf("%s: subtotal %s does not match the running total %s", stage.Ref, stageNumber(v), stageNumber(want))
			}
			// Draw the running level from zero without adding the source cell.
			stage.Kind, stage.Base = "subtotal", 0
		default:
			total.add(v)
			stage.End = total.total()
			if math.IsInf(stage.End, 0) || math.IsNaN(stage.End) {
				return fmt.Errorf("%s: waterfall running total exceeds the numeric range", stage.Ref)
			}
			switch {
			case !started:
				stage.Kind = "start"
			case v > 0:
				stage.Kind = "gain"
			case v < 0:
				stage.Kind = "loss"
			default:
				stage.Kind = "zero"
			}
			started = true
		}
		stages[i] = stage
	}
	p.Stages = stages
	return nil
}

func stageNumber(v float64) string { return strconv.FormatFloat(v, 'g', -1, 64) }
