package spreadsheets

import (
	"archive/zip"
	"bufio"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
)

// XLSX is written and read with archive/zip and encoding/xml only. Cell text
// is written inline (t="inlineStr") so sheets stream row by row without a
// shared string table. Formulas keep their text and a cached value.

const (
	nsMain          = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
	nsRelationships = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	nsPackageRels   = "http://schemas.openxmlformats.org/package/2006/relationships"
	relWorksheet    = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet"
	relStyles       = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles"
	relOfficeDoc    = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument"
	defaultColWidth = 96 // pixels, the grid's default
)

// WriteXLSX writes a workbook as an Office Open XML spreadsheet.
func WriteXLSX(w io.Writer, wb *Workbook) error {
	report, err := WriteXLSXWithReport(w, wb)
	if err != nil {
		return err
	}
	return report.strict()
}

// WriteXLSXWithReport returns a loss ledger for callers that review the
// conversion before publishing the generated archive.
func WriteXLSXWithReport(w io.Writer, wb *Workbook) (XLSXReport, error) {
	report := XLSXReport{Losses: []XLSXLoss{}}
	err := writeXLSX(w, wb, &report)
	return report, err
}

func writeXLSX(w io.Writer, wb *Workbook, report *XLSXReport) error {
	z := zip.NewWriter(w)
	styles := newStyleTable()
	e := NewEvaluator(wb)
	var drawings strings.Builder
	drawingBudget := maxXLSXTotal
	for i := range wb.Sheets {
		for _, a := range wb.Sheets[i].Analyses {
			report.loss(wb.Sheets[i].Name, a.ID, "analysis_recipe", "Saved analysis recipes are omitted. The source cells are exported")
		}
		if len(wb.Sheets[i].Charts) > 0 {
			if err := writeDrawings(z, wb, i, &drawings, report, &drawingBudget); err != nil {
				return err
			}
		}
		if err := writeSheetPart(z, e, wb, i, styles, report); err != nil {
			return err
		}
	}
	parts := []struct{ name, body string }{
		{"[Content_Types].xml", contentTypes(len(wb.Sheets), drawings.String())},
		{"_rels/.rels", xml.Header + `<Relationships xmlns="` + nsPackageRels + `"><Relationship Id="rId1" Type="` + relOfficeDoc + `" Target="xl/workbook.xml"/></Relationships>`},
		{"xl/workbook.xml", workbookPart(wb)},
		{"xl/_rels/workbook.xml.rels", workbookRels(len(wb.Sheets))},
		{"xl/styles.xml", styles.xml()},
	}
	for _, part := range parts {
		file, err := z.Create(part.name)
		if err != nil {
			return err
		}
		if _, err := io.WriteString(file, part.body); err != nil {
			return err
		}
	}
	return z.Close()
}

func contentTypes(sheets int, drawings string) string {
	var out strings.Builder
	out.WriteString(xml.Header + `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
		`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
		`<Default Extension="xml" ContentType="application/xml"/>` +
		`<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>` +
		`<Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>`)
	for i := 1; i <= sheets; i++ {
		fmt.Fprintf(&out, `<Override PartName="/xl/worksheets/sheet%d.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>`, i)
	}
	out.WriteString(drawings)
	out.WriteString(`</Types>`)
	return out.String()
}

func workbookPart(wb *Workbook) string {
	var out strings.Builder
	out.WriteString(xml.Header + `<workbook xmlns="` + nsMain + `" xmlns:r="` + nsRelationships + `">`)
	fmt.Fprintf(&out, `<bookViews><workbookView activeTab="%d"/></bookViews><sheets>`, wb.Active)
	for i, sheet := range wb.Sheets {
		fmt.Fprintf(&out, `<sheet name="%s" sheetId="%d" r:id="rId%d"/>`, escapeXML(sheet.Name), i+1, i+1)
	}
	out.WriteString(`</sheets>`)
	var names strings.Builder
	for i, sheet := range wb.Sheets {
		if sheet.Print.RepeatRows > 0 {
			fmt.Fprintf(&names, `<definedName name="_xlnm.Print_Titles" localSheetId="%d">%s!$1:$%d</definedName>`, i, escapeXML(QuoteSheet(sheet.Name)), sheet.Print.RepeatRows)
		}
	}
	if names.Len() > 0 {
		out.WriteString(`<definedNames>` + names.String() + `</definedNames>`)
	}
	out.WriteString(`</workbook>`)
	return out.String()
}

