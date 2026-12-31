package remote

import (
	"cmp"
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf8"

	"edzet/internal/model"
	"edzet/internal/remote/transport"
	"edzet/internal/spreadsheets"
)

// Keep display properties separate from the editor model. In particular,
// formulas, validation lists, conditional tests and metadata stay on desktop.
type workbookStyle struct {
	Bold      bool   `json:"bold,omitempty"`
	Italic    bool   `json:"italic,omitempty"`
	Underline bool   `json:"underline,omitempty"`
	Wrap      bool   `json:"wrap,omitempty"`
	Align     string `json:"align,omitempty"`
	Fill      string `json:"fill,omitempty"`
	Color     string `json:"color,omitempty"`
	Border    string `json:"border,omitempty"` // top, right, bottom, left: 0 none, 1 thin, 2 medium, 3 dashed
}

type workbookSheet struct {
	Name    string      `json:"name"`
	RTL     bool        `json:"rtl"`
	Widths  map[int]int `json:"widths,omitempty"`
	Heights map[int]int `json:"heights,omitempty"`
	// Sparse tuples [zero-based row, zero-based column, display text, style index].
	Cells [][4]any `json:"cells"`
}

type workbookSheetMeta struct {
	Name       string `json:"name"`
	RTL        bool   `json:"rtl,omitempty"`
	Rows       int    `json:"rows"`
	Cols       int    `json:"cols"`
	FrozenRows int    `json:"frozenRows,omitempty"`
	FrozenCols int    `json:"frozenCols,omitempty"`
}

type evaluatedWorkbook struct {
	version     int
	active      int
	sheets      []workbookSheet
	meta        []workbookSheetMeta
	styles      []workbookStyle
	fullJSON    []byte
	approxBytes int
}

// The phone retains the decoded cells while viewing the grid. Bound both
// the encoded bytes and the number of objects, independently of frame size.
const (
	maxWorkbookBytes      = 8 << 20
	maxWorkbookCells      = 100_000
	defaultSliceRowCount  = 150
	maxSliceRowCount      = 1000
)

func transferFormat(kind model.DocumentKind) string {
	if kind == model.DocumentSpreadsheet {
		return "workbook"
	}
	return "pdf"
}

