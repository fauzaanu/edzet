package spreadsheets

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"path"
	"strconv"
	"strings"
)

// Limits for reading untrusted XLSX files: the archive may claim any sizes,
// so every part is read through a bounded reader. maxXLSXTotal covers all the
// bytes uncompressed in one read, a part read twice counting twice.
const (
	maxXLSXPart  = 64 << 20
	maxXLSXTotal = 128 << 20
	maxXLSXParts = 4096
)

// xlsxBudget counts uncompressed bytes and keeps the first limit broken.
type xlsxBudget struct {
	totalBytes   int64
	cellBytes    int64
	formulaBytes int64
	columnWidths int
	cells        int
	err          error
}

type xlsxPart struct {
	io.ReadCloser
	name   string
	read   int64
	budget *xlsxBudget
}

func (p *xlsxPart) Read(b []byte) (int, error) {
	if p.budget.err != nil {
		return 0, p.budget.err
	}
	n, err := p.ReadCloser.Read(b)
	p.read += int64(n)
	p.budget.totalBytes += int64(n)
	switch {
	case p.read > maxXLSXPart:
		p.budget.err = fmt.Errorf("the XLSX part %s is larger than %d MiB uncompressed", p.name, maxXLSXPart>>20)
	case p.budget.totalBytes > maxXLSXTotal:
		p.budget.err = fmt.Errorf("the XLSX file is larger than %d MiB uncompressed", maxXLSXTotal>>20)
	default:
		return n, err
	}
	return 0, p.budget.err
}

// ReadXLSX reads the sheets, cell values, formulas and basic formatting of an
// XLSX workbook: column widths, row heights, frozen panes, right-to-left
// sheets, bold, italic, underline, colors, fills, alignment, wrap and number
// formats. It also maps supported print settings, rules and charts.
func ReadXLSX(data []byte) (*Workbook, error) {
	wb, report, err := ReadXLSXWithReport(data)
	if err != nil {
		return nil, err
	}
	if err := report.strict(); err != nil {
		return nil, err
	}
	return wb, nil
}

// ReadXLSXWithReport permits callers to review unsupported chart properties
// before accepting the converted workbook.
func ReadXLSXWithReport(data []byte) (*Workbook, XLSXReport, error) {
	report := XLSXReport{Losses: []XLSXLoss{}}
	wb, err := readXLSX(data, &report)
	return wb, report, err
}

