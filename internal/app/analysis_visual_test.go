package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"

	"edzet/internal/model"
	"edzet/internal/spreadsheets"
)

func TestReadAnalysisVisualPinnedPagingAndInvalidation(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, _, events := spreadsheetWorkspace(t)
	doc := must[WorkbookDocument](t)(w.CreateSpreadsheet(ctx, CreateSpreadsheetRequest{Title: "VisualVault", SheetName: "Obs"}))

	// 1,650 rows spans multiple visual pages for 2 value fields + weight (limit = 1,200).
	const dataRows = 1650
	cells := make(map[string]string, (dataRows+1)*4)
	cells["A1"], cells["B1"], cells["C1"], cells["D1"] = "Group", "X", "Y", "W"
	for i := 0; i < dataRows; i++ {
		r := i + 2
		grp := "North"
		if i%5 == 0 {
			grp = "South"
		}
		cells[fmt.Sprintf("A%d", r)] = grp
		cells[fmt.Sprintf("B%d", r)] = strconv.FormatFloat(float64(i)*0.5+1, 'g', -1, 64)
		cells[fmt.Sprintf("C%d", r)] = strconv.FormatFloat(float64(i%41)*1.25-5, 'g', -1, 64)
		cells[fmt.Sprintf("D%d", r)] = strconv.Itoa(1 + i%3)
		if i%29 == 0 {
			cells[fmt.Sprintf("B%d", r)] = "text"
		}
		if i%37 == 0 {
			cells[fmt.Sprintf("D%d", r)] = "0"
		}
	}
	doc.Workbook.Sheets[0].Cells = cells
	saved := must[WorkbookSaved](t)(w.SaveWorkbook(ctx, doc.ID, doc.Version, doc.Workbook))
	target := ChartTarget{ID: doc.ID, Sheet: "Obs"}
	eventCount := len(*events)

	spec := spreadsheets.AnalysisSpec{
		Schema:  1,
		ID:      "corr-pinned",
		Method:  "correlation",
		Range:   fmt.Sprintf("A1:D%d", dataRows+1),
		Headers: "first",
		Groups:  []string{"A"},
		Values:  []string{"B", "C"},
		Weight:  "D",
	}
	preview := must[AnalysisResult](t)(w.RunAnalysis(ctx, RunAnalysisRequest{
		ChartTarget: target,
		Version:     saved.Version,
		Spec:        spec,
	}))
	if preview.Visual != nil {
		t.Fatal("ordinary RunAnalysis must omit Visual")
	}
	northIdx := slices.IndexFunc(preview.Results, func(r spreadsheets.AnalysisRow) bool {
		return slices.Equal(r.Group, []string{"text:North"})
	})
	if northIdx < 0 {
		t.Fatal("missing North group")
	}

	// Multi-page pinned paging for North (1,320 rows -> 2 pages).
	var gotRows []int
	var gotX, gotW []*float64
	offset := 0
	pages := 0
	for {
		res := must[AnalysisResult](t)(w.ReadAnalysisVisual(ctx, AnalysisVisualRequest{
			ChartTarget: target,
			Version:     saved.Version,
			Spec:        spec,
			PreviewHash: preview.PreviewHash,
			Index:       northIdx,
			Offset:      offset,
		}))
		pages++
		if res.PreviewHash != preview.PreviewHash || res.Visual == nil {
			t.Fatalf("page %d missing visual or previewHash drift", pages)
		}
		if len(res.Results) != 1 || len(*events) != eventCount {
			t.Fatalf("page %d unexpected results=%d or emitted events", pages, len(res.Results))
		}
		if pages == 1 {
			if len(res.Visual.Pairs) != 4 || len(res.Visual.PairIndices) != 4 {
				t.Fatalf("page 1 pairs=%d indices=%d want 4", len(res.Visual.Pairs), len(res.Visual.PairIndices))
			}
		} else if len(res.Visual.Pairs) != 0 || len(res.Visual.PairIndices) != 0 {
			t.Fatalf("page %d should omit pairs", pages)
		}
		gotRows = append(gotRows, res.Visual.SourceRows...)
		gotX = append(gotX, res.Visual.Values[0]...)
		gotW = append(gotW, res.Visual.Weights...)
		offset += len(res.Visual.SourceRows)
		if offset == res.Visual.Total {
			if res.Visual.Total != 1320 {
				t.Fatalf("North total=%d want 1320", res.Visual.Total)
			}
			break
		}
	}
	if pages < 2 || len(gotRows) != 1320 || len(gotX) != 1320 || len(gotW) != 1320 {
		t.Fatalf("pages=%d rows=%d want >=2 pages and 1320 rows", pages, len(gotRows))
	}
	for _, r := range gotRows {
		if cells[fmt.Sprintf("A%d", r)] != "North" {
			t.Fatalf("row %d leaked outside North group", r)
		}
	}

	// Out-of-bounds offset and index return validation errors.
	for _, bad := range []struct{ idx, off int }{{-1, 0}, {preview.Total, 0}, {northIdx, -1}, {northIdx, 1320}} {
		if _, err := w.ReadAnalysisVisual(ctx, AnalysisVisualRequest{
			ChartTarget: target,
			Version:     saved.Version,
			Spec:        spec,
			PreviewHash: preview.PreviewHash,
			Index:       bad.idx,
			Offset:      bad.off,
		}); !errors.Is(err, model.ErrValidation) {
			t.Fatalf("bad (%d,%d): got %v want ErrValidation", bad.idx, bad.off, err)
		}
	}

	// Stale version fails with ErrConflict.
	if _, err := w.ReadAnalysisVisual(ctx, AnalysisVisualRequest{
		ChartTarget: target,
		Version:     saved.Version - 1,
		Spec:        spec,
		PreviewHash: preview.PreviewHash,
		Index:       northIdx,
		Offset:      0,
	}); !errors.Is(err, model.ErrConflict) {
		t.Fatalf("stale version: got %v want ErrConflict", err)
	}

	// Stale/empty previewHash fails with ErrConflict.
	for _, badHash := range []string{"", "0000000000000000000000000000000000000000000000000000000000000000"} {
		if _, err := w.ReadAnalysisVisual(ctx, AnalysisVisualRequest{
			ChartTarget: target,
			Version:     saved.Version,
			Spec:        spec,
			PreviewHash: badHash,
			Index:       northIdx,
			Offset:      0,
		}); !errors.Is(err, model.ErrConflict) {
			t.Fatalf("stale previewHash %q: got %v want ErrConflict", badHash, err)
		}
	}

	// Spec change with old previewHash fails with ErrConflict.
	changedSpec := spec
	changedSpec.Weight = ""
	if _, err := w.ReadAnalysisVisual(ctx, AnalysisVisualRequest{
		ChartTarget: target,
		Version:     saved.Version,
		Spec:        changedSpec,
		PreviewHash: preview.PreviewHash,
		Index:       northIdx,
		Offset:      0,
	}); !errors.Is(err, model.ErrConflict) {
		t.Fatalf("changed spec with old previewHash: got %v want ErrConflict", err)
	}

	// Modifying a cell invalidates BOTH old (version, previewHash) and (newVersion, oldPreviewHash).
	updated := must[WriteRangeResult](t)(w.WriteRange(ctx, WriteRangeRequest{
		ID:      doc.ID,
		Version: saved.Version,
		Sheet:   "Obs",
		Range:   "B3",
		Values:  [][]string{{"9999.5"}},
	}))
	if _, err := w.ReadAnalysisVisual(ctx, AnalysisVisualRequest{
		ChartTarget: target,
		Version:     saved.Version,
		Spec:        spec,
		PreviewHash: preview.PreviewHash,
		Index:       northIdx,
		Offset:      0,
	}); !errors.Is(err, model.ErrConflict) {
		t.Fatalf("post-edit old version: got %v want ErrConflict", err)
	}
	if _, err := w.ReadAnalysisVisual(ctx, AnalysisVisualRequest{
		ChartTarget: target,
		Version:     updated.Version,
		Spec:        spec,
		PreviewHash: preview.PreviewHash,
		Index:       northIdx,
		Offset:      0,
	}); !errors.Is(err, model.ErrConflict) {
		t.Fatalf("post-edit new version + old previewHash: got %v want ErrConflict", err)
	}

	// Re-previewing produces a new PreviewHash and succeeds with the updated cell value.
	refreshed := must[AnalysisResult](t)(w.RunAnalysis(ctx, RunAnalysisRequest{
		ChartTarget: target,
		Version:     updated.Version,
		Spec:        spec,
	}))
	if refreshed.PreviewHash == preview.PreviewHash {
		t.Fatal("previewHash did not change after cell edit")
	}
	freshVis := must[AnalysisResult](t)(w.ReadAnalysisVisual(ctx, AnalysisVisualRequest{
		ChartTarget: target,
		Version:     updated.Version,
		Spec:        spec,
		PreviewHash: refreshed.PreviewHash,
		Index:       northIdx,
		Offset:      0,
	}))
	if freshVis.Visual == nil || freshVis.Visual.SourceRows[0] != 3 || freshVis.Visual.Values[0][0] == nil || *freshVis.Visual.Values[0][0] != 9999.5 {
		t.Fatalf("expected updated row 3 value 9999.5, got %+v", freshVis.Visual)
	}

	// Cancelled context returns context.Canceled cleanly.
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := w.ReadAnalysisVisual(canceled, AnalysisVisualRequest{
		ChartTarget: target,
		Version:     updated.Version,
		Spec:        spec,
		PreviewHash: refreshed.PreviewHash,
		Index:       northIdx,
		Offset:      0,
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled ctx: got %v want context.Canceled", err)
	}
}

func TestReadAnalysisVisualMethodRejection(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, req, _, _ := chartSetup(t)
	methods := []spreadsheets.AnalysisSpec{
		{Schema: 1, ID: "a", Method: "pivot", Range: "A1:O203", Headers: "first", Values: []string{"O"}},
		{Schema: 1, ID: "b", Method: "crosstab", Range: "A1:O203", Headers: "first", Values: []string{"A", "B"}},
		{Schema: 1, ID: "c", Method: "regression", Range: "A1:O203", Headers: "first", Values: []string{"B", "C"}},
		{Schema: 1, ID: "d", Method: "model", Range: "A1:O203", Headers: "first", Values: []string{"B", "C"}, Model: &spreadsheets.ModelOptions{Family: "linear"}},
		{Schema: 1, ID: "e", Method: "forecast", Range: "A1:O203", Headers: "first", Values: []string{"B", "C"}},
		{Schema: 1, ID: "f", Method: "", Range: "A1:O203", Headers: "first", Values: []string{"O"}},
	}
	for _, spec := range methods {
		if _, err := w.ReadAnalysisVisual(ctx, AnalysisVisualRequest{
			ChartTarget: req.ChartTarget,
			Version:     req.Version,
			Spec:        spec,
			PreviewHash: "ignored",
		}); !errors.Is(err, model.ErrValidation) {
			t.Fatalf("method %q: got %v want ErrValidation", spec.Method, err)
		}
	}
}

func TestReadAnalysisVisualWorstCase16FieldEnvelope(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, _, _ := spreadsheetWorkspace(t)
	doc := must[WorkbookDocument](t)(w.CreateSpreadsheet(ctx, CreateSpreadsheetRequest{Title: "WorstCase16", SheetName: "Sheet<>&\""}))

	const dataRows = 600
	longGroup := strings.Repeat("<", 256) // 256 bytes -> 1,536 bytes escaped JSON per group label.
	cells := make(map[string]string, (dataRows+1)*21)
	headers := []string{"G1", "G2", "G3", "G4"}
	valueCols := make([]string, 16)
	for i := 0; i < 16; i++ {
		headers = append(headers, fmt.Sprintf("V%02d", i+1))
		valueCols[i] = spreadsheets.ColumnName(4 + i)
	}
	headers = append(headers, "W")
	for c, h := range headers {
		cells[spreadsheets.Cell{Row: 0, Col: c}.String()] = h
	}
	for r := 0; r < dataRows; r++ {
		for g := 0; g < 4; g++ {
			cells[spreadsheets.Cell{Row: r + 1, Col: g}.String()] = longGroup
		}
		for c := 0; c < 16; c++ {
			val := -1e-6 * (1.5 + 0.3712345678912345*math.Sin(float64(r*17+c*31+r*c*3+c*c*7)))
			cells[spreadsheets.Cell{Row: r + 1, Col: 4 + c}.String()] = strconv.FormatFloat(val, 'g', 17, 64)
		}
		cells[spreadsheets.Cell{Row: r + 1, Col: 20}.String()] = strconv.Itoa(1000000 + r%500)
	}
	// Inject every missing category across row 1 to maximize Profile.Excluded too.
	cells["E2"] = ""
	cells["F2"] = `=""`
	cells["G2"] = "text"
	cells["H2"] = "TRUE"
	cells["I2"] = "=1/0"

	doc.Workbook.Sheets[0].Cells = cells
	saved := must[WorkbookSaved](t)(w.SaveWorkbook(ctx, doc.ID, doc.Version, doc.Workbook))
	target := ChartTarget{ID: doc.ID, Sheet: doc.Workbook.Sheets[0].Name}
	spec := spreadsheets.AnalysisSpec{
		Schema:  1,
		ID:      strings.Repeat("x", 128),
		Method:  "correlation",
		Range:   fmt.Sprintf("A1:U%d", dataRows+1),
		Headers: "first",
		Groups:  []string{"A", "B", "C", "D"},
		Values:  valueCols,
		Weight:  "U",
	}
	preview := must[AnalysisResult](t)(w.RunAnalysis(ctx, RunAnalysisRequest{
		ChartTarget:         target,
		Version:             saved.Version,
		Spec:                spec,
		AnalysisPageRequest: AnalysisPageRequest{Limit: 1},
	}))
	if preview.Total != 480 {
		t.Fatalf("preview total=%d want 480", preview.Total)
	}

	offset := 0
	maxEncoded := 0
	pages := 0
	var allRows []int
	for {
		res := must[AnalysisResult](t)(w.ReadAnalysisVisual(ctx, AnalysisVisualRequest{
			ChartTarget: target,
			Version:     saved.Version,
			Spec:        spec,
			PreviewHash: preview.PreviewHash,
			Index:       0,
			Offset:      offset,
		}))
		raw, err := json.Marshal(res)
		if err != nil {
			t.Fatal(err)
		}
		if len(raw) > maxEncoded {
			maxEncoded = len(raw)
		}
		if len(raw) > maxChartResponse {
			t.Fatalf("page %d (offset %d) JSON %d bytes exceeds maxChartResponse %d", pages, offset, len(raw), maxChartResponse)
		}
		if len(raw) >= 256<<10 {
			t.Fatalf("page %d (offset %d) JSON %d bytes >= 256 KiB", pages, offset, len(raw))
		}
		if pages == 0 {
			if len(res.Visual.Pairs) != 480 || len(res.Visual.PairIndices) != 480 {
				t.Fatalf("page 0 pairs=%d indices=%d want 480", len(res.Visual.Pairs), len(res.Visual.PairIndices))
			}
		} else if len(res.Visual.Pairs) != 0 {
			t.Fatalf("page %d unexpected pairs %d", pages, len(res.Visual.Pairs))
		}
		allRows = append(allRows, res.Visual.SourceRows...)
		offset += len(res.Visual.SourceRows)
		pages++
		if offset == res.Visual.Total {
			break
		}
	}
	if len(allRows) != dataRows {
		t.Fatalf("reassembled %d rows want %d", len(allRows), dataRows)
	}
	for i, rowNum := range allRows {
		if rowNum != i+2 {
			t.Fatalf("row %d: got %d want %d", i, rowNum, i+2)
		}
	}
	t.Logf("16-field worst-case app.AnalysisResult envelope: pages=%d, maxJSON=%d bytes (maxChartResponse=%d, 256KiB=%d)", pages, maxEncoded, maxChartResponse, 256<<10)
}
