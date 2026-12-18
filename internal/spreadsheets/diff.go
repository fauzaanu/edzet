package spreadsheets

import (
	"reflect"
	"slices"
	"strings"

	"edzet/internal/model"
)

const (
	DefaultPreviewMaxRows = 80
	DefaultPreviewMaxCols = 26
	DefaultDiffMaxCells   = 200
)

// BuildPreview returns a bounded preview of wb suitable for sending over Wails
// IPC without ever shipping raw multi-megabyte workbooks to the WebView.
func BuildPreview(wb *Workbook, maxRows, maxCols int) *model.WorkbookPreview {
	if wb == nil {
		return &model.WorkbookPreview{Sheets: []model.SheetPreviewItem{}}
	}
	if maxRows <= 0 {
		maxRows = DefaultPreviewMaxRows
	}
	if maxCols <= 0 {
		maxCols = DefaultPreviewMaxCols
	}
	eval := NewEvaluator(wb)
	sheets := make([]model.SheetPreviewItem, 0, len(wb.Sheets))
	for idx, sheet := range wb.Sheets {
		if sheet == nil {
			continue
		}
		rows, cols := sheet.Bounds()
		cappedRows := min(rows, maxRows)
		cappedCols := min(cols, maxCols)
		truncated := rows > maxRows || cols > maxCols

		previewRows := make([][]string, cappedRows)
		for r := 0; r < cappedRows; r++ {
			line := make([]string, cappedCols)
			for c := 0; c < cappedCols; c++ {
				cell := Cell{Row: r, Col: c}
				if raw := sheet.Cells[cell.String()]; raw != "" {
					line[c] = eval.Value(idx, cell).String()
				}
			}
			previewRows[r] = line
		}
		sheets = append(sheets, model.SheetPreviewItem{
			Name:        sheet.Name,
			RTL:         sheet.RTL,
			RowCount:    rows,
			ColCount:    cols,
			PreviewRows: previewRows,
			Truncated:   truncated,
		})
	}
	return &model.WorkbookPreview{
		SheetCount: len(sheets),
		Sheets:     sheets,
	}
}

// DiffWorkbooks compares two workbooks in Go and returns sheet additions,
// removals, renames, and bounded cell-level diffs per sheet.
func DiffWorkbooks(fromWB, toWB *Workbook, maxCellsPerSheet int) *model.SpreadsheetDiff {
	if maxCellsPerSheet <= 0 {
		maxCellsPerSheet = DefaultDiffMaxCells
	}
	if fromWB == nil {
		fromWB = &Workbook{}
	}
	if toWB == nil {
		toWB = &Workbook{}
	}

	diff := &model.SpreadsheetDiff{
		SheetsAdded:   []string{},
		SheetsRemoved: []string{},
		SheetsRenamed: []model.SheetRename{},
		Sheets:        []model.SheetDiffItem{},
	}

	fromByName := make(map[string]int, len(fromWB.Sheets))
	for i, s := range fromWB.Sheets {
		if s != nil {
			fromByName[strings.ToLower(s.Name)] = i
		}
	}

	matchedFrom := make(map[int]bool, len(fromWB.Sheets))
	matchedTo := make(map[int]int, len(toWB.Sheets)) // toIdx -> fromIdx
	for j, s := range toWB.Sheets {
		if s == nil {
			continue
		}
		if i, ok := fromByName[strings.ToLower(s.Name)]; ok && !matchedFrom[i] {
			matchedFrom[i] = true
			matchedTo[j] = i
		}
	}

	// Detect sheet renames among unmatched sheets.
	var unmatchedFrom, unmatchedTo []int
	for i, s := range fromWB.Sheets {
		if s != nil && !matchedFrom[i] {
			unmatchedFrom = append(unmatchedFrom, i)
		}
	}
	for j, s := range toWB.Sheets {
		if s != nil {
			if _, ok := matchedTo[j]; !ok {
				unmatchedTo = append(unmatchedTo, j)
			}
		}
	}

	renamedFrom := map[int]bool{}
	renamedTo := map[int]int{} // toIdx -> fromIdx
	for _, j := range unmatchedTo {
		toSheet := toWB.Sheets[j]
		bestIdx := -1
		bestScore := -1.0
		for _, i := range unmatchedFrom {
			if renamedFrom[i] {
				continue
			}
			fromSheet := fromWB.Sheets[i]
			score := sheetRenameSimilarity(fromSheet, toSheet, i == j, len(unmatchedFrom) == 1 && len(unmatchedTo) == 1)
			if score > bestScore {
				bestScore = score
				bestIdx = i
			}
		}
		if bestIdx >= 0 && bestScore >= 0.5 {
			renamedFrom[bestIdx] = true
			renamedTo[j] = bestIdx
			matchedFrom[bestIdx] = true
			matchedTo[j] = bestIdx
			diff.SheetsRenamed = append(diff.SheetsRenamed, model.SheetRename{
				From: fromWB.Sheets[bestIdx].Name,
				To:   toSheet.Name,
			})
		}
	}

	// Process sheets in toWB order.
	for j, toSheet := range toWB.Sheets {
		if toSheet == nil {
			continue
		}
		fromIdx, matched := matchedTo[j]
		if !matched {
			diff.SheetsAdded = append(diff.SheetsAdded, toSheet.Name)
			item := diffSheetCells(nil, toSheet, "added", "", maxCellsPerSheet)
			diff.TotalChangedCharts += item.ChangedCharts
			diff.TotalChangedCells += item.ChangedCells
			diff.Sheets = append(diff.Sheets, item)
			continue
		}
		fromSheet := fromWB.Sheets[fromIdx]
		_, wasRenamed := renamedTo[j]
		status := "unchanged"
		prevName := ""
		if wasRenamed {
			status = "renamed"
			prevName = fromSheet.Name
		}
		item := diffSheetCells(fromSheet, toSheet, status, prevName, maxCellsPerSheet)
		if !wasRenamed && (item.ChangedCells > 0 || item.ChangedCharts > 0) {
			item.Status = "modified"
		}
		diff.TotalChangedCharts += item.ChangedCharts
		diff.TotalChangedCells += item.ChangedCells
		diff.Sheets = append(diff.Sheets, item)
	}

	// Process removed sheets.
	for i, fromSheet := range fromWB.Sheets {
		if fromSheet == nil || matchedFrom[i] {
			continue
		}
		diff.SheetsRemoved = append(diff.SheetsRemoved, fromSheet.Name)
		item := diffSheetCells(fromSheet, nil, "removed", fromSheet.Name, maxCellsPerSheet)
		diff.TotalChangedCharts += item.ChangedCharts
		diff.TotalChangedCells += item.ChangedCells
		diff.Sheets = append(diff.Sheets, item)
	}

	return diff
}

