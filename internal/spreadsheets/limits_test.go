package spreadsheets

import (
	"archive/zip"
	"bytes"
	"io"
	"strconv"
	"strings"
	"testing"
)

func TestDeepFormulaChainFailsCleanly(t *testing.T) {
	wb := NewWorkbook("Deep", false)
	const last = 100_000
	wb.Sheets[0].Cells["A1"] = "1"
	for row := 2; row <= last; row++ {
		wb.Sheets[0].Cells["A"+strconv.Itoa(row)] = "=A" + strconv.Itoa(row-1) + "+1"
	}
	e := NewEvaluator(wb)
	if got := e.Value(0, Cell{last - 1, 0}); got.Kind != KindError || got.String() != ErrRef {
		t.Fatalf("end of a deep chain = %q, want %s", got.String(), ErrRef)
	}
	if len(e.stack) != 0 || e.depth != 0 {
		t.Fatalf("stack = %d depth = %d after evaluating", len(e.stack), e.depth)
	}
	// Read from the top, as exports do, every cell is one step from a cached one.
	fresh := NewEvaluator(wb)
	for row := 0; row < 2000; row++ {
		if got := fresh.Value(0, Cell{row, 0}).String(); got != strconv.Itoa(row+1) {
			t.Fatalf("A%d = %q", row+1, got)
		}
	}
	// A chain within the bound evaluates from its far end.
	if got := NewEvaluator(wb).Value(0, Cell{maxEvalDepth - 1, 0}).String(); got != strconv.Itoa(maxEvalDepth) {
		t.Fatalf("A%d = %q", maxEvalDepth, got)
	}
}

func TestDeeplyNestedFormulasFailCleanly(t *testing.T) {
	nested := func(open, close string, levels int) string {
		return strings.Repeat(open, levels) + "1" + strings.Repeat(close, levels)
	}
	for name, parts := range map[string][2]string{"parentheses": {"(", ")"}, "calls": {"ABS(", ")"}, "signs": {"-", ""}} {
		if _, err := ParseFormula(nested(parts[0], parts[1], maxParseDepth)); err != nil {
			t.Errorf("%s at the bound: %v", name, err)
		}
		for _, levels := range []int{maxParseDepth + 1, 1_000_000} {
			if _, err := ParseFormula(nested(parts[0], parts[1], levels)); err == nil {
				t.Errorf("%d nested %s parsed", levels, name)
			}
		}
	}
	e := NewEvaluator(NewWorkbook("Deep", false))
	if got := e.Evaluate(0, nested("(", ")", 10_000)).String(); got != ErrParse {
		t.Fatalf("deep parentheses = %q", got)
	}
	// Operator chains parse in a loop but evaluate recursively.
	if got := e.Evaluate(0, "1"+strings.Repeat("+1", 1_000_000)).String(); got != ErrRef {
		t.Fatalf("long operator chain = %q", got)
	}
	if got := e.Evaluate(0, "1"+strings.Repeat("+1", 999)).String(); got != "1000" {
		t.Fatalf("1000 terms = %q", got)
	}
}

func TestReadXLSXByteBudget(t *testing.T) {
	archive := func(sheets int, padding int) []byte {
		var buf bytes.Buffer
		z := zip.NewWriter(&buf)
		add := func(name, body string) {
			w, _ := z.Create(name)
			_, _ = io.WriteString(w, body)
		}
		entries := ""
		for i := 1; i <= sheets; i++ {
			entries += `<sheet name="S` + strconv.Itoa(i) + `" sheetId="` + strconv.Itoa(i) + `" r:id="rId1"/>`
		}
		add("xl/workbook.xml", `<workbook xmlns="`+nsMain+`" xmlns:r="`+nsRelationships+`"><sheets>`+entries+`</sheets></workbook>`)
		add("xl/_rels/workbook.xml.rels", `<Relationships xmlns="`+nsPackageRels+`"><Relationship Id="rId1" Type="`+relWorksheet+`" Target="worksheets/data.xml"/></Relationships>`)
		add("xl/worksheets/data.xml", `<worksheet xmlns="`+nsMain+`">`+strings.Repeat(" ", padding)+`</worksheet>`)
		_ = z.Close()
		return buf.Bytes()
	}
	if _, err := ReadXLSX(archive(MaxSheets+1, 0)); err == nil || !strings.Contains(err.Error(), "sheets") {
		t.Fatalf("expected a sheet limit error instead of a partial workbook: %v", err)
	}
	if _, err := ReadXLSX(archive(2, 1<<20)); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadXLSX(archive(1, maxXLSXPart)); err == nil || !strings.Contains(err.Error(), "64 MiB") {
		t.Fatalf("oversized part: %v", err)
	}
	// Each part is within its own bound; together they pass the total.
	if _, err := ReadXLSX(archive(3, 50<<20)); err == nil || !strings.Contains(err.Error(), "128 MiB") {
		t.Fatalf("total budget: %v", err)
	}
}
