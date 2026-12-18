package spreadsheets

import (
	"archive/zip"
	"bufio"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
)

// One drawing per worksheet and one part per chart. Part names are local
// sequence numbers, never user-provided IDs.
func writeDrawings(z *zip.Writer, wb *Workbook, index int, types *strings.Builder, report *XLSXReport, budget *int) error {
	sheet := wb.Sheets[index]
	if len(sheet.Charts) > maxXLSXCharts-report.Charts {
		return fmt.Errorf("at most %d charts can be exported", maxXLSXCharts)
	}
	number := index + 1
	relationships := xml.Header + `<Relationships xmlns="` + nsPackageRels + `">`
	var drawing, rels strings.Builder
	drawing.WriteString(xml.Header + `<xdr:wsDr xmlns:xdr="` + nsSheetDrawing + `" xmlns:a="` + nsDrawing + `" xmlns:c="` + nsChart + `" xmlns:r="` + nsRelationships + `">`)
	rels.WriteString(relationships)
	for i, c := range sheet.Charts {
		if err := ValidateChart(c); err != nil {
			return fmt.Errorf("chart %q: %w", c.ID, err)
		}
		if c.Type == "bar" {
			c.Type = "column"
		}
		switch c.Type {
		case "column", "horizontal", "line", "area", "pie", "doughnut", "combo", "scatter", "bubble":
		case "radar":
			report.loss(sheet.Name, c.ID, "radar_chart", "Editable radar conversion is unavailable. The chart is omitted and source cells are retained")
			continue
		case "stock":
			report.loss(sheet.Name, c.ID, "stock_chart", "Editable stock conversion is unavailable. The chart is omitted and source cells are retained")
			continue
		case "waterfall", "funnel":
			report.loss(sheet.Name, c.ID, "stage_chart", "This stage chart has no editable XLSX conversion. The chart is omitted and source cells are retained")
			continue
		case "histogram", "pareto", "box":
			report.loss(sheet.Name, c.ID, "distribution_chart", "This distribution has no editable XLSX conversion. The chart is omitted and source cells are retained")
			continue
		case "network", "sankey", "alluvial", "chord":
			report.loss(sheet.Name, c.ID, "graph_chart", "This graph chart has no editable XLSX conversion. The chart is omitted and source cells are retained")
			continue
		case "geomap", "markermap", "arcmap":
			report.loss(sheet.Name, c.ID, "map_chart", "This map chart has no editable XLSX conversion. The chart is omitted and source cells are retained")
			continue
		case "treemap", "sunburst":
			report.loss(sheet.Name, c.ID, "hierarchy_chart", "This hierarchy chart has no editable XLSX conversion. The chart is omitted and source cells are retained")
			continue
		case "step":
			report.loss(sheet.Name, c.ID, "step", "Stepped area would become a straight-segment area chart")
			c.Type = "area"
		default:
			return fmt.Errorf("chart %q has no editable XLSX representation", c.ID)
		}
		anchor, err := chartAnchor(c, i)
		if err != nil {
			return err
		}
		style := 0
		if raw, ok := c.Extra[xlsxStyleKey]; ok {
			style = nativeChartStyle(raw)
			if style == 0 {
				return fmt.Errorf("chart %q has an invalid native style ID", c.ID)
			}
		}
		for key := range c.Extra {
			if key != xlsxAnchorKey && key != xlsxStyleKey {
				report.loss(sheet.Name, c.ID, "extension", "Custom chart metadata cannot be represented in XLSX")
				break
			}
		}
		p, err := PreviewChart(wb, sheet, c)
		if err != nil {
			return fmt.Errorf("chart %q: %w", c.ID, err)
		}
		if p.Rows == 0 {
			return fmt.Errorf("chart %q has a header but no data rows", c.ID)
		}
		if c.Extend {
			// Native references below must include the same observations as
			// the caches. Only materialize the local export copy.
			c.Range, c.Extend = p.Range, false
			report.loss(sheet.Name, c.ID, "dynamic_range", "The current data is exported as fixed references. The XLSX chart will not automatically expand")
		}
		if len(c.PointColors(p)) < len(c.Points) {
			report.loss(sheet.Name, c.ID, "suspended_points", "Missing or duplicated category labels prevent exporting all point fills")
		}
		for _, serial := range p.elapsed {
			if math.Trunc(serial) != serial {
				report.loss(sheet.Name, c.ID, "subday_axis", "Date axes in XLSX have a minimum base unit of one day. Fractional serials are retained but may share a position")
				break
			}
		}
		if c.Stacking == "percent" && hasMixedSigns(p) {
			report.loss(sheet.Name, c.ID, "signed_percent", "Edzet normalizes signs separately. Verify the destination spreadsheet's percentage denominators")
		}
		if (c.Type == "pie" || c.Type == "doughnut") && p.Series > 1 {
			report.loss(sheet.Name, c.ID, "pie_series", "Only the first weight series is bound to this chart")
		}
		if c.Type == "combo" {
			if c.Stacking == "stacked" && mixedAreaSigns(c, p) {
				report.loss(sheet.Name, c.ID, "signed_area", "Area series stack positive and negative values separately in Edzet. Verify mixed-sign baselines in the destination spreadsheet")
			}
			secondary := 0
			for _, s := range c.Series {
				if s.Axis == "secondary" {
					secondary++
				}
			}
			if secondary == 0 && c.SecondaryTitle != "" || secondary == p.Series && c.PrimaryTitle != "" {
				report.loss(sheet.Name, c.ID, "unused_axis", "An axis with no series cannot carry an editable title")
			}
		}
		if c.Type == "bubble" {
			for _, series := range c.Series {
				if series.Mark == "straight" || series.Mark == "smooth" {
					report.loss(sheet.Name, c.ID, "bubble_line", "Bubble connections cannot be represented in XLSX")
					break
				}
			}
		}
		partNumber := report.Charts + 1
		name := fmt.Sprintf("xl/charts/chart%d.xml", partNumber)
		file, err := z.Create(name)
		if err != nil {
			return err
		}
		out := bufio.NewWriter(&chartPartWriter{dst: file, remaining: maxChartXML, budget: budget})
		source := sheet.Name
		if c.SourceSheet != "" {
			source = p.SourceSheet
		}
		writeChartXML(out, source, c, p, style)
		if err := out.Flush(); err != nil {
			return err
		}
		fmt.Fprintf(types, `<Override PartName="/%s" ContentType="application/vnd.openxmlformats-officedocument.drawingml.chart+xml"/>`, name)
		fmt.Fprintf(&rels, `<Relationship Id="rId%d" Type="%s/chart" Target="../charts/chart%d.xml"/>`, i+1, nsRelationships, partNumber)
		anchor.write(&drawing, c, i+1)
		if drawing.Len() > maxChartXML {
			return fmt.Errorf("XLSX drawing exceeds %d MiB", maxChartXML>>20)
		}
		report.Charts++
	}
	drawing.WriteString(`</xdr:wsDr>`)
	rels.WriteString(`</Relationships>`)
	fmt.Fprintf(types, `<Override PartName="/xl/drawings/drawing%d.xml" ContentType="application/vnd.openxmlformats-officedocument.drawing+xml"/>`, number)
	for _, item := range []struct{ path, body string }{
		{fmt.Sprintf("xl/worksheets/_rels/sheet%d.xml.rels", number), relationships + fmt.Sprintf(`<Relationship Id="rId1" Type="%s/drawing" Target="../drawings/drawing%d.xml"/></Relationships>`, nsRelationships, number)},
		{fmt.Sprintf("xl/drawings/drawing%d.xml", number), drawing.String()},
		{fmt.Sprintf("xl/drawings/_rels/drawing%d.xml.rels", number), rels.String()},
	} {
		file, err := z.Create(item.path)
		if err != nil {
			return err
		}
		if _, err := io.WriteString(&chartPartWriter{dst: file, remaining: maxChartXML, budget: budget}, item.body); err != nil {
			return err
		}
	}
	return nil
}

