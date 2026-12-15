package mailmerge

import (
	"bytes"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"edzet/internal/spreadsheets"
)

// CellFormatter turns an evaluated spreadsheet value and its cell style into
// display text. When nil in LoadOptions, it defaults to spreadsheets.FormatValue.
type CellFormatter func(v spreadsheets.Value, style spreadsheets.Style) string

// LoadOptions configures how rows and headers are extracted from a workbook.
type LoadOptions struct {
	Sheet        string
	HeaderRow    int // 1-based; 0 defaults to 1
	RowStart     int // 1-based data row start; 0 = first row after header
	RowEnd       int // 1-based data row end; 0 = last used row
	FilterColumn string
	FilterValue  string
	GroupBy      string
	MaxRecords   int // <= 0 defaults to MaxRecords (1000); capped at HardMaxRecords
	Formatter    CellFormatter
}

// Dataset is an evaluated tabular view of a single spreadsheet tab ready for
// mail merge.
type Dataset struct {
	Sheet     string   `json:"sheet"`
	Sheets    []string `json:"sheets"`
	Headers   []string `json:"headers"`
	Records   []Record `json:"records"`
	TotalRows int      `json:"totalRows"`
	Truncated bool     `json:"truncated"`
	Warnings  []string `json:"warnings,omitempty"`
}

// Record is one logical merge record (a single sheet row, or a group of rows
// when LoadOptions.GroupBy is set).
type Record struct {
	Index     int                           `json:"index"`
	RowNumber int                           `json:"rowNumber"`
	Values    map[string]string             `json:"values"`
	RawValues map[string]spreadsheets.Value `json:"rawValues,omitempty"`
	Styles    map[string]spreadsheets.Style `json:"styles,omitempty"`
	Items     []map[string]string           `json:"items,omitempty"`
}

type colSpec struct {
	col    int
	header string
}

