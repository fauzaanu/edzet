package spreadsheets

import (
	"fmt"
	"strconv"
	"testing"
)

func collectRangeCells(e *Evaluator, sheet int, ref string) ([]Cell, []Value) {
	rng, err := ParseRange(ref)
	if err != nil {
		panic(err)
	}
	var cells []Cell
	var vals []Value
	rr := rangeRef{sheet: sheet, r: rng}
	rr.eachCell(e, func(c Cell, v Value) bool {
		cells = append(cells, c)
		vals = append(vals, v)
		return true
	})
	return cells, vals
}

func TestSpillRangeLookupEdgeCases(t *testing.T) {
	t.Run("disjoint_and_hole_and_anchor_only", func(t *testing.T) {
		wb := NewWorkbook("Sheet1", false)
		c := wb.Sheets[0].Cells
		// Two disjoint spills creating an overall bbox A1:K104 with a hole in the middle.
		c["A1"] = "=SEQUENCE(3, 2)"          // A1:B3 -> 1,2 / 3,4 / 5,6
		c["J100"] = "=SEQUENCE(5, 2, 100)"   // J100:K104 -> 100..109
		// Base cells in the hole between the two spills
		c["E50"] = "7"
		c["F51"] = "8"
		// Base cells completely outside overall bbox
		c["M1"] = "11"
		c["N2"] = "22"
		c["A110"] = "33"
		// Horizontal spill at D1:H1 (anchor D1) with base cells below anchor in D2:D5
		c["D1"] = "=SEQUENCE(1, 5, 10)" // D1:H1 -> 10,11,12,13,14
		c["D2"] = "5"
		c["D4"] = "6"

		// Queries (placed in rows 200..210 so full-row queries on rows 1/101/110 never include query cells)
		c["P201"] = "=SUM(M1:N5)"        // completely right of bbox -> 33
		c["P202"] = "=SUM(A108:B115)"    // completely below bbox -> 33
		c["P203"] = "=SUM(D40:G60)"      // inside bbox hole -> 15
		c["P204"] = "=SUM(D1:D5)"        // intersects D1:H1 ONLY at anchor D1 -> 10 + 5 + 6 = 21
		c["P205"] = "=SUM(A1:A10)"       // overlaps A1:B3 col A -> 1 + 3 + 5 = 9
		c["P206"] = "=SUM(Z1:AA10)"      // completely out of bounds -> 0
		c["P207"] = "=SUM(M:M)"          // full column disjoint from spills -> 11
		c["P208"] = "=SUM(110:110)"      // full row below spills -> 33
		c["P209"] = "=SUM(101:101)"      // full row intersecting J100:K104 row 101 -> 102 + 103 = 205
		c["P210"] = "=SUM(K:K)"          // full column intersecting J100:K104 col K -> 101+103+105+107+109 = 525
		c["P211"] = "=SUM(1:1)"          // full row intersecting A1:B3 (1,2), D1:H1 (10..14), M1 (11) -> 3+60+11 = 74

		e := NewEvaluator(wb)
		// Force spills first so sp.claims/regions are populated before disjoint queries.
		e.Value(0, mustCell(t, "A1"))
		e.Value(0, mustCell(t, "J100"))
		e.Value(0, mustCell(t, "D1"))

		checkValue(t, "P201", e.Value(0, mustCell(t, "P201")), 33.0)
		checkValue(t, "P202", e.Value(0, mustCell(t, "P202")), 33.0)
		checkValue(t, "P203", e.Value(0, mustCell(t, "P203")), 15.0)
		checkValue(t, "P204", e.Value(0, mustCell(t, "P204")), 21.0)
		checkValue(t, "P205", e.Value(0, mustCell(t, "P205")), 9.0)
		checkValue(t, "P206", e.Value(0, mustCell(t, "P206")), 0.0)
		checkValue(t, "P207", e.Value(0, mustCell(t, "P207")), 11.0)
		checkValue(t, "P208", e.Value(0, mustCell(t, "P208")), 33.0)
		checkValue(t, "P209", e.Value(0, mustCell(t, "P209")), 205.0)
		checkValue(t, "P210", e.Value(0, mustCell(t, "P210")), 525.0)
		checkValue(t, "P211", e.Value(0, mustCell(t, "P211")), 74.0)
	})

	t.Run("partial_and_full_overlap_exact_order", func(t *testing.T) {
		wb := NewWorkbook("Sheet1", false)
		c := wb.Sheets[0].Cells
		c["B2"] = "=SEQUENCE(3, 3)" // B2:D4 -> 1,2,3 / 4,5,6 / 7,8,9
		c["A2"] = "100"
		c["E3"] = "200"
		c["D5"] = "300"

		// Partial overlap excluding anchor: C3:E5 -> C3(5), D3(6), E3(200), C4(8), D4(9), D5(300)
		c["G1"] = `=TEXTJOIN(",", TRUE, C3:E5)`
		// Partial overlap including anchor: A1:C3 -> A2(100), B2(1), C2(2), B3(4), C3(5)
		c["G2"] = `=TEXTJOIN(",", TRUE, A1:C3)`
		// Single row inside spill (no anchor): B3:D3 -> 4,5,6
		c["G3"] = `=TEXTJOIN(",", TRUE, B3:D3)`
		// Single col inside spill (no anchor): D2:D4 -> 3,6,9
		c["G4"] = `=TEXTJOIN(",", TRUE, D2:D4)`
		// Full overlap with surrounding base cells: A1:E5
		c["G5"] = `=TEXTJOIN(",", TRUE, A1:E5)`
		// Spill reference B2#
		c["G6"] = "=SUM(B2#)"

		e := NewEvaluator(wb)
		checkValue(t, "G1", e.Value(0, mustCell(t, "G1")), "5,6,200,8,9,300")
		checkValue(t, "G2", e.Value(0, mustCell(t, "G2")), "100,1,2,4,5")
		checkValue(t, "G3", e.Value(0, mustCell(t, "G3")), "4,5,6")
		checkValue(t, "G4", e.Value(0, mustCell(t, "G4")), "3,6,9")
		checkValue(t, "G5", e.Value(0, mustCell(t, "G5")), "100,1,2,3,4,5,6,200,7,8,9,300")
		checkValue(t, "G6", e.Value(0, mustCell(t, "G6")), 45.0)
	})

	t.Run("multiple_adjacent_and_staggered_spills", func(t *testing.T) {
		wb := NewWorkbook("Sheet1", false)
		c := wb.Sheets[0].Cells
		// Adjacent horizontally: B1:C3 and D1:E3
		// Staggered vertically & horizontally: G1:G2 and E4:F5
		// Adjacent vertically: B4:C5
		// Interleaved base cells: A2, F2, D4, H5
		c["B1"] = "=SEQUENCE(3, 2, 1)"   // B1:C3 -> 1,2 / 3,4 / 5,6
		c["D1"] = "=SEQUENCE(3, 2, 10)"  // D1:E3 -> 10,11 / 12,13 / 14,15
		c["G1"] = "=SEQUENCE(2, 1, 50)"  // G1:G2 -> 50 / 51
		c["B4"] = "=SEQUENCE(2, 2, 20)"  // B4:C5 -> 20,21 / 22,23
		c["E4"] = "=SEQUENCE(2, 2, 30)"  // E4:F5 -> 30,31 / 32,33
		c["A2"] = "901"
		c["F2"] = "902"
		c["D4"] = "903"
		c["H5"] = "904"

		c["J1"] = `=TEXTJOIN(",", TRUE, A1:H5)`
		// Partial slice crossing 4 regions on rows 2..4, cols C..F
		c["J2"] = `=TEXTJOIN(",", TRUE, C2:F4)`

		e := NewEvaluator(wb)
		wantAll := "1,2,10,11,50," +
			"901,3,4,12,13,902,51," +
			"5,6,14,15," +
			"20,21,903,30,31," +
			"22,23,32,33,904"
		checkValue(t, "J1", e.Value(0, mustCell(t, "J1")), wantAll)

		// Row 2 (idx 1), cols C..F: C2(4), D2(12), E2(13), F2(902)
		// Row 3 (idx 2), cols C..F: C3(6), D3(14), E3(15)
		// Row 4 (idx 3), cols C..F: C4(21), D4(903), E4(30), F4(31)
		checkValue(t, "J2", e.Value(0, mustCell(t, "J2")), "4,12,13,902,6,14,15,21,903,30,31")

		// Verify strict ascending (Row, Col) order and no duplicate cells in eachCell.
		cells, _ := collectRangeCells(e, 0, "A1:H5")
		if len(cells) != 26 {
			t.Fatalf("visited %d cells, want 26", len(cells))
		}
		for i := 1; i < len(cells); i++ {
			prev, cur := cells[i-1], cells[i]
			if !(prev.Row < cur.Row || (prev.Row == cur.Row && prev.Col < cur.Col)) {
				t.Fatalf("cells out of strict ascending order at %d: %v then %v", i, prev, cur)
			}
		}
	})

	t.Run("spill_blocked_by_base_cell_and_empty_spill_values", func(t *testing.T) {
		wb := NewWorkbook("Sheet1", false)
		c := wb.Sheets[0].Cells
		// Blocked spill: A1 tries to spill A1:A3, obstructed by A2="block"
		c["A1"] = "=SEQUENCE(3, 1)"
		c["A2"] = "block"
		// Spill with empty strings and finalized empty cells (blank -> 0)
		c["C1"] = "10"
		// C2 intentionally blank
		c["C3"] = "30"
		c["E1"] = "=TRANSPOSE(C1:C3)" // E1:G1 -> 10, 0, 30
		c["E3"] = `=MAP(SEQUENCE(1, 3), LAMBDA(x, IF(x=2, "", x)))` // E3:G3 -> 1, "", 3

		c["I1"] = "=COUNTA(E1:G1)"
		c["I2"] = "=SUM(E1:G1)"
		c["I3"] = "=COUNTA(E3:G3)"
		c["I4"] = "=COUNT(E3:G3)"
		c["I5"] = `=COUNTIF(E3:G3, "")`
		c["I6"] = `=TEXTJOIN("|", FALSE, E3:G3)`

		e := NewEvaluator(wb)
		checkValue(t, "A1", e.Value(0, mustCell(t, "A1")), ErrSpill)
		checkValue(t, "A2", e.Value(0, mustCell(t, "A2")), "block")
		if got := e.Value(0, mustCell(t, "A3")); got.Kind != KindEmpty {
			t.Fatalf("A3 = %+v, want empty", got)
		}
		checkValue(t, "I1", e.Value(0, mustCell(t, "I1")), 3.0)
		checkValue(t, "I2", e.Value(0, mustCell(t, "I2")), 40.0)
		checkValue(t, "I3", e.Value(0, mustCell(t, "I3")), 3.0)
		checkValue(t, "I4", e.Value(0, mustCell(t, "I4")), 2.0)
		checkValue(t, "I5", e.Value(0, mustCell(t, "I5")), 1.0)
		checkValue(t, "I6", e.Value(0, mustCell(t, "I6")), "1||3")
	})

	t.Run("sparse_sheet_and_early_exit", func(t *testing.T) {
		wb := NewWorkbook("Sheet1", false)
		c := wb.Sheets[0].Cells
		c["A1"] = "10"
		c["A25000"] = "=SEQUENCE(5, 1, 1)" // A25000:A25004 -> 1..5
		c["A50000"] = "20"
		c["B1"] = "=SUM(A1:A50000)"

		e := NewEvaluator(wb)
		checkValue(t, "B1", e.Value(0, mustCell(t, "B1")), 45.0)

		cells, _ := collectRangeCells(e, 0, "A1:A50000")
		if len(cells) != 7 {
			t.Fatalf("sparse A1:A50000 visited %d cells, want 7", len(cells))
		}

		// Early exit stops immediately after 3 cells.
		rng, _ := ParseRange("A1:A50000")
		rr := rangeRef{sheet: 0, r: rng}
		visited := 0
		rr.eachCell(e, func(_ Cell, _ Value) bool {
			visited++
			return visited < 3
		})
		if visited != 3 {
			t.Fatalf("early exit visited %d cells, want 3", visited)
		}
	})

	t.Run("synthetic_shadowing_and_overlapping_regions_dedup", func(t *testing.T) {
		// Defensive check: even if two spill regions overlap or a spill shadows a
		// base cell, eachCell visits every coordinate once in strict ascending order
		// and returns the overriding cached value.
		wb := NewWorkbook("Sheet1", false)
		c := wb.Sheets[0].Cells
		c["B2"] = "base-under-spill"
		c["A1"] = "1"
		c["D4"] = "9"

		e := NewEvaluator(wb)
		_ = e.index(0)
		sp := &e.spills[0]
		sp.claims = map[uint64]Value{}
		sp.owners = map[uint64]Cell{}
		sp.regions = map[uint64]*spillRegion{}

		addSynthetic := func(anchor Cell, end Cell, val float64) {
			reg := &spillRegion{anchor: anchor, rng: Range{Start: anchor, End: end}}
			sp.regions[packCellPos(anchor)] = reg
			sp.regionList = append(sp.regionList, reg)
			for r := anchor.Row; r <= end.Row; r++ {
				for col := anchor.Col; col <= end.Col; col++ {
					if r == anchor.Row && col == anchor.Col {
						continue
					}
					cell := Cell{Row: r, Col: col}
					sp.claims[packCellPos(cell)] = Number(val)
					e.values[packCellKey(0, cell)] = Number(val)
				}
			}
		}
		addSynthetic(Cell{Row: 0, Col: 0}, Cell{Row: 2, Col: 2}, 42)
		addSynthetic(Cell{Row: 1, Col: 1}, Cell{Row: 3, Col: 2}, 99)
		sp.minRow, sp.minCol, sp.maxRow, sp.maxCol = 0, 0, 4, 3

		cells, vals := collectRangeCells(e, 0, "A1:D4")
		// Expected unique coordinates (12 cells):
		// Row 0: (0,0)=1, (0,1)=42, (0,2)=42
		// Row 1: (1,0)=42, (1,1)=42, (1,2)=99
		// Row 2: (2,0)=42, (2,1)=99, (2,2)=99
		// Row 3: (3,1)=99, (3,2)=99, (3,3)=9
		if len(cells) != 12 {
			t.Fatalf("visited %d cells (%v), want 12", len(cells), cells)
		}
		for i := 1; i < len(cells); i++ {
			prev, cur := cells[i-1], cells[i]
			if !(prev.Row < cur.Row || (prev.Row == cur.Row && prev.Col < cur.Col)) {
				t.Fatalf("duplicate or unsorted cell at %d: %v then %v", i, prev, cur)
			}
		}
		// B2 (row 1, col 1) should return the spilled value 42, not "base-under-spill".
		foundB2 := false
		for i, cell := range cells {
			if cell == (Cell{Row: 1, Col: 1}) {
				foundB2 = true
				checkValue(t, "B2", vals[i], 42.0)
			}
		}
		if !foundB2 {
			t.Fatal("B2 not visited")
		}
	})
}

