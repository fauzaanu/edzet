package spreadsheets

import (
	"context"
	"slices"

	"edzet/internal/spreadsheets/distributionstats"
)

func statsCategory(v Value) *string {
	if v.Kind == KindEmpty || v.Kind == KindError || v.Kind == KindNumber && !statsNumber(v) {
		return nil
	}
	key := analysisLabel(v)
	return &key
}

func statsTable(ctx context.Context, out *[]AnalysisRow, fields, labels []string, t *distributionstats.Table, rows []distributionstats.Row, firstRow int) error {
	if len(*out)+len(t.Cells)+len(t.RowTotals)+len(t.ColumnTotals)+1 > statsMaxRows {
		return statsLimitError()
	}
	emit := func(metric, row, col string, frequency int64, ids []int) {
		r := AnalysisRow{Group: labels, Field: fields[0], Other: fields[1], Count: len(ids), Frequency: frequency, Missing: len(t.Missing), sourceRows: ids}
		if row != "" {
			r.Group = append(slices.Clip(labels), row)
		}
		if col != "" {
			r.Column = []string{col}
		}
		statsBlock{r, out}.emit(metric, float64(frequency), "ok")
	}
	for _, c := range t.Cells {
		emit("frequency", c.Row, c.Column, c.Frequency, c.IDs)
	}
	// Cells can interleave in the source. Revisit included IDs once so
	// each margin drills in worksheet order regardless of cell order.
	rowIDs, colIDs := map[string][]int{}, map[string][]int{}
	for i, id := range t.Included {
		if i%256 == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		r := rows[id-firstRow]
		rowIDs[*r.RowKey] = append(rowIDs[*r.RowKey], id)
		colIDs[*r.ColumnKey] = append(colIDs[*r.ColumnKey], id)
	}
	for _, c := range t.Cells {
		if ids, ok := rowIDs[c.Row]; ok {
			emit("rowTotal", c.Row, "", t.RowTotals[c.Row].Frequency, ids)
			delete(rowIDs, c.Row)
		}
	}
	for _, c := range t.Cells {
		if ids, ok := colIDs[c.Column]; ok {
			emit("columnTotal", "", c.Column, t.ColumnTotals[c.Column].Frequency, ids)
			delete(colIDs, c.Column)
		}
	}
	emit("grandTotal", "", "", t.Frequency, t.Included)
	return nil
}
