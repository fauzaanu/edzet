package spreadsheets

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"edzet/internal/spreadsheets/distributionstats"
)

func buildVisualWorkbook(t testing.TB, rows [][]string) (*Workbook, *Sheet) {
	t.Helper()
	sheet := &Sheet{Name: "Data", Cells: make(map[string]string, len(rows)*len(rows[0]))}
	for r, row := range rows {
		for c, val := range row {
			if val == "" {
				continue
			}
			sheet.Cells[Cell{Row: r, Col: c}.String()] = val
		}
	}
	return &Workbook{Sheets: []*Sheet{sheet}}, sheet
}

func collectAllVisualPages(t *testing.T, out AnalysisOutput, index int) (*AnalysisVisual, int) {
	t.Helper()
	ctx := t.Context()
	var combined *AnalysisVisual
	maxJSON := 0
	offset := 0
	for pageNum := 0; ; pageNum++ {
		page, err := out.VisualPage(ctx, index, offset)
		if err != nil {
			t.Fatalf("page %d (offset %d): %v", pageNum, offset, err)
		}
		raw, err := json.Marshal(page)
		if err != nil {
			t.Fatalf("marshal page %d: %v", pageNum, err)
		}
		if len(raw) > maxJSON {
			maxJSON = len(raw)
		}
		if len(raw) > visualMaxJSONBytes {
			t.Fatalf("page %d encoded JSON %d exceeds visual budget %d", pageNum, len(raw), visualMaxJSONBytes)
		}
		if page.Offset != offset {
			t.Fatalf("page %d offset=%d want %d", pageNum, page.Offset, offset)
		}
		if len(page.SourceRows) == 0 {
			t.Fatalf("page %d made no forward progress", pageNum)
		}
		if len(page.Values) != len(page.Fields) {
			t.Fatalf("page %d value columns %d != fields %d", pageNum, len(page.Values), len(page.Fields))
		}
		for j, col := range page.Values {
			if len(col) != len(page.SourceRows) {
				t.Fatalf("page %d field %d len %d != rows %d", pageNum, j, len(col), len(page.SourceRows))
			}
		}
		if out.Spec.Weight != "" {
			if len(page.Weights) != len(page.SourceRows) {
				t.Fatalf("page %d weights len %d != rows %d", pageNum, len(page.Weights), len(page.SourceRows))
			}
		} else if page.Weights != nil {
			t.Fatalf("page %d unexpected weights on unweighted spec", pageNum)
		}
		if pageNum == 0 {
			combined = &AnalysisVisual{
				Group:       slices.Clone(page.Group),
				Fields:      slices.Clone(page.Fields),
				SourceRows:  slices.Clone(page.SourceRows),
				Values:      make([][]*float64, len(page.Values)),
				Pairs:       slices.Clone(page.Pairs),
				PairIndices: slices.Clone(page.PairIndices),
				Total:       page.Total,
			}
			for j := range page.Values {
				combined.Values[j] = slices.Clone(page.Values[j])
			}
			if page.Weights != nil {
				combined.Weights = slices.Clone(page.Weights)
			}
		} else {
			if page.Total != combined.Total {
				t.Fatalf("page %d total=%d want %d", pageNum, page.Total, combined.Total)
			}
			if !slices.Equal(page.Group, combined.Group) || !slices.Equal(page.Fields, combined.Fields) {
				t.Fatalf("page %d metadata mismatch", pageNum)
			}
			if len(page.Pairs) != 0 || len(page.PairIndices) != 0 {
				t.Fatalf("page %d should omit pairs when offset > 0", pageNum)
			}
			combined.SourceRows = append(combined.SourceRows, page.SourceRows...)
			for j := range page.Values {
				combined.Values[j] = append(combined.Values[j], page.Values[j]...)
			}
			if page.Weights != nil {
				combined.Weights = append(combined.Weights, page.Weights...)
			}
		}
		offset += len(page.SourceRows)
		if offset > page.Total {
			t.Fatalf("offset %d overran total %d", offset, page.Total)
		}
		if offset == page.Total {
			if _, err := out.VisualPage(ctx, index, offset); err == nil {
				t.Fatalf("expected error at offset == total (%d)", offset)
			}
			return combined, maxJSON
		}
	}
}

