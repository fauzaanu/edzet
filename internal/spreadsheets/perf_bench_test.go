package spreadsheets

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"testing"
)

func refRound15(n float64) float64 {
	if n == 0 || math.IsNaN(n) || math.IsInf(n, 0) {
		return n
	}
	res, _ := strconv.ParseFloat(strconv.FormatFloat(n, 'g', 15, 64), 64)
	return res
}

func TestRound15Parity(t *testing.T) {
	t.Parallel()
	cases := []float64{
		0, -0.0, 1, -1, 42, -999999999999999, 999999999999999,
		0.1 + 0.2, 0.1 * 3, 1.005 * 100, 2.675 * 100, 1.0 / 3, 1.0 / 7, -1.0 / 7,
		1e-7, 1e-8, 1e-20, 1e14, 1e15, 1e21, 1.2345678901234567,
		9.999999999999998, 999.9999999999999, 1000.0000000000001,
		0.000000123456789012345, 123456789012345.6, math.Pi, math.E,
		math.Inf(1), math.Inf(-1),
	}
	for _, n := range cases {
		got := round15(n)
		want := refRound15(n)
		if got != want {
			t.Errorf("round15(%.17g) = %.17g, want %.17g", n, got, want)
		}
	}
	for a := 1; a <= 50; a++ {
		for b := 1; b <= 50; b++ {
			for _, mult := range []float64{1e-6, 1e-3, 1, 1e3, 1e6, 1e9, -1} {
				n := (float64(a) / float64(b)) * mult
				got := round15(n)
				want := refRound15(n)
				if got != want {
					t.Fatalf("round15(%.17g) = %.17g, want %.17g", n, got, want)
				}
			}
		}
	}
	if !math.IsNaN(round15(math.NaN())) {
		t.Error("round15(NaN) should be NaN")
	}
}

func TestLookupExactAndApproximateEdgeCases(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("Sheet1", false)
	c := wb.Sheets[0].Cells
	// Header + sorted numbers with duplicates and empty gaps
	c["A1"] = "Score"
	c["A2"] = "10"
	c["A4"] = "20"
	c["A5"] = "20"
	c["A6"] = "20"
	c["A9"] = "30"
	c["B1"] = "Grade"
	c["B2"] = "F"
	c["B4"] = "C1"
	c["B5"] = "C2"
	c["B6"] = "C3"
	c["B9"] = "A"

	// Exact match returns FIRST duplicate; approximate match returns LAST duplicate
	c["D1"] = `=VLOOKUP(20, A1:B9, 2, FALSE)`
	c["D2"] = `=VLOOKUP(20, A1:B9, 2, TRUE)`
	c["D3"] = `=VLOOKUP(25, A1:B9, 2, TRUE)`
	c["D4"] = `=VLOOKUP(5, A1:B9, 2, TRUE)`
	c["D5"] = `=MATCH(20, A1:A9, 0)`
	c["D6"] = `=MATCH(20, A1:A9, 1)`

	// Descending MATCH with gaps and duplicates
	c["E1"] = "100"
	c["E3"] = "50"
	c["E4"] = "50"
	c["E6"] = "10"
	c["D7"] = `=MATCH(50, E1:E6, -1)`
	c["D8"] = `=MATCH(60, E1:E6, -1)`
	c["D9"] = `=MATCH(120, E1:E6, -1)`

	// Self-reference later in lookup column must NOT trigger #CYCLE! if earlier row matches
	c["F1"] = "hit"
	c["G1"] = "99"
	c["F5"] = `=VLOOKUP("hit", F1:G5, 2, FALSE)`

	// Sparse COUNTIF matching blanks and SUMIFS with blank criterion
	c["H1"] = "x"
	c["H10000"] = "y"
	c["I1"] = "10"
	c["I5000"] = "25"
	c["I10000"] = "5"
	c["D10"] = `=COUNTIF(H1:H10000, "")`
	c["D11"] = `=COUNTIF(H1:H10000, "<>x")`
	c["D12"] = `=SUMIF(H1:H10000, "", I1:I10000)`

	e := NewEvaluator(wb)
	checkValue(t, "D1", e.Value(0, mustCell(t, "D1")), "C1")
	checkValue(t, "D2", e.Value(0, mustCell(t, "D2")), "C3")
	checkValue(t, "D3", e.Value(0, mustCell(t, "D3")), "C3")
	checkValue(t, "D4", e.Value(0, mustCell(t, "D4")), "#N/A")
	checkValue(t, "D5", e.Value(0, mustCell(t, "D5")), 4.0)
	checkValue(t, "D6", e.Value(0, mustCell(t, "D6")), 6.0)
	checkValue(t, "D7", e.Value(0, mustCell(t, "D7")), 4.0)
	checkValue(t, "D8", e.Value(0, mustCell(t, "D8")), 1.0)
	checkValue(t, "D9", e.Value(0, mustCell(t, "D9")), "#N/A")
	checkValue(t, "F5", e.Value(0, mustCell(t, "F5")), 99.0)
	checkValue(t, "D10", e.Value(0, mustCell(t, "D10")), 9998.0)
	checkValue(t, "D11", e.Value(0, mustCell(t, "D11")), 9999.0)
	checkValue(t, "D12", e.Value(0, mustCell(t, "D12")), 25.0)
}

