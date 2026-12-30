package spreadsheets

import (
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"
	"time"
)

type fixtureSheet struct {
	Name  string            `json:"name"`
	Cells map[string]string `json:"cells"`
}

type fixture struct {
	Name        string                  `json:"name"`
	Sheets      []fixtureSheet          `json:"sheets"`
	ScriptCache map[string]ScriptResult `json:"scriptCache,omitempty"`
	Expect      map[string]any          `json:"expect"`
}

// TestFormulaFixtures runs the cases shared with the TypeScript engine.
func TestFormulaFixtures(t *testing.T) {
	t.Parallel()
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
			wb := &Workbook{ScriptCache: item.ScriptCache}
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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

func TestDateSerial1900And1904(t *testing.T) {
	t.Parallel()
	cases := []struct {
		iso    string
		serial float64
	}{
		{"1900-01-01", 1},
		{"1900-01-31", 31},
		{"1900-02-01", 32},
		{"1900-02-28", 59},
		{"1900-02-29", 60},
		{"1900-03-01", 61},
		{"1904-01-01", 1462},
		{"2024-02-29", 45351},
		{"9999-12-31", 2958465},
	}
	for _, tc := range cases {
		got, ok := ParseNumber(tc.iso)
		if !ok || got != tc.serial {
			t.Errorf("ParseNumber(%q) = (%v, %v), want (%v, true)", tc.iso, got, ok, tc.serial)
		}
		if back := SerialDate(tc.serial); back != tc.iso {
			t.Errorf("SerialDate(%v) = %q, want %q", tc.serial, back, tc.iso)
		}
	}
	if _, ok := ParseNumber("1899-12-31"); ok {
		t.Error("1899-12-31 should not parse as a 1900-system serial")
	}
	if s, ok := DateSerialForSystem(1904, 1, 1, true); !ok || s != 0 || SerialDateForSystem(0, true) != "1904-01-01" {
		t.Fatalf("1904 epoch: %v %v %q", s, ok, SerialDateForSystem(0, true))
	}
	if s, ok := DateSerialForSystem(2024, 3, 15, true); !ok || s != 43904 || SerialDateForSystem(43904, true) != "2024-03-15" {
		t.Fatalf("1904 date: %v %v %q", s, ok, SerialDateForSystem(43904, true))
	}
	if _, ok := DateSerialForSystem(1903, 12, 31, true); ok {
		t.Error("1903-12-31 should be rejected in 1904 system")
	}
}

func TestEvaluatorOptionsAndStandalone(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("Sheet1", false)
	fixed := time.Date(2026, 5, 10, 14, 30, 0, 0, time.UTC)
	d1904 := true
	e := NewEvaluatorWithOptions(wb, EvalOptions{
		Now:      func() time.Time { return fixed },
		Rand:     func() float64 { return 0.42 },
		Date1904: &d1904,
	})
	if !e.now().Equal(fixed) || e.rand() != 0.42 || !e.date1904 {
		t.Fatalf("options not applied: now=%v rand=%v date1904=%v", e.now(), e.rand(), e.date1904)
	}
	// Standalone ROW()/COLUMN() without an active cell return 1.
	if v := e.Evaluate(0, "ROW()"); v != Number(1) {
		t.Fatalf("standalone ROW() = %+v", v)
	}
	if v := e.Evaluate(0, "COLUMN()"); v != Number(1) {
		t.Fatalf("standalone COLUMN() = %+v", v)
	}
	// Default evaluator caches now within a single evaluator instance.
	def := NewEvaluator(wb)
	t1 := def.now()
	t2 := def.now()
	if !t1.Equal(t2) {
		t.Fatalf("default now not cached: %v vs %v", t1, t2)
	}
}

func TestSubtotalHiddenRows(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("Sheet1", false)
	s := wb.Sheets[0]
	s.Cells = map[string]string{
		"A1": "10",
		"A2": "20",
		"A3": "30",
		"A4": "=1/0",
		"B1": "=SUBTOTAL(9, A1:A3)",
		"B2": "=SUBTOTAL(109, A1:A3)",
		"B3": "=SUBTOTAL(109, A1:A4)",
		"B4": "=SUBTOTAL(101, A1:A3)",
	}
	s.Rows = map[string]int{"2": 0, "4": 0}
	e := NewEvaluator(wb)
	if v := e.Value(0, Cell{0, 1}); v != Number(60) {
		t.Fatalf("SUBTOTAL(9) = %+v, want 60", v)
	}
	if v := e.Value(0, Cell{1, 1}); v != Number(40) {
		t.Fatalf("SUBTOTAL(109) = %+v, want 40", v)
	}
	if v := e.Value(0, Cell{2, 1}); v != Number(40) {
		t.Fatalf("SUBTOTAL(109) skipping hidden error = %+v, want 40", v)
	}
	if v := e.Value(0, Cell{3, 1}); v != Number(20) {
		t.Fatalf("SUBTOTAL(101) = %+v, want 20", v)
	}
}

func TestWave2VolatileAndDate1904(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("Sheet1", false)
	fixed := time.Date(2026, 5, 10, 14, 30, 0, 0, time.UTC)
	seq := []float64{0.0, 0.5, 0.9999}
	idx := 0
	e := NewEvaluatorWithOptions(wb, EvalOptions{
		Now: func() time.Time { return fixed },
		Rand: func() float64 {
			v := seq[idx%len(seq)]
			idx++
			return v
		},
	})
	// 2026-05-10 in 1900 date system is 46152.
	wantToday, ok := DateSerialForSystem(2026, 5, 10, false)
	if !ok {
		t.Fatal("DateSerialForSystem failed")
	}
	if v := e.Evaluate(0, "TODAY()"); v != Number(wantToday) {
		t.Fatalf("TODAY() = %+v, want %v", v, wantToday)
	}
	wantNow := wantToday + (14.5 / 24.0)
	if v := e.Evaluate(0, "NOW()"); v.Kind != KindNumber || math.Abs(v.Num-wantNow) > 1e-12 {
		t.Fatalf("NOW() = %+v, want %v", v, wantNow)
	}
	if v := e.Evaluate(0, "RAND()"); v != Number(0.0) {
		t.Fatalf("RAND() #1 = %+v, want 0", v)
	}
	if v := e.Evaluate(0, "RANDBETWEEN(1, 6)"); v != Number(4) {
		t.Fatalf("RANDBETWEEN(1, 6) @ 0.5 = %+v, want 4", v)
	}
	if v := e.Evaluate(0, "RANDBETWEEN(1, 6)"); v != Number(6) {
		t.Fatalf("RANDBETWEEN(1, 6) @ 0.9999 = %+v, want 6", v)
	}
	if v := e.Evaluate(0, "RANDBETWEEN(10, 5)"); v != Error(ErrNum) {
		t.Fatalf("RANDBETWEEN(10, 5) = %+v, want #NUM!", v)
	}
	if v := e.Evaluate(0, "RANDBETWEEN(1.2, 5.8)"); v != Number(2) {
		t.Fatalf("RANDBETWEEN(1.2, 5.8) @ 0.0 = %+v, want 2", v)
	}

	// Verify 1904 date system for TODAY, NOW, DATE, YEAR/MONTH/DAY.
	d1904 := true
	e1904 := NewEvaluatorWithOptions(wb, EvalOptions{
		Now:      func() time.Time { return fixed },
		Date1904: &d1904,
	})
	want1904, _ := DateSerialForSystem(2026, 5, 10, true)
	if v := e1904.Evaluate(0, "TODAY()"); v != Number(want1904) {
		t.Fatalf("1904 TODAY() = %+v, want %v", v, want1904)
	}
	if v := e1904.Evaluate(0, "DATE(1904, 1, 1)"); v != Number(0) {
		t.Fatalf("1904 DATE(1904,1,1) = %+v, want 0", v)
	}
	if v := e1904.Evaluate(0, "YEAR(0)"); v != Number(1904) {
		t.Fatalf("1904 YEAR(0) = %+v, want 1904", v)
	}
	if v := e1904.Evaluate(0, `TEXT(DATE(2024, 3, 15), "yyyy-mm-dd")`); v != Text("2024-03-15") {
		t.Fatalf("1904 TEXT date = %+v", v)
	}

	// Verify Wave 6 function count (217 + 4 = 221).
	if got := len(Functions()); got != 221 {
		t.Fatalf("len(Functions()) = %d, want 221", got)
	}
}

func TestWave4DynamicArraysBoundsAndSpills(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("Sheet1", false)
	s := wb.Sheets[0]
	s.Cells = map[string]string{
		"A1":        "=SEQUENCE(2, 3)",
		"A1048575":  "=SEQUENCE(5)",
		"XFC1":      "=SEQUENCE(1, 5)",
		"E1":        "=SEQUENCE(100000, 100000)",
		"E2":        "=SEQUENCE(500, 500)",
		"E3":        "=MAKEARRAY(1000, 1000, LAMBDA(r, c, r+c))",
		"E4":        "=LET(f, LAMBDA(x, f(x+1)), f(1))",
	}
	e := NewEvaluator(wb)
	if v := e.Value(0, mustCell(t, "E1")); v != Error(ErrNum) {
		t.Fatalf("SEQUENCE(100000, 100000) = %+v, want #NUM!", v)
	}
	if v := e.Value(0, mustCell(t, "E2")); v != Error(ErrNum) {
		t.Fatalf("SEQUENCE(500, 500) = %+v, want #NUM!", v)
	}
	if v := e.Value(0, mustCell(t, "E3")); v != Error(ErrNum) {
		t.Fatalf("MAKEARRAY(1000, 1000, ...) = %+v, want #NUM!", v)
	}
	if v := e.Value(0, mustCell(t, "E4")); v != Error(ErrNum) {
		t.Fatalf("infinite recursive LAMBDA = %+v, want #NUM!", v)
	}
	if v := e.Value(0, mustCell(t, "A1048575")); v != Error(ErrSpill) {
		t.Fatalf("out-of-bounds row spill = %+v, want #SPILL!", v)
	}
	if v := e.Value(0, mustCell(t, "XFC1")); v != Error(ErrSpill) {
		t.Fatalf("out-of-bounds col spill = %+v, want #SPILL!", v)
	}

	sheetVals := e.EvaluateSheet(0)
	for ref, want := range map[string]float64{
		"A1": 1, "B1": 2, "C1": 3,
		"A2": 4, "B2": 5, "C2": 6,
	} {
		if got, ok := sheetVals[ref]; !ok || got != Number(want) {
			t.Fatalf("EvaluateSheet[%s] = %+v (ok=%v), want %v", ref, got, ok, want)
		}
	}
}
