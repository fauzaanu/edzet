package spreadsheets

import (
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"slices"
	"strconv"
	"strings"
)

type xlsxOpen func(string) (io.ReadCloser, error)

// Follow only the two local, typed edges from a worksheet to its charts.
// Neither external URLs nor targets outside xl/ are ever dereferenced.
func drawingRelationships(open xlsxOpen, owner, kind string) (map[string]string, error) {
	var rels struct {
		XMLName xml.Name `xml:"Relationships"`
		Items   []struct {
			ID     string `xml:"Id,attr"`
			Type   string `xml:"Type,attr"`
			Target string `xml:"Target,attr"`
			Mode   string `xml:"TargetMode,attr"`
		} `xml:"Relationship"`
	}
	name := path.Join(path.Dir(owner), "_rels", path.Base(owner)+".rels")
	if _, err := decodeDrawingPart(open, name, &rels); err != nil {
		return nil, err
	}
	targets := map[string]string{}
	for _, rel := range rels.Items {
		if rel.Type != nsRelationships+"/"+kind {
			continue
		}
		if rel.ID == "" || targets[rel.ID] != "" || rel.Mode != "" && rel.Mode != "Internal" || strings.ContainsAny(rel.Target, "\\:#?%") {
			return nil, fmt.Errorf("invalid or external %s relationship", kind)
		}
		target := path.Join(path.Dir(owner), rel.Target)
		if strings.HasPrefix(rel.Target, "/") {
			target = strings.TrimPrefix(rel.Target, "/")
		}
		if path.Clean(target) != target || !strings.HasPrefix(target, "xl/") || path.Ext(target) != ".xml" {
			return nil, fmt.Errorf("invalid %s target", kind)
		}
		targets[rel.ID] = target
	}
	return targets, nil
}

// Count structural elements before the decoder can allocate slices. Cached
// points remain untrusted and are skipped. Live cell references are authoritative.
type chartTokens struct {
	d                                                     *xml.Decoder
	depth, series, anchors, relationships, groups, points int
	features                                              map[string]bool
}

func (r *chartTokens) Token() (xml.Token, error) {
	tok, err := r.d.Token()
	if err != nil {
		return tok, err
	}
	if r.d.InputOffset() > maxChartXML {
		return nil, fmt.Errorf("chart XML exceeds %d MiB", maxChartXML>>20)
	}
	switch t := tok.(type) {
	case xml.StartElement:
		r.depth++
		switch t.Name.Local {
		case "ser":
			r.series++
		case "oneCellAnchor", "twoCellAnchor", "absoluteAnchor":
			r.anchors++
		case "Relationship":
			r.relationships++
		case "dPt":
			r.points++
			r.features["dPt"] = true
		case "AlternateContent", "extLst", "dLbls", "externalData", "pivotSource", "manualLayout", "pictureOptions", "gradFill", "pattFill", "majorUnit", "minorUnit", "minorGridlines", "dispEq", "dispRSqr", "intercept", "forward", "backward", "explosion", "trendlineLbl":
			r.features[t.Name.Local] = true
		case "dispBlanksAs", "smooth", "symbol", "holeSize":
			for _, attr := range t.Attr {
				if attr.Name.Local == "val" {
					if t.Name.Local == "dispBlanksAs" && attr.Value != "gap" || t.Name.Local == "smooth" && attr.Value != "0" && attr.Value != "false" || t.Name.Local == "symbol" && attr.Value != "none" || t.Name.Local == "holeSize" && attr.Value != "50" {
						r.features[t.Name.Local] = true
					}
				}
			}
		}
		if r.depth <= 4 {
			r.groups++
		}
		if r.points > MaxChartCells || r.depth > 64 || r.series > MaxChartSeries || r.anchors > maxXLSXCharts || r.relationships > maxXLSXParts || r.groups > maxXLSXParts*4 {
			return nil, fmt.Errorf("excessive XLSX drawing structure")
		}
	case xml.EndElement:
		r.depth--
	case xml.Directive:
		return nil, fmt.Errorf("directives are not allowed in chart XML")
	}
	return tok, nil
}