func TestStoredValidatedParity(t *testing.T) {
	t.Parallel()
	wb1 := sampleWorkbook()
	wb1.Sheets[0].Cells["$d$4"] = "normalized"
	wb1.Sheets[0].Cells["e5"] = ""
	wb2 := wb1.Clone()

	wb1.Normalize()
	if err := wb1.Validate(); err != nil {
		t.Fatal(err)
	}
	want, err := Stored(wb1)
	if err != nil {
		t.Fatal(err)
	}

	got, err := StoredValidated(wb2)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("StoredValidated differs:\nGOT:\n%s\nWANT:\n%s", got, want)
	}
	if wb2.Sheets[0].Cells["D4"] != "normalized" || wb2.Sheets[0].Cells["e5"] != "" {
		t.Fatalf("wb2 was not normalized in place: %+v", wb2.Sheets[0].Cells)
	}
}

func BenchmarkVLookup5000(b *testing.B) {
	wb := NewWorkbook("Lookup", false)
	prices := NewSheet("Prices", false)
	wb.Sheets = append(wb.Sheets, prices)
	for i := 1; i <= 5000; i++ {
		prices.Cells["A"+strconv.Itoa(i)] = "SKU-" + strconv.Itoa(i)
		prices.Cells["B"+strconv.Itoa(i)] = strconv.Itoa(i * 10)
		wb.Sheets[0].Cells["A"+strconv.Itoa(i)] = "SKU-" + strconv.Itoa(5001-i)
		wb.Sheets[0].Cells["B"+strconv.Itoa(i)] = fmt.Sprintf("=VLOOKUP(A%d, Prices!A$1:B$5000, 2, FALSE)", i)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		e := NewEvaluator(wb)
		for row := 0; row < 5000; row++ {
			v := e.Value(0, Cell{Row: row, Col: 1})
			if v.Kind != KindNumber {
				b.Fatalf("row %d: %v", row, v)
			}
		}
	}
}

func BenchmarkApproximateVLookup5000(b *testing.B) {
	wb := NewWorkbook("Lookup", false)
	prices := NewSheet("Prices", false)
	wb.Sheets = append(wb.Sheets, prices)
	for i := 1; i <= 5000; i++ {
		prices.Cells["A"+strconv.Itoa(i)] = strconv.Itoa(i * 2)
		prices.Cells["B"+strconv.Itoa(i)] = strconv.Itoa(i * 10)
		wb.Sheets[0].Cells["A"+strconv.Itoa(i)] = strconv.Itoa(i*2 + 1)
		wb.Sheets[0].Cells["B"+strconv.Itoa(i)] = fmt.Sprintf("=VLOOKUP(A%d, Prices!A$1:B$5000, 2, TRUE)", i)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		e := NewEvaluator(wb)
		for row := 0; row < 5000; row++ {
			v := e.Value(0, Cell{Row: row, Col: 1})
			if v.Kind != KindNumber {
				b.Fatalf("row %d: %v", row, v)
			}
		}
	}
}

