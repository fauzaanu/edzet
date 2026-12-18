package spreadsheets

import (
	"encoding/xml"
	"fmt"
	"math"
	"path"
	"strconv"
	"strings"
)

func xlsxTrue(s string) bool { return s == "1" || s == "true" }

type xlsxSharedSeg struct {
	literal string
	base    Cell
	absCol  bool
	absRow  bool
}

type xlsxSharedFormula struct {
	origin         Cell
	area           Range
	source         string
	compiled       bool
	compiledSource string
	valid          bool
	segs           []xlsxSharedSeg
	tail           string
}

// compileSharedFormula tokenizes a shared formula leader once so follower cells
// can shift references without re-tokenizing.
func compileSharedFormula(origin Cell, area Range, source string) xlsxSharedFormula {
	f := xlsxSharedFormula{origin: origin, area: area, source: source, compiled: true, compiledSource: source}
	if len(source) > MaxCellText*4 {
		return f
	}
	tokens, err := tokenize(source)
	if err != nil {
		return f
	}
	start := 0
	for i, t := range tokens {
		if t.kind == tokColon {
			// Whole rows and columns need a different translation. Fall
			// back to cached values instead of shifting only half a range.
			if i == 0 {
				return f
			}
			if _, err := ParseCell(tokens[i-1].text); err != nil {
				return f
			}
			if _, err := ParseCell(tokens[i+1].text); err != nil {
				return f
			}
		}
		if t.kind != tokIdent || tokens[i+1].kind == tokLParen {
			continue
		}
		ref, absCol, absRow, ok := parseCellRef(t.text)
		if !ok {
			continue
		}
		f.segs = append(f.segs, xlsxSharedSeg{
			literal: source[start:t.start],
			base:    ref,
			absCol:  absCol,
			absRow:  absRow,
		})
		start = t.end
	}
	f.tail = source[start:]
	f.valid = true
	return f
}

// Rewrite only A1 identifiers. Sheet names, quoted text and function names
// such as LOG10 must survive verbatim. Use the cache for unsupported syntax.
func (f xlsxSharedFormula) shift(to Cell) string {
	if !f.compiled || f.compiledSource != f.source {
		f = compileSharedFormula(f.origin, f.area, f.source)
	}
	if !f.valid {
		return ""
	}
	if len(f.segs) == 0 {
		return f.tail
	}
	dCol := to.Col - f.origin.Col
	dRow := to.Row - f.origin.Row
	var out strings.Builder
	out.Grow(len(f.source) + 8)
	var refBuf [24]byte
	for _, seg := range f.segs {
		out.WriteString(seg.literal)
		col := seg.base.Col
		row := seg.base.Row
		if !seg.absCol {
			col += dCol
		}
		if !seg.absRow {
			row += dRow
		}
		if col < 0 || col >= MaxColumns || row < 0 || row >= MaxRows {
			out.WriteString(ErrRef)
			continue
		}
		b := refBuf[:0]
		if seg.absCol {
			b = append(b, '$')
		}
		var colBuf [8]byte
		ci := len(colBuf)
		c := col
		for c >= 0 {
			ci--
			colBuf[ci] = byte('A' + c%26)
			c = c/26 - 1
		}
		b = append(b, colBuf[ci:]...)
		if seg.absRow {
			b = append(b, '$')
		}
		b = strconv.AppendInt(b, int64(row+1), 10)
		out.Write(b)
	}
	out.WriteString(f.tail)
	return out.String()
}

func readPrintTitles(sheet *Sheet, text string) {
	// Excel may include a repeated column range in the same defined name.
	for text != "" {
		name, rest, err := SplitSheetRef(text)
		if err != nil || !strings.EqualFold(name, sheet.Name) {
			return
		}
		var ref string
		ref, text, _ = strings.Cut(rest, ",")
		if r, err := ParseRange(ref); err == nil && r.Start.Row == 0 && r.Cols() == MaxColumns && r.Rows() < MaxRows {
			sheet.Print.RepeatRows = r.Rows()
			return
		}
	}
}

