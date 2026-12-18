package spreadsheets

import (
	"bufio"
	"fmt"
	"math"
	"strconv"
	"strings"
)

type xlsxScaling struct {
	Min         *xlsxVal `xml:"min"`
	Max         *xlsxVal `xml:"max"`
	LogBase     *xlsxVal `xml:"logBase"`
	Orientation xlsxVal  `xml:"orientation"`
}

type xlsxValueAxis struct {
	ID        xlsxVal     `xml:"axId"`
	Position  xlsxVal     `xml:"axPos"`
	Title     xlsxTitle   `xml:"title"`
	Scaling   xlsxScaling `xml:"scaling"`
	CrossesAt *xlsxVal    `xml:"crossesAt"`
	Grid      *struct{}   `xml:"majorGridlines"`
	Format    struct {
		Code   string `xml:"formatCode,attr"`
		Linked string `xml:"sourceLinked,attr"`
	} `xml:"numFmt"`
}

func chartScaleCode(s *ChartScale) string {
	if s == nil || s.Format == "" && s.Decimals == nil {
		return ""
	}
	format := s.Format
	if format == "" {
		format = "number"
	}
	if format == "scientific" {
		n := 2
		if s.Decimals != nil {
			n = *s.Decimals
		}
		fraction := ""
		if n > 0 {
			fraction = "." + strings.Repeat("0", n)
		}
		return "0" + fraction + "E+00"
	}
	return NumberFormatCode(Style{Format: format, Decimals: s.Decimals})
}

// Accept only formats with a faithful Edzet mapping. Do not guess at
// arbitrary custom codes or preserve executable workbook fragments.
func (a xlsxValueAxis) bindFormat(s *ChartScale, features map[string]bool) {
	code := a.Format.Code
	if code == "" || strings.EqualFold(code, "General") {
		return
	}
	if a.Format.Linked == "1" || a.Format.Linked == "true" {
		features["linkedAxisFormat"] = true
	}
	for _, format := range []string{"number", "currency", "percent", "scientific"} {
		for n := 0; n <= 6; n++ {
			if chartScaleCode(&ChartScale{Format: format, Decimals: &n}) == code {
				s.Format, s.Decimals = format, &n
				return
			}
		}
	}
	features["axisFormat"] = true
}

func nativeScaleNumber(x *xlsxVal, features map[string]bool) *float64 {
	if x == nil {
		return nil
	}
	v, err := strconv.ParseFloat(x.Value, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		features["invalidAxisNumber"] = true
		return nil
	}
	return &v
}

func supportsValueScale(c Chart) bool {
	return (&ChartScale{}).Validate(c.Type, c.Stacking) == nil
}

func (src xlsxChart) bindScale(c *Chart, features map[string]bool) {
	var crossing *xlsxVal
	for _, g := range src.Plot.Groups {
		if g.XMLName.Local != "catAx" && g.XMLName.Local != "dateAx" {
			continue
		}
		if g.CrossesAt != nil {
			if len(src.Plot.Axes) != 1 || g.CrossAxis.Value == "" || g.CrossAxis.Value != src.Plot.Axes[0].ID.Value || crossing != nil {
				features["crossingAxis"] = true
			} else {
				crossing = g.CrossesAt
			}
		} else if g.Crosses.Value != "" && g.Crosses.Value != "autoZero" && supportsValueScale(*c) {
			features["crossingPosition"] = true
		}
		if g.Scaling.Min != nil || g.Scaling.Max != nil || g.Scaling.LogBase != nil {
			features["categoryScale"] = true
		}
	}
	for _, a := range src.Plot.Axes {
		if a.CrossesAt != nil {
			features["categoryCrossing"] = true
		}
		if a.Scaling.Orientation.Value == "maxMin" {
			features["reverseAxis"] = true
		}
		if len(src.Plot.Axes) != 1 || !supportsValueScale(*c) {
			if crossing != nil || a.Scaling.Min != nil || a.Scaling.Max != nil || a.Scaling.LogBase != nil || (a.Format.Code != "" && a.Format.Code != "General" && a.Format.Linked == "0") {
				features["axisScale"] = true
			}
			continue
		}
		s := &ChartScale{Min: nativeScaleNumber(a.Scaling.Min, features), Max: nativeScaleNumber(a.Scaling.Max, features), Crossing: nativeScaleNumber(crossing, features)}
		if base := nativeScaleNumber(a.Scaling.LogBase, features); base != nil {
			s.LogBase = *base
			if *base == 0 {
				features["invalidLogBase"] = true
			}
		}
		a.bindFormat(s, features)
		if a.Grid == nil {
			s.Grid = "off"
		} else if *s != (ChartScale{}) {
			s.Grid = "on"
		}
		if *s == (ChartScale{}) {
			continue
		}
		if err := s.Validate(c.Type, c.Stacking); err != nil {
			features["axisScale"] = true
			continue
		}
		c.Scale = s
	}
}

