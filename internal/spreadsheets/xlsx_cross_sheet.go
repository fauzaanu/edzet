package spreadsheets

import (
	"fmt"
	"strings"
)

// Keep original workbook names for resolving formula text. Sanitized names
// are used only after an unambiguous in-workbook reference has been found.
type xlsxSourceSheet struct {
	name  string
	sheet *Sheet
}

func (src xlsxChart) sourceSheet(sources []xlsxSourceSheet) (xlsxSourceSheet, error) {
	var data xlsxSourceSheet
	for _, group := range src.Plot.Groups {
		for _, series := range group.Series {
			formula := series.Values
			if group.XMLName.Local == "scatterChart" || group.XMLName.Local == "bubbleChart" {
				formula = series.Y
			}
			if formula == "" {
				continue
			}
			name, _, err := SplitSheetRef(formula)
			if err != nil || name == "" || strings.ContainsAny(name, "[]") {
				return data, fmt.Errorf("chart requires a named source worksheet in this workbook")
			}
			for _, candidate := range sources {
				if strings.EqualFold(name, candidate.name) {
					if data.sheet != nil {
						return data, fmt.Errorf("chart source worksheet is ambiguous")
					}
					data = candidate
				}
			}
			if data.sheet == nil {
				return data, fmt.Errorf("chart source worksheet is missing")
			}
			return data, nil // bind and bindXY check every remaining role.
		}
	}
	return data, fmt.Errorf("chart has no referenced values")
}

func xlsxChartSource(wb *Workbook, owner *Sheet, c Chart) *Sheet {
	if c.SourceSheet == "" {
		return owner
	}
	data, _ := wb.Sheet(c.SourceSheet)
	return data
}