// The editor represents one contiguous range per rule and compares against
// literals. Do not turn references, formulas or disjoint ranges into literals.
func readConditional(d *xml.Decoder, t xml.StartElement, s *Sheet, ref string, styles []Style) error {
	var rule struct {
		Type     string   `xml:"type,attr"`
		ID       string   `xml:"dxfId,attr"`
		Operator string   `xml:"operator,attr"`
		Values   []string `xml:"formula"`
	}
	if err := d.DecodeElement(&rule, &t); err != nil {
		return err
	}
	id, err := strconv.Atoi(rule.ID)
	if err != nil || id < 0 || id >= len(styles) || styles[id] == (Style{}) || rule.Type != "cellIs" || len(rule.Values) == 0 || len(s.Conditional) >= 1024 {
		return nil
	}
	r, err := ParseRange(ref)
	if err != nil {
		return nil
	}
	op := map[string]string{"greaterThan": "gt", "lessThan": "lt", "equal": "eq", "between": "between"}[rule.Operator]
	if op == "" || !xlsxNumber(rule.Values[0]) {
		return nil
	}
	c := Conditional{Range: r.String(), Op: op, Value: rule.Values[0], Style: styles[id]}
	if op == "between" {
		if len(rule.Values) != 2 || !xlsxNumber(rule.Values[1]) {
			return nil
		}
		c.Value2 = rule.Values[1]
	}
	s.Conditional = append(s.Conditional, c)
	return nil
}

func xlsxNumber(s string) bool {
	n, err := strconv.ParseFloat(s, 64)
	return err == nil && !math.IsInf(n, 0) && !math.IsNaN(n)
}

func readValidation(d *xml.Decoder, t xml.StartElement, s *Sheet) error {
	var rule struct {
		Type     string `xml:"type,attr"`
		Ref      string `xml:"sqref,attr"`
		Operator string `xml:"operator,attr"`
		First    string `xml:"formula1"`
		Second   string `xml:"formula2"`
	}
	if err := d.DecodeElement(&rule, &t); err != nil {
		return err
	}
	r, err := ParseRange(rule.Ref)
	if err != nil || len(s.Validation) >= 1024 {
		return nil
	}
	v := Validation{Range: r.String()}
	switch rule.Type {
	case "list":
		if len(rule.First) < 3 || len(rule.First) > 1024 || !strings.HasPrefix(rule.First, "\"") || !strings.HasSuffix(rule.First, "\"") {
			return nil
		}
		v.Type = "list"
		v.Values = strings.Split(strings.ReplaceAll(rule.First[1:len(rule.First)-1], `""`, `"`), ",")
	case "decimal":
		if rule.Operator != "" && rule.Operator != "between" || !xlsxNumber(rule.First) || !xlsxNumber(rule.Second) {
			return nil
		}
		v.Type, v.Min, v.Max = "number", rule.First, rule.Second
	default:
		return nil
	}
	s.Validation = append(s.Validation, v)
	return nil
}

type xlsxDecode func(string, any) error

// Only follow package-local worksheet -> drawing -> chart relationships.
// Optional broken drawings should not make a workbook unreadable.
func chartTargets(part, kind string, decode xlsxDecode) map[string]string {
	var rels struct {
		Items []struct {
			ID     string `xml:"Id,attr"`
			Target string `xml:"Target,attr"`
			Mode   string `xml:"TargetMode,attr"`
			Type   string `xml:"Type,attr"`
		} `xml:"Relationship"`
	}
	dir := path.Dir(part)
	if decode(path.Join(dir, "_rels", path.Base(part)+".rels"), &rels) != nil {
		return nil
	}
	result := map[string]string{}
	for _, r := range rels.Items {
		if r.ID == "" || (r.Mode != "" && r.Mode != "Internal") || !strings.HasSuffix(r.Type, "/"+kind) {
			continue
		}
		target := path.Join(dir, r.Target)
		if strings.HasPrefix(r.Target, "/") {
			target = path.Clean(r.Target[1:])
		}
		if strings.HasPrefix(target, "xl/") {
			result[r.ID] = target
		}
	}
	return result
}