func TestAnalysisVisualMultiPageReassemblyMatchesDistributionStats(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	// 1,650 data rows spans multiple pages for 2 value fields + weight (limit = 4800/4 = 1200).
	const dataRows = 1650
	rows := make([][]string, 0, dataRows+1)
	rows = append(rows, []string{"Group", "X", "Y", "W"})
	for i := 0; i < dataRows; i++ {
		grp := "Alpha"
		if i%3 == 0 {
			grp = "Beta"
		}
		x := strconv.FormatFloat(float64(i%97)*1.25-30.5, 'g', -1, 64)
		y := strconv.FormatFloat(float64((i*7)%89)*0.75+12.25, 'g', -1, 64)
		w := strconv.Itoa(1 + i%4)
		switch i % 19 {
		case 0:
			x = ""
		case 1:
			x = `=""`
		case 2:
			y = "text"
		case 3:
			y = "TRUE"
		case 4:
			x = "=1/0"
		case 5:
			w = "0"
		case 6:
			w = ""
		case 7:
			w = "skip"
		}
		rows = append(rows, []string{grp, x, y, w})
	}
	wb, sheet := buildVisualWorkbook(t, rows)
	rng := fmt.Sprintf("A1:D%d", dataRows+1)

	for _, method := range []string{"summary", "correlation"} {
		t.Run(method, func(t *testing.T) {
			spec := AnalysisSpec{
				Schema:  1,
				ID:      "vis-" + method,
				Method:  method,
				Range:   rng,
				Headers: "first",
				Groups:  []string{"A"},
				Values:  []string{"B", "C"},
				Weight:  "D",
			}
			if method == "summary" {
				spec.Quantile = 0.75
			}
			out, err := RunAnalysis(ctx, wb, sheet, spec)
			if err != nil {
				t.Fatal(err)
			}

			// Find first result index for group "text:Alpha" (1,100 rows) and "text:Beta" (550 rows),
			// plus check ungrouped multi-page below.
			alphaIdx := slices.IndexFunc(out.Results, func(r AnalysisRow) bool {
				return slices.Equal(r.Group, []string{"text:Alpha"})
			})
			if alphaIdx < 0 {
				t.Fatal("missing Alpha group")
			}

			// Also verify multi-page ungrouped (1,650 rows > 1,200 limit -> 2 pages).
			ungroupedSpec := spec
			ungroupedSpec.Groups = nil
			ungroupedOut, err := RunAnalysis(ctx, wb, sheet, ungroupedSpec)
			if err != nil {
				t.Fatal(err)
			}
			firstPage, err := ungroupedOut.VisualPage(ctx, 0, 0)
			if err != nil {
				t.Fatal(err)
			}
			if len(firstPage.SourceRows) >= firstPage.Total {
				t.Fatalf("expected multiple pages, got %d of %d rows on page 0", len(firstPage.SourceRows), firstPage.Total)
			}
			all, _ := collectAllVisualPages(t, ungroupedOut, 0)
			if len(all.SourceRows) != dataRows || all.Total != dataRows {
				t.Fatalf("reassembled %d rows (total %d), want %d", len(all.SourceRows), all.Total, dataRows)
			}
			for i, r := range all.SourceRows {
				if r != i+2 {
					t.Fatalf("row %d: got sheet row %d want %d", i, r, i+2)
				}
			}

			// Feed reassembled observations straight into distributionstats.Analyze and verify exact parity.
			dsRows := make([]distributionstats.Row, len(all.SourceRows))
			for i, id := range all.SourceRows {
				vals := make([]*float64, len(all.Fields))
				for j := range all.Fields {
					vals[j] = all.Values[j][i]
				}
				dsRows[i] = distributionstats.Row{
					ID:     id,
					Group:  "0",
					Values: vals,
					Weight: all.Weights[i],
				}
			}
			opts := distributionstats.Options{
				Fields:    all.Fields,
				Frequency: true,
			}
			if method == "summary" {
				opts.Probabilities = []float64{0.75}
			} else {
				opts.Pairs = true
			}
			rep, err := distributionstats.Analyze(ctx, dsRows, opts)
			if err != nil {
				t.Fatal(err)
			}
			if len(rep.Groups) != 1 {
				t.Fatalf("got %d groups", len(rep.Groups))
			}
			g := rep.Groups[0]
			if method == "summary" {
				if len(all.Pairs) != 0 || len(all.PairIndices) != 0 {
					t.Fatal("summary visual must not populate pairs")
				}
				for _, s := range g.Summaries {
					checkMetric := func(metric string, want distributionstats.Estimate) {
						idx := slices.IndexFunc(ungroupedOut.Results, func(r AnalysisRow) bool {
							return r.Field == s.Field && r.Metric == metric
						})
						if idx < 0 {
							t.Fatalf("missing result for %s/%s", s.Field, metric)
						}
						got := ungroupedOut.Results[idx]
						if got.Count != len(s.Included) || got.Missing != len(s.Missing) || got.Frequency != s.Frequency || !slices.Equal(got.sourceRows, s.Included) {
							t.Fatalf("%s/%s population mismatch: got (%d,%d,%d) want (%d,%d,%d)", s.Field, metric, got.Count, got.Missing, got.Frequency, len(s.Included), len(s.Missing), s.Frequency)
						}
						if got.Status != want.Status || (got.Estimate == nil) != (want.Value == nil) {
							t.Fatalf("%s/%s estimate mismatch: got %v want %v", s.Field, metric, got, want)
						}
						if got.Estimate != nil && *got.Estimate != *want.Value {
							t.Fatalf("%s/%s got %.17g want %.17g", s.Field, metric, *got.Estimate, *want.Value)
						}
					}
					checkMetric("sum", s.Sum)
					checkMetric("mean", s.Mean)
					checkMetric("min", s.Min)
					checkMetric("max", s.Max)
					checkMetric("varianceSample", s.VarianceSample)
					checkMetric("variancePopulation", s.VariancePopulation)
					checkMetric("median", s.Median)
					checkMetric("mad", s.MAD)
					checkMetric("iqr", s.IQR)
					checkMetric("percentile", s.Percentiles[0])
				}
			} else {
				if len(all.Pairs) != 4 || len(all.PairIndices) != 4 {
					t.Fatalf("expected 4 pair rows, got %d / %d", len(all.Pairs), len(all.PairIndices))
				}
				for k, pairRow := range all.Pairs {
					orig := ungroupedOut.Results[all.PairIndices[k]]
					if pairRow.Field != orig.Field || pairRow.Other != orig.Other || pairRow.Metric != orig.Metric || pairRow.Status != orig.Status || pairRow.Count != orig.Count || pairRow.Missing != orig.Missing || pairRow.Frequency != orig.Frequency {
						t.Fatalf("pair %d mismatch against Results[%d]", k, all.PairIndices[k])
					}
					if pairRow.Group != nil || pairRow.sourceRows != nil || pairRow.diagnostics != nil {
						t.Fatalf("pair %d leaked group or internal slices", k)
					}
				}
				p := g.Pairs[0]
				wantMap := map[string]distributionstats.Estimate{
					"covariance": p.CovarianceSample,
					"pearson":    p.Pearson,
					"spearman":   p.Spearman,
					"kendall":    p.Kendall,
				}
				for _, r := range all.Pairs {
					want := wantMap[r.Metric]
					if r.Count != len(p.Included) || r.Missing != len(p.Missing) || r.Frequency != p.Frequency {
						t.Fatalf("pair %s population mismatch", r.Metric)
					}
					if r.Status != want.Status || (r.Estimate == nil) != (want.Value == nil) || (r.Estimate != nil && *r.Estimate != *want.Value) {
						t.Fatalf("pair %s got %v want %v", r.Metric, r, want)
					}
				}
			}

			// Verify grouped visual strips Group from Pairs without mutating out.Results[i].Group.
			groupedPage, err := out.VisualPage(ctx, alphaIdx, 0)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(groupedPage.Group, []string{"text:Alpha"}) || groupedPage.Total != 1100 {
				t.Fatalf("grouped page %v", groupedPage)
			}
			if method == "correlation" {
				for k, p := range groupedPage.Pairs {
					if p.Group != nil {
						t.Fatalf("pair %d should omit group", k)
					}
					if !slices.Equal(out.Results[groupedPage.PairIndices[k]].Group, []string{"text:Alpha"}) {
						t.Fatalf("VisualPage mutated out.Results[%d].Group", groupedPage.PairIndices[k])
					}
				}
			}
		})
	}
}

