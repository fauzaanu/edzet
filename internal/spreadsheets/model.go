// Package spreadsheets holds Edzet's workbook model: the portable plain-text
// storage format, A1 references, the formula engine, CSV/TSV and XLSX import
// and export, and range reads and writes. It has no storage or transport
// dependencies; internal/app stores workbooks as spreadsheet documents.
package spreadsheets

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// Limits keep a workbook within what the desktop grid and the AI tools can
// handle. Columns run to XFD and rows to 1048576, matching XLSX.
const (
	MaxColumns   = 16384
	MaxRows      = 1048576
	MaxSheets    = 200
	MaxSheetName = 100
	MaxCellText  = 32767
)

// Workbook is a spreadsheet document: ordered sheets plus workbook settings.
type Workbook struct {
	Active      int                     `json:"active"`
	Date1904    bool                    `json:"date1904,omitempty"`
	ScriptCache map[string]ScriptResult `json:"scriptCache,omitempty"`
	Sheets      []*Sheet                `json:"sheets"`
	// Extra holds workbook metadata keys Edzet does not know, kept as written.
	Extra map[string]any `json:"-"`
}

// Sheet is one tab of a workbook. Cells maps A1 references to raw input:
// a formula starting with "=", a number, TRUE/FALSE, or text ("'" forces text).
type Sheet struct {
	Analyses    []AnalysisSpec    `json:"analyses,omitempty"`
	Dashboards  []DashboardSpec   `json:"dashboards,omitempty"`
	Stories     []StorySpec       `json:"stories,omitempty"`
	Name        string            `json:"name"`
	RTL         bool              `json:"rtl"`
	Cells       map[string]string `json:"cells"`
	Cols        map[string]int    `json:"cols,omitempty"`
	Rows        map[string]int    `json:"rows,omitempty"`
	Freeze      Freeze            `json:"freeze"`
	Styles      map[string]Style  `json:"styles,omitempty"`
	Validation  []Validation      `json:"validation,omitempty"`
	Conditional []Conditional     `json:"conditional,omitempty"`
	Charts      []Chart           `json:"charts,omitempty"`
	Print       Print             `json:"print"`
	// Extra holds sheet metadata keys Edzet does not know, kept as written.
	Extra map[string]any `json:"-"`
}

type Freeze struct {
	Rows int `json:"rows" yaml:"rows,omitempty"`
	Cols int `json:"cols" yaml:"cols,omitempty"`
}

// Print controls the printed layout of a sheet.
type Print struct {
	FitWidth   bool `json:"fitWidth" yaml:"fit_width,omitempty"`
	RepeatRows int  `json:"repeatRows" yaml:"repeat_rows,omitempty"`
}

// Style is the display formatting of one cell. Number formats change only
// how a value is shown; the stored value stays as typed.
type Style struct {
	Bold      bool    `json:"bold,omitempty" yaml:"bold,omitempty"`
	Italic    bool    `json:"italic,omitempty" yaml:"italic,omitempty"`
	Underline bool    `json:"underline,omitempty" yaml:"underline,omitempty"`
	Color     string  `json:"color,omitempty" yaml:"color,omitempty"`
	Fill      string  `json:"fill,omitempty" yaml:"fill,omitempty"`
	Align     string  `json:"align,omitempty" yaml:"align,omitempty"` // left, center, right
	Wrap      bool    `json:"wrap,omitempty" yaml:"wrap,omitempty"`
	Format    string  `json:"format,omitempty" yaml:"format,omitempty"` // general, number, percent, currency, date
	Decimals  *int    `json:"decimals,omitempty" yaml:"decimals,omitempty"`
	Currency  string  `json:"currency,omitempty" yaml:"currency,omitempty"` // MVR, USD, or a symbol
	Border    *Border `json:"border,omitempty" yaml:"border,omitempty"`
}

// Border sides hold a line style: thin, medium or dashed.
type Border struct {
	Top    string `json:"top,omitempty" yaml:"top,omitempty"`
	Right  string `json:"right,omitempty" yaml:"right,omitempty"`
	Bottom string `json:"bottom,omitempty" yaml:"bottom,omitempty"`
	Left   string `json:"left,omitempty" yaml:"left,omitempty"`
}

// Validation restricts the input of a range: a dropdown list, or a number or
// date range. Min and Max are numbers or ISO dates.
type Validation struct {
	Range  string   `json:"range" yaml:"range"`
	Type   string   `json:"type" yaml:"type"` // list, number, date
	Values []string `json:"values,omitempty" yaml:"values,omitempty"`
	Min    string   `json:"min,omitempty" yaml:"min,omitempty"`
	Max    string   `json:"max,omitempty" yaml:"max,omitempty"`
}

