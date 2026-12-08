package spreadsheets

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

// MaxImportCells bounds the cells one import may create.
const MaxImportCells = 2_000_000

// ImportDelimited streams CSV (comma) or TSV (tab) text into a new sheet,
// one record at a time. A UTF-8 byte order mark is skipped. Values are kept
// as typed; a value that starts with "=" stays text, so importing data never
// creates formulas.
func ImportDelimited(r io.Reader, comma rune, name string) (*Sheet, error) {
	buffered := bufio.NewReaderSize(r, 64<<10)
	if bom, err := buffered.Peek(3); err == nil && bytes.Equal(bom, []byte("\xef\xbb\xbf")) {
		_, _ = buffered.Discard(3)
	}
	reader := csv.NewReader(buffered)
	reader.Comma = comma
	reader.FieldsPerRecord = -1
	reader.LazyQuotes = true
	reader.ReuseRecord = true
	sheet := NewSheet(name, false)
	cells := 0
	// The CSV reader skips blank lines; line numbers put those rows back so
	// data below a blank row keeps its place.
	nextLine := 1
	for row := 0; ; row++ {
		record, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("row %d: %w", row+1, err)
		}
		if start, _ := reader.FieldPos(0); start > nextLine {
			row += start - nextLine
		}
		end, _ := reader.FieldPos(len(record) - 1)
		nextLine = end + strings.Count(record[len(record)-1], "\n") + 1
		if row >= MaxRows {
			return nil, fmt.Errorf("the file has more than %d rows", MaxRows)
		}
		if len(record) > MaxColumns {
			return nil, fmt.Errorf("row %d has more than %d columns", row+1, MaxColumns)
		}
		rtl := false
		for col, value := range record {
			value = strings.TrimSuffix(value, "\r")
			if value == "" {
				continue
			}
			if !utf8.ValidString(value) {
				return nil, fmt.Errorf("row %d: expected UTF-8 text", row+1)
			}
			if cells++; cells > MaxImportCells {
				return nil, fmt.Errorf("the file has more than %d cells", MaxImportCells)
			}
			if strings.HasPrefix(value, "=") || strings.HasPrefix(value, "'") {
				value = "'" + value
			}
			if !rtl && row < 50 && hasThaana(value) {
				rtl = true
			}
			sheet.Cells[Cell{row, col}.String()] = value
		}
		if rtl {
			sheet.RTL = true
		}
	}
	return sheet, nil
}

// hasThaana reports whether text holds Thaana letters, used to start
// Dhivehi imports as right-to-left sheets.
func hasThaana(text string) bool {
	for _, r := range text {
		if r >= 0x0780 && r <= 0x07BF {
			return true
		}
	}
	return false
}

// ExportDelimited streams a sheet's evaluated values as RFC 4180 CSV (CRLF
// line ends) or TSV, row by row.
func ExportDelimited(w io.Writer, wb *Workbook, sheet int, comma rune) error {
	writer := csv.NewWriter(w)
	writer.Comma = comma
	writer.UseCRLF = comma == ','
	e := NewEvaluator(wb)
	index := e.index(sheet)
	record := make([]string, 0, index.cols)
	next := 0
	for row := 0; row < index.rows; row++ {
		record = record[:0]
		last := -1
		for next < len(index.cells) && index.cells[next].Row == row {
			cell := index.cells[next]
			for len(record) < cell.Col {
				record = append(record, "")
			}
			record = append(record, e.Value(sheet, cell).String())
			last = cell.Col
			next++
		}
		if last < 0 {
			record = append(record, "")
		}
		if err := writer.Write(record); err != nil {
			return err
		}
	}
	writer.Flush()
	return writer.Error()
}
