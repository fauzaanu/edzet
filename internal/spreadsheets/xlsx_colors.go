package spreadsheets

import (
	"bufio"
	"fmt"
	"strconv"
	"strings"
)

// The optional theme hint distinguishes materialized palette colors from
// user overrides. It never replaces or rewrites the native series formulas.
func chartDrawingName(c Chart) string {
	prefix := chartNamePrefix
	if c.Type == "combo" {
		prefix = comboNamePrefix
	}
	if c.Theme != "" {
		prefix = strings.Replace(prefix, "Edzet ", "Edzet "+c.Theme+" ", 1)
	}
	if c.Orientation == "rows" {
		// One cell has no geometric direction, header or category reference.
		// Larger bindings convey their orientation via the worksheet formulas.
		if r, err := ParseRange(c.Range); err == nil && r.Start == r.End {
			prefix = strings.Replace(prefix, "Edzet ", "Edzet rows ", 1)
		}
	}
	return prefix + c.ID
}

func chartDrawingIdentity(name, fallback string) (id, theme string, combo bool) {
	for _, palette := range []string{"", "classic", "ocean", "ember"} {
		for _, kind := range []string{"column", "combo"} {
			prefix := chartDrawingName(Chart{Theme: palette, Type: kind})
			if original, ok := strings.CutPrefix(name, prefix); ok && original != "" {
				return original, palette, kind == "combo"
			}
		}
	}
	return fallback, "", false
}

type xlsxPoint struct {
	Index   xlsxVal   `xml:"idx"`
	Fill    xlsxVal   `xml:"spPr>solidFill>srgbClr"`
	Outline *struct{} `xml:"spPr>ln"`
}

func writePointColors(out *bufio.Writer, c Chart, p *ChartPreview, i int, colors map[Cell]string) {
	circle := c.Type == "pie" || c.Type == "doughnut"
	if len(colors) == 0 && (!circle || c.Theme == "") {
		return
	}
	col := p.columns[i]
	ordinal := 0
	for row, gap := range col.gaps {
		if gap != "" && len(colors) == 0 {
			continue
		}
		color := colors[Cell{p.firstRow + row, col.col}]
		if gap == "" {
			if circle && c.Theme != "" && color == "" {
				color = c.ThemeColor(ordinal)
			}
			ordinal++
		}
		if color == "" {
			continue
		}
		if _, err := fmt.Fprintf(out, `<c:dPt><c:idx val="%d"/><c:spPr><a:solidFill><a:srgbClr val="%s"/></a:solidFill></c:spPr></c:dPt>`, row, color[1:]); err != nil {
			return
		}
	}
}

// Bind colors by category so edits and sorting keep a label's appearance.
// Never trust point cache text or evaluate a formula during workbook import.
func (src xlsxChart) bindPoints(c *Chart, sheet *Sheet, originalName string, features map[string]bool) {
	if !features["dPt"] {
		return
	}
	circle := c.Type == "pie" || c.Type == "doughnut"
	if !circle && c.Type != "column" && c.Type != "horizontal" {
		return
	}
	rows := c.Orientation == "rows"
	if rows && (!circle || c.Theme == "") {
		return
	}
	layout := ChartPreview{Orientation: c.Orientation}
	bounds, cols, _, err := c.chartLayout()
	if err != nil || len(cols) < 2 && (!circle || c.Theme == "") {
		return
	}
	first := bounds.Start.Row + boolInt(c.Headers == "first")
	labels := make([]string, bounds.End.Row-first+1)
	counts := map[string]int{}
	formulaLabels := false
	for i := range labels {
		if len(cols) == 1 {
			break
		}
		raw := sheet.Cells[layout.sourceCell(first+i, cols[0]).String()]
		if IsFormula(raw) {
			formulaLabels = true
			break
		}
		label := ParseInput(raw).String()
		labels[i] = label
		counts[label]++
	}
	found, loss := false, false
	for _, group := range src.Plot.Groups {
		for _, series := range group.Series {
			if len(series.Points) == 0 {
				continue
			}
			rng, err := chartRole(series.Values, originalName, rows)
			if err != nil {
				return
			}
			col := rng.Start.Col
			// Formula weights can change the included-slice ordinal, so theme
			// matching is valid only while the prefix is known.
			var palette map[int]string
			unknownOrdinal := len(labels)
			if circle && c.Theme != "" {
				palette = map[int]string{}
				for i := range labels {
					raw := sheet.Cells[layout.sourceCell(first+i, col).String()]
					if IsFormula(raw) {
						unknownOrdinal = i
						break
					}
					if ParseInput(raw).Kind == KindNumber {
						palette[i] = c.ThemeColor(len(palette))
					}
				}
			}
			seen := map[int]bool{}
			for _, point := range series.Points {
				found = true
				i, err := strconv.Atoi(point.Index.Value)
				color := "#" + point.Fill.Value
				if err != nil || i < 0 || i >= len(labels) || seen[i] || !chartHex.MatchString(color) {
					loss = true
					continue
				}
				seen[i] = true
				if point.Outline != nil {
					loss = true
				}
				if strings.EqualFold(color, palette[i]) {
					continue
				}
				if i >= unknownOrdinal || formulaLabels {
					features["pointFormula"] = true
					continue
				}
				label := labels[i]
				if counts[label] != 1 || strings.TrimSpace(label) == "" {
					features["ambiguousPointCategory"] = true
					continue
				}
				if rows || len(label) > 512 || len(c.Points) >= 256 {
					loss = true
					continue
				}
				c.Points = append(c.Points, ChartPoint{Column: ColumnName(col), Category: label, Color: color})
			}
		}
	}
	if found && !loss {
		delete(features, "dPt")
	}
}