func TestAnalysisVisualWorstCase16FieldJSONBudget(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	// 4 group columns (256-byte labels filled with '<', expanding 6x to \u003c in JSON),
	// 16 value columns with maximum-length finite floats, 1 weight column, 600 rows.
	const dataRows = 600
	longGroup := strings.Repeat("<", 256) // 256 bytes -> 1,536 JSON bytes (\u003c) per label.
	header := []string{"G1", "G2", "G3", "G4"}
	valueCols := make([]string, 16)
	for i := 0; i < 16; i++ {
		header = append(header, fmt.Sprintf("V%02d", i+1))
		valueCols[i] = ColumnName(4 + i)
	}
	header = append(header, "W")
	weightCol := ColumnName(20)

	rows := make([][]string, 0, dataRows+1)
	rows = append(rows, header)
	for r := 0; r < dataRows; r++ {
		row := make([]string, 21)
		row[0], row[1], row[2], row[3] = longGroup, longGroup, longGroup, longGroup
		for c := 0; c < 16; c++ {
			if r >= 264 {
				// Short trailing rows after the byte-budget cutoff verify that
				// pageFull preserves contiguous order instead of skipping rows.
				row[4+c] = "1"
				continue
			}
			// Non-linear 17-digit floats near -1e-6 serialize to 25 JSON bytes
			// and produce full-precision non-trivial correlation estimates.
			val := -1e-6 * (1.5 + 0.3712345678912345*math.Sin(float64(r*17+c*31+r*c*3+c*c*7)))
			row[4+c] = strconv.FormatFloat(val, 'g', 17, 64)
		}
		row[20] = strconv.Itoa(1000000 + r%500)
		rows = append(rows, row)
	}
	wb, sheet := buildVisualWorkbook(t, rows)
	spec := AnalysisSpec{
		Schema:  1,
		ID:      "worst-case-16-field-correlation",
		Method:  "correlation",
		Range:   fmt.Sprintf("A1:U%d", dataRows+1),
		Headers: "first",
		Groups:  []string{"A", "B", "C", "D"},
		Values:  valueCols,
		Weight:  weightCol,
	}
	out, err := RunAnalysis(ctx, wb, sheet, spec)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Results) != 480 {
		t.Fatalf("got %d results want 480 (120 pairs x 4 metrics)", len(out.Results))
	}
	page0, err := out.VisualPage(ctx, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(page0.Pairs) != 480 || len(page0.PairIndices) != 480 {
		t.Fatalf("page0 pairs=%d indices=%d want 480", len(page0.Pairs), len(page0.PairIndices))
	}
	if len(page0.SourceRows) == 0 || len(page0.SourceRows) >= 4800/18 {
		t.Fatalf("expected byte budget to cap page0 below %d rows, got %d", 4800/18, len(page0.SourceRows))
	}
	all, maxJSON := collectAllVisualPages(t, out, 0)
	if len(all.SourceRows) != dataRows {
		t.Fatalf("reassembled %d rows want %d", len(all.SourceRows), dataRows)
	}
	for i, rowNum := range all.SourceRows {
		if rowNum != i+2 {
			t.Fatalf("non-contiguous reassembly at %d: got row %d want %d", i, rowNum, i+2)
		}
	}
	if maxJSON > visualMaxJSONBytes {
		t.Fatalf("max visual JSON %d > budget %d", maxJSON, visualMaxJSONBytes)
	}
	t.Logf("16-field worst-case visual: page0 rows=%d, max visual JSON=%d bytes (budget=%d)", len(page0.SourceRows), maxJSON, visualMaxJSONBytes)

	// Verify actionable error when pairs/metadata alone exceed budget.
	oversized := out
	oversized.Results = make([]AnalysisRow, 0, 2000)
	for i := 0; i < 2000; i++ {
		oversized.Results = append(oversized.Results, out.Results[i%len(out.Results)])
	}
	if _, err := oversized.VisualPage(ctx, 0, 0); err == nil || !strings.Contains(err.Error(), "budget") {
		t.Fatalf("expected budget error for oversized pairs, got %v", err)
	}
}

