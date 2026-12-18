package spreadsheets

import (
	"fmt"
	"strconv"
	"strings"
)

// SheetInfo summarizes a sheet for listings.
type SheetInfo struct {
	Index      int    `json:"index"`
	Name       string `json:"name"`
	RTL        bool   `json:"rtl"`
	Rows       int    `json:"rows"`
	Cols       int    `json:"cols"`
	Cells      int    `json:"cells"`
	ChartCount int    `json:"chartCount,omitempty"`
	UsedRange  string `json:"usedRange"`
	Active     bool   `json:"active"`
}

// SheetInfos lists the sheets of a workbook with their used extent.
func (w *Workbook) SheetInfos() []SheetInfo {
	result := make([]SheetInfo, len(w.Sheets))
	for i, sheet := range w.Sheets {
		rows, cols := sheet.Bounds()
		used := ""
		if rows > 0 {
			used = Range{Cell{0, 0}, Cell{rows - 1, cols - 1}}.String()
		}
		result[i] = SheetInfo{Index: i, Name: sheet.Name, RTL: sheet.RTL, Rows: rows, Cols: cols, Cells: len(sheet.Cells),
			ChartCount: len(sheet.Charts), UsedRange: used, Active: i == w.Active}
	}
	return result
}

// NextSheetName suggests an unused "SheetN" name.
func (w *Workbook) NextSheetName() string {
	for n := len(w.Sheets) + 1; ; n++ {
		name := "Sheet" + strconv.Itoa(n)
		if sheet, _ := w.Sheet(name); sheet == nil {
			return name
		}
	}
}

// AddSheet inserts an empty sheet at position, or at the end when position
// is out of range.
func (w *Workbook) AddSheet(name string, rtl bool, position int) (*Sheet, error) {
	if name == "" {
		name = w.NextSheetName()
	}
	if err := w.ValidateSheetName(name, -1); err != nil {
		return nil, err
	}
	if len(w.Sheets) >= MaxSheets {
		return nil, fmt.Errorf("a workbook holds at most %d sheets", MaxSheets)
	}
	sheet := NewSheet(name, rtl)
	if position < 0 || position >= len(w.Sheets) {
		w.Sheets = append(w.Sheets, sheet)
		return sheet, nil
	}
	w.Sheets = append(w.Sheets[:position], append([]*Sheet{sheet}, w.Sheets[position:]...)...)
	if w.Active >= position {
		w.Active++
	}
	return sheet, nil
}

// RenameSheet renames a sheet and rewrites formula references to it in
// every sheet.
func (w *Workbook) RenameSheet(from, to string) error {
	sheet, index := w.Sheet(from)
	if sheet == nil {
		return fmt.Errorf("no sheet named %q", from)
	}
	if err := w.ValidateSheetName(to, index); err != nil {
		return err
	}
	old := sheet.Name
	for _, other := range w.Sheets {
		for i, c := range other.Charts {
			if strings.EqualFold(c.SourceSheet, old) {
				other.Charts[i].SourceSheet = to
			}
			if c.Graph != nil && strings.EqualFold(c.Graph.NodeSheet, old) {
				other.Charts[i].Graph.NodeSheet = to
			}
		}
		for di := range other.Dashboards {
			for pi := range other.Dashboards[di].Panels {
				if strings.EqualFold(other.Dashboards[di].Panels[pi].SourceSheet, old) {
					other.Dashboards[di].Panels[pi].SourceSheet = to
				}
			}
		}
		for ref, raw := range other.Cells {
			if IsFormula(raw) {
				other.Cells[ref] = RenameSheetInFormula(raw, old, to)
			}
		}
	}
	sheet.Name = to
	return nil
}

// DeleteSheet removes a sheet. The last sheet cannot be removed. Formulas
// that referred to it show #REF!.
func (w *Workbook) DeleteSheet(name string) error {
	sheet, index := w.Sheet(name)
	if sheet == nil {
		return fmt.Errorf("no sheet named %q", name)
	}
	if len(w.Sheets) == 1 {
		return fmt.Errorf("a workbook needs at least one sheet")
	}
	w.Sheets = append(w.Sheets[:index], w.Sheets[index+1:]...)
	for _, owner := range w.Sheets {
		for i, c := range owner.Charts {
			if strings.EqualFold(c.SourceSheet, sheet.Name) {
				owner.Charts[i].Range = "#REF!"
				owner.Charts[i].SourceSheet = ""
			}
			if c.Graph != nil && strings.EqualFold(c.Graph.NodeSheet, sheet.Name) {
				owner.Charts[i].Graph.NodeRange = "#REF!"
				owner.Charts[i].Graph.NodeSheet = ""
			}
		}
		for di := range owner.Dashboards {
			for pi := range owner.Dashboards[di].Panels {
				if strings.EqualFold(owner.Dashboards[di].Panels[pi].SourceSheet, sheet.Name) {
					owner.Dashboards[di].Panels[pi].Range = "#REF!"
					owner.Dashboards[di].Panels[pi].SourceSheet = ""
				}
			}
		}
	}
	if w.Active > index || w.Active >= len(w.Sheets) {
		w.Active = max(0, w.Active-1)
	}
	return nil
}