func decodeDrawingPart(open xlsxOpen, name string, value any) (map[string]bool, error) {
	reader, err := open(name)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	tokens := &chartTokens{d: xml.NewDecoder(io.LimitReader(reader, maxChartXML+1)), features: map[string]bool{}}
	d := xml.NewTokenDecoder(tokens)
	if err := d.Decode(value); err != nil {
		return nil, err
	}
	for {
		t, err := d.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if _, ok := t.(xml.StartElement); ok {
			return nil, fmt.Errorf("extra XML root in drawing")
		}
	}
	return tokens.features, nil
}

func readDrawings(open xlsxOpen, owner, id string, sheet *Sheet, sources []xlsxSourceSheet, report *XLSXReport) error {
	targets, err := drawingRelationships(open, owner, "drawing")
	if err != nil {
		return err
	}
	drawing := targets[id]
	if drawing == "" {
		return fmt.Errorf("missing drawing relationship")
	}
	var doc struct {
		XMLName xml.Name     `xml:"http://schemas.openxmlformats.org/drawingml/2006/spreadsheetDrawing wsDr"`
		Anchors []xlsxAnchor `xml:",any"`
	}
	if _, err := decodeDrawingPart(open, drawing, &doc); err != nil {
		return err
	}
	var charts map[string]string
	ids := map[string]bool{}
	for i, anchor := range doc.Anchors {
		if anchor.Frame.Chart == nil {
			continue // Images and shapes can share this drawing.
		}
		rid := anchor.Frame.Chart.ID
		if rid == "" {
			return fmt.Errorf("chart has no relationship ID")
		}
		if charts == nil {
			charts, err = drawingRelationships(open, drawing, "chart")
			if err != nil {
				return err
			}
		}
		if charts[rid] == "" {
			return fmt.Errorf("missing chart relationship")
		}
		if report.Charts >= maxXLSXCharts || len(report.Losses) > maxXLSXCharts*8 {
			return fmt.Errorf("too many XLSX charts or unsupported properties")
		}
		var source xlsxChart
		features, err := decodeDrawingPart(open, charts[rid], &source)
		if err != nil {
			return err
		}
		name := anchor.Frame.NonVisual.Name
		rowName, hint := strings.CutPrefix(name, "Edzet rows ")
		if hint {
			name = "Edzet " + rowName
		}
		id, theme, combo := chartDrawingIdentity(name, fmt.Sprintf("xlsx-%d", i+1))
		if ids[id] {
			return fmt.Errorf("duplicate chart identity")
		}
		ids[id] = true
		chart := Chart{Schema: ChartSchema, ID: id, Theme: theme, Title: source.Title.text(), Description: anchor.Frame.NonVisual.Description}
		if hint {
			chart.Orientation = "rows"
		}
		if !anchor.valid() {
			report.loss(sheet.Name, id, "anchor", "Unsupported anchor, using a default position")
		} else {
			raw, err := json.Marshal(anchor)
			if err != nil {
				return err
			}
			chart.Extra = map[string]any{xlsxAnchorKey: string(raw)}
		}
		if source.Style != nil {
			if nativeChartStyle(source.Style.Value) == 0 {
				features["style"] = true
			} else {
				if chart.Extra == nil {
					chart.Extra = map[string]any{}
				}
				chart.Extra[xlsxStyleKey] = source.Style.Value
			}
		}
		if source.Title.Formula != "" {
			features["linkedTitle"] = true
		}
		data, err := source.sourceSheet(sources)
		if err != nil {
			report.loss(sheet.Name, id, "binding", err.Error())
			continue
		}
		if data.sheet != sheet {
			chart.SourceSheet = data.sheet.Name
		}
		if err := source.bind(&chart, data.name, features, combo); err != nil {
			report.loss(sheet.Name, id, "binding", err.Error())
			continue
		}
		source.bindPoints(&chart, data.sheet, data.name, features)
		source.bindScale(&chart, features)
		if err := ValidateChart(chart); err != nil {
			report.loss(sheet.Name, id, "invalid_chart", err.Error())
			continue
		}
		for _, feature := range sortedFeatures(features) {
			report.loss(sheet.Name, id, "property", "Unsupported chart property "+feature)
		}
		sheet.Charts = append(sheet.Charts, chart)
		report.Charts++
	}
	return nil
}