// Conditional highlights the cells of a range whose value matches a rule.
type Conditional struct {
	Range  string `json:"range" yaml:"range"`
	Op     string `json:"op" yaml:"op"` // gt, lt, between, eq, contains
	Value  string `json:"value" yaml:"value"`
	Value2 string `json:"value2,omitempty" yaml:"value2,omitempty"`
	Style  Style  `json:"style" yaml:"style"`
}

// Chart is an SVG chart drawn from a range: the first column (or row) holds
// labels and the rest hold series.
type Chart struct {
	Hierarchy      *HierarchyOptions    `json:"hierarchy,omitempty" yaml:"hierarchy,omitempty"`
	Map            *MapOptions          `json:"map,omitempty" yaml:"map,omitempty"`
	Graph          *GraphOptions        `json:"graph,omitempty" yaml:"graph,omitempty"`
	Radar          string               `json:"radar,omitempty" yaml:"radar,omitempty"`
	Market         *MarketOptions       `json:"market,omitempty" yaml:"market,omitempty"`
	Subtotals      []string             `json:"subtotals,omitempty" yaml:"subtotals,omitempty"`
	Distribution   *DistributionOptions `json:"distribution,omitempty" yaml:"distribution,omitempty"`
	Extend         bool                 `json:"extend,omitempty" yaml:"extend,omitempty"`
	Orientation    string               `json:"orientation,omitempty" yaml:"orientation,omitempty"`
	SourceSheet    string               `json:"sourceSheet,omitempty" yaml:"sourceSheet,omitempty"`
	Scale          *ChartScale          `json:"scale,omitempty" yaml:"scale,omitempty"`
	Theme          string               `json:"theme,omitempty" yaml:"theme,omitempty"`
	Points         []ChartPoint         `json:"points,omitempty" yaml:"points,omitempty"`
	Spacing        string               `json:"spacing,omitempty" yaml:"spacing,omitempty"`
	HideMarkers    bool                 `json:"hideMarkers,omitempty" yaml:"hideMarkers,omitempty"`
	Stacking       string               `json:"stacking,omitempty" yaml:"stacking,omitempty"`
	PrimaryTitle   string               `json:"primaryTitle,omitempty" yaml:"primaryTitle,omitempty"`
	SecondaryTitle string               `json:"secondaryTitle,omitempty" yaml:"secondaryTitle,omitempty"`
	Series         []ChartSeries        `json:"series,omitempty" yaml:"series,omitempty"`
	Schema         int                  `json:"schema,omitempty" yaml:"schema,omitempty"`
	Headers        string               `json:"headers,omitempty" yaml:"headers,omitempty"`
	Description    string               `json:"description,omitempty" yaml:"description,omitempty"`
	Legacy         bool                 `json:"legacy,omitempty" yaml:"legacy,omitempty"`
	Extra          map[string]any       `json:"extra,omitempty" yaml:",inline"`
	ID             string               `json:"id" yaml:"id"`
	Type           string               `json:"type" yaml:"type"`
	Range          string               `json:"range" yaml:"range"`
	Title          string               `json:"title,omitempty" yaml:"title,omitempty"`
}

// NewWorkbook returns a workbook with one empty sheet.
func NewWorkbook(sheetName string, rtl bool) *Workbook {
	if strings.TrimSpace(sheetName) == "" {
		sheetName = "Sheet1"
	}
	return &Workbook{Sheets: []*Sheet{NewSheet(sheetName, rtl)}}
}

func NewSheet(name string, rtl bool) *Sheet {
	return &Sheet{Name: name, RTL: rtl, Cells: map[string]string{}}
}

// Sheet finds a sheet by name, ignoring case like formula references do.
func (w *Workbook) Sheet(name string) (*Sheet, int) {
	for i, sheet := range w.Sheets {
		if strings.EqualFold(sheet.Name, name) {
			return sheet, i
		}
	}
	return nil, -1
}

// SheetOrActive resolves an optional sheet name to a sheet, defaulting to
// the active sheet.
func (w *Workbook) SheetOrActive(name string) (*Sheet, int, error) {
	if strings.TrimSpace(name) == "" {
		index := w.Active
		if index < 0 || index >= len(w.Sheets) {
			index = 0
		}
		return w.Sheets[index], index, nil
	}
	sheet, index := w.Sheet(name)
	if sheet == nil {
		return nil, -1, fmt.Errorf("no sheet named %q", name)
	}
	return sheet, index, nil
}

// ValidateSheetName checks a new sheet name against the workbook. except is
// the index of a sheet being renamed, or -1.
func (w *Workbook) ValidateSheetName(name string, except int) error {
	if strings.TrimSpace(name) != name || name == "" {
		return fmt.Errorf("sheet name must not be empty or start or end with spaces")
	}
	if utf8.RuneCountInString(name) > MaxSheetName {
		return fmt.Errorf("sheet name is longer than %d characters", MaxSheetName)
	}
	if strings.ContainsAny(name, "\r\n\t[]*?/\\:") {
		return fmt.Errorf("sheet name cannot contain line breaks, tabs or any of [ ] * ? / \\ :")
	}
	if strings.HasPrefix(name, "'") || strings.HasSuffix(name, "'") {
		return fmt.Errorf("sheet name cannot start or end with an apostrophe")
	}
	for i, sheet := range w.Sheets {
		if i != except && strings.EqualFold(sheet.Name, name) {
			return fmt.Errorf("a sheet named %q already exists", sheet.Name)
		}
	}
	return nil
}