func readXLSX(data []byte, report *XLSXReport) (*Workbook, error) {
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("not an XLSX file: %w", err)
	}
	if len(archive.File) > maxXLSXParts {
		return nil, fmt.Errorf("the XLSX file has too many parts")
	}
	files := map[string]*zip.File{}
	for _, file := range archive.File {
		if file.FileInfo().IsDir() {
			continue
		}
		name := strings.TrimPrefix(file.Name, "/")
		if name == "" || strings.Contains(name, "\\") || path.Clean(name) != name || strings.HasPrefix(name, "../") || files[name] != nil {
			return nil, fmt.Errorf("invalid or duplicate XLSX part name")
		}
		files[name] = file
	}
	budget := &xlsxBudget{}
	open := func(name string) (io.ReadCloser, error) {
		file := files[name]
		if file == nil {
			return nil, fmt.Errorf("missing %s", name)
		}
		reader, err := file.Open()
		if err != nil {
			return nil, err
		}
		return &xlsxPart{ReadCloser: reader, name: name, budget: budget}, nil
	}
	decode := func(name string, target any) error {
		reader, err := open(name)
		if err != nil {
			return err
		}
		defer reader.Close()
		return xml.NewDecoder(reader).Decode(target)
	}

	var book struct {
		Properties struct {
			Date1904 string `xml:"date1904,attr"`
		} `xml:"workbookPr"`
		Names []struct {
			Name  string `xml:"name,attr"`
			Local string `xml:"localSheetId,attr"`
			Text  string `xml:",chardata"`
		} `xml:"definedNames>definedName"`
		Views struct {
			View []struct {
				ActiveTab int `xml:"activeTab,attr"`
			} `xml:"workbookView"`
		} `xml:"bookViews"`
		Sheets struct {
			Sheet []struct {
				Name string `xml:"name,attr"`
				ID   string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
			} `xml:"sheet"`
		} `xml:"sheets"`
	}
	if err := decode("xl/workbook.xml", &book); err != nil {
		return nil, fmt.Errorf("workbook: %w", err)
	}
	var rels struct {
		Items []struct {
			ID     string `xml:"Id,attr"`
			Target string `xml:"Target,attr"`
			Type   string `xml:"Type,attr"`
			Mode   string `xml:"TargetMode,attr"`
		} `xml:"Relationship"`
	}
	if err := decode("xl/_rels/workbook.xml.rels", &rels); err != nil {
		return nil, fmt.Errorf("workbook relationships: %w", err)
	}
	targets := map[string]string{}
	chartSheets := map[string]bool{}
	for _, item := range rels.Items {
		if item.Type != relWorksheet && item.Type != nsRelationships+"/chartsheet" && item.Type != "" {
			continue
		}
		if item.Mode != "" && item.Mode != "Internal" {
			return nil, fmt.Errorf("external worksheet relationships are not supported")
		}
		if targets[item.ID] != "" {
			return nil, fmt.Errorf("duplicate sheet relationship")
		}
		chartSheets[item.ID] = item.Type == nsRelationships+"/chartsheet"
		target := item.Target
		if strings.HasPrefix(target, "/") {
			target = strings.TrimPrefix(target, "/")
		} else {
			target = path.Join("xl", target)
		}
		if !strings.HasPrefix(target, "xl/") || path.Clean(target) != target {
			return nil, fmt.Errorf("invalid worksheet part")
		}
		targets[item.ID] = target
	}
	shared, err := readSharedStrings(files["xl/sharedStrings.xml"] != nil, func() (io.ReadCloser, error) { return open("xl/sharedStrings.xml") })
	if err != nil {
		return nil, err
	}
	styles, differential := readStyles(files["xl/styles.xml"] != nil, func() (io.ReadCloser, error) { return open("xl/styles.xml") })
	// Unreadable styles are only dropped, but a broken limit still fails.
	if budget.err != nil {
		return nil, budget.err
	}

	wb := &Workbook{}
	names := map[string]bool{}
	date1904 := xlsxTrue(book.Properties.Date1904)
	wb.Date1904 = date1904
	importer := xlsxImporter{shared: shared, styles: styles, differential: differential, date1904: date1904, budget: budget, wb: wb, report: report}
	if len(book.Sheets.Sheet) > MaxSheets {
		return nil, fmt.Errorf("the XLSX file contains more than %d sheets", MaxSheets)
	}
	for i, entry := range book.Sheets.Sheet {
		wb.Sheets = append(wb.Sheets, NewSheet(uniqueSheetName(entry.Name, names, i), false))
	}
	drawings := make([]string, len(wb.Sheets))
	var sources []xlsxSourceSheet
	for i, entry := range book.Sheets.Sheet {
		sheet := wb.Sheets[i]
		target := targets[entry.ID]
		if target == "" {
			return nil, fmt.Errorf("sheet %q has no part", entry.Name)
		}
		if chartSheets[entry.ID] {
			report.loss(sheet.Name, "", "chart_sheet", "Dedicated chart sheets require a separate layout")
			continue
		}
		reader, err := open(target)
		if err != nil {
			return nil, err
		}
		err = importer.readSheet(reader, sheet, &drawings[i])
		reader.Close()
		if err != nil {
			return nil, fmt.Errorf("sheet %q: %w", entry.Name, err)
		}
		sources = append(sources, xlsxSourceSheet{entry.Name, sheet})
	}
	// A chart on an earlier worksheet may need later cells for point keys
	// and axis validation. Only follow drawings once every sheet is loaded.
	for i, drawing := range drawings {
		if drawing == "" {
			continue
		}
		entry := book.Sheets.Sheet[i]
		if err := readDrawings(open, targets[entry.ID], drawing, wb.Sheets[i], sources, report); err != nil {
			return nil, fmt.Errorf("drawings on %q: %w", entry.Name, err)
		}
		if budget.err != nil {
			return nil, budget.err
		}
	}
	if len(wb.Sheets) == 0 {
		return nil, fmt.Errorf("the XLSX file has no sheets")
	}
	for _, n := range book.Names {
		i, err := strconv.Atoi(n.Local)
		if n.Name == "_xlnm.Print_Titles" && err == nil && i >= 0 && i < len(wb.Sheets) {
			readPrintTitles(wb.Sheets[i], n.Text)
		}
	}
	if len(book.Views.View) > 0 && book.Views.View[0].ActiveTab >= 0 && book.Views.View[0].ActiveTab < len(wb.Sheets) {
		wb.Active = book.Views.View[0].ActiveTab
	}
	if date1904 {
		for _, sheet := range wb.Sheets {
			for _, c := range sheet.Charts {
				if c.Spacing == "elapsed" {
					report.loss(sheet.Name, c.ID, "epoch_1904", "Workbook uses the 1904 epoch. Rebase source dates before using this elapsed axis")
				}
			}
		}
	}
	checkXLSXStackSources(wb, report)
	checkXLSXScaleSources(wb, report)
	return wb, nil
}