func TestAnalysisVisualStrictGroupBoundariesAndTypedKeys(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	// Distinct typed keys that could collide if untyped: empty, "", "1", 1, 0/-0, TRUE, #N/A, Dhivehi text.
	rows := [][]string{
		{"G", "X", "Y"},
		{"", "1", "10"},            // row 2: empty:
		{`=""`, "2", "20"},         // row 3: text:
		{"'1", "3", "30"},          // row 4: text:1
		{"1", "4", "40"},           // row 5: number:1
		{"0", "5", "50"},           // row 6: number:0
		{"=-0", "6", "60"},         // row 7: number:0 (merges with 0)
		{"TRUE", "7", "70"},        // row 8: boolean:TRUE
		{"=1/0", "8", "80"},        // row 9: error:#DIV/0!
		{"މާލެ", "9", "90"},        // row 10: text:މާލެ
		{"މާލެ", "10", "100"},      // row 11: text:މާލެ
	}
	wb, sheet := buildVisualWorkbook(t, rows)
	spec := AnalysisSpec{
		Schema:  1,
		ID:      "typed-groups",
		Method:  "summary",
		Range:   "A1:C11",
		Headers: "first",
		Groups:  []string{"A"},
		Values:  []string{"B", "C"},
	}
	out, err := RunAnalysis(ctx, wb, sheet, spec)
	if err != nil {
		t.Fatal(err)
	}
	wantRowsByGroup := map[string][]int{
		"empty:":        {2},
		"text:":         {3},
		"text:1":        {4},
		"number:1":      {5},
		"number:0":      {6, 7},
		"boolean:TRUE":  {8},
		"error:#DIV/0!": {9},
		"text:މާލެ":     {10, 11},
	}
	seen := map[string]bool{}
	for idx, res := range out.Results {
		label := res.Group[0]
		if seen[label] {
			continue
		}
		seen[label] = true
		v, err := out.VisualPage(ctx, idx, 0)
		if err != nil {
			t.Fatalf("group %q (idx %d): %v", label, idx, err)
		}
		wantRows := wantRowsByGroup[label]
		if v.Total != len(wantRows) || !slices.Equal(v.SourceRows, wantRows) {
			t.Fatalf("group %q: got total=%d rows=%v want %v", label, v.Total, v.SourceRows, wantRows)
		}
		// Cannot read past group boundary.
		if _, err := out.VisualPage(ctx, idx, len(wantRows)); err == nil {
			t.Fatalf("group %q: expected error at offset %d", label, len(wantRows))
		}
		// Mutating returned slices must not mutate AnalysisOutput.
		v.Group[0] = "tampered"
		v.Fields[0] = "Z"
		if out.Results[idx].Group[0] != label || out.Spec.Values[0] != "B" {
			t.Fatal("VisualPage aliased AnalysisOutput slices")
		}
	}
	if len(seen) != len(wantRowsByGroup) {
		t.Fatalf("saw %d groups want %d", len(seen), len(wantRowsByGroup))
	}

	// Out-of-bounds indices and negative offsets.
	for _, tc := range []struct {
		index, offset int
	}{
		{-1, 0},
		{len(out.Results), 0},
		{0, -1},
		{0, 100},
	} {
		if _, err := out.VisualPage(ctx, tc.index, tc.offset); err == nil {
			t.Fatalf("expected error for index=%d offset=%d", tc.index, tc.offset)
		}
	}
}