type chartPartWriter struct {
	dst       io.Writer
	remaining int
	budget    *int // Shared by all chart and drawing parts, even across worksheets.
}

func (w *chartPartWriter) Write(b []byte) (int, error) {
	if len(b) > w.remaining {
		return 0, fmt.Errorf("XLSX chart exceeds %d MiB, reduce the selected range", maxChartXML>>20)
	}
	if len(b) > *w.budget {
		return 0, fmt.Errorf("XLSX drawings exceed %d MiB, reduce the chart sources", maxXLSXTotal>>20)
	}
	*w.budget -= len(b)
	w.remaining -= len(b)
	return w.dst.Write(b)
}

func writeChartTitle(w io.Writer, title string) {
	if title != "" {
		fmt.Fprintf(w, `<c:title><c:tx><c:rich><a:bodyPr/><a:lstStyle/><a:p><a:r><a:t>%s</a:t></a:r></a:p></c:rich></c:tx></c:title>`, escapeXML(title))
	}
}

func writeChartXML(out *bufio.Writer, sheet string, c Chart, p *ChartPreview, style int) {
	out.WriteString(xml.Header + `<c:chartSpace xmlns:c="` + nsChart + `" xmlns:a="` + nsDrawing + `">`)
	if style != 0 {
		fmt.Fprintf(out, `<c:style val="%d"/>`, style)
	}
	out.WriteString(`<c:chart>`)
	writeChartTitle(out, c.Title)
	out.WriteString(`<c:plotArea><c:layout/>`)
	if xyChart(c.Type) {
		writeChartXY(out, sheet, c, p)
	} else {
		writeChartGroups(out, sheet, c, p)
	}
	out.WriteString(`</c:plotArea><c:legend><c:legendPos val="r"/></c:legend><c:plotVisOnly val="0"/><c:dispBlanksAs val="gap"/></c:chart></c:chartSpace>`)
}
func writeChartGroups(out *bufio.Writer, sheet string, c Chart, p *ChartPreview) {
	rng, _, _, _ := c.chartLayout()
	configured := map[string]ChartSeries{}
	for _, series := range c.Series {
		configured[series.Column] = series
	}
	marks := make([]ChartSeries, len(p.columns))
	for i, col := range p.columns {
		s := configured[ColumnName(col.col)]
		if c.Type != "combo" {
			s.Mark = c.Type
		} else if s.Mark == "" {
			s.Mark = "column"
		}
		if s.Axis == "" {
			s.Axis = "primary"
		}
		if s.Color == "" && c.Theme != "" && c.Type != "pie" && c.Type != "doughnut" {
			s.Color = c.ThemeColor(i)
		}
		marks[i] = s
	}
	colors := c.PointColors(p)
	axes := [2]bool{}
	stackCombo := c.Type == "combo" && c.Stacking == "stacked"
	for _, indexes := range xlsxSeriesGroups(marks, stackCombo) {
		s := marks[indexes[0]]
		axis := 0
		if s.Axis == "secondary" {
			axis = 1
		}
		element := s.Mark + "Chart"
		if s.Mark == "column" || s.Mark == "horizontal" {
			element = "barChart"
		}
		out.WriteString("<c:" + element + ">")
		grouping := "standard"
		if element == "barChart" {
			direction := "col"
			if s.Mark == "horizontal" {
				direction = "bar"
			}
			fmt.Fprintf(out, `<c:barDir val="%s"/>`, direction)
			grouping = "clustered"
		}
		switch c.Stacking {
		case "stacked":
			if !stackCombo || s.Mark == "area" {
				grouping = "stacked"
			}
		case "percent":
			grouping = "percentStacked"
		}
		if s.Mark == "pie" || s.Mark == "doughnut" {
			out.WriteString(`<c:varyColors val="1"/>`)
		} else {
			fmt.Fprintf(out, `<c:grouping val="%s"/>`, grouping)
		}
		for _, i := range indexes {
			writeChartSeries(out, sheet, rng, p, i, marks[i], c, colors)
			if out.Flush() != nil {
				return
			}
		}
		if c.Type == "line" {
			fmt.Fprintf(out, `<c:marker val="%d"/>`, boolInt(!c.HideMarkers))
		}
		if element == "barChart" && grouping != "clustered" {
			out.WriteString(`<c:overlap val="100"/>`)
		}
		if s.Mark == "doughnut" {
			out.WriteString(`<c:holeSize val="50"/>`)
		}
		if s.Mark != "pie" && s.Mark != "doughnut" {
			axes[axis] = true
			fmt.Fprintf(out, `<c:axId val="%d"/><c:axId val="%d"/>`, axis*2+1, axis*2+2)
		}
		out.WriteString("</c:" + element + ">")
	}
	for i, used := range axes {
		if !used {
			continue
		}
		x, y := i*2+1, i*2+2
		side, cross, title := "l", "autoZero", c.PrimaryTitle
		if i == 1 {
			side, cross, title = "r", "max", c.SecondaryTitle
		}
		categorySide := "b"
		if c.Type == "horizontal" {
			categorySide, side = "l", "b"
		}
		if c.Spacing == "elapsed" {
			fmt.Fprintf(out, `<c:dateAx><c:axId val="%d"/><c:scaling><c:orientation val="minMax"/></c:scaling><c:axPos val="b"/><c:numFmt formatCode="yyyy-mm-dd" sourceLinked="0"/><c:crossAx val="%d"/>%s<c:auto val="0"/><c:baseTimeUnit val="days"/></c:dateAx>`, x, y, categoryCrossing(c.Scale))
		} else {
			fmt.Fprintf(out, `<c:catAx><c:axId val="%d"/><c:scaling><c:orientation val="minMax"/></c:scaling><c:delete val="%d"/><c:axPos val="%s"/><c:crossAx val="%d"/>%s</c:catAx>`, x, boolInt(i == 1 && axes[0]), categorySide, y, categoryCrossing(c.Scale))
		}
		fmt.Fprintf(out, `<c:valAx><c:axId val="%d"/>`, y)
		writeScaleLimits(out, c.Scale)
		fmt.Fprintf(out, `<c:axPos val="%s"/>`, side)
		writeScaleGridlines(out, c)
		writeChartTitle(out, title)
		writeScaleNumFmt(out, c)
		fmt.Fprintf(out, `<c:crossAx val="%d"/><c:crosses val="%s"/><c:crossBetween val="between"/></c:valAx>`, x, cross)
	}
}