func workbookRels(sheets int) string {
	var out strings.Builder
	out.WriteString(xml.Header + `<Relationships xmlns="` + nsPackageRels + `">`)
	for i := 1; i <= sheets; i++ {
		fmt.Fprintf(&out, `<Relationship Id="rId%d" Type="%s" Target="worksheets/sheet%d.xml"/>`, i, relWorksheet, i)
	}
	fmt.Fprintf(&out, `<Relationship Id="rId%d" Type="%s" Target="styles.xml"/></Relationships>`, sheets+1, relStyles)
	return out.String()
}

func writeSheetPart(z *zip.Writer, e *Evaluator, wb *Workbook, index int, styles *styleTable, report *XLSXReport) error {
	sheet := wb.Sheets[index]
	part, err := z.Create(fmt.Sprintf("xl/worksheets/sheet%d.xml", index+1))
	if err != nil {
		return err
	}
	out := bufio.NewWriterSize(part, 64<<10)
	out.WriteString(xml.Header + `<worksheet xmlns="` + nsMain + `" xmlns:r="` + nsRelationships + `">`)
	if sheet.Print.FitWidth {
		out.WriteString(`<sheetPr><pageSetUpPr fitToPage="1"/></sheetPr>`)
	}
	out.WriteString(`<sheetViews><sheetView workbookViewId="0"`)
	if sheet.RTL {
		out.WriteString(` rightToLeft="1"`)
	}
	if index == wb.Active {
		out.WriteString(` tabSelected="1"`)
	}
	out.WriteString(`>`)
	if f := sheet.Freeze; f.Rows > 0 || f.Cols > 0 {
		pane := "bottomRight"
		switch {
		case f.Rows == 0:
			pane = "topRight"
		case f.Cols == 0:
			pane = "bottomLeft"
		}
		out.WriteString(`<pane`)
		if f.Cols > 0 {
			fmt.Fprintf(out, ` xSplit="%d"`, f.Cols)
		}
		if f.Rows > 0 {
			fmt.Fprintf(out, ` ySplit="%d"`, f.Rows)
		}
		fmt.Fprintf(out, ` topLeftCell="%s" activePane="%s" state="frozen"/>`, Cell{f.Rows, f.Cols}.String(), pane)
	}
	out.WriteString(`</sheetView></sheetViews><sheetFormatPr defaultRowHeight="15"/>`)
	if len(sheet.Cols) > 0 {
		type width struct{ col, px int }
		var widths []width
		for letters, px := range sheet.Cols {
			if col := ColumnIndex(letters); col >= 0 && px > 0 {
				widths = append(widths, width{col, px})
			}
		}
		sort.Slice(widths, func(i, j int) bool { return widths[i].col < widths[j].col })
		if len(widths) > 0 {
			out.WriteString(`<cols>`)
			for _, item := range widths {
				fmt.Fprintf(out, `<col min="%d" max="%d" width="%s" customWidth="1"/>`, item.col+1, item.col+1,
					strconv.FormatFloat(math.Round(float64(item.px)/7*100)/100, 'f', -1, 64))
			}
			out.WriteString(`</cols>`)
		}
	}
	out.WriteString(`<sheetData>`)
	positions := e.index(index).cells
	styled := map[Cell]Style{}
	for ref, style := range sheet.Styles {
		if cell, err := ParseCell(ref); err == nil {
			styled[cell] = style
			if sheet.Cells[ref] == "" {
				positions = append(positions, cell)
			}
		}
	}
	sort.Slice(positions, func(i, j int) bool {
		a, b := positions[i], positions[j]
		return a.Row < b.Row || a.Row == b.Row && a.Col < b.Col
	})
	var sparks []xlsxSpark
	row := -1
	for _, cell := range positions {
		if cell.Row != row {
			if row >= 0 {
				out.WriteString(`</row>`)
			}
			row = cell.Row
			fmt.Fprintf(out, `<row r="%d"`, row+1)
			if px := sheet.Rows[strconv.Itoa(row+1)]; px > 0 {
				fmt.Fprintf(out, ` ht="%s" customHeight="1"`, strconv.FormatFloat(float64(px)*0.75, 'f', -1, 64))
			}
			out.WriteString(`>`)
		}
		spark, ok, err := exportSpark(e, index, cell, sheet.Cells[cell.String()], report)
		if err != nil {
			return err
		}
		if ok {
			sparks = append(sparks, spark)
		}
		writeCell(out, e, sheet, index, cell, styles.index(styled[cell]), ok)
	}
	if row >= 0 {
		out.WriteString(`</row>`)
	}
	out.WriteString(`</sheetData>`)
	if sheet.Print.FitWidth {
		out.WriteString(`<pageSetup fitToWidth="1" fitToHeight="0"/>`)
	}
	if len(sheet.Charts) > 0 {
		out.WriteString(`<drawing r:id="rId1"/>`)
	}
	writeSparks(out, sparks)
	out.WriteString(`</worksheet>`)
	return out.Flush()
}

