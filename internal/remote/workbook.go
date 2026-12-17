package remote

import (
	"cmp"
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"edzet/internal/model"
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

// The phone retains the decoded cells while viewing the grid. Bound both
// the encoded bytes and the number of objects, independently of frame size.
const (
	maxWorkbookBytes = 8 << 20
	maxWorkbookCells = 100_000
)

func transferFormat(kind model.DocumentKind) string {
	if kind == model.DocumentSpreadsheet {
		return "workbook"
	}
	return "pdf"
}

func (s *Session) startWorkbook(ctx context.Context, d model.Document) []byte {
	if d.Kind != model.DocumentSpreadsheet || d.ProjectID != s.projectID {
		return failure("denied")
	}
	data := workbookPreview(ctx, d)
	if ctx.Err() != nil {
		return failure("cancelled")
	}
	if len(data) < 1<<20 {
		return data
	}
	return s.transferPages(ctx, d, data)
}

func workbookPreview(ctx context.Context, d model.Document) []byte {
	if len(d.Body) > 4<<20 {
		return failure("too_large")
	}
	if ctx.Err() != nil {
		return failure("cancelled")
	}
	wb := spreadsheets.FromStored(d.Body)
	if wb.Validate() != nil {
		return failure("unsupported")
	}
	eval := spreadsheets.NewEvaluator(wb)
	sheets := make([]workbookSheet, 0, len(wb.Sheets))
	styles := []workbookStyle{}
	ids := map[workbookStyle]int{}
	// Reject oversized results early, including formulas that expand short
	// inputs to long text. Check the full JSON including styles below.
	remaining := maxWorkbookBytes
	cellsLeft := maxWorkbookCells
	for i, s := range wb.Sheets {
		if ctx.Err() != nil {
			return failure("cancelled")
		}
		if len(s.Cells) > cellsLeft {
			return failure("too_large")
		}
		out := workbookSheet{Name: s.Name, RTL: s.RTL, Widths: map[int]int{}, Heights: map[int]int{}, Cells: [][4]any{}}
		for key, n := range s.Cols {
			if col := spreadsheets.ColumnIndex(key); col >= 0 && n > 0 {
				out.Widths[col] = min(n, 1024)
			}
		}
		for key, n := range s.Rows {
			if row, err := strconv.Atoi(key); err == nil && row >= 1 && row <= spreadsheets.MaxRows && n > 0 {
				out.Heights[row-1] = min(n, 1024)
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
			return failure("too_large")
		}
		rules := []workbookRule{}
		for _, r := range s.Conditional {
			if area, err := spreadsheets.ParseRange(r.Range); err == nil {
				rules = append(rules, workbookRule{area, r, spreadsheets.ParseInput(r.Value), spreadsheets.ParseInput(r.Value2)})
			}
		}
		for _, key := range spreadsheets.SortedRefs(refs) {
			if ctx.Err() != nil {
				return failure("cancelled")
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
					style.Wrap = style.Wrap || overlay.Wrap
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
				return failure("too_large")
			}
			// HTML escaping can expand each input byte sixfold.
			encoded, err := json.Marshal(text)
			if err != nil {
				return failure("unsupported")
			}
			remaining -= len(encoded) + 9
			if remaining < 0 {
				return failure("too_large")
			}
			out.Cells = append(out.Cells, [4]any{c.Row, c.Col, text, id})
		}
		sheets = append(sheets, out)
	}
	result, err := json.Marshal(map[string]any{"ok": true, "version": d.Version, "format": "sheets", "active": wb.Active, "sheets": sheets, "styles": styles})
	if err != nil || len(result) > maxWorkbookBytes {
		return failure("too_large")
	}
	return result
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
	style := workbookStyle{Bold: s.Bold, Italic: s.Italic, Underline: s.Underline, Wrap: s.Wrap, Fill: color(s.Fill), Color: color(s.Color)}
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