func writeChartSeries(out *bufio.Writer, sheet string, r Range, p *ChartPreview, i int, s ChartSeries, c Chart, colors map[Cell]string) {
	col := p.columns[i]
	writeSeriesHeader(out, sheet, p, i)
	if s.Color != "" {
		fill := `<a:solidFill><a:srgbClr val="` + s.Color[1:] + `"/></a:solidFill>`
		if s.Mark == "line" {
			fill = "<a:ln>" + fill + "</a:ln>"
		}
		out.WriteString("<c:spPr>" + fill + "</c:spPr>")
	}
	if c.Type == "line" {
		symbol := "circle"
		if c.HideMarkers {
			symbol = "none"
		}
		fmt.Fprintf(out, `<c:marker><c:symbol val="%s"/></c:marker>`, symbol)
	}
	writePointColors(out, c, p, i, colors)
	if s.Trend {
		out.WriteString(`<c:trendline><c:trendlineType val="linear"/></c:trendline>`)
	}
	if s.Error > 0 {
		fmt.Fprintf(out, `<c:errBars><c:errDir val="y"/><c:errBarType val="both"/><c:errValType val="fixedVal"/><c:val val="%s"/></c:errBars>`, strconv.FormatFloat(s.Error, 'g', -1, 64))
	}
	if len(p.elapsed) > 0 {
		writeNumberCache(out, "cat", sheet, p, r.Start.Col, p.elapsed, nil)
	} else if r.Cols() > 1 {
		fmt.Fprintf(out, `<c:cat><c:strRef><c:f>%s</c:f><c:strCache><c:ptCount val="%d"/>`, absoluteChartRef(sheet, p, r.Start.Col, p.firstRow, r.End.Row), p.Rows)
		for row, label := range p.labels {
			if label != "" {
				if _, err := fmt.Fprintf(out, `<c:pt idx="%d"><c:v>%s</c:v></c:pt>`, row, escapeXML(label)); err != nil {
					return
				}
			}
		}
		out.WriteString(`</c:strCache></c:strRef></c:cat>`)
	}
	writeNumberCache(out, "val", sheet, p, col.col, col.values, col.gaps)
	out.WriteString("</c:ser>")
}