// LoadWorkbook evaluates a workbook sheet and extracts headers, records,
// filtering, optional grouping, and formula/header warnings.
func LoadWorkbook(wb *spreadsheets.Workbook, opts LoadOptions) (*Dataset, error) {
	if wb == nil || len(wb.Sheets) == 0 {
		return nil, fmt.Errorf("workbook has no sheets")
	}

	sheetNames := make([]string, len(wb.Sheets))
	for i, s := range wb.Sheets {
		if s == nil {
			return nil, fmt.Errorf("workbook sheet %d is nil", i+1)
		}
		sheetNames[i] = s.Name
	}

	sheet, sheetIdx, err := wb.SheetOrActive(opts.Sheet)
	if err != nil {
		return nil, err
	}

	headerRow := opts.HeaderRow
	if headerRow == 0 {
		headerRow = 1
	}
	if err := validateRowBounds(headerRow, opts.RowStart, opts.RowEnd); err != nil {
		return nil, err
	}

	filterColOpt := strings.TrimSpace(opts.FilterColumn)
	filterValOpt := strings.TrimSpace(opts.FilterValue)
	if filterValOpt != "" && filterColOpt == "" {
		return nil, fmt.Errorf("filterValue requires filterColumn to be set")
	}

	groupByOpt := strings.TrimSpace(opts.GroupBy)

	maxRecords := opts.MaxRecords
	if maxRecords <= 0 {
		maxRecords = MaxRecords
	}
	if maxRecords > HardMaxRecords {
		maxRecords = HardMaxRecords
	}

	format := opts.Formatter
	if format == nil {
		format = spreadsheets.FormatValue
	}

	headerRowIdx := headerRow - 1
	startRowIdx := headerRowIdx + 1
	if opts.RowStart > 0 {
		startRowIdx = opts.RowStart - 1
	}

	// Scan populated cells once so sparse sheets remain fast.
	headerColSet := make(map[int]bool)
	dataColCandidates := make(map[int]bool)
	dataRowSet := make(map[int]bool)
	maxRowIdx := -1
	for ref, raw := range sheet.Cells {
		if raw == "" {
			continue
		}
		cell, parseErr := spreadsheets.ParseCell(ref)
		if parseErr != nil {
			continue
		}
		if cell.Row > maxRowIdx {
			maxRowIdx = cell.Row
		}
		if cell.Row == headerRowIdx {
			headerColSet[cell.Col] = true
			continue
		}
		if cell.Row < startRowIdx {
			continue
		}
		if opts.RowEnd > 0 && cell.Row > opts.RowEnd-1 {
			continue
		}
		dataColCandidates[cell.Col] = true
		dataRowSet[cell.Row] = true
	}

	dataRows := make([]int, 0, len(dataRowSet))
	for r := range dataRowSet {
		dataRows = append(dataRows, r)
	}
	sort.Ints(dataRows)

	eval := spreadsheets.NewEvaluator(wb)

	styleAt := func(cell spreadsheets.Cell) spreadsheets.Style {
		if sheet.Styles == nil {
			return spreadsheets.Style{}
		}
		return sheet.Styles[cell.String()]
	}

	// Gather all candidate columns in ascending column order.
	allColSet := make(map[int]bool, len(headerColSet)+len(dataColCandidates))
	for c := range headerColSet {
		allColSet[c] = true
	}
	for c := range dataColCandidates {
		allColSet[c] = true
	}
	allCols := make([]int, 0, len(allColSet))
	for c := range allColSet {
		allCols = append(allCols, c)
	}
	sort.Ints(allCols)

	// Determine which headerless columns actually have non-empty evaluated data.
	colHasData := func(c int) bool {
		if !dataColCandidates[c] {
			return false
		}
		for _, r := range dataRows {
			cell := spreadsheets.Cell{Row: r, Col: c}
			if sheet.Cells[cell.String()] == "" {
				continue
			}
			val := eval.Value(sheetIdx, cell)
			if val.Kind == spreadsheets.KindError {
				return true
			}
			if val.Kind != spreadsheets.KindEmpty && strings.TrimSpace(format(val, styleAt(cell))) != "" {
				return true
			}
		}
		return false
	}

	var warnings []string
	cols := make([]colSpec, 0, len(allCols))
	headers := make([]string, 0, len(allCols))
	usedHeaderKeys := make(map[string]bool, len(allCols))

	for _, c := range allCols {
		cell := spreadsheets.Cell{Row: headerRowIdx, Col: c}
		var headerText string
		if sheet.Cells[cell.String()] != "" {
			val := eval.Value(sheetIdx, cell)
			if val.Kind == spreadsheets.KindError {
				warnings = append(warnings, fmt.Sprintf("header %s: formula error %s", cell.String(), val.String()))
			}
			headerText = strings.TrimSpace(format(val, styleAt(cell)))
		}

		if headerText == "" {
			if !colHasData(c) {
				continue
			}
			headerText = "Col" + spreadsheets.ColumnName(c)
		}

		unique := disambiguateHeader(headerText, usedHeaderKeys)
		if unique != headerText {
			warnings = append(warnings, fmt.Sprintf("column %s: duplicate header %q renamed to %q", spreadsheets.ColumnName(c), headerText, unique))
		}
		usedHeaderKeys[strings.ToLower(unique)] = true
		cols = append(cols, colSpec{col: c, header: unique})
		headers = append(headers, unique)
	}

	var filterHeader string
	if filterColOpt != "" {
		resolved, ok := matchHeader(filterColOpt, headers)
		if !ok {
			return nil, fmt.Errorf("filter column %q not found in headers", opts.FilterColumn)
		}
		filterHeader = resolved
	}

	var groupHeader string
	if groupByOpt != "" {
		resolved, ok := matchHeader(groupByOpt, headers)
		if !ok {
			return nil, fmt.Errorf("groupBy column %q not found in headers", opts.GroupBy)
		}
		groupHeader = resolved
	}

	ds := &Dataset{
		Sheet:    sheet.Name,
		Sheets:   sheetNames,
		Headers:  headers,
		Records:  make([]Record, 0),
		Warnings: warnings,
	}

	if len(cols) == 0 || len(dataRows) == 0 {
		return ds, nil
	}

	groupIndex := make(map[string]int)
	groupCapped := make(map[string]bool)

	for _, r := range dataRows {
		values := make(map[string]string, len(cols))
		rawValues := make(map[string]spreadsheets.Value, len(cols))
		styles := make(map[string]spreadsheets.Style, len(cols))
		var rowWarnings []string
		nonEmpty := false

		for _, spec := range cols {
			cell := spreadsheets.Cell{Row: r, Col: spec.col}
			raw := sheet.Cells[cell.String()]
			st := styleAt(cell)
			if st != (spreadsheets.Style{}) {
				styles[spec.header] = st
			}
			if raw == "" {
				values[spec.header] = ""
				rawValues[spec.header] = spreadsheets.Value{}
				continue
			}

			val := eval.Value(sheetIdx, cell)
			rawValues[spec.header] = val
			formatted := format(val, st)
			values[spec.header] = formatted

			if val.Kind == spreadsheets.KindError {
				nonEmpty = true
				rowWarnings = append(rowWarnings, fmt.Sprintf("row %d (%s, column %q): formula error %s", r+1, cell.String(), spec.header, val.String()))
			} else if val.Kind != spreadsheets.KindEmpty && strings.TrimSpace(formatted) != "" {
				nonEmpty = true
			}
		}

		if !nonEmpty {
			continue
		}

		ds.TotalRows++

		if filterHeader != "" {
			if !strings.EqualFold(strings.TrimSpace(values[filterHeader]), filterValOpt) {
				continue
			}
		}

		if groupHeader != "" {
			key := strings.TrimSpace(values[groupHeader])
			if idx, exists := groupIndex[key]; exists {
				if len(ds.Records[idx].Items) >= MaxGroupItems {
					if !groupCapped[key] {
						groupCapped[key] = true
						ds.Truncated = true
						ds.Warnings = append(ds.Warnings, fmt.Sprintf("group %q exceeded %d items; remaining items omitted", key, MaxGroupItems))
					}
					continue
				}
				ds.Records[idx].Items = append(ds.Records[idx].Items, cloneStringMap(values))
				ds.Warnings = append(ds.Warnings, rowWarnings...)
				continue
			}
			if len(ds.Records) >= maxRecords {
				ds.Truncated = true
				continue
			}
			idx := len(ds.Records)
			groupIndex[key] = idx
			ds.Records = append(ds.Records, Record{
				Index:     idx,
				RowNumber: r + 1,
				Values:    values,
				RawValues: rawValues,
				Styles:    styles,
				Items:     []map[string]string{cloneStringMap(values)},
			})
			ds.Warnings = append(ds.Warnings, rowWarnings...)
			continue
		}

		if len(ds.Records) >= maxRecords {
			ds.Truncated = true
			break
		}

		ds.Records = append(ds.Records, Record{
			Index:     len(ds.Records),
			RowNumber: r + 1,
			Values:    values,
			RawValues: rawValues,
			Styles:    styles,
		})
		ds.Warnings = append(ds.Warnings, rowWarnings...)
	}

	return ds, nil
}

