package spreadsheets

import (
	"fmt"
	"strconv"
	"strings"
)

func (c Chart) validateOrientation() error {
	switch c.Orientation {
	case "", "columns":
		return nil
	case "rows":
		switch c.Type {
		case "column", "horizontal", "line", "area", "step", "pie", "doughnut":
		default:
			return fmt.Errorf("chart.orientation rows is unavailable for %s", c.Type)
		}
		if strings.Contains(c.Range, ",") {
			return fmt.Errorf("chart.orientation rows requires one contiguous rectangle")
		}
		if len(c.Points) != 0 || len(c.Series) != 0 {
			return fmt.Errorf("chart.orientation rows cannot use column-based point or series overrides")
		}
		return nil
	default:
		return fmt.Errorf("chart.orientation must be columns or rows")
	}
}

// chartLayout returns logical observation and series axes, followed by the
// canonical physical range. Only coordinates are transposed. Values and
// formulas are always evaluated in their original workbook cells.
func (c Chart) chartLayout() (Range, []int, string, error) {
	if c.Orientation != "rows" {
		r, fields, err := parseChartSource(c.Range)
		if err != nil {
			return Range{}, nil, "", err
		}
		return r, fields, chartSourceName(r, fields), nil
	}
	r, err := ParseRange(c.Range)
	if err != nil {
		return Range{}, nil, "", err
	}
	if r.Rows() > MaxChartSeries+1 {
		return Range{}, nil, "", fmt.Errorf("select at most %d chart rows", MaxChartSeries+1)
	}
	fields := make([]int, r.Rows())
	for i := range fields {
		fields[i] = r.Start.Row + i
	}
	logical := Range{Cell{r.Start.Col, r.Start.Row}, Cell{r.End.Col, r.End.Row}}
	return logical, fields, r.String(), nil
}

func (p *ChartPreview) sourceCell(row, col int) Cell {
	if p.Orientation == "rows" {
		return Cell{col, row}
	}
	return Cell{row, col}
}

func (p *ChartPreview) fieldID(col int) string {
	if p.Orientation == "rows" {
		return strconv.Itoa(col + 1)
	}
	return ColumnName(col)
}

func (p *ChartPreview) observationID(row int) string {
	if p.Orientation == "rows" {
		return ColumnName(row)
	}
	return strconv.Itoa(row + 1)
}