func sortedFeatures(features map[string]bool) []string {
	names := make([]string, 0, len(features))
	for name := range features {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func chartFormula(formula, sheet string) (Range, error) {
	return chartRole(formula, sheet, false)
}

func (src xlsxChart) bind(c *Chart, sheet string, features map[string]bool, comboHint bool) error {
	for _, g := range src.Plot.Groups {
		if g.XMLName.Local == "scatterChart" || g.XMLName.Local == "bubbleChart" {
			return src.bindXY(c, sheet, g, features)
		}
	}
	axes := map[string]string{}
	combo := false
	for _, axis := range src.Plot.Axes {
		if axis.Title.Formula != "" {
			features["linkedTitle"] = true
		}
		if axis.Position.Value == "r" {
			axes[axis.ID.Value] = "secondary"
			c.SecondaryTitle = axis.Title.text()
			combo = true
		} else {
			axes[axis.ID.Value] = "primary"
			c.PrimaryTitle = axis.Title.text()
			if c.PrimaryTitle != "" {
				combo = true
			}
		}
	}
	var r Range
	var hasCategory, hasHeader bool
	var series []ChartSeries
	var order []string
	var stacks nativeAreaStacks
	mixedMarks := false
	hiddenMarkers := 0
	lineSeries := 0
	unsupportedSymbol := false
	for _, g := range src.Plot.Groups {
		var mark string
		switch g.XMLName.Local {
		case "barChart":
			switch g.Direction.Value {
			case "col":
				mark = "column"
			case "bar":
				mark = "horizontal"
			default:
				return fmt.Errorf("bar chart has no recognized orientation")
			}
		case "doughnutChart":
			mark = "doughnut"
		case "pieChart":
			mark = "pie"
		case "lineChart":
			mark = "line"
		case "areaChart":
			mark = "area"
		case "dateAx":
			c.Spacing = "elapsed"
			if g.BaseTimeUnit.Value != "" && g.BaseTimeUnit.Value != "days" {
				features["baseTimeUnit"] = true
			}
			continue
		case "layout", "catAx", "spPr", "extLst":
			continue
		default:
			return fmt.Errorf("unsupported chart family or coordinate system")
		}
		stacking := ""
		switch g.Grouping.Value {
		case "stacked":
			stacking = "stacked"
		case "percentStacked":
			stacking = "percent"
		case "standard", "clustered", "":
		default:
			return fmt.Errorf("unsupported chart grouping")
		}
		if stacking != "" {
			c.Stacking = stacking
		}
		if c.Type == "" {
			c.Type = mark
		} else if c.Type != mark {
			if mark == "pie" || c.Type == "pie" || mark == "doughnut" || c.Type == "doughnut" || mark == "horizontal" || c.Type == "horizontal" {
				return fmt.Errorf("circular and horizontal charts cannot be combined")
			}
			mixedMarks = true
			combo = true
		}
		axis := "primary"
		for _, a := range g.AxisIDs {
			if name, ok := axes[a.Value]; ok {
				axis = name
			}
		}
		if err := stacks.record(mark, axis, stacking, len(g.Series)); err != nil {
			return err
		}
		for _, s := range g.Series {
			if mark == "line" {
				lineSeries++
				switch s.Symbol.Value {
				case "none":
					hiddenMarkers++
				case "":
					if g.Marker.Value == "0" || g.Marker.Value == "false" {
						hiddenMarkers++
					}
				case "circle", "auto":
				default:
					unsupportedSymbol = true
				}
			}
			if len(series) == 0 && s.rowBinding() {
				c.Orientation = "rows"
			}
			rows := c.Orientation == "rows"
			values, err := chartRole(s.Values, sheet, rows)
			if err != nil {
				return err
			}
			cat := s.Categories
			if cat == "" {
				cat = s.NumericCategories
			}
			if len(series) == 0 {
				r = values
				hasCategory = cat != ""
				hasHeader = s.Header != ""
				if hasCategory {
					cats, err := chartRole(cat, sheet, rows)
					if err != nil {
						return err
					}
					r.Start.Col = cats.Start.Col
				}
				if hasHeader {
					r.Start.Row--
				}
				if r.Start.Row < 0 || r.Start.Col < 0 {
					return fmt.Errorf("invalid source rectangle")
				}
			} else if hasCategory != (cat != "") || hasHeader != (s.Header != "") || !hasCategory {
				return fmt.Errorf("series require consistent headers and a shared category column")
			}
			first := r.Start.Row + boolInt(hasHeader)
			if values.Start.Row != first || values.End.Row != r.End.Row {
				return fmt.Errorf("series use different row bounds")
			}
			if hasCategory {
				cats, err := chartRole(cat, sheet, rows)
				if err != nil || cats.Start.Col != r.Start.Col || cats.Start.Row != first || cats.End.Row != r.End.Row {
					return fmt.Errorf("category references do not align")
				}
			}
			if hasHeader {
				header, err := chartRole(s.Header, sheet, rows)
				if err != nil || header.Start.Col != values.Start.Col || header.Start.Row != r.Start.Row || header.Rows() != 1 {
					return fmt.Errorf("series header must reference the preceding row")
				}
			}
			if s.Name != "" {
				features["literalSeriesName"] = true
			}
			r.End.Col = max(r.End.Col, values.Start.Col)
			cfg := ChartSeries{Column: ColumnName(values.Start.Col), Axis: axis, Mark: mark}
			if rows {
				if values.Start.Col != r.Start.Col+boolInt(hasCategory)+len(series) {
					return fmt.Errorf("row series must use consecutive rows in source order")
				}
				cfg.Column = strconv.Itoa(values.Start.Col + 1)
			}
			paletteIndex := len(series)
			if index, err := strconv.Atoi(s.Order.Value); err == nil && index >= 0 && index < MaxChartSeries {
				paletteIndex = index
			}
			if color := s.Fill.Value + s.Stroke.Value; color != "" && !(c.Theme != "" && strings.EqualFold("#"+color, c.ThemeColor(paletteIndex))) {
				if chartHex.MatchString("#"+color) && mark != "pie" {
					cfg.Color = "#" + color
					combo = true
				} else {
					features["color"] = true
				}
			}
			if s.Trend.Value != "" {
				if s.Trend.Value == "linear" && mark != "pie" {
					cfg.Trend = true
					combo = true
				} else {
					features["trendline"] = true
				}
			}
			if s.ErrorType.Value != "" {
				n, err := strconv.ParseFloat(s.Error.Value, 64)
				if err == nil && n > 0 && s.ErrorType.Value == "fixedVal" && s.ErrorCenter.Value == "both" && mark != "pie" {
					cfg.Error = n
					combo = true
				} else {
					features["errorBars"] = true
				}
			}
			if mark == "area" && stacking == "stacked" && (cfg.Error != 0 || cfg.Trend) {
				features["stackedAreaOverlay"] = true
				cfg.Error, cfg.Trend = 0, false
			}
			order = append(order, s.Order.Value)
			series = append(series, cfg)
		}
	}
	if len(series) == 0 || (c.Type == "pie" || c.Type == "doughnut") && len(series) != 1 {
		return fmt.Errorf("unsupported or empty chart series")
	}
	if stacks.otherStack && mixedMarks {
		return fmt.Errorf("only area groups may stack within a combination chart")
	}
	stackedCombo := len(stacks.groups) > 0 && stacks.largest >= 2 && (combo || comboHint)
	if mixedMarks && len(stacks.groups) > 0 && !stackedCombo {
		return fmt.Errorf("a combination requires two stacked areas on a shared axis")
	}
	if stackedCombo {
		series = orderedStackSeries(series, order)
		combo = true
	}
	var columns []int
	if hasCategory {
		columns = append(columns, r.Start.Col)
	}
	for i, s := range series {
		col := ColumnIndex(s.Column)
		if c.Orientation == "rows" {
			col = r.Start.Col + boolInt(hasCategory) + i
		}
		if len(columns) > 0 && col <= columns[len(columns)-1] {
			return fmt.Errorf("series require distinct source columns in increasing order")
		}
		columns = append(columns, col)
	}
	if r.Rows() > MaxChartCells/len(columns) {
		return fmt.Errorf("chart source exceeds the supported range size")
	}
	// Native single-mark combo charts look identical to a plain chart.
	// Only honor the drawing name for compatible axis and mark types.
	if comboHint && c.Stacking == "" && (c.Type == "column" || c.Type == "line" || c.Type == "area") {
		combo = true
	}
	if mixedMarks && c.Orientation == "rows" {
		return fmt.Errorf("combination charts require vertical source columns")
	}
	if combo && (c.Orientation == "rows" || c.Spacing == "elapsed" || c.Stacking != "" && !stackedCombo || c.Type == "horizontal" || c.Type == "doughnut") {
		features["seriesOverrides"] = true
		c.PrimaryTitle, c.SecondaryTitle = "", ""
		combo = false
	}
	if combo {
		c.Type = "combo"
		c.Series = series
	}
	if c.Type == "line" {
		if !unsupportedSymbol {
			delete(features, "symbol")
		}
		c.HideMarkers = hiddenMarkers == lineSeries
		if hiddenMarkers > 0 && !c.HideMarkers {
			features["mixedLineMarkers"] = true
		}
	}
	if c.Spacing == "elapsed" && (!hasCategory || (c.Type != "line" && c.Type != "area")) {
		return fmt.Errorf("date axes require a line or area chart with a date source")
	}
	if c.Orientation == "rows" {
		c.Range = transposeXLSXRange(r).String()
	} else {
		c.Range = chartSourceName(r, columns)
	}
	c.Headers = "none"
	if hasHeader {
		c.Headers = "first"
	}
	return nil
}

// Check source signs without evaluating formulas from an untrusted workbook.
// Count repeated references against one workbook-wide inspection budget.
func checkXLSXStackSources(wb *Workbook, report *XLSXReport) {
	budget := MaxImportCells
	for _, sheet := range wb.Sheets {
		for _, c := range sheet.Charts {
			area := c.Type == "combo" && c.Stacking == "stacked"
			if !area && c.Stacking != "percent" {
				continue
			}
			data := xlsxChartSource(wb, sheet, c)
			r, cols, _, err := c.chartLayout()
			layout := ChartPreview{Orientation: c.Orientation}
			if data == nil || err != nil || len(cols) < 3 {
				continue
			}
			axes := map[int]int{}
			if area {
				axes = stackedAreaAxes(c)
			} else {
				for _, col := range cols[1:] {
					axes[col] = 0
				}
			}
			uncertain, mixed := false, false
			for row := r.Start.Row + boolInt(c.Headers == "first"); row <= r.End.Row && !mixed; row++ {
				if budget < len(axes) {
					uncertain = true
					break
				}
				budget -= len(axes)
				var signs stackSigns
				for col, axis := range axes {
					raw := data.Cells[layout.sourceCell(row, col).String()]
					if IsFormula(raw) {
						uncertain = true
						continue
					}
					if v := ParseInput(raw); v.Kind == KindNumber && signs.mixed(axis, v.Num) {
						mixed = true
						break
					}
				}
			}
			switch {
			case area && mixed:
				report.loss(sheet.Name, c.ID, "signed_area", "Edzet stacks positive and negative areas separately. Check mixed-sign baselines against the source spreadsheet")
			case area && uncertain:
				report.loss(sheet.Name, c.ID, "unchecked_area", "Check stacked area baselines after recalculation. Some values could not be checked for mixed signs during import")
			case mixed:
				report.loss(sheet.Name, c.ID, "signed_percent", "Edzet normalizes signs separately. Check the source spreadsheet's percentage denominators")
			case uncertain:
				report.loss(sheet.Name, c.ID, "unchecked_percent", "Check percentage denominators after recalculation. Some values could not be checked for mixed signs during import")
			}
		}
	}
}