func readSharedStrings(present bool, open func() (io.ReadCloser, error)) ([]string, error) {
	if !present {
		return nil, nil
	}
	reader, err := open()
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	decoder := xml.NewDecoder(reader)
	var result []string
	var current strings.Builder
	inItem, inText, inPhonetic := false, false, false
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			return result, nil
		}
		if err != nil {
			return nil, fmt.Errorf("shared strings: %w", err)
		}
		switch t := token.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "si":
				inItem = true
				current.Reset()
			case "t":
				inText = inItem && !inPhonetic
			case "rPh":
				inPhonetic = true
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "si":
				inItem = false
				result = append(result, current.String())
				if len(result) > MaxImportCells {
					return nil, fmt.Errorf("too many shared strings")
				}
			case "t":
				inText = false
			case "rPh":
				inPhonetic = false
			}
		case xml.CharData:
			if inText {
				current.Write(t)
			}
		}
	}
}

// readStyles maps each cell format index to an Edzet style.
func readStyles(present bool, open func() (io.ReadCloser, error)) ([]Style, []Style) {
	if !present {
		return nil, nil
	}
	reader, err := open()
	if err != nil {
		return nil, nil
	}
	defer reader.Close()
	type color struct {
		RGB string `xml:"rgb,attr"`
	}
	type toggle struct {
		Val string `xml:"val,attr"`
	}
	enabled := func(t *toggle) bool { return t != nil && t.Val != "0" && t.Val != "false" && t.Val != "none" }
	var sheet struct {
		Differential []struct {
			Bg     *color  `xml:"fill>patternFill>bgColor"`
			Fg     *color  `xml:"fill>patternFill>fgColor"`
			Color  *color  `xml:"font>color"`
			Bold   *toggle `xml:"font>b"`
			Italic *toggle `xml:"font>i"`
		} `xml:"dxfs>dxf"`
		NumFmts struct {
			Items []struct {
				ID   int    `xml:"numFmtId,attr"`
				Code string `xml:"formatCode,attr"`
			} `xml:"numFmt"`
		} `xml:"numFmts"`
		Fonts struct {
			Items []struct {
				B     *toggle `xml:"b"`
				I     *toggle `xml:"i"`
				U     *toggle `xml:"u"`
				Color *color  `xml:"color"`
			} `xml:"font"`
		} `xml:"fonts"`
		Fills struct {
			Items []struct {
				Pattern struct {
					Type string `xml:"patternType,attr"`
					Fg   *color `xml:"fgColor"`
				} `xml:"patternFill"`
			} `xml:"fill"`
		} `xml:"fills"`
		Borders struct {
			Items []struct {
				Left struct {
					Style string `xml:"style,attr"`
				} `xml:"left"`
				Right struct {
					Style string `xml:"style,attr"`
				} `xml:"right"`
				Top struct {
					Style string `xml:"style,attr"`
				} `xml:"top"`
				Bottom struct {
					Style string `xml:"style,attr"`
				} `xml:"bottom"`
			} `xml:"border"`
		} `xml:"borders"`
		CellXfs struct {
			Items []struct {
				NumFmtID  int `xml:"numFmtId,attr"`
				FontID    int `xml:"fontId,attr"`
				FillID    int `xml:"fillId,attr"`
				BorderID  int `xml:"borderId,attr"`
				Alignment *struct {
					Horizontal string `xml:"horizontal,attr"`
					Wrap       string `xml:"wrapText,attr"`
				} `xml:"alignment"`
			} `xml:"xf"`
		} `xml:"cellXfs"`
	}
	if xml.NewDecoder(reader).Decode(&sheet) != nil {
		return nil, nil
	}
	codes := map[int]string{}
	for _, item := range sheet.NumFmts.Items {
		codes[item.ID] = item.Code
	}
	rgb := func(c *color) string {
		if c == nil || len(c.RGB) != 8 {
			return ""
		}
		return "#" + strings.ToLower(c.RGB[2:])
	}
	line := func(style string) string {
		switch style {
		case "thin", "hair":
			return "thin"
		case "medium", "thick", "double":
			return "medium"
		case "dashed", "dotted", "mediumDashed", "dashDot", "mediumDashDot", "dashDotDot":
			return "dashed"
		}
		return ""
	}
	result := make([]Style, len(sheet.CellXfs.Items))
	for i, xf := range sheet.CellXfs.Items {
		var style Style
		if xf.FontID > 0 && xf.FontID < len(sheet.Fonts.Items) {
			font := sheet.Fonts.Items[xf.FontID]
			style.Bold, style.Italic, style.Underline = enabled(font.B), enabled(font.I), enabled(font.U)
			if c := rgb(font.Color); c != "#000000" {
				style.Color = c
			}
		}
		if xf.FillID > 1 && xf.FillID < len(sheet.Fills.Items) {
			if fill := sheet.Fills.Items[xf.FillID]; fill.Pattern.Type == "solid" {
				style.Fill = rgb(fill.Pattern.Fg)
			}
		}
		if xf.BorderID > 0 && xf.BorderID < len(sheet.Borders.Items) {
			b := sheet.Borders.Items[xf.BorderID]
			border := Border{Top: line(b.Top.Style), Right: line(b.Right.Style), Bottom: line(b.Bottom.Style), Left: line(b.Left.Style)}
			if border != (Border{}) {
				style.Border = &border
			}
		}
		if a := xf.Alignment; a != nil {
			switch a.Horizontal {
			case "left", "center", "right":
				style.Align = a.Horizontal
			}
			switch a.Wrap {
			case "1", "true":
				wrap := true
				style.Wrap = &wrap
			case "0", "false":
				wrap := false
				style.Wrap = &wrap
			}
		}
		applyNumberFormat(&style, xf.NumFmtID, codes[xf.NumFmtID])
		result[i] = style
	}
	diff := make([]Style, len(sheet.Differential))
	for i, d := range sheet.Differential {
		diff[i] = Style{Color: rgb(d.Color), Bold: enabled(d.Bold), Italic: enabled(d.Italic), Fill: rgb(d.Bg)}
		if diff[i].Fill == "" {
			diff[i].Fill = rgb(d.Fg)
		}
	}
	return result, diff
}