// LoadExternalBytes parses an external .xlsx, .csv, or .tsv file into a
// Dataset using LoadWorkbook.
func LoadExternalBytes(filename string, data []byte, opts LoadOptions) (*Dataset, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("external file %q is empty", filename)
	}
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(filename)))
	switch ext {
	case ".xlsx":
		wb, err := spreadsheets.ReadXLSX(data)
		if err != nil {
			return nil, fmt.Errorf("read xlsx %q: %w", filename, err)
		}
		return LoadWorkbook(wb, opts)
	case ".csv", ".tsv":
		comma := ','
		if ext == ".tsv" {
			comma = '\t'
		}
		sheetName := sheetNameFromFilename(filename)
		sheet, err := spreadsheets.ImportDelimited(bytes.NewReader(data), comma, sheetName)
		if err != nil {
			return nil, fmt.Errorf("read %s %q: %w", strings.TrimPrefix(ext, "."), filename, err)
		}
		wb := &spreadsheets.Workbook{Sheets: []*spreadsheets.Sheet{sheet}}
		return LoadWorkbook(wb, opts)
	case "":
		return nil, fmt.Errorf("external file %q is missing a file extension (supported: .xlsx, .csv, .tsv)", filename)
	default:
		return nil, fmt.Errorf("unsupported file format %q (supported: .xlsx, .csv, .tsv)", ext)
	}
}

func disambiguateHeader(base string, usedLower map[string]bool) string {
	if !usedLower[strings.ToLower(base)] {
		return base
	}
	for n := 2; ; n++ {
		candidate := fmt.Sprintf("%s_%d", base, n)
		if !usedLower[strings.ToLower(candidate)] {
			return candidate
		}
	}
}

func cloneStringMap(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func sheetNameFromFilename(filename string) string {
	base := filepath.Base(strings.TrimSpace(filename))
	ext := filepath.Ext(base)
	name := strings.TrimSpace(strings.TrimSuffix(base, ext))
	if name == "" || name == "." || name == ".." {
		return "Sheet1"
	}
	name = strings.Trim(name, "'")
	var b strings.Builder
	for _, r := range name {
		if strings.ContainsRune("\r\n\t[]*?/\\:", r) {
			b.WriteByte('_')
			continue
		}
		b.WriteRune(r)
	}
	cleaned := strings.TrimSpace(b.String())
	if cleaned == "" {
		return "Sheet1"
	}
	runes := []rune(cleaned)
	if len(runes) > spreadsheets.MaxSheetName {
		cleaned = strings.TrimSpace(string(runes[:spreadsheets.MaxSheetName]))
	}
	if cleaned == "" {
		return "Sheet1"
	}
	return cleaned
}
