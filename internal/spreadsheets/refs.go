package spreadsheets

import (
	"fmt"
	"strconv"
	"strings"
)

// Cell is a zero-based cell position.
type Cell struct {
	Row int
	Col int
}

func (c Cell) String() string { return ColumnName(c.Col) + strconv.Itoa(c.Row+1) }

// Range is an inclusive rectangle of cells.
type Range struct {
	Start Cell
	End   Cell
}

func (r Range) String() string {
	if r.Start == r.End {
		return r.Start.String()
	}
	return r.Start.String() + ":" + r.End.String()
}

func (r Range) Rows() int { return r.End.Row - r.Start.Row + 1 }
func (r Range) Cols() int { return r.End.Col - r.Start.Col + 1 }

func (r Range) Contains(c Cell) bool {
	return c.Row >= r.Start.Row && c.Row <= r.End.Row && c.Col >= r.Start.Col && c.Col <= r.End.Col
}

// ColumnName turns a zero-based column index into letters: 0 is A, 26 is AA.
func ColumnName(col int) string {
	if col < 0 {
		return ""
	}
	var name []byte
	for col >= 0 {
		name = append([]byte{byte('A' + col%26)}, name...)
		col = col/26 - 1
	}
	return string(name)
}

// ColumnIndex turns column letters into a zero-based index, or -1.
func ColumnIndex(letters string) int {
	if letters == "" || len(letters) > 3 {
		return -1
	}
	index := 0
	for _, r := range strings.ToUpper(letters) {
		if r < 'A' || r > 'Z' {
			return -1
		}
		index = index*26 + int(r-'A') + 1
	}
	if index > MaxColumns {
		return -1
	}
	return index - 1
}

// ParseCell reads an A1 reference, ignoring $ markers.
func ParseCell(ref string) (Cell, error) {
	cell, _, _, ok := parseCellRef(ref)
	if !ok {
		return Cell{}, fmt.Errorf("invalid cell reference %q", ref)
	}
	return cell, nil
}

// parseCellRef reads an A1 reference with optional $ markers.
func parseCellRef(ref string) (cell Cell, absCol, absRow, ok bool) {
	s := ref
	if strings.HasPrefix(s, "$") {
		absCol, s = true, s[1:]
	}
	i := 0
	for i < len(s) && (s[i] >= 'A' && s[i] <= 'Z' || s[i] >= 'a' && s[i] <= 'z') {
		i++
	}
	col := ColumnIndex(s[:i])
	if col < 0 {
		return Cell{}, false, false, false
	}
	s = s[i:]
	if strings.HasPrefix(s, "$") {
		absRow, s = true, s[1:]
	}
	if s == "" || s[0] == '0' || len(s) > 7 {
		return Cell{}, false, false, false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return Cell{}, false, false, false
		}
	}
	row, _ := strconv.Atoi(s)
	if row > MaxRows {
		return Cell{}, false, false, false
	}
	return Cell{Row: row - 1, Col: col}, absCol, absRow, true
}

// ParseRange reads "A1", "A1:C10", "A:C" or "2:5". Whole columns and rows
// span the full sheet; callers clip them to the used extent.
func ParseRange(ref string) (Range, error) {
	ref = strings.TrimSpace(ref)
	left, right, pair := strings.Cut(ref, ":")
	if !pair {
		cell, err := ParseCell(ref)
		return Range{cell, cell}, err
	}
	if a, err := ParseCell(left); err == nil {
		b, err := ParseCell(right)
		if err != nil {
			return Range{}, fmt.Errorf("invalid range %q", ref)
		}
		return normalizeRange(a, b), nil
	}
	if a, b := ColumnIndex(strings.ReplaceAll(left, "$", "")), ColumnIndex(strings.ReplaceAll(right, "$", "")); a >= 0 && b >= 0 {
		return normalizeRange(Cell{0, a}, Cell{MaxRows - 1, b}), nil
	}
	a, errA := strconv.Atoi(strings.ReplaceAll(left, "$", ""))
	b, errB := strconv.Atoi(strings.ReplaceAll(right, "$", ""))
	if errA == nil && errB == nil && a >= 1 && b >= 1 && a <= MaxRows && b <= MaxRows {
		return normalizeRange(Cell{a - 1, 0}, Cell{b - 1, MaxColumns - 1}), nil
	}
	return Range{}, fmt.Errorf("invalid range %q", ref)
}

func normalizeRange(a, b Cell) Range {
	return Range{Cell{min(a.Row, b.Row), min(a.Col, b.Col)}, Cell{max(a.Row, b.Row), max(a.Col, b.Col)}}
}

// SplitSheetRef separates "Sheet2!A1" or "'My Sheet'!A1:B2" into the sheet
// name and the reference. A reference without a sheet returns an empty name.
func SplitSheetRef(ref string) (sheet, rest string, err error) {
	ref = strings.TrimSpace(ref)
	if strings.HasPrefix(ref, "'") {
		var name strings.Builder
		for i := 1; i < len(ref); i++ {
			if ref[i] == '\'' {
				if i+1 < len(ref) && ref[i+1] == '\'' {
					name.WriteByte('\'')
					i++
					continue
				}
				if i+1 < len(ref) && ref[i+1] == '!' {
					return name.String(), ref[i+2:], nil
				}
				return "", "", fmt.Errorf("invalid sheet reference %q", ref)
			}
			name.WriteByte(ref[i])
		}
		return "", "", fmt.Errorf("invalid sheet reference %q", ref)
	}
	if i := strings.LastIndex(ref, "!"); i >= 0 {
		return ref[:i], ref[i+1:], nil
	}
	return "", ref, nil
}

// QuoteSheet writes a sheet name for use in a formula reference.
func QuoteSheet(name string) string {
	plain := name != ""
	for i, r := range name {
		if !(r == '_' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || i > 0 && r >= '0' && r <= '9') {
			plain = false
			break
		}
	}
	if plain && ColumnIndex(strings.TrimRight(name, "0123456789")) < 0 {
		return name
	}
	return "'" + strings.ReplaceAll(name, "'", "''") + "'"
}