func sheetRenameSimilarity(a, b *Sheet, sameIndex, onlyPair bool) float64 {
	if len(a.Cells) == 0 && len(b.Cells) == 0 {
		if sameIndex || onlyPair {
			return 0.75
		}
		return 0
	}
	if len(a.Cells) == 0 || len(b.Cells) == 0 {
		if sameIndex && onlyPair {
			return 0.5
		}
		return 0
	}
	shared := 0
	for ref, val := range a.Cells {
		if b.Cells[ref] == val {
			shared++
		}
	}
	denom := max(len(a.Cells), len(b.Cells))
	ratio := float64(shared) / float64(denom)
	if sameIndex && ratio >= 0.3 {
		ratio += 0.25
	}
	return ratio
}

func diffSheetCells(fromSheet, toSheet *Sheet, status, prevName string, maxCells int) model.SheetDiffItem {
	name := ""
	if toSheet != nil {
		name = toSheet.Name
	} else if fromSheet != nil {
		name = fromSheet.Name
	}
	var fromCells, toCells map[string]string
	if fromSheet != nil {
		fromCells = fromSheet.Cells
	}
	if toSheet != nil {
		toCells = toSheet.Cells
	}

	type refPos struct {
		ref  string
		cell Cell
	}
	seen := make(map[string]struct{}, len(fromCells)+len(toCells))
	refs := make([]refPos, 0, len(fromCells)+len(toCells))
	addRef := func(ref string) {
		if _, ok := seen[ref]; ok {
			return
		}
		seen[ref] = struct{}{}
		pos, _ := ParseCell(ref)
		refs = append(refs, refPos{ref: ref, cell: pos})
	}
	for ref := range fromCells {
		addRef(ref)
	}
	for ref := range toCells {
		addRef(ref)
	}
	slices.SortFunc(refs, func(a, b refPos) int {
		if a.cell.Row != b.cell.Row {
			if a.cell.Row < b.cell.Row {
				return -1
			}
			return 1
		}
		if a.cell.Col != b.cell.Col {
			if a.cell.Col < b.cell.Col {
				return -1
			}
			return 1
		}
		return strings.Compare(a.ref, b.ref)
	})

	item := model.SheetDiffItem{
		Name:         name,
		PreviousName: prevName,
		Status:       status,
		Cells:        []model.CellDiffItem{},
	}
	diffSheetCharts(&item, fromSheet, toSheet, maxCells)
	for _, r := range refs {
		before := fromCells[r.ref]
		after := toCells[r.ref]
		if before == after {
			continue
		}
		item.ChangedCells++
		if len(item.Cells) < maxCells {
			item.Cells = append(item.Cells, model.CellDiffItem{
				CellRef: r.ref,
				Before:  before,
				After:   after,
				Kind:    classifyCellDiff(before, after),
			})
		} else {
			item.Truncated = true
		}
	}
	return item
}

func classifyCellDiff(before, after string) string {
	if after == "" {
		return "cleared"
	}
	if IsFormula(after) || IsFormula(before) {
		return "formula"
	}
	return "value"
}

// Chart order is visible, so a move also changes the displaced cards.
func diffSheetCharts(item *model.SheetDiffItem, before, after *Sheet, limit int) {
	old := map[string]int{}
	if before != nil {
		for i, c := range before.Charts {
			old[c.ID] = i
		}
	}
	changed := func(id string) {
		item.ChangedCharts++
		if len(item.ChartIDs) < limit {
			item.ChartIDs = append(item.ChartIDs, id)
		} else {
			item.Truncated = true
		}
	}
	if after != nil {
		for i, c := range after.Charts {
			j, ok := old[c.ID]
			if !ok || i != j || !reflect.DeepEqual(before.Charts[j], c) {
				changed(c.ID)
			}
			delete(old, c.ID)
		}
	}
	if before != nil {
		for _, c := range before.Charts {
			if _, ok := old[c.ID]; ok {
				changed(c.ID)
			}
		}
	}
}