func BenchmarkSumIfsSparse50k(b *testing.B) {
	wb := NewWorkbook("Data", false)
	c := wb.Sheets[0].Cells
	for i := 1; i <= 500; i++ {
		r := strconv.Itoa(i * 100)
		if i%2 == 0 {
			c["A"+r] = "north"
		} else {
			c["A"+r] = "south"
		}
		c["B"+r] = strconv.Itoa(i)
	}
	c["D1"] = `=SUMIFS(B1:B50000, A1:A50000, "north", B1:B50000, ">100")`
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		e := NewEvaluator(wb)
		v := e.Value(0, Cell{0, 3})
		if v.Kind != KindNumber || v.Num == 0 {
			b.Fatalf("unexpected SUMIFS: %v", v)
		}
	}
}

func BenchmarkRecalc10kCells(b *testing.B) {
	wb := NewWorkbook("Sheet1", false)
	c := wb.Sheets[0].Cells
	for i := 1; i <= 2500; i++ {
		r := strconv.Itoa(i)
		c["A"+r] = strconv.Itoa(i)
		c["B"+r] = strconv.Itoa(i * 3)
		c["C"+r] = fmt.Sprintf("=A%s*B%s+1", r, r)
		c["D"+r] = fmt.Sprintf("=IF(C%s>1000, C%s*0.9, C%s)", r, r, r)
	}
	c["E1"] = "=SUM(D1:D2500)"
	c["E2"] = `=SUMIF(A1:A2500, ">1250", D1:D2500)`
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		e := NewEvaluator(wb)
		e.EvaluateSheet(0)
	}
}

func BenchmarkStoredValidated50kCells(b *testing.B) {
	wb := NewWorkbook("Sheet1", false)
	c := wb.Sheets[0].Cells
	for r := 0; r < 5000; r++ {
		for col := 0; col < 10; col++ {
			c[Cell{Row: r, Col: col}.String()] = strconv.Itoa(r*10 + col)
		}
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := StoredValidated(wb); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkReadXLSXSharedFormulas10k(b *testing.B) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	add := func(name, body string) {
		w, _ := z.Create(name)
		_, _ = io.WriteString(w, body)
	}
	add("xl/workbook.xml", `<workbook xmlns="`+nsMain+`" xmlns:r="`+nsRelationships+`"><sheets><sheet name="Data" sheetId="1" r:id="rId1"/></sheets></workbook>`)
	add("xl/_rels/workbook.xml.rels", `<Relationships xmlns="`+nsPackageRels+`"><Relationship Id="rId1" Type="`+relWorksheet+`" Target="worksheets/sheet1.xml"/></Relationships>`)
	var sb strings.Builder
	sb.WriteString(`<worksheet xmlns="` + nsMain + `"><sheetData>`)
	sb.WriteString(`<row r="1"><c r="A1"><v>1</v></c><c r="B1"><f t="shared" ref="B1:B10000" si="0">SUM($A1:A1)*2+1</f><v>3</v></c></row>`)
	for i := 2; i <= 10000; i++ {
		fmt.Fprintf(&sb, `<row r="%d"><c r="A%d"><v>%d</v></c><c r="B%d"><f t="shared" si="0"/><v>%d</v></c></row>`, i, i, i, i, i*2+1)
	}
	sb.WriteString(`</sheetData></worksheet>`)
	add("xl/worksheets/sheet1.xml", sb.String())
	_ = z.Close()
	data := buf.Bytes()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		wb, err := ReadXLSX(data)
		if err != nil || len(wb.Sheets[0].Cells) != 20000 {
			b.Fatalf("ReadXLSX: err=%v cells=%d", err, len(wb.Sheets[0].Cells))
		}
	}
}

func BenchmarkWriteXLSXStyled10k(b *testing.B) {
	wb := NewWorkbook("Styled", false)
	s := wb.Sheets[0]
	s.Styles = make(map[string]Style, 10000)
	two := 2
	st1 := Style{Bold: true, Fill: "#eef2ff", Format: "currency", Currency: "MVR", Decimals: &two}
	st2 := Style{Italic: true, Color: "#0f766e", Align: "right", Border: &Border{Bottom: "thin"}}
	for r := 0; r < 2500; r++ {
		for c := 0; c < 4; c++ {
			ref := Cell{Row: r, Col: c}.String()
			s.Cells[ref] = strconv.Itoa(r*4 + c)
			if (r+c)%2 == 0 {
				s.Styles[ref] = st1
			} else {
				s.Styles[ref] = st2
			}
		}
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var out bytes.Buffer
		if err := WriteXLSX(&out, wb); err != nil {
			b.Fatal(err)
		}
	}
}