// applyNumberFormat maps an XLSX number format to the closest Edzet format.
func applyNumberFormat(style *Style, id int, code string) {
	decimals := func(code string) *int {
		n := 0
		if _, fraction, ok := strings.Cut(code, "."); ok {
			for _, r := range fraction {
				if r != '0' {
					break
				}
				n++
			}
		}
		return &n
	}
	switch {
	case id >= 14 && id <= 17 || id == 22:
		style.Format = "date"
	case id >= 18 && id <= 21 || id >= 45 && id <= 47:
		// Times and durations have no date epoch. Preserve the serial.
		style.Format = "number"
	case id == 9 || id == 10:
		style.Format = "percent"
		style.Decimals = decimals(map[int]string{9: "0%", 10: "0.00%"}[id])
	case id >= 1 && id <= 4:
		style.Format = "number"
		style.Decimals = decimals(map[int]string{1: "0", 2: "0.00", 3: "#,##0", 4: "#,##0.00"}[id])
	case id >= 5 && id <= 8:
		style.Format, style.Currency = "currency", "USD"
		style.Decimals = decimals("0.00")
	case code != "":
		lower := strings.ToLower(code)
		plain := strings.Split(lower, ";")[0]
		switch {
		case strings.Contains(plain, "%"):
			style.Format, style.Decimals = "percent", decimals(plain)
		case strings.Contains(plain, "yy") || strings.Contains(plain, "dd") || strings.Contains(plain, "mmm"):
			style.Format = "date"
		case strings.Contains(plain, "mvr") || strings.Contains(plain, "ރ"):
			style.Format, style.Currency, style.Decimals = "currency", "MVR", decimals(plain)
		case strings.Contains(plain, "$"):
			style.Format, style.Currency, style.Decimals = "currency", "USD", decimals(plain)
		case strings.ContainsAny(plain, "0#"):
			style.Format, style.Decimals = "number", decimals(plain)
		}
	}
}

type xlsxImporter struct {
	shared               []string
	styles, differential []Style
	date1904             bool
	budget               *xlsxBudget
	wb                   *Workbook
	report               *XLSXReport
}