func TestAnalysisVisualMissingSemanticsAndMethods(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	rows := [][]string{
		{"X", "Y", "W"},
		{"", "10", "2"},        // blank X
		{`=""`, "20", "2"},     // empty formula X
		{"text", "30", "2"},    // text X
		{"'42", "40", "2"},     // forced text X
		{"TRUE", "50", "2"},    // bool X
		{"=FALSE()", "60", "2"}, // bool formula X
		{"=1/0", "70", "2"},    // error X
		{"0", "80", "0"},       // numeric zero X and zero weight (non-nil!)
		{"5.5", "90", ""},      // missing blank weight
		{"6.5", "100", `=""`},  // missing empty-formula weight
		{"7.5", "110", "bad"},  // missing text weight
		{"8.5", "120", "TRUE"}, // missing bool weight
		{"9.5", "130", "=1/0"}, // missing error weight
	}
	wb, sheet := buildVisualWorkbook(t, rows)
	out, err := RunAnalysis(ctx, wb, sheet, AnalysisSpec{
		Schema:  1,
		ID:      "missing-semantics",
		Method:  "summary",
		Range:   "A1:C14",
		Headers: "first",
		Values:  []string{"A", "B"},
		Weight:  "C",
	})
	if err != nil {
		t.Fatal(err)
	}
	v, err := out.VisualPage(ctx, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if v.Total != 13 || len(v.SourceRows) != 13 {
		t.Fatalf("total=%d rows=%d want 13", v.Total, len(v.SourceRows))
	}
	for i := 0; i < 7; i++ {
		if v.Values[0][i] != nil {
			t.Fatalf("row %d: expected nil X, got %v", i+2, *v.Values[0][i])
		}
		if v.Values[1][i] == nil || *v.Values[1][i] != float64((i+1)*10) {
			t.Fatalf("row %d: unexpected Y %v", i+2, v.Values[1][i])
		}
		if v.Weights[i] == nil || *v.Weights[i] != 2 {
			t.Fatalf("row %d: unexpected weight %v", i+2, v.Weights[i])
		}
	}
	// Row 9 (index 7): numeric 0 and zero weight are non-nil 0.
	if v.Values[0][7] == nil || *v.Values[0][7] != 0 || v.Weights[7] == nil || *v.Weights[7] != 0 {
		t.Fatalf("zero row: X=%v W=%v", v.Values[0][7], v.Weights[7])
	}
	// Rows 10..14 (indices 8..12): missing weights map to nil while X/Y stay numeric.
	for i := 8; i < 13; i++ {
		if v.Values[0][i] == nil || v.Values[1][i] == nil {
			t.Fatalf("row %d: expected numeric X/Y", i+2)
		}
		if v.Weights[i] != nil {
			t.Fatalf("row %d: expected nil weight, got %v", i+2, *v.Weights[i])
		}
	}

	// Non-summary / non-correlation outputs and empty AnalysisOutput must fail cleanly.
	if _, err := (AnalysisOutput{}).VisualPage(ctx, 0, 0); err == nil {
		t.Fatal("expected error for zero AnalysisOutput")
	}
	nonVisualSpecs := []AnalysisSpec{
		{Schema: 1, ID: "p", Method: "pivot", Range: "A1:C14", Headers: "first", Values: []string{"B"}},
		{Schema: 1, ID: "c", Method: "crosstab", Range: "A1:C14", Headers: "first", Values: []string{"A", "B"}},
		{Schema: 1, ID: "r", Method: "regression", Range: "A1:C14", Headers: "first", Values: []string{"A", "B"}},
		{Schema: 1, ID: "m", Method: "model", Range: "A1:C14", Headers: "first", Values: []string{"A", "B"}, Model: &ModelOptions{Family: "linear"}},
	}
	for _, spec := range nonVisualSpecs {
		other, err := RunAnalysis(ctx, wb, sheet, spec)
		if err != nil {
			t.Fatalf("RunAnalysis(%s): %v", spec.Method, err)
		}
		if _, err := other.VisualPage(ctx, 0, 0); err == nil {
			t.Fatalf("expected VisualPage error for method %s", spec.Method)
		}
	}
}

type countdownCancelContext struct {
	context.Context
	remaining atomic.Int32
}

func (c *countdownCancelContext) Err() error {
	if c.remaining.Add(-1) < 0 {
		return context.Canceled
	}
	return nil
}

func TestAnalysisVisualContextCancellation(t *testing.T) {
	t.Parallel()
	rows := make([][]string, 0, 1025)
	rows = append(rows, []string{"X", "Y"})
	for i := 0; i < 1024; i++ {
		rows = append(rows, []string{strconv.Itoa(i), strconv.Itoa(i * 2)})
	}
	wb, sheet := buildVisualWorkbook(t, rows)
	out, err := RunAnalysis(t.Context(), wb, sheet, AnalysisSpec{
		Schema:  1,
		ID:      "cancel-check",
		Method:  "correlation",
		Range:   "A1:B1025",
		Headers: "first",
		Values:  []string{"A", "B"},
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Pre-cancelled context must fail immediately with nil visual.
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := out.VisualPage(canceled, 0, 0); !errors.Is(err, context.Canceled) || got != nil {
		t.Fatalf("pre-canceled: got=(%v, %v) want (nil, context.Canceled)", got, err)
	}

	// 2. Mid-scan cancellation (cancels on 3rd Err() check -> i == 256 in loop) must stop cleanly with nil visual.
	midCtx := &countdownCancelContext{Context: t.Context()}
	midCtx.remaining.Store(2)
	if got, err := out.VisualPage(midCtx, 0, 0); !errors.Is(err, context.Canceled) || got != nil {
		t.Fatalf("mid-scan cancel: got=(%v, %v) want (nil, context.Canceled)", got, err)
	}
}

func TestVisualHelpersParity(t *testing.T) {
	t.Parallel()
	// Verify matchesAnalysisLabel matches analysisLabel across all Value kinds.
	samples := []Value{
		{},
		Number(0),
		Number(math.Copysign(0, -1)),
		Number(1),
		Number(-123.456789),
		Number(math.MaxFloat64),
		Number(math.NaN()),
		Number(math.Inf(1)),
		Number(math.Inf(-1)),
		Bool(true),
		Bool(false),
		Text(""),
		Text("1"),
		Text("މާލެ"),
		Error(ErrNA),
		Error(ErrDiv0),
	}
	for i, v := range samples {
		want := analysisLabel(v)
		if !matchesAnalysisLabel(v, want) {
			t.Fatalf("sample %d (%v): matchesAnalysisLabel failed on %q", i, v, want)
		}
		if matchesAnalysisLabel(v, want+"x") {
			t.Fatalf("sample %d (%v): matchesAnalysisLabel falsely matched %q", i, v, want+"x")
		}
	}

	// Verify visualFloatJSONBytes is always >= len(json.Marshal(f)).
	var scratch [32]byte
	floats := []float64{
		0, math.Copysign(0, -1), 1, -1, 1e-7, 9.999999999999999e-7, 1e-6,
		-0.0000012345678901234567, 1e20, 1e21, math.MaxFloat64, -math.MaxFloat64,
		math.SmallestNonzeroFloat64, -math.SmallestNonzeroFloat64,
	}
	for _, f := range floats {
		raw, err := json.Marshal(f)
		if err != nil {
			t.Fatal(err)
		}
		est := visualFloatJSONBytes(f, &scratch)
		if est < len(raw) {
			t.Fatalf("float %v: estimate %d < json %d (%s)", f, est, len(raw), raw)
		}
	}
}

func BenchmarkAnalysisVisualPage(b *testing.B) {
	ctx := b.Context()

	b.Run("SummaryPage0_1Field_4000Rows", func(b *testing.B) {
		rows := make([][]string, 0, 4001)
		rows = append(rows, []string{"G", "X"})
		for i := 0; i < 4000; i++ {
			rows = append(rows, []string{"G" + strconv.Itoa(i%4), strconv.FormatFloat(float64(i)*0.125, 'g', -1, 64)})
		}
		wb, sheet := buildVisualWorkbook(b, rows)
		out, err := RunAnalysis(ctx, wb, sheet, AnalysisSpec{
			Schema: 1, ID: "bench-sum", Method: "summary", Range: "A1:B4001", Headers: "first",
			Groups: []string{"A"}, Values: []string{"B"},
		})
		if err != nil {
			b.Fatal(err)
		}
		var maxBytes int
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			v, err := out.VisualPage(ctx, 0, 0)
			if err != nil {
				b.Fatal(err)
			}
			if maxBytes == 0 {
				raw, _ := json.Marshal(v)
				maxBytes = len(raw)
			}
		}
		b.ReportMetric(float64(maxBytes), "json_bytes")
	})

	// Build 16-field weighted correlation dataset (600 rows, 480 pair rows).
	const corrRows = 600
	header := make([]string, 17)
	valueCols := make([]string, 16)
	for c := 0; c < 16; c++ {
		header[c] = fmt.Sprintf("F%02d", c+1)
		valueCols[c] = ColumnName(c)
	}
	header[16] = "W"
	rows := make([][]string, 0, corrRows+1)
	rows = append(rows, header)
	for r := 0; r < corrRows; r++ {
		row := make([]string, 17)
		for c := 0; c < 16; c++ {
			row[c] = strconv.FormatFloat(-1e-6*(1.1234567890123456+float64((r*13+c*7)%89)*0.0314159265358979), 'g', 17, 64)
		}
		row[16] = strconv.Itoa(1 + r%5)
		rows = append(rows, row)
	}
	wb, sheet := buildVisualWorkbook(b, rows)
	corrSpec := AnalysisSpec{
		Schema: 1, ID: "bench-corr", Method: "correlation", Range: fmt.Sprintf("A1:Q%d", corrRows+1),
		Headers: "first", Values: valueCols, Weight: "Q",
	}
	corrOut, err := RunAnalysis(ctx, wb, sheet, corrSpec)
	if err != nil {
		b.Fatal(err)
	}
	page0, err := corrOut.VisualPage(ctx, 0, 0)
	if err != nil {
		b.Fatal(err)
	}
	page1Offset := len(page0.SourceRows)

	b.Run("CorrelationPage0_16Fields_600Rows_Weighted", func(b *testing.B) {
		raw, _ := json.Marshal(page0)
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			if _, err := corrOut.VisualPage(ctx, 0, 0); err != nil {
				b.Fatal(err)
			}
		}
		b.ReportMetric(float64(len(raw)), "json_bytes")
	})

	b.Run("CorrelationPage1_16Fields_600Rows_Weighted", func(b *testing.B) {
		p1, err := corrOut.VisualPage(ctx, 0, page1Offset)
		if err != nil {
			b.Fatal(err)
		}
		raw, _ := json.Marshal(p1)
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			if _, err := corrOut.VisualPage(ctx, 0, page1Offset); err != nil {
				b.Fatal(err)
			}
		}
		b.ReportMetric(float64(len(raw)), "json_bytes")
	})

	b.Run("RepeatedRecompute_RunAnalysisPlusVisualPage_16Fields", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			out, err := RunAnalysis(ctx, wb, sheet, corrSpec)
			if err != nil {
				b.Fatal(err)
			}
			if _, err := out.VisualPage(ctx, 0, 0); err != nil {
				b.Fatal(err)
			}
		}
	})
}
