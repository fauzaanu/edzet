package spreadsheets

import (
	"context"
	"errors"
	"io"
	"reflect"
	"testing"
)

func TestSavedAnalysisContract(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("ލިސްޓް", true)
	sh := wb.Sheets[0]
	sh.Cells = map[string]string{"A1": "Place", "B1": "Amount", "A2": "މާލެ", "B2": "=C2+1", "C2": "2", "A3": "މާލެ", "B3": "=1/0"}
	s := AnalysisSpec{Schema: 1, ID: "net", Range: "A1:B3", Method: "summary", Groups: []string{"A"}, Values: []string{"B"}, Extra: map[string]any{"future": "preserved"}}
	run := func() AnalysisOutput {
		out, err := RunAnalysis(t.Context(), wb, sh, s)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	a := run()
	if !a.Profile.Header || a.Profile.Rows != 2 || a.Profile.Excluded["B"]["error"] != 1 {
		t.Fatal(a.Profile)
	}
	sh.Cells["D1"] = "ignored"
	if run().Profile.Fingerprint != a.Profile.Fingerprint {
		t.Fatal("unrelated edit")
	}
	sh.Cells["C2"] = "7"
	if run().Profile.Fingerprint == a.Profile.Fingerprint {
		t.Fatal("stale computed input")
	}
	sh.Analyses = []AnalysisSpec{a.Spec}
	if err := wb.Validate(); err != nil {
		t.Fatal(err)
	}
	stored, err := Stored(wb)
	if err != nil {
		t.Fatal(err)
	}
	reopened := FromStored(stored)
	if !reflect.DeepEqual(reopened.Sheets[0].Analyses, sh.Analyses) {
		t.Fatal(stored)
	}
	copy := wb.Clone()
	copy.Sheets[0].Analyses[0].Values[0] = "D"
	diff := DiffWorkbooks(wb, copy, 2)
	if diff.TotalChangedAnalyses != 1 || diff.TotalChangedCells != 0 || diff.Sheets[0].AnalysisIDs[0] != "net" {
		t.Fatal(diff)
	}
	report, err := WriteXLSXWithReport(io.Discard, wb)
	if err != nil || len(report.Losses) != 1 || report.Losses[0].Code != "analysis_recipe" || WriteXLSX(io.Discard, wb) == nil {
		t.Fatal(report, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := RunAnalysis(ctx, wb, sh, s); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
func TestRejectInvalidAnalysis(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("A", false)
	s := AnalysisSpec{Schema: 1, ID: "a", Range: "A1:B3", Method: "summary", Values: []string{"B"}}
	for _, change := range []func(*AnalysisSpec){
		func(a *AnalysisSpec) { a.Schema++ }, func(a *AnalysisSpec) { a.Engine = "future" }, func(a *AnalysisSpec) { a.Groups = []string{"B"} },
		func(a *AnalysisSpec) { a.Range = "A1:B50001" }, func(a *AnalysisSpec) { a.Extra = map[string]any{"values": "x"} },
		func(a *AnalysisSpec) { a.Weight = "C" }, func(a *AnalysisSpec) { a.Columns = []string{"A"} }, func(a *AnalysisSpec) { a.Method = "correlation" },
	} {
		bad := s
		change(&bad)
		wb.Sheets[0].Analyses = []AnalysisSpec{bad}
		if wb.Validate() == nil {
			t.Errorf("accepted %+v", bad)
		}
		if (bad.Schema > 1 || bad.Engine != "") && wb.CheckChartVersions() == nil {
			t.Fatal("version guard")
		}
	}
	s.Range = "#REF!"
	wb.Sheets[0].Analyses = []AnalysisSpec{s}
	if err := wb.Validate(); err != nil {
		t.Fatal(err)
	}
	wb.Sheets[0].Analyses = append(wb.Sheets[0].Analyses, s)
	if wb.Validate() == nil {
		t.Fatal("duplicate ID")
	}
}