func (imp xlsxImporter) readSheet(reader io.Reader, sheet *Sheet, drawing *string) error {
	budget, styles := imp.budget, imp.styles
	decoder := xml.NewDecoder(reader)
	sharedFormulas := map[int]xlsxSharedFormula{}
	formulaID := -1
	var formulaRange string
	var conditionalRange string
	var (
		ref, kind            string
		style                int
		inCell, inValue, inF bool
		inInline             bool
		hasFormula           bool
		formulaBuf           strings.Builder
		valueBuf             strings.Builder
		inline               strings.Builder
		nextRow              int
		nextCol              int
	)
	attr := func(t xml.StartElement, name string) string {
		for _, a := range t.Attr {
			if a.Name.Local == name {
				return a.Value
			}
		}
		return ""
	}
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		switch t := token.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "sparklineGroup":
				if t.Name.Space == nsSpark && imp.wb != nil && imp.report != nil {
					if err := readSparkGroup(decoder, t, imp.wb, sheet, imp.report, &budget.cells); err != nil {
						return err
					}
				}
			case "pageSetUpPr":
				sheet.Print.FitWidth = xlsxTrue(attr(t, "fitToPage"))
			case "pageSetup":
				if w := attr(t, "fitToWidth"); w != "" && w != "1" {
					sheet.Print.FitWidth = false
				}
			case "drawing":
				if *drawing != "" || attr(t, "id") == "" {
					return fmt.Errorf("invalid sheet drawing reference")
				}
				*drawing = attr(t, "id")
			case "conditionalFormatting":
				conditionalRange = attr(t, "sqref")
			case "cfRule":
				if err := readConditional(decoder, t, sheet, conditionalRange, imp.differential); err != nil {
					return err
				}
			case "dataValidation":
				if err := readValidation(decoder, t, sheet); err != nil {
					return err
				}
			case "sheetView":
				if xlsxTrue(attr(t, "rightToLeft")) {
					sheet.RTL = true
				}
			case "pane":
				if attr(t, "state") == "frozen" || attr(t, "state") == "frozenSplit" {
					x, _ := strconv.ParseFloat(attr(t, "xSplit"), 64)
					y, _ := strconv.ParseFloat(attr(t, "ySplit"), 64)
					// Frozen rows and columns are rendered eagerly by the grid.
					if x >= 0 && x <= 128 && y >= 0 && y <= 128 && math.Trunc(x) == x && math.Trunc(y) == y {
						sheet.Freeze = Freeze{Rows: int(y), Cols: int(x)}
					}
				}
			case "col":
				lo, _ := strconv.Atoi(attr(t, "min"))
				hi, _ := strconv.Atoi(attr(t, "max"))
				width, err := strconv.ParseFloat(attr(t, "width"), 64)
				custom := attr(t, "customWidth")
				if err == nil && lo >= 1 && hi >= lo && hi <= MaxColumns && width > 0 && width <= 255 && (custom == "" || xlsxTrue(custom)) {
					budget.columnWidths += hi - lo + 1
					if budget.columnWidths > MaxSheets*MaxColumns {
						return fmt.Errorf("too many column widths")
					}
					if sheet.Cols == nil {
						sheet.Cols = map[string]int{}
					}
					for c := lo; c <= hi; c++ {
						sheet.Cols[ColumnName(c-1)] = int(math.Round(width * 7))
					}
				}
			case "row":
				if r, err := strconv.Atoi(attr(t, "r")); err == nil && r >= 1 {
					nextRow = r - 1
				}
				nextCol = 0
				if ht, err := strconv.ParseFloat(attr(t, "ht"), 64); err == nil && ht > 0 && ht <= 409 && nextRow < MaxRows && xlsxTrue(attr(t, "customHeight")) {
					if sheet.Rows == nil {
						sheet.Rows = map[string]int{}
					}
					sheet.Rows[strconv.Itoa(nextRow+1)] = int(math.Round(ht / 0.75))
				}
			case "c":
				inCell, hasFormula = true, false
				formulaID, formulaRange = -1, ""
				budget.cells++
				if budget.cells > MaxImportCells {
					return fmt.Errorf("more than %d cells", MaxImportCells)
				}
				ref, kind = attr(t, "r"), attr(t, "t")
				formulaBuf.Reset()
				valueBuf.Reset()
				style, _ = strconv.Atoi(attr(t, "s"))
				inline.Reset()
			case "v":
				inValue = inCell
			case "f":
				inF = inCell
				hasFormula = inCell
				if attr(t, "t") == "shared" {
					if id, err := strconv.Atoi(attr(t, "si")); err == nil {
						formulaID, formulaRange = id, attr(t, "ref")
					}
				}
			case "is":
				inInline = inCell
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "conditionalFormatting":
				conditionalRange = ""
			case "v":
				inValue = false
			case "f":
				inF = false
			case "is":
				inInline = false
			case "c":
				inCell = false
				var cell Cell
				var canonicalKey string
				if ref == "" {
					cell = Cell{nextRow, nextCol}
				} else {
					var absCol, absRow, ok bool
					cell, absCol, absRow, ok = parseCellRef(ref)
					if !ok {
						continue
					}
					if isCanonicalCellRef(ref, absCol, absRow) {
						canonicalKey = ref
					}
				}
				nextRow, nextCol = cell.Row, cell.Col+1
				formula := formulaBuf.String()
				if formulaID >= 0 {
					if formula != "" {
						if r, err := ParseRange(formulaRange); err == nil && r.Contains(cell) {
							sharedFormulas[formulaID] = compileSharedFormula(cell, r, formula)
						}
					} else if f, ok := sharedFormulas[formulaID]; ok && f.area.Contains(cell) {
						// Charge failed translations too. An unsupported leader may
						// otherwise be reparsed millions of times without emitting text.
						budget.formulaBytes += int64(len(f.source))
						if budget.formulaBytes > maxXLSXTotal {
							return fmt.Errorf("shared formulas exceed %d MiB", maxXLSXTotal>>20)
						}
						formula = f.shift(cell)
					}
				}
				raw := cellInput(kind, valueBuf.String(), inline.String(), formula, hasFormula, imp.shared)
				hasStyle := style > 0 && style < len(styles) && styles[style] != (Style{})
				if (hasStyle || raw != "") && canonicalKey == "" {
					canonicalKey = cell.String()
				}
				if hasStyle {
					if sheet.Styles == nil {
						sheet.Styles = map[string]Style{}
					}
					sheet.Styles[canonicalKey] = styles[style]
					if styles[style].Format == "date" && raw != "" && !IsFormula(raw) {
						if n, err := strconv.ParseFloat(raw, 64); err == nil {
							if imp.date1904 {
								n += 1462
								raw = NumberText(n)
							}
							if n >= minDateSerial && n < maxDateSerial && math.Trunc(n) == n {
								raw = SerialDate(n)
							}
						}
					}
				}
				if raw == "" {
					continue
				}
				budget.cellBytes += int64(len(raw))
				if budget.cellBytes > maxXLSXTotal {
					return fmt.Errorf("expanded cell text exceeds %d MiB", maxXLSXTotal>>20)
				}
				sheet.Cells[canonicalKey] = raw
			}
		case xml.CharData:
			switch {
			case inF:
				formulaBuf.Write(t)
			case inValue:
				valueBuf.Write(t)
			case inInline:
				inline.Write(t)
			}
		}
	}
}