func BenchmarkSpillDisjointRanges(b *testing.B) {
	wb := NewWorkbook("Sheet1", false)
	c := wb.Sheets[0].Cells
	// Large spill region of 10,000 cells in column Z.
	c["Z1"] = "=SEQUENCE(10000, 1)"
	// Base data in columns A..B + 2,000 disjoint SUM range formulas in column D.
	for i := 1; i <= 2010; i++ {
		r := strconv.Itoa(i)
		c["A"+r] = strconv.Itoa(i)
		c["B"+r] = strconv.Itoa(i * 2)
	}
	for i := 1; i <= 2000; i++ {
		c["D"+strconv.Itoa(i)] = fmt.Sprintf("=SUM(A%d:B%d)", i, i+9)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		e := NewEvaluator(wb)
		// Ensure spill is active before evaluating range formulas.
		if v := e.Value(0, Cell{Row: 0, Col: 25}); v.Kind != KindNumber {
			b.Fatalf("spill anchor: %v", v)
		}
		for row := 0; row < 2000; row++ {
			v := e.Value(0, Cell{Row: row, Col: 3})
			if v.Kind != KindNumber {
				b.Fatalf("row %d: %v", row, v)
			}
		}
	}
}

func BenchmarkSpillPartialOverlapRanges(b *testing.B) {
	wb := NewWorkbook("Sheet1", false)
	c := wb.Sheets[0].Cells
	// Large spill region of 10,000 cells in column Z.
	c["Z1"] = "=SEQUENCE(10000, 1)"
	// 2,000 small range formulas overlapping 10 rows each of the 10,000-cell spill.
	for i := 1; i <= 2000; i++ {
		c["D"+strconv.Itoa(i)] = fmt.Sprintf("=SUM(Z%d:Z%d)", i, i+9)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		e := NewEvaluator(wb)
		if v := e.Value(0, Cell{Row: 0, Col: 25}); v.Kind != KindNumber {
			b.Fatalf("spill anchor: %v", v)
		}
		for row := 0; row < 2000; row++ {
			v := e.Value(0, Cell{Row: row, Col: 3})
			if v.Kind != KindNumber {
				b.Fatalf("row %d: %v", row, v)
			}
		}
	}
}

func BenchmarkSpillManyRegionsDisjoint(b *testing.B) {
	wb := NewWorkbook("Sheet1", false)
	c := wb.Sheets[0].Cells
	// 200 distinct spill regions in columns M..N (20,000 spilled cells total).
	for k := 0; k < 200; k++ {
		row := k*50 + 1
		c["M"+strconv.Itoa(row)] = "=SEQUENCE(50, 2)"
	}
	// Base data in A..B + 2,000 disjoint range formulas in D.
	for i := 1; i <= 2010; i++ {
		r := strconv.Itoa(i)
		c["A"+r] = strconv.Itoa(i)
		c["B"+r] = strconv.Itoa(i * 2)
	}
	for i := 1; i <= 2000; i++ {
		c["D"+strconv.Itoa(i)] = fmt.Sprintf("=SUM(A%d:B%d)", i, i+9)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		e := NewEvaluator(wb)
		for k := 0; k < 200; k++ {
			e.Value(0, Cell{Row: k * 50, Col: 12})
		}
		for row := 0; row < 2000; row++ {
			v := e.Value(0, Cell{Row: row, Col: 3})
			if v.Kind != KindNumber {
				b.Fatalf("row %d: %v", row, v)
			}
		}
	}
}
