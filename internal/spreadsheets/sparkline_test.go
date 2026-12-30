package spreadsheets

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"
)

func TestSparklineParity(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("testdata/sparklines.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cells map[string]string
		Cases [][2]string
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	wb := NewWorkbook("Data", true)
	wb.Sheets[0].Cells = fixture.Cells
	e := NewEvaluator(wb)
	for _, c := range fixture.Cases {
		got := e.Evaluate(0, c[0])
		if got.String() != c[1] || (got.Kind == KindError) != IsErrorValue(c[1]) {
			t.Errorf("%s returned %+v, expected %s", c[0], got, c[1])
		}
	}
}

func TestSparklineReopen(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("މާލެ", true)
	wb.Sheets = append(wb.Sheets, NewSheet("Source", false))
	wb.Sheets[1].Cells = map[string]string{"A1": "-4", "A3": "7"}
	formula := `=SPARKLINE(Source!A1:A3,"column",-5,10)`
	wb.Sheets[0].Cells["C2"] = formula
	stored, err := Stored(wb)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if _, err := WriteXLSXWithReport(&buf, wb); err != nil {
		t.Fatal(err)
	}
	imported, _, err := ReadXLSXWithReport(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	for _, round := range []*Workbook{FromStored(stored), imported} {
		if round.Sheets[0].Cells["C2"] != formula {
			t.Fatal(round.Sheets[0].Cells)
		}
		got := NewEvaluator(round).Value(0, Cell{1, 2})
		if got.String() != "column · values 2/3 · gaps 1 · scale -5 to 10" {
			t.Fatal(got)
		}
		round.Sheets[1].Cells["A3"] = "11"
		if got := NewEvaluator(round).Value(0, Cell{1, 2}); got != Error(ErrNum) {
			t.Fatal(got)
		}
	}
}