// Check explicit limits against the live source cells, never the chart cache.
// Do not evaluate formulas from an untrusted import. The engine rechecks
// edited values and formula results when previewing or exporting the chart.
func checkXLSXScaleSources(wb *Workbook, report *XLSXReport) {
	budget := MaxImportCells
	for _, sheet := range wb.Sheets {
		for i := range sheet.Charts {
			c := &sheet.Charts[i]
			s := c.Scale
			if s == nil || s.Min == nil && s.Max == nil && s.Crossing == nil && s.LogBase == 0 {
				continue
			}
			data := xlsxChartSource(wb, sheet, *c)
			r, cols, _, err := c.chartLayout()
			if data == nil || err != nil {
				continue
			}
			if len(cols) > 1 {
				cols = cols[1:]
			}
			p := ChartPreview{Orientation: c.Orientation}
			unchecked := false
			for row := r.Start.Row + boolInt(c.Headers == "first"); row <= r.End.Row; row++ {
				if budget < len(cols) {
					unchecked = true
					break
				}
				budget -= len(cols)
				for _, col := range cols {
					raw := data.Cells[p.sourceCell(row, col).String()]
					if IsFormula(raw) {
						unchecked = true
						continue
					}
					if v := ParseInput(raw); v.Kind == KindNumber {
						p.include(v.Num)
					}
				}
			}
			if unchecked {
				report.loss(sheet.Name, c.ID, "unchecked_scale", "Recheck numeric bounds after recalculation. Some values could not be checked during import")
				continue
			}
			if _, err := s.Resolve(c.Type, c.Stacking, &p); err != nil {
				report.loss(sheet.Name, c.ID, "axis_scale", err.Error())
				c.Scale = nil
			}
		}
	}
}

func writeScaleLimits(out *bufio.Writer, s *ChartScale) {
	out.WriteString("<c:scaling>")
	if s != nil && s.LogBase != 0 {
		fmt.Fprintf(out, `<c:logBase val="%g"/>`, s.LogBase)
	}
	out.WriteString(`<c:orientation val="minMax"/>`)
	if s != nil {
		if s.Max != nil {
			fmt.Fprintf(out, `<c:max val="%g"/>`, *s.Max)
		}
		if s.Min != nil {
			fmt.Fprintf(out, `<c:min val="%g"/>`, *s.Min)
		}
	}
	out.WriteString("</c:scaling>")
}

func writeScaleGridlines(out *bufio.Writer, c Chart) {
	if supportsValueScale(c) && (c.Scale == nil || c.Scale.Grid != "off") {
		out.WriteString("<c:majorGridlines/>")
	}
}

func writeScaleNumFmt(out *bufio.Writer, c Chart) {
	if code := chartScaleCode(c.Scale); code != "" {
		fmt.Fprintf(out, `<c:numFmt formatCode="%s" sourceLinked="0"/>`, escapeXML(code))
	}
}

// OOXML records the intersection on the other axis.
func categoryCrossing(s *ChartScale) string {
	if s != nil && s.Crossing != nil {
		return fmt.Sprintf(`<c:crossesAt val="%g"/>`, *s.Crossing)
	}
	return `<c:crosses val="autoZero"/>`
}
