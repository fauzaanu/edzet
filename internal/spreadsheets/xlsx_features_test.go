package spreadsheets

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"reflect"
	"strings"
	"testing"
)

func TestXLSXWorkbookFeaturesReopen(t *testing.T) {
	t.Parallel()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	add := func(name, body string) {
		w, err := z.Create("xl/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = io.WriteString(w, body); err != nil {
			t.Fatal(err)
		}
	}
	add("workbook.xml", `<workbook xmlns:r="`+nsRelationships+`"><workbookPr date1904="true"/><sheets><sheet name="Sales data" r:id="ws"/></sheets>
 <definedNames><definedName name="_xlnm.Print_Titles" localSheetId="0">'Sales data'!$A:$A,'Sales data'!$1:$2</definedName></definedNames></workbook>`)
	add("_rels/workbook.xml.rels", `<Relationships><Relationship Id="ws" Target="worksheets/records.xml"/></Relationships>`)
	add("styles.xml", `<styleSheet><fonts><font/><font><b val="false"/><i val="1"/><u val="none"/></font></fonts>
 <cellXfs><xf/><xf numFmtId="14" fontId="1"/></cellXfs>
 <dxfs><dxf><fill><patternFill><bgColor rgb="FFF2E48C"/></patternFill></fill></dxf></dxfs></styleSheet>`)
	add("worksheets/records.xml", `<worksheet xmlns:r="`+nsRelationships+`"><sheetPr><pageSetUpPr fitToPage="true"/></sheetPr>
 <sheetData><row r="1" customHeight="true" ht="27.75"><c r="B1" t="inlineStr"><is><t>Sales</t></is></c></row>
 <row r="2"><c r="A2" s="1"><v>0</v></c><c r="B2"><v>15</v></c></row>
 <row r="3"><c r="A3" s="1"><v>1.5</v></c><c r="B3"><v>12</v></c></row></sheetData>
 <conditionalFormatting sqref="B2:B3"><cfRule type="cellIs" operator="greaterThan" dxfId="0"><formula>14</formula></cfRule>
 <cfRule type="cellIs" operator="lessThan" dxfId="0"><formula>B1</formula></cfRule></conditionalFormatting>
 <dataValidations><dataValidation type="list" sqref="C2:C3"><formula1>"Yes,އާނ"</formula1></dataValidation>
 <dataValidation type="list" sqref="D2:D3"><formula1>$A$1:$A$3</formula1></dataValidation>
 <dataValidation type="decimal" operator="between" sqref="B2:B3"><formula1>0</formula1><formula2>50</formula2></dataValidation></dataValidations>
 <pageSetup fitToHeight="0"/><drawing r:id="draw"/></worksheet>`)
	add("worksheets/_rels/records.xml.rels", `<Relationships><Relationship Id="draw" Type="`+nsRelationships+`/drawing" Target="../drawings/d.xml"/></Relationships>`)
	add("drawings/d.xml", `<wsDr xmlns="http://schemas.openxmlformats.org/drawingml/2006/spreadsheetDrawing" xmlns:r="`+nsRelationships+`"><twoCellAnchor><from><col>4</col><colOff>0</colOff><row>1</row><rowOff>0</rowOff></from><to><col>10</col><colOff>0</colOff><row>14</row><rowOff>0</rowOff></to><graphicFrame><nvGraphicFramePr><cNvPr id="2" name="Sales chart"/></nvGraphicFramePr><graphic><graphicData><chart xmlns="http://schemas.openxmlformats.org/drawingml/2006/chart" r:id="plot"/></graphicData></graphic></graphicFrame></twoCellAnchor></wsDr>`)
	add("drawings/_rels/d.xml.rels", `<Relationships><Relationship Id="plot" Type="`+nsRelationships+`/chart" Target="/xl/charts/c.xml"/></Relationships>`)
	add("charts/c.xml", `<chartSpace xmlns="http://schemas.openxmlformats.org/drawingml/2006/chart" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><chart><title><tx><rich><a:p><a:r><a:t>Sales report</a:t></a:r></a:p></rich></tx></title>
 <plotArea><barChart><barDir val="col"/><grouping val="clustered"/><ser><idx val="0"/><order val="0"/><tx><strRef><f>'Sales data'!$B$1</f></strRef></tx>
 <cat><numRef><f>'Sales data'!$A$2:$A$3</f></numRef></cat>
 <val><numRef><f>'Sales data'!$B$2:$B$3</f></numRef></val></ser><axId val="1"/><axId val="2"/></barChart><catAx><axId val="1"/><axPos val="b"/><crossAx val="2"/></catAx><valAx><axId val="2"/><axPos val="l"/><crossAx val="1"/></valAx></plotArea></chart></chartSpace>`)
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	wb, err := ReadXLSX(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	stored, err := Stored(wb)
	if err != nil {
		t.Fatal(err)
	}
	sheet := FromStored(stored).Sheets[0]
	if sheet.Print != (Print{FitWidth: true, RepeatRows: 2}) || sheet.Rows["1"] != 37 {
		t.Errorf("layout: %+v %v", sheet.Print, sheet.Rows)
	}
	if sheet.Cells["A2"] != "1904-01-01" || sheet.Cells["A3"] != "1463.5" {
		t.Errorf("dates: %v", sheet.Cells)
	}
	if st := sheet.Styles["A2"]; st.Bold || !st.Italic || st.Underline {
		t.Errorf("font toggles: %+v", st)
	}
	if len(sheet.Charts) != 1 || sheet.Charts[0].ID != "xlsx-1" || sheet.Charts[0].Type != "column" || sheet.Charts[0].Range != "A1:B3" || sheet.Charts[0].Title != "Sales report" || sheet.Charts[0].Schema != ChartSchema {
		t.Errorf("charts: %+v", sheet.Charts)
	}
	if !reflect.DeepEqual(sheet.Conditional, []Conditional{{Range: "B2:B3", Op: "gt", Value: "14", Style: Style{Fill: "#f2e48c"}}}) {
		t.Errorf("conditional: %+v", sheet.Conditional)
	}
	if !reflect.DeepEqual(sheet.Validation, []Validation{{Range: "C2:C3", Type: "list", Values: []string{"Yes", "އާނ"}}, {Range: "B2:B3", Type: "number", Min: "0", Max: "50"}}) {
		t.Errorf("validation: %+v", sheet.Validation)
	}
}

func TestXLSXSharedFormulaShift(t *testing.T) {
	t.Parallel()
	f := xlsxSharedFormula{origin: Cell{1, 1}, source: `SUM($A2:B$5,'A1'!$A$1,LOG10(C3),"B4")`}
	if got := f.shift(Cell{2, 2}); got != `SUM($A3:C$5,'A1'!$A$1,LOG10(D4),"B4")` {
		t.Fatal(got)
	}
	f.source = "Table1[Amounts]"
	if got := f.shift(Cell{2, 2}); got != "" {
		t.Fatal(got)
	}
}

func TestXLSXChartRanges(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ kind, values, want string }{
		{"lineChart", "Data!C2:C3", "A2:C3"},
		{"lineChart", "Data!D2:D3", ""},
		{"lineChart", "Elsewhere!C2:C3", ""},
		{"lineChart", "Data!C2:C4", ""},
		{"pieChart", "", "A2:B3"},
	} {
		var p xlsxPlot
		series := `<ser><cat><strRef><f>Data!A2:A3</f></strRef></cat><val><numRef><f>Data!B2:B3</f></numRef></val></ser>`
		if tc.values != "" {
			series += strings.Replace(series, "Data!B2:B3", tc.values, 1)
		}
		if err := xml.Unmarshal([]byte("<"+tc.kind+">"+series+"</"+tc.kind+">"), &p); err != nil {
			t.Fatal(err)
		}
		if c, ok := p.chart("Data"); ok != (tc.want != "") || c.Range != tc.want {
			t.Errorf("%+v: %+v, %t", tc, c, ok)
		}
	}
}