func writeCell(out *bufio.Writer, e *Evaluator, sheet *Sheet, index int, cell Cell, style int, spark bool) {
	raw := sheet.Cells[cell.String()]
	fmt.Fprintf(out, `<c r="%s"`, cell.String())
	if style > 0 {
		fmt.Fprintf(out, ` s="%d"`, style)
	}
	if raw == "" || spark {
		out.WriteString(`/>`)
		return
	}
	value := e.Value(index, cell)
	if IsFormula(raw) {
		formula := `<f>` + escapeXML(raw[1:]) + `</f>`
		switch value.Kind {
		case KindNumber:
			fmt.Fprintf(out, `>%s<v>%s</v></c>`, formula, strconv.FormatFloat(value.Num, 'g', -1, 64))
		case KindBool:
			fmt.Fprintf(out, ` t="b">%s<v>%d</v></c>`, formula, boolInt(value.Bool))
		case KindError:
			fmt.Fprintf(out, ` t="e">%s<v>%s</v></c>`, formula, escapeXML(value.Text))
		default:
			fmt.Fprintf(out, ` t="str">%s<v>%s</v></c>`, formula, escapeXML(value.Text))
		}
		return
	}
	switch value.Kind {
	case KindNumber:
		fmt.Fprintf(out, `><v>%s</v></c>`, strconv.FormatFloat(value.Num, 'g', -1, 64))
	case KindBool:
		fmt.Fprintf(out, ` t="b"><v>%d</v></c>`, boolInt(value.Bool))
	case KindError:
		fmt.Fprintf(out, ` t="e"><v>%s</v></c>`, escapeXML(value.Text))
	default:
		fmt.Fprintf(out, ` t="inlineStr"><is><t xml:space="preserve">%s</t></is></c>`, escapeXML(value.Text))
	}
}

func escapeXML(text string) string {
	var out strings.Builder
	for _, r := range text {
		// XML 1.0 forbids most control characters even when escaped.
		if r < 0x20 && r != '\t' && r != '\n' && r != '\r' || r == 0xFFFE || r == 0xFFFF {
			continue
		}
		switch r {
		case '&':
			out.WriteString("&amp;")
		case '<':
			out.WriteString("&lt;")
		case '>':
			out.WriteString("&gt;")
		case '"':
			out.WriteString("&quot;")
		default:
			out.WriteRune(r)
		}
	}
	return out.String()
}

// styleTable collects the distinct cell styles of a workbook as XLSX
// fonts, fills, borders, number formats and cell formats.
type styleTable struct {
	keys    map[string]int
	xfs     []string
	fonts   []string
	fills   []string
	borders []string
	formats map[string]int
	order   []string
}

func newStyleTable() *styleTable {
	return &styleTable{
		keys:    map[string]int{"": 0},
		xfs:     []string{`<xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/>`},
		fonts:   []string{`<font><sz val="11"/><name val="Calibri"/></font>`},
		fills:   []string{`<fill><patternFill patternType="none"/></fill>`, `<fill><patternFill patternType="gray125"/></fill>`},
		borders: []string{`<border><left/><right/><top/><bottom/><diagonal/></border>`},
		formats: map[string]int{},
	}
}

func lookupOrAdd(list *[]string, item string) int {
	for i, existing := range *list {
		if existing == item {
			return i
		}
	}
	*list = append(*list, item)
	return len(*list) - 1
}

func argb(color string) string {
	color = strings.TrimPrefix(strings.TrimSpace(color), "#")
	if len(color) == 3 {
		color = string([]byte{color[0], color[0], color[1], color[1], color[2], color[2]})
	}
	if len(color) != 6 {
		return ""
	}
	if _, err := strconv.ParseUint(color, 16, 32); err != nil {
		return ""
	}
	return "FF" + strings.ToUpper(color)
}

// NumberFormatCode is the XLSX format code of a style's number format.
func NumberFormatCode(style Style) string {
	decimals := 2
	if style.Decimals != nil {
		decimals = max(0, min(10, *style.Decimals))
	}
	fraction := ""
	if decimals > 0 {
		fraction = "." + strings.Repeat("0", decimals)
	}
	switch style.Format {
	case "number":
		return "#,##0" + fraction
	case "percent":
		return "0" + fraction + "%"
	case "currency":
		symbol := strings.TrimSpace(style.Currency)
		switch strings.ToUpper(symbol) {
		case "", "MVR":
			symbol = "MVR "
		case "USD":
			symbol = "$"
		default:
			symbol += " "
		}
		return `"` + strings.ReplaceAll(symbol, `"`, "") + `"#,##0` + fraction
	case "date":
		return "yyyy-mm-dd"
	}
	return ""
}

