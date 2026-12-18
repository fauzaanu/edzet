package spreadsheets

import (
	"bufio"
	"fmt"
	"strings"
)

func writeChartXY(out *bufio.Writer, sheet string, c Chart, p *ChartPreview) {
	element := c.Type + "Chart"
	fmt.Fprintf(out, "<c:%s>", element)
	if c.Type == "scatter" {
		style := "marker"
		for _, l := range p.xy.layers {
			if l.style.Mark == "straight" || l.style.Mark == "smooth" {
				style = "lineMarker"
				break
			}
		}
		fmt.Fprintf(out, `<c:scatterStyle val="%s"/>`, style)
	}
	for i, layer := range p.xy.layers {
		col := p.columns[i]
		s := layer.style
		if s.Color == "" && c.Theme != "" {
			s.Color = c.ThemeColor(i)
		}
		writeSeriesHeader(out, sheet, p, i)
		fill := ""
		if s.Color != "" {
			fill = `<a:solidFill><a:srgbClr val="` + s.Color[1:] + `"/></a:solidFill>`
		}
		if c.Type == "scatter" {
			line := fill
			if s.Mark == "" || s.Mark == "points" {
				line = `<a:noFill/>`
			}
			if line != "" {
				out.WriteString("<c:spPr><a:ln>" + line + "</a:ln></c:spPr>")
			}
			if s.HideMarkers {
				out.WriteString(`<c:marker><c:symbol val="none"/></c:marker>`)
			} else {
				out.WriteString(`<c:marker><c:symbol val="circle"/>`)
				if fill != "" {
					out.WriteString("<c:spPr>" + fill + "</c:spPr>")
				}
				out.WriteString("</c:marker>")
			}
		} else if fill != "" {
			out.WriteString("<c:spPr>" + fill + "</c:spPr>")
		}
		// A missing role removes the entire observation from all three caches.
		// Keeping the source index intact preserves irregular spacing and gaps.
		writeNumberCache(out, "xVal", sheet, p, ColumnIndex(s.XColumn), layer.x, col.gaps)
		writeNumberCache(out, "yVal", sheet, p, col.col, col.values, col.gaps)
		if c.Type == "bubble" {
			writeNumberCache(out, "bubbleSize", sheet, p, ColumnIndex(s.SizeColumn), layer.size, col.gaps)
		} else {
			fmt.Fprintf(out, `<c:smooth val="%d"/>`, boolInt(s.Mark == "smooth"))
		}
		out.WriteString("</c:ser>")
		if out.Flush() != nil {
			return
		}
	}
	if c.Type == "bubble" {
		out.WriteString(`<c:bubble3D val="0"/><c:showNegBubbles val="0"/><c:sizeRepresents val="area"/>`)
	}
	fmt.Fprintf(out, `<c:axId val="1"/><c:axId val="2"/></c:%s>`, element)
	for i, side := range []string{"b", "l"} {
		fmt.Fprintf(out, `<c:valAx><c:axId val="%d"/><c:scaling><c:orientation val="minMax"/></c:scaling><c:axPos val="%s"/>`, i+1, side)
		writeChartTitle(out, []string{c.SecondaryTitle, c.PrimaryTitle}[i])
		fmt.Fprintf(out, `<c:crossAx val="%d"/><c:crosses val="autoZero"/></c:valAx>`, 2-i)
	}
}