// cellInput turns an XLSX cell into raw Edzet input.
func cellInput(kind, value, inline, formula string, hasFormula bool, shared []string) string {
	if hasFormula && strings.TrimSpace(formula) != "" {
		// Calc emits these constant functions for Boolean cells. Both
		// Edzet engines accept the equivalent bare Boolean in a formula.
		expression := strings.TrimPrefix(formula, "=")
		if strings.EqualFold(expression, "TRUE()") || strings.EqualFold(expression, "FALSE()") {
			expression = strings.TrimSuffix(expression, "()")
		}
		return "=" + stripXlfnPrefixes(expression)
	}
	var text string
	switch kind {
	case "s":
		index, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || index < 0 || index >= len(shared) {
			return ""
		}
		text = shared[index]
	case "inlineStr":
		text = inline
	case "str":
		text = value
	case "b":
		if xlsxTrue(strings.TrimSpace(value)) {
			return "TRUE"
		}
		return "FALSE"
	case "e":
		return strings.TrimSpace(value)
	default:
		value = strings.TrimSpace(value)
		if value == "" {
			return ""
		}
		if n, err := strconv.ParseFloat(value, 64); err == nil {
			return NumberText(n)
		}
		return value
	}
	// Text that would read as a number, boolean, formula or error stays text.
	if text != "" && (ParseInput(text).Kind != KindText || strings.HasPrefix(text, "'") || strings.HasPrefix(text, "=")) {
		return "'" + text
	}
	return text
}