func absoluteChartRef(sheet string, p *ChartPreview, column, first, last int) string {
	start, end := p.sourceCell(first, column), p.sourceCell(last, column)
	f := fmt.Sprintf("%s!$%s$%d", QuoteSheet(sheet), ColumnName(start.Col), start.Row+1)
	if start != end {
		f += fmt.Sprintf(":$%s$%d", ColumnName(end.Col), end.Row+1)
	}
	return escapeXML(f)
}

func writeSeriesHeader(out *bufio.Writer, sheet string, p *ChartPreview, i int) {
	col := p.columns[i]
	fmt.Fprintf(out, `<c:ser><c:idx val="%d"/><c:order val="%d"/>`, i, i)
	if p.Header {
		fmt.Fprintf(out, `<c:tx><c:strRef><c:f>%s</c:f><c:strCache><c:ptCount val="1"/><c:pt idx="0"><c:v>%s</c:v></c:pt></c:strCache></c:strRef></c:tx>`, absoluteChartRef(sheet, p, col.col, p.firstRow-1, p.firstRow-1), escapeXML(col.name))
	}
}

func writeNumberCache(out *bufio.Writer, role, sheet string, p *ChartPreview, column int, values []float64, gaps []string) {
	first := p.firstRow
	fmt.Fprintf(out, `<c:%s><c:numRef><c:f>%s</c:f><c:numCache><c:formatCode>General</c:formatCode><c:ptCount val="%d"/>`, role, absoluteChartRef(sheet, p, column, first, first+len(values)-1), len(values))
	for row, value := range values {
		if gaps == nil || gaps[row] == "" {
			fmt.Fprintf(out, `<c:pt idx="%d"><c:v>%s</c:v></c:pt>`, row, strconv.FormatFloat(value, 'g', -1, 64))
		}
	}
	fmt.Fprintf(out, `</c:numCache></c:numRef></c:%s>`, role)
}

func hasMixedSigns(p *ChartPreview) bool {
	for i := 0; i < p.Rows; i++ {
		positive, negative := false, false
		for _, series := range p.columns {
			positive = positive || series.values[i] > 0
			negative = negative || series.values[i] < 0
		}
		if positive && negative {
			return true
		}
	}
	return false
}
