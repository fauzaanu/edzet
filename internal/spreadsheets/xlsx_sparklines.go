package spreadsheets

import (
	"bufio"
	"encoding/xml"
	"fmt"
	"math"
	"strconv"
	"strings"
)

const (
	nsSpark        = "http://schemas.microsoft.com/office/spreadsheetml/2009/9/main"
	nsSparkFormula = "http://schemas.microsoft.com/office/excel/2006/main"
	maxXLSXSparks  = 8192
)

type xlsxSpark struct {
	kind, source, target string
	low, high            string
}

func writeSparks(out *bufio.Writer, sparks []xlsxSpark) {
	if len(sparks) == 0 {
		return
	}
	out.WriteString(`<extLst><ext xmlns:x14="` + nsSpark + `" uri="{05C60535-1F16-4fd2-B633-F4F36F0B64E0}"><x14:sparklineGroups xmlns:xm="` + nsSparkFormula + `">`)
	for _, s := range sparks {
		fmt.Fprintf(out, `<x14:sparklineGroup type="%s" displayEmptyCellsAs="gap"`, s.kind)
		if s.low != "" {
			fmt.Fprintf(out, ` minAxisType="custom" maxAxisType="custom" manualMin="%s" manualMax="%s"`, s.low, s.high)
		}
		fmt.Fprintf(out, `><x14:colorSeries rgb="FF346788"/><x14:sparklines><x14:sparkline><xm:f>%s</xm:f><xm:sqref>%s</xm:sqref></x14:sparkline></x14:sparklines></x14:sparklineGroup>`, escapeXML(s.source), s.target)
	}
	out.WriteString(`</x14:sparklineGroups></ext></extLst>`)
}

// Excel stores sparklines in a worksheet extension, not in the host cell.
// Only replace a complete, valid SPARKLINE expression with a native group.
func exportSpark(e *Evaluator, index int, cell Cell, raw string, report *XLSXReport) (xlsxSpark, bool, error) {
	if !IsFormula(raw) || !strings.HasPrefix(strings.ToUpper(strings.TrimSpace(raw[1:])), "SPARKLINE") {
		return xlsxSpark{}, false, nil
	}
	n, err := ParseFormula(raw[1:])
	call, ok := n.(callNode)
	if err != nil || !ok || call.name != "SPARKLINE" {
		return xlsxSpark{}, false, nil
	}
	if report.Sparklines+len(report.Losses) >= maxXLSXSparks {
		return xlsxSpark{}, false, fmt.Errorf("too many XLSX sparklines or conversion losses")
	}
	sheet := e.wb.Sheets[index]
	skipped := func(detail string) (xlsxSpark, bool, error) {
		report.loss(sheet.Name, cell.String(), "sparkline", detail)
		return xlsxSpark{}, false, nil
	}
	if e.Value(index, cell).Kind != KindText {
		return skipped("Invalid sparkline input cannot form a native Excel sparkline")
	}
	var source string
	switch ref := call.args[0].(type) {
	case refNode:
		source = QuoteSheet(e.wb.Sheets[e.resolveSheet(index, ref.sheet, ref.hasSheet)].Name) + "!" + ref.cell.String()
	case rangeNode:
		if ref.whole {
			return skipped("Use an explicit one-dimensional sparkline range")
		}
		source = QuoteSheet(e.wb.Sheets[e.resolveSheet(index, ref.sheet, ref.hasSheet)].Name) + "!" + ref.rng.String()
	default:
		return skipped("A computed reference cannot bind a native Excel sparkline")
	}
	s := xlsxSpark{kind: "line", source: source, target: cell.String()}
	if len(call.args) > 1 {
		text, ok := call.args[1].(textNode)
		if !ok {
			return skipped("A dynamic sparkline type cannot be represented in XLSX")
		}
		switch strings.ToLower(strings.TrimSpace(text.value)) {
		case "line", "column":
			s.kind = strings.ToLower(strings.TrimSpace(text.value))
		case "winloss", "win/loss":
			s.kind = "stacked"
		default:
			return skipped("Excel has no native horizontal stacked bar sparkline")
		}
	}
	if len(call.args) == 4 {
		for i, dest := range []*string{&s.low, &s.high} {
			arg := call.args[i+2]
			literal := arg
			if unary, ok := arg.(unaryNode); ok {
				literal = unary.x
			}
			if _, ok := literal.(numNode); !ok {
				report.loss(sheet.Name, s.target, "sparkline_limit", "Linked sparkline limits become fixed numbers in XLSX")
			}
			value, failure := numberArg(e, index, arg)
			if failure != nil {
				return skipped("Sparkline scale could not be resolved")
			}
			*dest = strconv.FormatFloat(value, 'g', -1, 64)
		}
	}
	report.Sparklines++
	return s, true, nil
}

