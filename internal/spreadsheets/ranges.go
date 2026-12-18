package spreadsheets

import (
	"fmt"
	"strings"
)

// Range reads and writes for AI tools and the desktop. Caps keep one call
// small enough for a model's context.
const (
	DefaultReadCells = 2000
	MaxReadCells     = 10000
	MaxReadRows      = 1000
	MaxWriteCells    = 5000
)

// RangeCell is one cell of a range read.
type RangeCell struct {
	Ref     string `json:"ref"`
	Value   any    `json:"value"`
	Display string `json:"display"`
	Formula string `json:"formula,omitempty"`
}

// RangeRead is a rectangle of cells: values evaluated, formulas raw. Rows
// holds the evaluated display text row by row; Cells lists each non-empty
// cell with its value and formula.
type RangeRead struct {
	Sheet     string      `json:"sheet"`
	Range     string      `json:"range"`
	Rows      [][]string  `json:"rows"`
	Cells     []RangeCell `json:"cells"`
	Truncated bool        `json:"truncated"`
	UsedRange string      `json:"usedRange"`
}

// ResolveRange parses an optional "Sheet!A1:B2" reference against a workbook.
// An empty reference is the used range of the active sheet.
func ResolveRange(wb *Workbook, sheetName, ref string) (int, Range, error) {
	inline, rest, err := SplitSheetRef(ref)
	if err != nil {
		return -1, Range{}, err
	}
	if inline != "" {
		if sheetName != "" && !strings.EqualFold(sheetName, inline) {
			return -1, Range{}, fmt.Errorf("the range names sheet %q but sheet %q was given", inline, sheetName)
		}
		sheetName = inline
	}
	_, index, err := wb.SheetOrActive(sheetName)
	if err != nil {
		return -1, Range{}, err
	}
	rows, cols := wb.Sheets[index].Bounds()
	if strings.TrimSpace(rest) == "" {
		return index, Range{Cell{0, 0}, Cell{max(rows, 1) - 1, max(cols, 1) - 1}}, nil
	}
	r, err := ParseRange(rest)
	if err != nil {
		return -1, Range{}, err
	}
	// Whole rows and columns stop at the used extent.
	if r.End.Row == MaxRows-1 {
		r.End.Row = max(r.Start.Row, rows-1)
	}
	if r.End.Col == MaxColumns-1 {
		r.End.Col = max(r.Start.Col, cols-1)
	}
	return index, r, nil
}

// ReadRange returns at most maxCells cells and MaxReadRows rows of a range,
// cutting rows from the end and marking the result truncated.
func ReadRange(wb *Workbook, sheetName, ref string, maxCells int) (RangeRead, error) {
	index, r, err := ResolveRange(wb, sheetName, ref)
	if err != nil {
		return RangeRead{}, err
	}
	if maxCells <= 0 {
		maxCells = DefaultReadCells
	}
	maxCells = min(maxCells, MaxReadCells)
	sheet := wb.Sheets[index]
	rows, cols := sheet.Bounds()
	result := RangeRead{Sheet: sheet.Name, UsedRange: Range{Cell{0, 0}, Cell{max(rows, 1) - 1, max(cols, 1) - 1}}.String()}
	if r.Cols() > maxCells {
		r.End.Col = r.Start.Col + maxCells - 1
		result.Truncated = true
	}
	allowed := min(MaxReadRows, max(1, maxCells/r.Cols()))
	if r.Rows() > allowed {
		r.End.Row = r.Start.Row + allowed - 1
		result.Truncated = true
	}
	result.Range = r.String()
	e := NewEvaluator(wb)
	idx := e.index(index)
	result.Rows = make([][]string, r.Rows())
	for i := range result.Rows {
		result.Rows[i] = make([]string, r.Cols())
	}
	for _, cell := range idx.rowSlice(r.Start.Row, r.End.Row) {
		if cell.Col < r.Start.Col || cell.Col > r.End.Col {
			continue
		}
		raw := idx.raw[packCellPos(cell)]
		if raw == "" {
			continue
		}
		value := e.Value(index, cell)
		display := value.String()
		result.Rows[cell.Row-r.Start.Row][cell.Col-r.Start.Col] = display
		item := RangeCell{Ref: cell.String(), Value: value.JSON(), Display: display}
		if IsFormula(raw) {
			item.Formula = raw
		}
		result.Cells = append(result.Cells, item)
	}
	if result.Cells == nil {
		result.Cells = []RangeCell{}
	}
	return result, nil
}

// CellChange is one cell a write changed, with its raw input before and after.
type CellChange struct {
	Ref    string `json:"ref"`
	Before string `json:"before"`
	After  string `json:"after"`
}

// WriteRange writes rows of raw input starting at the top-left cell of ref.
// An empty string clears a cell. It returns the cells that changed.
func WriteRange(wb *Workbook, sheetName, ref string, values [][]string) (int, []CellChange, error) {
	index, r, err := ResolveRange(wb, sheetName, ref)
	if err != nil {
		return -1, nil, err
	}
	count := 0
	for _, row := range values {
		count += len(row)
	}
	if count == 0 {
		return index, nil, fmt.Errorf("provide at least one value")
	}
	if count > MaxWriteCells {
		return index, nil, fmt.Errorf("a write changes at most %d cells", MaxWriteCells)
	}
	if r.Start.Row+len(values) > MaxRows {
		return index, nil, fmt.Errorf("the values run past the last row")
	}
	sheet := wb.Sheets[index]
	var changes []CellChange
	for i, row := range values {
		if r.Start.Col+len(row) > MaxColumns {
			return index, nil, fmt.Errorf("the values run past the last column")
		}
		for j, value := range row {
			if len([]rune(value)) > MaxCellText {
				return index, nil, fmt.Errorf("a cell holds at most %d characters", MaxCellText)
			}
			if IsFormula(value) {
				if _, err := ParseFormula(value[1:]); err != nil {
					return index, nil, fmt.Errorf("%s: invalid formula: %v", Cell{r.Start.Row + i, r.Start.Col + j}, err)
				}
			}
			key := Cell{r.Start.Row + i, r.Start.Col + j}.String()
			before := sheet.Cells[key]
			if before == value {
				continue
			}
			if value == "" {
				delete(sheet.Cells, key)
			} else {
				sheet.Cells[key] = value
			}
			changes = append(changes, CellChange{Ref: key, Before: before, After: value})
		}
	}
	return index, changes, nil
}
