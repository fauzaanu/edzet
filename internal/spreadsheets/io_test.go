package spreadsheets

import (
	"archive/zip"
	"bytes"
	"io"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func sampleWorkbook() *Workbook {
	two := 2
	wb := &Workbook{Active: 1, Extra: map[string]any{"theme": "ledger"}}
	wb.Sheets = []*Sheet{
		{Name: "Budget", Cells: map[string]string{
			"A1": "Item", "B1": "Amount", "A2": "Rice", "B2": "12.5", "A3": "Line\tbreak\nand \\ slash", "B3": "=SUM(B2:B2)*2",
		}, Cols: map[string]int{"A": 140}, Rows: map[string]int{"1": 28}, Freeze: Freeze{Rows: 1},
			Styles: map[string]Style{"A1": {Bold: true, Fill: "#eef2ff"}, "B2": {Format: "currency", Currency: "MVR", Decimals: &two,
				Border: &Border{Top: "thin", Bottom: "medium"}}},
			Validation:  []Validation{{Range: "C2:C10", Type: "list", Values: []string{"Yes", "No"}}},
			Conditional: []Conditional{{Range: "B2:B10", Op: "gt", Value: "10", Style: Style{Fill: "#fde68a"}}},
			Charts:      []Chart{{ID: "c1", Schema: 2, Type: "column", Range: "A1:B3", Title: "Spend"}},
			Print:       Print{FitWidth: true, RepeatRows: 1},
			Extra:       map[string]any{"owner": "finance"}},
		{Name: "ދިވެހި", RTL: true, Cells: map[string]string{"A1": "ނަން", "B1": "=LEN(A1)"}},
	}
	return wb
}

func TestStoredRoundTrip(t *testing.T) {
	t.Parallel()
	wb := sampleWorkbook()
	stored, err := Stored(wb)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(stored, storedPrefix) || strings.Count(strings.SplitN(stored, "\n", 2)[0], "-->") != 1 {
		t.Fatalf("stored header = %q", strings.SplitN(stored, "\n", 2)[0])
	}
	back := FromStored(stored)
	if !reflect.DeepEqual(back, wb) {
		t.Fatalf("round trip changed the workbook:\n%#v\n%#v", back.Sheets[0], wb.Sheets[0])
	}
	again, err := Stored(back)
	if err != nil || again != stored {
		t.Fatal("storing twice is not stable")
	}
	meta, body := SplitStored(stored)
	if meta.Extra["theme"] != "ledger" || meta.Sheets[0].Extra["owner"] != "finance" {
		t.Fatalf("unknown metadata lost: %+v", meta)
	}
	want := "## Budget\n\nA1\tItem\nB1\tAmount\nA2\tRice\nB2\t12.5\nA3\tLine\\tbreak\\nand \\\\ slash\nB3\t=SUM(B2:B2)*2\n\n## ދިވެހި\n\nA1\tނަން\nB1\t=LEN(A1)\n"
	if body != want {
		t.Fatalf("body =\n%s\nwant\n%s", body, want)
	}
}

func TestDecodeIsLenient(t *testing.T) {
	t.Parallel()
	// Cells before any heading land on a first sheet; stray lines are kept.
	wb := Decode(Meta{}, "A1\t5\nnot a cell line\n## Two\nB2\t=A1\n## Two\n")
	if len(wb.Sheets) != 3 || wb.Sheets[0].Name != "Sheet1" || wb.Sheets[0].Cells["A1"] != "5" || wb.Sheets[2].Name != "Two 2" {
		t.Fatalf("decoded %#v", wb.Sheets)
	}
	if lines, _ := wb.Extra["unparsed"].([]string); len(lines) != 1 || lines[0] != "not a cell line" {
		t.Fatalf("unparsed = %#v", wb.Extra)
	}
	// Metadata follows a sheet by name even when the order changed.
	meta := Meta{Sheets: []SheetMeta{{Name: "B", RTL: true}, {Name: "A"}}}
	wb = Decode(meta, "## A\n\n## B\n")
	if wb.Sheets[0].RTL || !wb.Sheets[1].RTL {
		t.Fatal("sheet metadata matched by position instead of name")
	}
	if empty := FromStored(""); len(empty.Sheets) != 1 || empty.Sheets[0].Name != "Sheet1" {
		t.Fatalf("empty workbook = %#v", empty.Sheets)
	}
}

func TestValidateSheetNames(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("Data", false)
	for _, bad := range []string{"", " Data", "data", "a/b", "'quoted'", strings.Repeat("x", 101), "two\nlines"} {
		if wb.ValidateSheetName(bad, -1) == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if err := wb.ValidateSheetName("ޝީޓް", -1); err != nil {
		t.Fatal(err)
	}
	if err := wb.ValidateSheetName("DATA", 0); err != nil {
		t.Fatal("renaming a sheet to a new case of its own name should work")
	}
}

func TestDelimitedRoundTrip(t *testing.T) {
	t.Parallel()
	input := "\xef\xbb\xbfname,amount,note\r\n\"Ali, Jr\",12,\"says \"\"hi\"\"\"\r\nނަން,=1+1,\r\n\r\nlast,,x\r\n"
	sheet, err := ImportDelimited(strings.NewReader(input), ',', "Data")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"A1": "name", "B1": "amount", "C1": "note", "A2": "Ali, Jr", "B2": "12", "C2": `says "hi"`,
		"A3": "ނަން", "B3": "'=1+1", "A5": "last", "C5": "x"}
	if !reflect.DeepEqual(sheet.Cells, want) {
		t.Fatalf("cells = %#v", sheet.Cells)
	}
	if !sheet.RTL {
		t.Fatal("a Dhivehi import should start right to left")
	}
	var out bytes.Buffer
	if err := ExportDelimited(&out, &Workbook{Sheets: []*Sheet{sheet}}, 0, ','); err != nil {
		t.Fatal(err)
	}
	wantCSV := "name,amount,note\r\n\"Ali, Jr\",12,\"says \"\"hi\"\"\"\r\nނަން,=1+1\r\n\r\nlast,,x\r\n"
	if out.String() != wantCSV {
		t.Fatalf("csv =\n%q\nwant\n%q", out.String(), wantCSV)
	}
	tsv, err := ImportDelimited(strings.NewReader("a\tb\n1\t=A2*2\n"), '\t', "T")
	if err != nil || tsv.Cells["B2"] != "'=A2*2" || tsv.Cells["B1"] != "b" {
		t.Fatalf("tsv = %#v %v", tsv.Cells, err)
	}
	formulas := &Workbook{Sheets: []*Sheet{{Name: "S", Cells: map[string]string{"A1": "2", "B1": "=A1*21"}}}}
	out.Reset()
	if err := ExportDelimited(&out, formulas, 0, '\t'); err != nil || out.String() != "2\t42\n" {
		t.Fatalf("tsv export = %q %v", out.String(), err)
	}
}

func TestDelimitedStreamsLargeInput(t *testing.T) {
	t.Parallel()
	reader, writer := io.Pipe()
	go func() {
		for i := 0; i < 50000; i++ {
			_, _ = io.WriteString(writer, "row,"+itoa(i)+"\n")
		}
		_ = writer.Close()
	}()
	sheet, err := ImportDelimited(reader, ',', "Big")
	if err != nil || len(sheet.Cells) != 100000 || sheet.Cells["B50000"] != "49999" {
		t.Fatalf("large import: %d cells, %v", len(sheet.Cells), err)
	}
}

func TestXLSXRoundTrip(t *testing.T) {
	t.Parallel()
	wb := sampleWorkbook()
	wb.Sheets[0].Cells["C1"] = "'0042"
	wb.Sheets[0].Cells["C2"] = "2024-03-15"
	wb.Sheets[0].Cells["C3"] = "TRUE"
	wb.Sheets[0].Cells["C4"] = "=1/0"
	wb.Sheets[0].Styles["C2"] = Style{Format: "date"}
	var out bytes.Buffer
	if err := WriteXLSX(&out, wb); err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(out.Bytes()), int64(out.Len()))
	if err != nil {
		t.Fatal(err)
	}
	parts := map[string]string{}
	for _, file := range archive.File {
		reader, _ := file.Open()
		data, _ := io.ReadAll(reader)
		_ = reader.Close()
		parts[file.Name] = string(data)
	}
	if !strings.Contains(parts["xl/worksheets/sheet2.xml"], `rightToLeft="1"`) {
		t.Fatal("RTL sheet is missing rightToLeft=\"1\"")
	}
	if strings.Contains(parts["xl/worksheets/sheet1.xml"], `rightToLeft`) {
		t.Fatal("LTR sheet must not be right to left")
	}
	for _, want := range []string{`state="frozen"`, `<f>SUM(B2:B2)*2</f><v>25</v>`, `customWidth="1"`, `fitToWidth="1"`} {
		if !strings.Contains(parts["xl/worksheets/sheet1.xml"], want) {
			t.Fatalf("sheet1 lacks %s:\n%s", want, parts["xl/worksheets/sheet1.xml"])
		}
	}
	if !strings.Contains(parts["xl/workbook.xml"], `_xlnm.Print_Titles`) || !strings.Contains(parts["xl/styles.xml"], `MVR `) {
		t.Fatal("print titles or currency format missing")
	}

	back, err := ReadXLSX(out.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if len(back.Sheets) != 2 || back.Active != 1 || back.Sheets[1].Name != "ދިވެހި" || !back.Sheets[1].RTL || back.Sheets[0].RTL {
		t.Fatalf("sheets = %+v", back.Sheets)
	}
	first := back.Sheets[0]
	for ref, want := range map[string]string{"A1": "Item", "B2": "12.5", "A3": "Line\tbreak\nand \\ slash", "B3": "=SUM(B2:B2)*2",
		"C1": "'0042", "C2": "2024-03-15", "C3": "TRUE", "C4": "=1/0"} {
		if first.Cells[ref] != want {
			t.Errorf("%s = %q, want %q", ref, first.Cells[ref], want)
		}
	}
	if first.Print != wb.Sheets[0].Print {
		t.Fatalf("print settings lost: %+v", first.Print)
	}
	if first.Freeze != (Freeze{Rows: 1}) || first.Cols["A"] != 140 || first.Rows["1"] != 28 {
		t.Fatalf("layout = %+v %v %v", first.Freeze, first.Cols, first.Rows)
	}
	if s := first.Styles["A1"]; !s.Bold || s.Fill != "#eef2ff" {
		t.Fatalf("A1 style = %+v", s)
	}
	if s := first.Styles["B2"]; s.Format != "currency" || s.Currency != "MVR" || s.Decimals == nil || *s.Decimals != 2 || s.Border == nil || s.Border.Bottom != "medium" {
		t.Fatalf("B2 style = %+v", s)
	}
	if first.Styles["C2"].Format != "date" {
		t.Fatal("date format lost")
	}
}

func TestReadXLSXSharedStringsAndFormulas(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	add := func(name, body string) {
		w, _ := z.Create(name)
		_, _ = io.WriteString(w, body)
	}
	add("xl/workbook.xml", `<workbook xmlns="`+nsMain+`" xmlns:r="`+nsRelationships+`"><sheets><sheet name="Data" sheetId="1" r:id="rId1"/></sheets></workbook>`)
	add("xl/_rels/workbook.xml.rels", `<Relationships xmlns="`+nsPackageRels+`"><Relationship Id="rId1" Type="`+relWorksheet+`" Target="/xl/worksheets/data.xml"/></Relationships>`)
	add("xl/sharedStrings.xml", `<sst xmlns="`+nsMain+`"><si><t>plain</t></si><si><r><t>rich </t></r><r><t>text</t></r><rPh><t>skip</t></rPh></si></sst>`)
	add("xl/worksheets/data.xml", `<worksheet xmlns="`+nsMain+`"><sheetViews><sheetView rightToLeft="1"/></sheetViews><sheetData>`+
		`<row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c></row>`+
		`<row r="2"><c r="A2"><v>3</v></c><c r="B2"><f t="shared" ref="B2:B3" si="0">A2*2</f><v>6</v></c></row>`+
		`<row r="3"><c r="A3"><v>4</v></c><c r="B3"><f t="shared" si="0"/><v>8</v></c><c><v>0.1</v></c></row></sheetData></worksheet>`)
	_ = z.Close()
	wb, err := ReadXLSX(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"A1": "plain", "B1": "rich text", "A2": "3", "B2": "=A2*2", "A3": "4", "B3": "=A3*2", "C3": "0.1"}
	if !reflect.DeepEqual(wb.Sheets[0].Cells, want) || !wb.Sheets[0].RTL {
		t.Fatalf("cells = %#v rtl=%v", wb.Sheets[0].Cells, wb.Sheets[0].RTL)
	}
	if _, err := ReadXLSX([]byte("not a zip")); err == nil {
		t.Fatal("garbage read as XLSX")
	}
}

func TestReadAndWriteRange(t *testing.T) {
	t.Parallel()
	wb := sampleWorkbook()
	read, err := ReadRange(wb, "Budget", "A1:B3", 0)
	if err != nil {
		t.Fatal(err)
	}
	if read.Range != "A1:B3" || len(read.Rows) != 3 || read.Rows[2][1] != "25" || read.Truncated {
		t.Fatalf("read = %+v", read)
	}
	var formula RangeCell
	for _, cell := range read.Cells {
		if cell.Ref == "B3" {
			formula = cell
		}
	}
	if formula.Formula != "=SUM(B2:B2)*2" || formula.Value != 25.0 {
		t.Fatalf("B3 = %+v", formula)
	}
	if capped, _ := ReadRange(wb, "", "'Budget'!A1:B3", 4); !capped.Truncated || len(capped.Rows) != 2 {
		t.Fatalf("capped = %+v", capped)
	}
	if used, _ := ReadRange(wb, "Budget", "", 0); used.Range != "A1:B3" {
		t.Fatalf("used range = %s", used.Range)
	}
	if _, err := ReadRange(wb, "Nope", "A1", 0); err == nil {
		t.Fatal("unknown sheet read")
	}
	_, changes, err := WriteRange(wb, "Budget", "B2", [][]string{{"20"}, {"=B2*3"}, {""}})
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 2 || changes[0] != (CellChange{"B2", "12.5", "20"}) || changes[1].Before != "=SUM(B2:B2)*2" {
		t.Fatalf("changes = %+v", changes)
	}
	if _, _, err := WriteRange(wb, "Budget", "A1", [][]string{{"=SUM("}}); err == nil {
		t.Fatal("invalid formula written")
	}
}

func TestXLSXXlfnRoundTrip(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("Sheet1", false)
	s := wb.Sheets[0]
	s.Cells = map[string]string{
		"A1": "10", "B1": "alpha",
		"A2": "20", "B2": "beta",
		"C1": `=XLOOKUP(20, A1:A2, B1:B2, "none")`,
		"C2": `=IFS(A1>5, "big", TRUE, "small")`,
		"C3": `=SWITCH(A1, 10, "ten", "other")`,
		"C4": `=MAXIFS(A1:A2, B1:B2, "beta")`,
		"C5": `=MINIFS(A1:A2, B1:B2, "alpha")`,
		"C6": `=IFNA(XMATCH(99, A1:A2), 0)`,
		"C7": `=XOR(TRUE, FALSE)`,
		"C8": `=CONCAT(B1, "-", B2)`,
		"C9": `=FILTER(A1:A2, A1:A2>10)`,
		"C10": `=SORT(A1:A2)`,
		"C11": `="XLOOKUP(literal)"`,
		"C12": `=NETWORKDAYS.INTL(DATE(2024, 3, 1), DATE(2024, 3, 10), 7)`,
		"C13": `=WORKDAY.INTL(DATE(2024, 3, 3), 5, 7)`,
		"C14": `=TEXTJOIN(",", TRUE, B1:B2)`,
		"C15": `=CEILING(2.5, 2)`,
	}
	var out bytes.Buffer
	if err := WriteXLSX(&out, wb); err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(out.Bytes()), int64(out.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var sheetXML string
	for _, f := range archive.File {
		if f.Name == "xl/worksheets/sheet1.xml" {
			r, _ := f.Open()
			b, _ := io.ReadAll(r)
			_ = r.Close()
			sheetXML = string(b)
		}
	}
	for _, want := range []string{
		`<f>_xlfn.XLOOKUP(20, A1:A2, B1:B2, &quot;none&quot;)</f>`,
		`<f>_xlfn.IFS(A1&gt;5, &quot;big&quot;, TRUE, &quot;small&quot;)</f>`,
		`<f>_xlfn.SWITCH(A1, 10, &quot;ten&quot;, &quot;other&quot;)</f>`,
		`<f>_xlfn.MAXIFS(A1:A2, B1:B2, &quot;beta&quot;)</f>`,
		`<f>_xlfn.MINIFS(A1:A2, B1:B2, &quot;alpha&quot;)</f>`,
		`<f>_xlfn.IFNA(_xlfn.XMATCH(99, A1:A2), 0)</f>`,
		`<f>_xlfn.XOR(TRUE, FALSE)</f>`,
		`<f>_xlfn.CONCAT(B1, &quot;-&quot;, B2)</f>`,
		`<f>_xlfn._xlws.FILTER(A1:A2, A1:A2&gt;10)</f>`,
		`<f>_xlfn._xlws.SORT(A1:A2)</f>`,
		`<f>&quot;XLOOKUP(literal)&quot;</f>`,
		`<f>_xlfn.NETWORKDAYS.INTL(DATE(2024, 3, 1), DATE(2024, 3, 10), 7)</f>`,
		`<f>_xlfn.WORKDAY.INTL(DATE(2024, 3, 3), 5, 7)</f>`,
		`<f>_xlfn.TEXTJOIN(&quot;,&quot;, TRUE, B1:B2)</f>`,
		`<f>CEILING(2.5, 2)</f>`,
	} {
		if !strings.Contains(sheetXML, want) {
			t.Errorf("sheet1.xml missing %s:\n%s", want, sheetXML)
		}
	}

	back, err := ReadXLSX(out.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	for ref, want := range s.Cells {
		if got := back.Sheets[0].Cells[ref]; got != want {
			t.Errorf("round-trip %s = %q, want %q", ref, got, want)
		}
	}

	// Verify case-insensitive _xlfn.xlws. and _xlfn._xlws. stripping on import.
	if got := stripXlfnPrefixes(`_XLFN.XLWS.FILTER(A1:A5, _xlfn.XLOOKUP(1, A1:A5, B1:B5))`); got != `FILTER(A1:A5, XLOOKUP(1, A1:A5, B1:B5))` {
		t.Fatalf("stripXlfnPrefixes = %q", got)
	}

	// Verify Tier 2 dot-named stats functions get _xlfn. prefixes on export while legacy aliases stay unprefixed.
	for _, fn := range []string{
		"MODE.SNGL", "STDEV.S", "STDEV.P", "VAR.S", "VAR.P",
		"PERCENTILE.INC", "PERCENTILE.EXC", "QUARTILE.INC", "QUARTILE.EXC",
		"PERCENTRANK.INC", "RANK.EQ", "RANK.AVG", "FORECAST.LINEAR",
		"NORM.DIST", "NORM.INV", "NORM.S.DIST", "NORM.S.INV",
		"T.DIST", "T.INV", "CHISQ.DIST", "CONFIDENCE.NORM",
	} {
		expr := fn + "(A1:A5)"
		want := "_xlfn." + expr
		if got := addXlfnPrefixes(expr); got != want {
			t.Errorf("addXlfnPrefixes(%q) = %q, want %q", expr, got, want)
		}
		if back := stripXlfnPrefixes(want); back != expr {
			t.Errorf("stripXlfnPrefixes(%q) = %q, want %q", want, back, expr)
		}
	}
	for _, legacy := range []string{
		"MODE", "STDEV", "STDEVP", "VAR", "VARP",
		"PERCENTILE", "QUARTILE", "PERCENTRANK", "RANK", "FORECAST",
		"TRANSPOSE", "FREQUENCY",
	} {
		expr := legacy + "(A1:A5)"
		if got := addXlfnPrefixes(expr); got != expr {
			t.Errorf("addXlfnPrefixes(%q) = %q, want unprefixed %q", expr, got, expr)
		}
	}

	// Verify Tier 3 dynamic array and lambda functions get _xlfn. / _xlfn._xlws. prefixes on export and round-trip via XLSX.
	for _, fn := range []string{
		"SORTBY", "UNIQUE", "SEQUENCE", "TOCOL", "TOROW",
		"VSTACK", "HSTACK", "TAKE", "DROP", "CHOOSECOLS", "CHOOSEROWS",
		"LET", "LAMBDA", "MAP", "REDUCE", "SCAN", "BYROW", "BYCOL",
		"MAKEARRAY", "ISOMITTED",
	} {
		expr := fn + "(A1:A5)"
		want := "_xlfn." + expr
		if got := addXlfnPrefixes(expr); got != want {
			t.Errorf("addXlfnPrefixes(%q) = %q, want %q", expr, got, want)
		}
		if back := stripXlfnPrefixes(want); back != expr {
			t.Errorf("stripXlfnPrefixes(%q) = %q, want %q", want, back, expr)
		}
	}

	wbDA := NewWorkbook("Sheet1", false)
	wbDA.Sheets[0].Cells = map[string]string{
		"A1": "10", "A2": "20", "A3": "30",
		"B1": `=LET(x, SEQUENCE(3), MAP(x, LAMBDA(v, v*2)))`,
		"C1": `=FILTER(A1:A3, A1:A3>15)`,
		"D1": `=SORT(UNIQUE(A1:A3))`,
		"E1": `=TRANSPOSE(A1:A3)`,
		"F1": `=FREQUENCY(A1:A3, {15,25})`,
		"G1": `=SUM(B1#)`,
	}
	var outDA bytes.Buffer
	if err := WriteXLSX(&outDA, wbDA); err != nil {
		t.Fatal(err)
	}
	archDA, err := zip.NewReader(bytes.NewReader(outDA.Bytes()), int64(outDA.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var xmlDA string
	for _, f := range archDA.File {
		if f.Name == "xl/worksheets/sheet1.xml" {
			r, _ := f.Open()
			b, _ := io.ReadAll(r)
			_ = r.Close()
			xmlDA = string(b)
		}
	}
	for _, want := range []string{
		`<f>_xlfn.LET(x, _xlfn.SEQUENCE(3), _xlfn.MAP(x, _xlfn.LAMBDA(v, v*2)))</f>`,
		`<f>_xlfn._xlws.FILTER(A1:A3, A1:A3&gt;15)</f>`,
		`<f>_xlfn._xlws.SORT(_xlfn.UNIQUE(A1:A3))</f>`,
		`<f>TRANSPOSE(A1:A3)</f>`,
		`<f>FREQUENCY(A1:A3, {15,25})</f>`,
		`<f>SUM(B1#)</f>`,
	} {
		if !strings.Contains(xmlDA, want) {
			t.Errorf("dynamic array sheet1.xml missing %s:\n%s", want, xmlDA)
		}
	}
	backDA, err := ReadXLSX(outDA.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	for ref, want := range wbDA.Sheets[0].Cells {
		if got := backDA.Sheets[0].Cells[ref]; got != want {
			t.Errorf("dynamic array round-trip %s = %q, want %q", ref, got, want)
		}
	}
}

func TestXLSXDate1904RoundTrip(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("Sheet1", false)
	wb.Date1904 = true
	wb.Sheets[0].Cells = map[string]string{
		"A1": "2024-03-15",
		"A2": "1904-01-01",
		"B1": "42",
	}
	wb.Sheets[0].Styles = map[string]Style{
		"A1": {Format: "date"},
		"A2": {Format: "date"},
	}

	// Stored format round-trip preserves Date1904.
	stored, err := Stored(wb)
	if err != nil {
		t.Fatal(err)
	}
	fromStored := FromStored(stored)
	if !fromStored.Date1904 {
		t.Fatal("Stored/FromStored lost Date1904")
	}

	var out bytes.Buffer
	if err := WriteXLSX(&out, wb); err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(out.Bytes()), int64(out.Len()))
	if err != nil {
		t.Fatal(err)
	}
	parts := map[string]string{}
	for _, f := range archive.File {
		r, _ := f.Open()
		b, _ := io.ReadAll(r)
		_ = r.Close()
		parts[f.Name] = string(b)
	}
	if !strings.Contains(parts["xl/workbook.xml"], `<workbookPr date1904="1"/>`) {
		t.Fatalf("workbook.xml missing date1904: %s", parts["xl/workbook.xml"])
	}
	if !strings.Contains(parts["xl/worksheets/sheet1.xml"], `<v>43904</v>`) || !strings.Contains(parts["xl/worksheets/sheet1.xml"], `<v>0</v>`) {
		t.Fatalf("sheet1.xml missing 1904-rebased date serials: %s", parts["xl/worksheets/sheet1.xml"])
	}

	back, err := ReadXLSX(out.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if !back.Date1904 {
		t.Fatal("ReadXLSX lost Date1904")
	}
	if back.Sheets[0].Cells["A1"] != "2024-03-15" || back.Sheets[0].Cells["A2"] != "1904-01-01" || back.Sheets[0].Cells["B1"] != "42" {
		t.Fatalf("date1904 cells = %#v", back.Sheets[0].Cells)
	}
}

func TestStyleWrapPersistence(t *testing.T) {
	t.Parallel()
	wrapFalse := false
	wrapTrue := true

	wb := NewWorkbook("Wrap", false)
	wb.Sheets[0].Cells = map[string]string{
		"A1": "Default omitted wrap",
		"B1": "Explicit wrap off",
		"C1": "Explicit wrap on",
		"D1": "Bold with wrap off",
	}
	wb.Sheets[0].Styles = map[string]Style{
		"A1": {Bold: true},
		"B1": {Wrap: &wrapFalse},
		"C1": {Wrap: &wrapTrue},
		"D1": {Bold: true, Wrap: &wrapFalse},
	}

	assertWrapStates := func(t *testing.T, label string, styles map[string]Style) {
		t.Helper()
		if got := styles["A1"]; !got.Bold || got.Wrap != nil {
			t.Fatalf("%s: A1 style = %+v, want bold=true wrap=nil", label, got)
		}
		if got := styles["B1"]; got.Wrap == nil || *got.Wrap != false {
			t.Fatalf("%s: B1 style = %+v, want wrap=&false", label, got)
		}
		if got := styles["C1"]; got.Wrap == nil || *got.Wrap != true {
			t.Fatalf("%s: C1 style = %+v, want wrap=&true", label, got)
		}
		if got := styles["D1"]; !got.Bold || got.Wrap == nil || *got.Wrap != false {
			t.Fatalf("%s: D1 style = %+v, want bold=true wrap=&false", label, got)
		}
	}

	// 1. Stored JSON header round-trip.
	stored, err := Stored(wb)
	if err != nil {
		t.Fatal(err)
	}
	header := strings.SplitN(stored, "\n", 2)[0]
	if !strings.Contains(header, `"B1":{"wrap":false}`) {
		t.Fatalf("stored JSON dropped explicit wrap:false: %s", header)
	}
	if !strings.Contains(header, `"C1":{"wrap":true}`) {
		t.Fatalf("stored JSON missing explicit wrap:true: %s", header)
	}
	if strings.Contains(header, `"A1":{"bold":true,"wrap"`) {
		t.Fatalf("stored JSON should omit nil wrap on A1: %s", header)
	}
	assertWrapStates(t, "Stored/FromStored", FromStored(stored).Sheets[0].Styles)

	// 2. Vault YAML frontmatter round-trip.
	meta, body := Encode(wb)
	rawYAML, err := yaml.Marshal(meta)
	if err != nil {
		t.Fatal(err)
	}
	yamlText := string(rawYAML)
	if !strings.Contains(yamlText, "wrap: false") || !strings.Contains(yamlText, "wrap: true") {
		t.Fatalf("YAML missing explicit wrap values:\n%s", yamlText)
	}
	var decodedMeta Meta
	if err := yaml.Unmarshal(rawYAML, &decodedMeta); err != nil {
		t.Fatal(err)
	}
	assertWrapStates(t, "YAML Encode/Decode", Decode(decodedMeta, body).Sheets[0].Styles)

	// 3. XLSX export/import round-trip.
	var xlsx bytes.Buffer
	if err := WriteXLSX(&xlsx, wb); err != nil {
		t.Fatal(err)
	}
	fromXLSX, err := ReadXLSX(xlsx.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	assertWrapStates(t, "XLSX Write/Read", fromXLSX.Sheets[0].Styles)
}