// Validate checks a whole workbook before it is stored.
func (w *Workbook) Validate() error {
	if len(w.Sheets) == 0 {
		return fmt.Errorf("a workbook needs at least one sheet")
	}
	if len(w.Sheets) > MaxSheets {
		return fmt.Errorf("a workbook holds at most %d sheets", MaxSheets)
	}
	for i, sheet := range w.Sheets {
		if sheet == nil {
			return fmt.Errorf("sheet %d is missing", i+1)
		}
		if err := w.ValidateSheetName(sheet.Name, i); err != nil {
			return err
		}
		if err := validateSheetAnalyses(sheet); err != nil {
			return err
		}
		if err := validateSheetCharts(sheet); err != nil {
			return fmt.Errorf("%s: %w", sheet.Name, err)
		}
		if err := validateSheetDashboards(sheet); err != nil {
			return fmt.Errorf("%s: %w", sheet.Name, err)
		}
		if err := validateSheetStories(sheet); err != nil {
			return fmt.Errorf("%s: %w", sheet.Name, err)
		}
		for ref, value := range sheet.Cells {
			if _, err := ParseCell(ref); err != nil {
				return fmt.Errorf("%s: %w", sheet.Name, err)
			}
			if !utf8.ValidString(value) {
				return fmt.Errorf("%s!%s: expected UTF-8 text", sheet.Name, ref)
			}
			if len(value) > MaxCellText*4 || utf8.RuneCountInString(value) > MaxCellText {
				return fmt.Errorf("%s!%s: a cell holds at most %d characters", sheet.Name, ref, MaxCellText)
			}
		}
	}
	if w.Active < 0 || w.Active >= len(w.Sheets) {
		w.Active = 0
	}
	return nil
}

// Normalize fills nil maps and rewrites cell keys in canonical form.
func (w *Workbook) Normalize() {
	for _, sheet := range w.Sheets {
		if sheet == nil {
			continue
		}
		cells := make(map[string]string, len(sheet.Cells))
		for ref, value := range sheet.Cells {
			if value == "" {
				continue
			}
			if cell, err := ParseCell(ref); err == nil {
				ref = cell.String()
			}
			cells[ref] = value
		}
		sheet.Cells = cells
		migrateCharts(sheet)
	}
}

// Bounds reports the used extent of a sheet: the count of rows and columns
// up to the last non-empty cell.
func (s *Sheet) Bounds() (rows, cols int) {
	for ref := range s.Cells {
		cell, err := ParseCell(ref)
		if err != nil {
			continue
		}
		rows = max(rows, cell.Row+1)
		cols = max(cols, cell.Col+1)
	}
	return rows, cols
}

// Clone copies a workbook deeply enough that cell edits do not leak.
func (w *Workbook) Clone() *Workbook {
	result := &Workbook{Active: w.Active, Date1904: w.Date1904, ScriptCache: cloneScriptCache(w.ScriptCache), Extra: w.Extra}
	for _, sheet := range w.Sheets {
		copied := *sheet
		copied.Analyses = slices.Clone(sheet.Analyses)
		for i, a := range copied.Analyses {
			copied.Analyses[i] = a.clone()
		}
		copied.Dashboards = slices.Clone(sheet.Dashboards)
		for i, d := range copied.Dashboards {
			copied.Dashboards[i] = d.Clone()
		}
		copied.Stories = slices.Clone(sheet.Stories)
		for i, s := range copied.Stories {
			copied.Stories[i] = s.Clone()
		}
		copied.Charts = slices.Clone(sheet.Charts)
		for i, c := range copied.Charts {
			copied.Charts[i].Hierarchy = c.Hierarchy.Clone()
			copied.Charts[i].Map = c.Map.Clone()
			copied.Charts[i].Graph = c.Graph.Clone()
			copied.Charts[i].Distribution = c.Distribution.Clone()
			copied.Charts[i].Subtotals = slices.Clone(c.Subtotals)
			if c.Market != nil {
				m := *c.Market
				copied.Charts[i].Market = &m
			}
			copied.Charts[i].Scale = c.Scale.Clone()
			copied.Charts[i].Points = slices.Clone(c.Points)
			copied.Charts[i].Series = slices.Clone(c.Series)
		}
		copied.Cells = make(map[string]string, len(sheet.Cells))
		for ref, value := range sheet.Cells {
			copied.Cells[ref] = value
		}
		result.Sheets = append(result.Sheets, &copied)
	}
	return result
}
