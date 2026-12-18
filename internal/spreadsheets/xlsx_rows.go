package spreadsheets

import (
	"fmt"
	"strings"
)

// A horizontal value reference establishes orientation. A single point can
// still be resolved from the relative position of its header or categories.
func (s xlsxSeries) rowBinding() bool {
	_, ref, err := SplitSheetRef(s.Values)
	if err != nil {
		return false
	}
	values, err := ParseRange(ref)
	if err != nil || values.Rows() != 1 {
		return false
	}
	if values.Cols() > 1 {
		return true
	}
	for _, formula := range []string{s.Header, s.Categories, s.NumericCategories} {
		if formula == "" {
			continue
		}
		_, ref, err := SplitSheetRef(formula)
		if err != nil {
			continue
		}
		other, err := ParseRange(ref)
		if err != nil {
			continue
		}
		if formula == s.Header {
			return other.Start.Row == values.Start.Row && other.Start.Col+1 == values.Start.Col
		}
		return other.Start.Col == values.Start.Col && other.Start.Row < values.Start.Row
	}
	return false
}

func transposeXLSXRange(r Range) Range {
	return Range{Start: Cell{r.Start.Col, r.Start.Row}, End: Cell{r.End.Col, r.End.Row}}
}

func chartRole(formula, sheet string, rows bool) (Range, error) {
	name, ref, err := SplitSheetRef(formula)
	if err != nil || !strings.EqualFold(name, sheet) {
		return Range{}, fmt.Errorf("chart roles must reference the same worksheet in this workbook")
	}
	r, err := ParseRange(ref)
	if rows {
		r = transposeXLSXRange(r)
	}
	if err != nil || r.Cols() != 1 {
		return Range{}, fmt.Errorf("chart needs one aligned row or column per binding")
	}
	return r, nil
}
