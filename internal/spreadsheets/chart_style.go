package spreadsheets

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Category is a user-visible key, not a physical row index. A duplicated
// or missing key suspends the override until the source is unambiguous.
type ChartPoint struct {
	Column   string `json:"column" yaml:"column"`
	Category string `json:"category" yaml:"category"`
	Color    string `json:"color" yaml:"color"`
}

var oceanPalette = [...]string{"#006b83", "#368852", "#6f53a2", "#a65829", "#2053a6", "#ae366d", "#637413", "#55616c"}
var emberPalette = [...]string{"#b8402a", "#815098", "#a36404", "#287977", "#a52a60", "#426a99", "#677026", "#76574a"}

func (c Chart) ThemeColor(index int) string {
	i := index % len(chartPalette)
	switch c.Theme {
	case "ocean":
		return oceanPalette[i]
	case "ember":
		return emberPalette[i]
	default:
		return chartPalette[i]
	}
}

func (c Chart) validateStyle(r Range, columns []int) error {
	switch c.Theme {
	case "", "classic", "ocean", "ember":
	default:
		return fmt.Errorf("theme must be classic, ocean or ember")
	}
	if len(c.Points) == 0 {
		return nil
	}
	if len(c.Points) > 256 {
		return fmt.Errorf("at most 256 point overrides per chart")
	}
	ring := c.Type == "pie" || c.Type == "doughnut"
	if !ring && c.Type != "column" && c.Type != "horizontal" {
		return fmt.Errorf("point colors require bars, columns, pie or doughnut")
	}
	if r.Cols() < 2 {
		return fmt.Errorf("point colors require a category column")
	}
	first := r.Start.Col + 1
	if len(columns) > 1 {
		first = columns[1]
	}
	seen := map[[2]string]bool{}
	for i, p := range c.Points {
		col := ColumnIndex(p.Column)
		if col < first || col > r.End.Col || ColumnName(col) != p.Column || ring && col != first || !selectedColumn(columns, col) {
			return fmt.Errorf("points[%d] requires a selected value column", i)
		}
		key := [2]string{p.Column, p.Category}
		if seen[key] || strings.TrimSpace(p.Category) == "" || !utf8.ValidString(p.Category) || len(p.Category) > 512 || !chartHex.MatchString(p.Color) {
			return fmt.Errorf("points[%d] requires a unique column and category pair (up to 512 bytes) and #RRGGBB color", i)
		}
		seen[key] = true
	}
	return nil
}

func (c Chart) PointColors(p *ChartPreview) map[Cell]string {
	if len(c.Points) == 0 {
		return nil
	}
	rows := map[string]int{}
	for i, label := range p.labels {
		if _, ok := rows[label]; ok {
			rows[label] = -1
		} else {
			rows[label] = i
		}
	}
	colors := map[Cell]string{}
	for _, pt := range c.Points {
		if i, ok := rows[pt.Category]; ok && i >= 0 {
			colors[Cell{p.firstRow + i, ColumnIndex(pt.Column)}] = pt.Color
		}
	}
	return colors
}

func (s *chartSVG) pointColor(cell Cell, fallback string) string {
	if color := s.points[cell]; color != "" {
		return color
	}
	return fallback
}
