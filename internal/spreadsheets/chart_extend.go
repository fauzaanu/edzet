package spreadsheets

import (
	"context"
	"fmt"
)

// The saved range is the minimum extent. Only appended observations count.
// A formula occupies a cell even when it currently evaluates to an empty
// string. Formatting and unselected columns never bridge a blank record.
func extendChartRange(ctx context.Context, sheet *Sheet, r Range, fields []int, rows bool) (Range, string, error) {
	limit := MaxRows
	if rows {
		limit = MaxColumns
	}
	for i := r.End.Row + 1; i < limit; i++ {
		if err := ctx.Err(); err != nil {
			return Range{}, "", err
		}
		present := false
		for _, col := range fields {
			cell := Cell{i, col}
			if rows {
				cell = Cell{col, i}
			}
			if sheet.Cells[cell.String()] != "" {
				present = true
				break
			}
		}
		if !present {
			break
		}
		r.End.Row = i
		if r.Rows() > MaxChartCells/len(fields) {
			return Range{}, "", fmt.Errorf("extended chart exceeds %d cells, disable automatic growth or shorten the table", MaxChartCells)
		}
	}
	if rows {
		return r, Range{Cell{r.Start.Col, r.Start.Row}, Cell{r.End.Col, r.End.Row}}.String(), nil
	}
	return r, chartSourceName(r, fields), nil
}