// Parse only local one-dimensional references. A payload in xm:f is never
// evaluated or pasted verbatim into an Edzet formula.
func (s xlsxSpark) formula(wb *Workbook, sheet string) (string, error) {
	source, ref, err := SplitSheetRef(s.source)
	if err != nil {
		return "", fmt.Errorf("sparkline requires a local sheet range")
	}
	prefix := ""
	if source != "" && !strings.EqualFold(source, sheet) {
		target, _ := wb.Sheet(source)
		if target == nil {
			return "", fmt.Errorf("sparkline source is not in this workbook")
		}
		prefix = QuoteSheet(target.Name) + "!"
	}
	r, err := ParseRange(ref)
	if err != nil || r.Cols() > 1 && r.Rows() > 1 || max(r.Cols(), r.Rows()) > 256 {
		return "", fmt.Errorf("sparkline needs a row or column of at most 256 cells")
	}
	kind := s.kind
	switch kind {
	case "":
		kind = "line"
	case "line", "column":
	case "stacked":
		kind = "winloss"
	default:
		return "", fmt.Errorf("unknown sparkline type")
	}
	formula := `=SPARKLINE(` + prefix + r.String() + `,"` + kind + `"`
	if s.low != "" || s.high != "" {
		a, errA := strconv.ParseFloat(s.low, 64)
		b, errB := strconv.ParseFloat(s.high, 64)
		if errA != nil || errB != nil || math.IsInf(a, 0) || math.IsInf(b, 0) || !(a < b) {
			return "", fmt.Errorf("sparkline limits must be finite and ordered")
		}
		formula += "," + strconv.FormatFloat(a, 'g', -1, 64) + "," + strconv.FormatFloat(b, 'g', -1, 64)
	}
	return formula + ")", nil
}

func readSparkGroup(d *xml.Decoder, start xml.StartElement, wb *Workbook, sheet *Sheet, report *XLSXReport, total *int) error {
	if report.Sparklines+len(report.Losses) >= maxXLSXSparks || len(start.Attr) > 64 {
		return fmt.Errorf("too many XLSX sparkline properties")
	}
	var group xlsxSpark
	for _, a := range start.Attr {
		switch a.Name.Local {
		case "type":
			group.kind = a.Value
		case "manualMin":
			group.low = a.Value
		case "manualMax":
			group.high = a.Value
		case "minAxisType", "maxAxisType":
			if a.Value != "individual" && a.Value != "custom" {
				report.loss(sheet.Name, "", "sparkline_axis", "Shared sparkline bounds require explicit numeric limits")
			}
		case "displayEmptyCellsAs":
			if a.Value != "gap" {
				report.loss(sheet.Name, "", "sparkline_missing", "Only sparkline gaps are supported")
			}
		case "markers", "high", "low", "first", "last", "negative", "displayXAxis", "rightToLeft", "dateAxis", "displayHidden":
			if a.Value == "1" || a.Value == "true" {
				report.loss(sheet.Name, "", "sparkline_style", "Unsupported sparkline setting "+a.Name.Local)
			}
		}
	}
	for {
		token, err := d.Token()
		if err != nil {
			return err
		}
		switch t := token.(type) {
		case xml.EndElement:
			if t.Name == start.Name {
				return nil
			}
		case xml.StartElement:
			if t.Name.Space != nsSpark || t.Name.Local != "sparkline" {
				continue
			}
			if report.Sparklines+len(report.Losses) >= maxXLSXSparks {
				return fmt.Errorf("too many XLSX sparklines or conversion losses")
			}
			var item struct {
				Source string `xml:"http://schemas.microsoft.com/office/excel/2006/main f"`
				Target string `xml:"http://schemas.microsoft.com/office/excel/2006/main sqref"`
			}
			if err := d.DecodeElement(&item, &t); err != nil {
				return err
			}
			cell, err := ParseCell(item.Target)
			if err != nil {
				return fmt.Errorf("invalid sparkline target")
			}
			if sheet.Cells[cell.String()] != "" {
				report.loss(sheet.Name, cell.String(), "sparkline_target", "Occupied sparkline target preserved")
				continue
			}
			group.source = item.Source
			formula, err := group.formula(wb, sheet.Name)
			if err != nil {
				report.loss(sheet.Name, cell.String(), "sparkline", err.Error())
				continue
			}
			if *total++; *total > MaxImportCells {
				return fmt.Errorf("more than %d cells", MaxImportCells)
			}
			sheet.Cells[cell.String()] = formula
			report.Sparklines++
		}
	}
}