func (src xlsxChart) bindXY(c *Chart, sheet string, g xlsxGroup, features map[string]bool) error {
	groups := 0
	for _, other := range src.Plot.Groups {
		if strings.HasSuffix(other.XMLName.Local, "Chart") {
			groups++
		}
	}
	if groups != 1 || len(g.Series) == 0 || len(g.AxisIDs) != 2 {
		return fmt.Errorf("XY charts need one series group and two numeric axes")
	}
	delete(features, "smooth")
	delete(features, "symbol")
	c.Type = strings.TrimSuffix(g.XMLName.Local, "Chart")
	if g.SizeRepresents.Value != "" && g.SizeRepresents.Value != "area" {
		features["bubbleWidth"] = true
	}
	if g.Bubble3D.Value == "1" || g.Bubble3D.Value == "true" {
		features["bubble3D"] = true
	}
	if g.BubbleScale.Value != "" && g.BubbleScale.Value != "100" {
		features["bubbleScale"] = true
	}
	for _, a := range src.Plot.Axes {
		if a.Title.Formula != "" {
			features["linkedTitle"] = true
		}
		switch a.ID.Value {
		case g.AxisIDs[0].Value:
			c.SecondaryTitle = a.Title.text()
		case g.AxisIDs[1].Value:
			c.PrimaryTitle = a.Title.text()
		}
	}
	var bounds Range
	hasHeader := g.Series[0].Header != ""
	for i, s := range g.Series {
		y, err := chartFormula(s.Y, sheet)
		if err != nil {
			return err
		}
		x, err := chartFormula(s.X, sheet)
		if err != nil {
			return err
		}
		if i == 0 {
			bounds = y
		}
		if y.Start.Row != bounds.Start.Row || y.End.Row != bounds.End.Row || x.Start.Row != y.Start.Row || x.End.Row != y.End.Row {
			return fmt.Errorf("XY series have different row bounds")
		}
		bounds.Start.Col = min(bounds.Start.Col, x.Start.Col, y.Start.Col)
		bounds.End.Col = max(bounds.End.Col, x.Start.Col, y.Start.Col)
		if hasHeader != (s.Header != "") {
			return fmt.Errorf("XY headers differ between series")
		}
		if hasHeader {
			h, err := chartFormula(s.Header, sheet)
			if err != nil || h.Start.Col != y.Start.Col || h.Start.Row != y.Start.Row-1 || h.Rows() != 1 {
				return fmt.Errorf("XY header must reference the preceding row")
			}
		}
		style := ChartSeries{Column: ColumnName(y.Start.Col), XColumn: ColumnName(x.Start.Col), Mark: "points"}
		if s.Trend.Value != "" || s.ErrorType.Value != "" {
			features["xyOverlay"] = true
		}
		if s.Name != "" {
			features["literalSeriesName"] = true
		}
		if c.Type == "bubble" {
			size, err := chartFormula(s.Size, sheet)
			if err != nil || size.Start.Row != y.Start.Row || size.End.Row != y.End.Row {
				return fmt.Errorf("bubble size does not match the Y range")
			}
			style.SizeColumn = ColumnName(size.Start.Col)
			bounds.Start.Col = min(bounds.Start.Col, size.Start.Col)
			bounds.End.Col = max(bounds.End.Col, size.End.Col)
		} else {
			switch g.ScatterStyle.Value {
			case "smooth", "smoothMarker":
				style.Mark = "smooth"
			case "line", "lineMarker":
				style.Mark = "straight"
			case "", "marker", "none":
			default:
				features["scatterStyle"] = true
			}
			if s.Smooth.Value == "1" || s.Smooth.Value == "true" {
				style.Mark = "smooth"
			}
			if s.NoLine != nil {
				style.Mark = "points"
			}
			style.HideMarkers = s.Symbol.Value == "none" || s.Symbol.Value == "" && (g.ScatterStyle.Value == "line" || g.ScatterStyle.Value == "smooth")
			if s.Symbol.Value != "" && s.Symbol.Value != "none" && s.Symbol.Value != "circle" {
				features["markerShape"] = true
			}
		}
		for _, color := range []string{s.Stroke.Value, s.Fill.Value, s.MarkerColor.Value} {
			if color != "" {
				candidate := "#" + color
				if !chartHex.MatchString(candidate) {
					features["color"] = true
					continue
				}
				if style.Color != "" && !strings.EqualFold(style.Color, candidate) {
					features["markerColor"] = true
				}
				style.Color = candidate
			}
		}
		if c.Theme != "" && strings.EqualFold(style.Color, c.ThemeColor(i)) {
			style.Color = ""
		}
		c.Series = append(c.Series, style)
	}
	c.Headers = "none"
	if hasHeader {
		bounds.Start.Row--
		c.Headers = "first"
	}
	if bounds.Rows() > MaxChartCells/bounds.Cols() || bounds.Cols()-1 > MaxChartSeries {
		return fmt.Errorf("XY data exceed the supported rectangle")
	}
	c.Range = bounds.String()
	return nil
}
