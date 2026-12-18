package distributionstats

import (
	"context"
	"fmt"
)

type Count struct {
	Rows      int
	Frequency int64
}

type Cell struct {
	Row, Column string
	Count
	IDs []int
}

// Table stores observed cells only. Absent combinations have count zero.
type Table struct {
	Population
	RowTotals, ColumnTotals map[string]Count
	Cells                   []Cell
}

func tabulate(ctx context.Context, rows []Row, indices []int, weighted bool, remaining int) (*Table, error) {
	t := &Table{RowTotals: map[string]Count{}, ColumnTotals: map[string]Count{}}
	positions := map[[2]string]int{}
	for j, i := range indices {
		if j%512 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		r := rows[i]
		w := t.include(r, weighted, r.RowKey != nil && r.ColumnKey != nil)
		if w == 0 {
			continue
		}
		key := [2]string{*r.RowKey, *r.ColumnKey}
		pos, ok := positions[key]
		if !ok {
			if len(t.Cells) >= remaining {
				return nil, fmt.Errorf("reduce categories to 4096 observed cells across all groups")
			}
			pos = len(t.Cells)
			positions[key] = pos
			t.Cells = append(t.Cells, Cell{Row: key[0], Column: key[1]})
		}
		c := &t.Cells[pos]
		c.Rows++
		c.Frequency += w
		c.IDs = append(c.IDs, r.ID)
		row, col := t.RowTotals[c.Row], t.ColumnTotals[c.Column]
		row.Rows++
		row.Frequency += w
		col.Rows++
		col.Frequency += w
		t.RowTotals[c.Row], t.ColumnTotals[c.Column] = row, col
	}
	return t, nil
}