func (t *styleTable) index(style Style) int {
	if style == (Style{}) {
		return 0
	}
	key := fmt.Sprintf("%v|%v|%v|%s|%s|%s|%v|%s|%v|%s|%+v", style.Bold, style.Italic, style.Underline, style.Color, style.Fill,
		style.Align, style.Wrap, style.Format, derefInt(style.Decimals), style.Currency, derefBorder(style.Border))
	if index, ok := t.keys[key]; ok {
		return index
	}
	var font strings.Builder
	font.WriteString("<font>")
	if style.Bold {
		font.WriteString("<b/>")
	}
	if style.Italic {
		font.WriteString("<i/>")
	}
	if style.Underline {
		font.WriteString("<u/>")
	}
	font.WriteString(`<sz val="11"/>`)
	if color := argb(style.Color); color != "" {
		font.WriteString(`<color rgb="` + color + `"/>`)
	}
	font.WriteString(`<name val="Calibri"/></font>`)
	fontID := lookupOrAdd(&t.fonts, font.String())
	fillID := 0
	if color := argb(style.Fill); color != "" {
		fillID = lookupOrAdd(&t.fills, `<fill><patternFill patternType="solid"><fgColor rgb="`+color+`"/><bgColor indexed="64"/></patternFill></fill>`)
	}
	borderID := 0
	if b := style.Border; b != nil {
		side := func(name, line string) string {
			switch line {
			case "thin", "medium", "dashed":
				return `<` + name + ` style="` + line + `"><color auto="1"/></` + name + `>`
			}
			return `<` + name + `/>`
		}
		borderID = lookupOrAdd(&t.borders, "<border>"+side("left", b.Left)+side("right", b.Right)+side("top", b.Top)+side("bottom", b.Bottom)+"<diagonal/></border>")
	}
	formatID := 0
	if code := NumberFormatCode(style); code != "" {
		id, ok := t.formats[code]
		if !ok {
			id = 164 + len(t.order)
			t.formats[code] = id
			t.order = append(t.order, code)
		}
		formatID = id
	}
	xf := fmt.Sprintf(`<xf numFmtId="%d" fontId="%d" fillId="%d" borderId="%d" xfId="0"`, formatID, fontID, fillID, borderID)
	if formatID > 0 {
		xf += ` applyNumberFormat="1"`
	}
	if fontID > 0 {
		xf += ` applyFont="1"`
	}
	if fillID > 0 {
		xf += ` applyFill="1"`
	}
	if borderID > 0 {
		xf += ` applyBorder="1"`
	}
	if style.Align != "" || style.Wrap {
		xf += ` applyAlignment="1"><alignment`
		switch style.Align {
		case "left", "center", "right":
			xf += ` horizontal="` + style.Align + `"`
		}
		if style.Wrap {
			xf += ` wrapText="1"`
		}
		xf += `/></xf>`
	} else {
		xf += `/>`
	}
	t.xfs = append(t.xfs, xf)
	t.keys[key] = len(t.xfs) - 1
	return len(t.xfs) - 1
}

func derefInt(value *int) any {
	if value == nil {
		return nil
	}
	return *value
}

func derefBorder(value *Border) Border {
	if value == nil {
		return Border{}
	}
	return *value
}

func (t *styleTable) xml() string {
	var out strings.Builder
	out.WriteString(xml.Header + `<styleSheet xmlns="` + nsMain + `">`)
	if len(t.order) > 0 {
		fmt.Fprintf(&out, `<numFmts count="%d">`, len(t.order))
		for _, code := range t.order {
			fmt.Fprintf(&out, `<numFmt numFmtId="%d" formatCode="%s"/>`, t.formats[code], escapeXML(code))
		}
		out.WriteString(`</numFmts>`)
	}
	list := func(tag string, items []string) {
		fmt.Fprintf(&out, `<%s count="%d">%s</%s>`, tag, len(items), strings.Join(items, ""), tag)
	}
	list("fonts", t.fonts)
	list("fills", t.fills)
	list("borders", t.borders)
	out.WriteString(`<cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>`)
	list("cellXfs", t.xfs)
	out.WriteString(`<cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles></styleSheet>`)
	return out.String()
}