func readCharts(sheet *Sheet, part, id string, decode xlsxDecode) {
	drawing := chartTargets(part, "drawing", decode)[id]
	if drawing == "" {
		return
	}
	type anchor struct {
		ID string `xml:"id,attr"`
	}
	var doc struct {
		Two      []anchor `xml:"twoCellAnchor>graphicFrame>graphic>graphicData>chart"`
		One      []anchor `xml:"oneCellAnchor>graphicFrame>graphic>graphicData>chart"`
		Absolute []anchor `xml:"absoluteAnchor>graphicFrame>graphic>graphicData>chart"`
	}
	if decode(drawing, &doc) != nil {
		return
	}
	targets := chartTargets(drawing, "chart", decode)
	for i, a := range append(append(doc.Two, doc.One...), doc.Absolute...) {
		if i >= 128 {
			return
		}
		target := targets[a.ID]
		if target == "" {
			continue
		}
		var data struct {
			Title []string   `xml:"chart>title>tx>rich>p>r>t"`
			Bar   []xlsxPlot `xml:"chart>plotArea>barChart"`
			Line  []xlsxPlot `xml:"chart>plotArea>lineChart"`
			Pie   []xlsxPlot `xml:"chart>plotArea>pieChart"`
		}
		if decode(target, &data) != nil {
			continue
		}
		plots := append(append(data.Bar, data.Line...), data.Pie...)
		if len(plots) != 1 {
			continue
		}
		chart, ok := plots[0].chart(sheet.Name)
		if !ok {
			continue
		}
		chart.ID = fmt.Sprintf("xlsx-%d", i+1)
		chart.Title = strings.Join(data.Title, "")
		sheet.Charts = append(sheet.Charts, chart)
	}
}

type xlsxPlot struct {
	XMLName xml.Name
	Series  []struct {
		Header  string `xml:"tx>strRef>f"`
		Labels  string `xml:"cat>strRef>f"`
		Numbers string `xml:"cat>numRef>f"`
		Values  string `xml:"val>numRef>f"`
	} `xml:"ser"`
}

// A native chart reads one local rectangle, with labels in its first
// column. Reject separated or cross-sheet series instead of plotting gaps.
func (p xlsxPlot) chart(name string) (Chart, bool) {
	kind := map[string]string{"barChart": "bar", "lineChart": "line", "pieChart": "pie"}[p.XMLName.Local]
	if kind == "" || len(p.Series) == 0 || len(p.Series) > 12 || (kind == "pie" && len(p.Series) > 1) {
		return Chart{}, false
	}
	column := func(text string) (Range, bool) {
		sheet, ref, err := SplitSheetRef(text)
		if err != nil || !strings.EqualFold(sheet, name) {
			return Range{}, false
		}
		r, err := ParseRange(ref)
		return r, err == nil && r.Cols() == 1 && r.Rows() <= 200
	}
	var area Range
	header := true
	for i, ser := range p.Series {
		values, ok := column(ser.Values)
		if !ok {
			return Chart{}, false
		}
		labels := ser.Labels
		if labels == "" {
			labels = ser.Numbers
		}
		if i == 0 {
			area = values
			if labels != "" {
				area.Start.Col--
			} else if len(p.Series) > 1 {
				return Chart{}, false
			}
		}
		if labels != "" {
			cats, ok := column(labels)
			if !ok || cats.Start != area.Start || cats.End.Row != area.End.Row {
				return Chart{}, false
			}
		}
		if values.Start.Row != area.Start.Row || values.End.Row != area.End.Row || values.Start.Col != area.End.Col {
			return Chart{}, false
		}
		if title, ok := column(ser.Header); !ok || title.Rows() != 1 || title.Start.Col != values.Start.Col || title.Start.Row != values.Start.Row-1 {
			header = false
		}
		if i+1 < len(p.Series) {
			area.End.Col++
		}
	}
	if header {
		area.Start.Row--
	}
	return Chart{Type: kind, Range: area.String()}, true
}
