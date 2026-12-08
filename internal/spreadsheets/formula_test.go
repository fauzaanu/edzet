package spreadsheets

import (
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"
)

type fixtureSheet struct {
	Name  string            `json:"name"`
	Cells map[string]string `json:"cells"`
}

type fixture struct {
	Name   string         `json:"name"`
	Sheets []fixtureSheet `json:"sheets"`
	Expect map[string]any `json:"expect"`
}

// TestFormulaFixtures runs the cases shared with the TypeScript engine.
func TestFormulaFixtures(t *testing.T) {
	data, err := os.ReadFile("testdata/formulas.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixtures []fixture
	if err := json.Unmarshal(data, &fixtures); err != nil {
		t.Fatal(err)
	}
	if len(fixtures) < 10 {
		t.Fatalf("only %d fixtures", len(fixtures))
	}
	for _, item := range fixtures {
		t.Run(item.Name, func(t *testing.T) {
			wb := &Workbook{}
			for _, sheet := range item.Sheets {
				wb.Sheets = append(wb.Sheets, &Sheet{Name: sheet.Name, Cells: sheet.Cells})
			}
			// Evaluate in two orders: results must not depend on which cell is
			// computed first.
			for pass := 0; pass < 2; pass++ {
				e := NewEvaluator(wb)
				refs := make([]string, 0, len(item.Expect))
				for ref := range item.Expect {
					refs = append(refs, ref)
				}
				if pass == 1 {
					for i, j := 0, len(refs)-1; i < j; i, j = i+1, j-1 {
						refs[i], refs[j] = refs[j], refs[i]
					}
				}
				for _, ref := range refs {
					want := item.Expect[ref]
					sheetName, cellRef, _ := SplitSheetRef(ref)
					index := 0
					if sheetName != "" {
						_, index = wb.Sheet(sheetName)
					}
					got := e.Value(index, mustCell(t, cellRef))
					checkValue(t, ref, got, want)
				}
			}
		})
	}
}

func mustCell(t *testing.T, ref string) Cell {
	t.Helper()
	cell, err := ParseCell(ref)
	if err != nil {
		t.Fatal(err)
	}
	return cell
}

func checkValue(t *testing.T, ref string, got Value, want any) {
	t.Helper()
	switch want := want.(type) {
	case float64:
		if got.Kind != KindNumber || math.Abs(got.Num-want) > 1e-9*math.Max(1, math.Abs(want)) {
			t.Errorf("%s = %v (%v), want %v", ref, got.String(), got.Kind, want)
		}
	case bool:
		if got.Kind != KindBool || got.Bool != want {
			t.Errorf("%s = %v, want %v", ref, got.String(), want)
		}
	case string:
		if IsErrorValue(want) {
			if got.Kind != KindError || got.Text != want {
				t.Errorf("%s = %v, want error %v", ref, got.String(), want)
			}
		} else if got.Kind != KindText || got.Text != want {
			t.Errorf("%s = %q (%v), want %q", ref, got.String(), got.Kind, want)
		}
	default:
		t.Fatalf("%s: unsupported expectation %T", ref, want)
	}
}

func TestReferences(t *testing.T) {
	for col, name := range map[int]string{0: "A", 25: "Z", 26: "AA", 701: "ZZ", 702: "AAA", 16383: "XFD"} {
		if ColumnName(col) != name || ColumnIndex(name) != col {
			t.Errorf("column %d <-> %s", col, name)
		}
	}
	if ColumnIndex("XFE") != -1 || ColumnIndex("") != -1 {
		t.Error("columns past XFD must be rejected")
	}
	for _, bad := range []string{"A0", "1A", "A", "A1048577", "$", "A1B", ""} {
		if _, err := ParseCell(bad); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
	r, err := ParseRange("$C$10:a2")
	if err != nil || r.String() != "A2:C10" || r.Rows() != 9 || r.Cols() != 3 {
		t.Fatalf("range = %v %v", r, err)
	}
	if r, err := ParseRange("B:D"); err != nil || r.Start != (Cell{0, 1}) || r.End.Row != MaxRows-1 {
		t.Fatalf("column range = %v %v", r, err)
	}
	for ref, want := range map[string][2]string{
		"Sheet2!A1":          {"Sheet2", "A1"},
		"'Sales 2024'!A1:B2": {"Sales 2024", "A1:B2"},
		"'It''s'!C3":         {"It's", "C3"},
		"B5":                 {"", "B5"},
	} {
		sheet, rest, err := SplitSheetRef(ref)
		if err != nil || sheet != want[0] || rest != want[1] {
			t.Errorf("%s -> %q %q %v", ref, sheet, rest, err)
		}
	}
	for name, want := range map[string]string{"Data": "Data", "Sales 2024": "'Sales 2024'", "AB12": "'AB12'", "It's": "'It''s'"} {
		if got := QuoteSheet(name); got != want {
			t.Errorf("QuoteSheet(%q) = %q", name, got)
		}
	}
}

func TestNumberText(t *testing.T) {
	for n, want := range map[float64]string{0: "0", 1: "1", -2.5: "-2.5", 0.1 + 0.2: "0.3", 1e21: "1e+21", 123456789012: "123456789012",
		0.000001: "0.000001", 1.5e-7: "1.5e-7", 1.0 / 3: "0.333333333333333"} {
		if got := NumberText(n); got != want {
			t.Errorf("NumberText(%v) = %q, want %q", n, got, want)
		}
	}
	if serial, ok := ParseNumber("2024-02-29"); !ok || serial != 45351 || SerialDate(serial) != "2024-02-29" {
		t.Fatalf("date serial = %v %v", serial, ok)
	}
	if _, ok := ParseNumber("2023-02-29"); ok {
		t.Fatal("invalid date parsed")
	}
}

func TestEvaluateLargeSparseRange(t *testing.T) {
	wb := NewWorkbook("Sheet1", false)
	cells := wb.Sheets[0].Cells
	for i := 1; i <= 5000; i++ {
		cells["A"+itoa(i)] = itoa(i)
	}
	cells["C1"] = "=SUM(A1:A1000000)"
	cells["C2"] = "=SUMIF(A:A, \">4990\")"
	cells["C3"] = "=VLOOKUP(4999, A:A, 1, FALSE)"
	e := NewEvaluator(wb)
	if v := e.Value(0, Cell{0, 2}); v.Num != 12502500 {
		t.Fatalf("SUM = %v", v.String())
	}
	if v := e.Value(0, Cell{1, 2}); v.Num != 49955 {
		t.Fatalf("SUMIF = %v", v.String())
	}
	if v := e.Value(0, Cell{2, 2}); v.Num != 4999 {
		t.Fatalf("VLOOKUP = %v", v.String())
	}
}

func itoa(n int) string { return strings.TrimSpace(NumberText(float64(n))) }