// jsonStringLen computes the exact byte length of encoding/json.Marshal(s)
// without allocating. Accounts for quotes, ASCII escapes, HTML escapes
// (<, >, &), U+2028/U+2029, and invalid UTF-8 replacement bytes.
func jsonStringLen(s string) int {
	n := 2 // surrounding quotes
	for i := 0; i < len(s); {
		b := s[i]
		if b < utf8.RuneSelf {
			switch b {
			case '"', '\\', '\n', '\r', '\t':
				n += 2
			case '<', '>', '&':
				n += 6
			default:
				if b < 0x20 {
					n += 6
				} else {
					n++
				}
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			n += 6 // \ufffd
		} else if r == '\u2028' || r == '\u2029' {
			n += 6
		} else {
			n += size
		}
		i += size
	}
	return n
}

func (s *Session) getEvaluatedWorkbook(ctx context.Context, projectID string, d model.Document) (*evaluatedWorkbook, string) {
	cache := s.getCache()
	key := workbookCacheKey{projectID: projectID, docID: d.ID, version: d.Version}
	if cached, ok := cache.Get(key); ok {
		if wb, ok := cached.(*evaluatedWorkbook); ok && wb != nil {
			return wb, ""
		}
	}
	wb, errCode := evaluateWorkbook(ctx, d)
	if errCode != "" {
		return nil, errCode
	}
	cache.Put(key, wb, wb.approxBytes)
	return wb, ""
}

func (s *Session) startWorkbook(ctx context.Context, ap activeProject, d model.Document) []byte {
	if d.Kind != model.DocumentSpreadsheet || d.ProjectID != ap.project.ID {
		return failure("denied")
	}
	wb, errCode := s.getEvaluatedWorkbook(ctx, ap.project.ID, d)
	if errCode != "" {
		return failure(errCode)
	}
	if ctx.Err() != nil {
		return failure("cancelled")
	}
	data := wb.fullJSON
	if len(data) < 1<<20 {
		return data
	}
	caps := s.capsFor(ctx)
	if caps.gzip {
		// Most workbooks compress 6-10x via gzip and fit into a single 0x01 frame.
		if packed := transport.PackJSON(data, true); len(packed) <= transport.MaxFramePayload {
			return packed
		}
	}
	return s.transferPages(ctx, ap, d, data)
}

func (s *Session) workbookSlice(ctx context.Context, ap activeProject, d model.Document, req command) []byte {
	if d.Kind != model.DocumentSpreadsheet || d.ProjectID != ap.project.ID {
		return failure("denied")
	}
	if req.RowStart < 0 || req.RowCount < 0 {
		return failure("invalid")
	}
	wb, errCode := s.getEvaluatedWorkbook(ctx, ap.project.ID, d)
	if errCode != "" {
		return failure(errCode)
	}
	if ctx.Err() != nil {
		return failure("cancelled")
	}
	if len(wb.sheets) == 0 {
		return failure("unsupported")
	}
	sheetIdx := wb.active
	if req.Sheet != nil && *req.Sheet >= 0 {
		sheetIdx = *req.Sheet
	}
	if sheetIdx < 0 || sheetIdx >= len(wb.sheets) {
		return failure("invalid")
	}
	rowCount := req.RowCount
	if rowCount == 0 {
		rowCount = defaultSliceRowCount
	}
	if rowCount > maxSliceRowCount {
		rowCount = maxSliceRowCount
	}
	totalRows := wb.meta[sheetIdx].Rows
	rowStart := req.RowStart
	if rowStart < 0 {
		rowStart = 0
	}
	if rowStart > totalRows {
		rowStart = totalRows
	}
	rowEnd := rowStart + rowCount
	if rowEnd < rowStart || rowEnd > totalRows {
		rowEnd = totalRows
	}

	src := wb.sheets[sheetIdx]
	sliced := workbookSheet{
		Name:    src.Name,
		RTL:     src.RTL,
		Widths:  src.Widths,
		Heights: map[int]int{},
		Cells:   [][4]any{},
	}
	for r, h := range src.Heights {
		if r >= rowStart && r < rowEnd {
			sliced.Heights[r] = h
		}
	}
	for _, cell := range src.Cells {
		r := cell[0].(int)
		if r >= rowStart && r < rowEnd {
			sliced.Cells = append(sliced.Cells, cell)
		}
	}
	hasMore := rowEnd < totalRows
	return encode(map[string]any{
		"ok":          true,
		"format":      "workbook_v2",
		"version":     wb.version,
		"activeSheet": wb.active,
		"sheetIndex":  sheetIdx,
		"rowStart":    rowStart,
		"rowCount":    rowCount,
		"hasMore":     hasMore,
		"sheets":      wb.meta,
		"sheet":       sliced,
		"styles":      wb.styles,
	})
}

func workbookPreview(ctx context.Context, d model.Document) []byte {
	wb, errCode := evaluateWorkbook(ctx, d)
	if errCode != "" {
		return failure(errCode)
	}
	return wb.fullJSON
}

func evaluateWorkbook(ctx context.Context, d model.Document) (*evaluatedWorkbook, string) {
	if len(d.Body) > 4<<20 {
		return nil, "too_large"
	}
	if ctx.Err() != nil {
		return nil, "cancelled"
	}
	wb := spreadsheets.FromStored(d.Body)
	if wb.Validate() != nil {
		return nil, "unsupported"
	}
	eval := spreadsheets.NewEvaluator(wb)
	sheets := make([]workbookSheet, 0, len(wb.Sheets))
	meta := make([]workbookSheetMeta, 0, len(wb.Sheets))
	styles := []workbookStyle{}
	ids := map[workbookStyle]int{}
	// Reject oversized results early, including formulas that expand short
	// inputs to long text. Check the full JSON including styles below.
	remaining := maxWorkbookBytes
	cellsLeft := maxWorkbookCells
	for i, s := range wb.Sheets {
		if ctx.Err() != nil {
			return nil, "cancelled"
		}
		if len(s.Cells) > cellsLeft {
			return nil, "too_large"
		}
		out := workbookSheet{Name: s.Name, RTL: s.RTL, Widths: map[int]int{}, Heights: map[int]int{}, Cells: [][4]any{}}
		maxRow, maxCol := 0, 0
		for key, n := range s.Cols {
			if col := spreadsheets.ColumnIndex(key); col >= 0 && n > 0 {
				out.Widths[col] = min(n, 1024)
				if col+1 > maxCol {
					maxCol = col + 1
				}
			}
		}
		for key, n := range s.Rows {
			if row, err := strconv.Atoi(key); err == nil && row >= 1 && row <= spreadsheets.MaxRows && n > 0 {
				out.Heights[row-1] = min(n, 1024)
				if row > maxRow {
					maxRow = row
				}
			}
		}
		refs := make(map[string]string, len(s.Cells))
		for key := range s.Cells {
			refs[key] = ""
		}
		for key := range s.Styles {
			if c, err := spreadsheets.ParseCell(key); err == nil && c.String() == key {
				refs[key] = ""
			}
		}
		cellsLeft -= len(refs)
		if cellsLeft < 0 || len(refs) > remaining/11 {
			return nil, "too_large"
		}
		rules := []workbookRule{}
		for _, r := range s.Conditional {
			if area, err := spreadsheets.ParseRange(r.Range); err == nil {
				rules = append(rules, workbookRule{area, r, spreadsheets.ParseInput(r.Value), spreadsheets.ParseInput(r.Value2)})
			}
		}
		for _, key := range spreadsheets.SortedRefs(refs) {
			if ctx.Err() != nil {
				return nil, "cancelled"
			}
			c, _ := spreadsheets.ParseCell(key)
			v := eval.Value(i, c)
			base := s.Styles[key]
			style := displayStyle(base)
			for _, rule := range rules {
				if rule.area.Contains(c) && rule.matches(v) {
					overlay := displayStyle(rule.rule.Style)
					style.Bold = style.Bold || overlay.Bold
					style.Italic = style.Italic || overlay.Italic
					style.Underline = style.Underline || overlay.Underline
					if rule.rule.Style.Wrap != nil {
						style.Wrap = *rule.rule.Style.Wrap
					}
					style.Fill = cmp.Or(overlay.Fill, style.Fill)
					style.Color = cmp.Or(overlay.Color, style.Color)
					style.Align = cmp.Or(overlay.Align, style.Align)
					style.Border = cmp.Or(overlay.Border, style.Border)
					break
				}
			}
			if style.Align == "" && v.Kind == spreadsheets.KindNumber {
				style.Align = "right"
			}
			id, ok := ids[style]
			if !ok {
				id = len(styles)
				styles = append(styles, style)
				ids[style] = id
			}
			text := spreadsheets.FormatValue(v, base)
			if len(text) > remaining {
				return nil, "too_large"
			}
			// Zero-alloc JSON-escaped string length accounting.
			remaining -= jsonStringLen(text) + 9
			if remaining < 0 {
				return nil, "too_large"
			}
			if c.Row+1 > maxRow {
				maxRow = c.Row + 1
			}
			if c.Col+1 > maxCol {
				maxCol = c.Col + 1
			}
			out.Cells = append(out.Cells, [4]any{c.Row, c.Col, text, id})
		}
		sheets = append(sheets, out)
		meta = append(meta, workbookSheetMeta{
			Name:       s.Name,
			RTL:        s.RTL,
			Rows:       maxRow,
			Cols:       maxCol,
			FrozenRows: s.Freeze.Rows,
			FrozenCols: s.Freeze.Cols,
		})
	}
	result, err := json.Marshal(map[string]any{"ok": true, "version": d.Version, "format": "sheets", "active": wb.Active, "sheets": sheets, "styles": styles})
	if err != nil || len(result) > maxWorkbookBytes {
		return nil, "too_large"
	}
	return &evaluatedWorkbook{
		version:     d.Version,
		active:      wb.Active,
		sheets:      sheets,
		meta:        meta,
		styles:      styles,
		fullJSON:    result,
		approxBytes: len(result) * 2,
	}, ""
}

func displayStyle(s spreadsheets.Style) workbookStyle {
	color := func(raw string) string {
		if len(raw) == 7 && raw[0] == '#' {
			if _, err := strconv.ParseUint(raw[1:], 16, 24); err == nil {
				return raw
			}
		}
		return ""
	}
	style := workbookStyle{Bold: s.Bold, Italic: s.Italic, Underline: s.Underline, Wrap: s.Wrap != nil && *s.Wrap, Fill: color(s.Fill), Color: color(s.Color)}
	switch s.Align {
	case "left", "right", "center":
		style.Align = s.Align
	}
	if b := s.Border; b != nil {
		for _, side := range []string{b.Top, b.Right, b.Bottom, b.Left} {
			switch side {
			case "thin":
				style.Border += "1"
			case "medium":
				style.Border += "2"
			case "dashed":
				style.Border += "3"
			default:
				style.Border += "0"
			}
		}
	}
	return style
}

type workbookRule struct {
	area spreadsheets.Range
	rule spreadsheets.Conditional
	a, b spreadsheets.Value
}

// Match the first applicable desktop grid rule without sending its operands.
func (r workbookRule) matches(v spreadsheets.Value) bool {
	if v.Kind == spreadsheets.KindEmpty || v.Kind == spreadsheets.KindError {
		return false
	}
	if r.rule.Op == "contains" {
		return r.rule.Value != "" && strings.Contains(strings.ToLower(v.String()), strings.ToLower(r.rule.Value))
	}
	compare := func(x spreadsheets.Value) (int, bool) {
		if x.Kind == spreadsheets.KindEmpty || x.Kind == spreadsheets.KindError || (v.Kind == spreadsheets.KindNumber) != (x.Kind == spreadsheets.KindNumber) {
			return 0, false
		}
		if v.Kind == spreadsheets.KindNumber {
			return cmp.Compare(v.Num, x.Num), true
		}
		if v.Kind != x.Kind {
			return cmp.Compare(v.Kind, x.Kind), true
		}
		return strings.Compare(strings.ToLower(v.String()), strings.ToLower(x.String())), true
	}
	a, ok := compare(r.a)
	if !ok {
		return false
	}
	switch r.rule.Op {
	case "eq":
		return a == 0
	case "gt":
		return a > 0
	case "lt":
		return a < 0
	case "between":
		b, ok := compare(r.b)
		return ok && a*b <= 0
	}
	return false
}