func TestXLSXImportBoundsAndBoolean(t *testing.T) {
	t.Parallel()
	const body = `<worksheet><sheetViews><sheetView><pane state="frozen" xSplit="1" ySplit="1000000"/></sheetView></sheetViews><cols><col min="1" max="300" customWidth="true" width="20"/></cols><sheetData>
 <row r="1"><c r="A1" t="b"><f>TRUE()</f><v>1</v></c><c r="B1" t="b"><f>FALSE()</f><v>0</v></c><c r="C1" s="1"/></row>
 </sheetData></worksheet>`
	imp := xlsxImporter{budget: &xlsxBudget{}}
	wb := NewWorkbook("Sample", false)
	var drawing string
	if err := imp.readSheet(strings.NewReader(body), wb.Sheets[0], &drawing); err != nil {
		t.Fatal(err)
	}
	ev := NewEvaluator(wb)
	if wb.Sheets[0].Cols[ColumnName(299)] != 140 || wb.Sheets[0].Freeze != (Freeze{}) || ev.Value(0, Cell{}) != Bool(true) || ev.Value(0, Cell{0, 1}) != Bool(false) {
		t.Fatal(wb.Sheets[0])
	}
	for _, budget := range []*xlsxBudget{{cells: MaxImportCells - 2}, {cellBytes: maxXLSXTotal}} {
		imp.budget = budget
		if err := imp.readSheet(strings.NewReader(body), wb.Sheets[0], &drawing); err == nil {
			t.Fatal("exceeded import budget")
		}
	}
}
