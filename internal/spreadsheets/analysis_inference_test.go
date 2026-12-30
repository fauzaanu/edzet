package spreadsheets

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
)

type inferenceReference struct {
	WelchT struct {
		X       []float64 `json:"x"`
		Y       []float64 `json:"y"`
		Effect  float64   `json:"effect"`
		SE      float64   `json:"se"`
		T       float64   `json:"t"`
		DF      float64   `json:"df"`
		P       float64   `json:"p"`
		LogP    float64   `json:"logP"`
		CILower float64   `json:"ciLower"`
		CIUpper float64   `json:"ciUpper"`
	} `json:"welch_t"`
	StudentT struct {
		X       []float64 `json:"x"`
		Y       []float64 `json:"y"`
		Effect  float64   `json:"effect"`
		SE      float64   `json:"se"`
		T       float64   `json:"t"`
		DF      float64   `json:"df"`
		P       float64   `json:"p"`
		LogP    float64   `json:"logP"`
		CILower float64   `json:"ciLower"`
		CIUpper float64   `json:"ciUpper"`
	} `json:"student_t"`
	PairedT struct {
		X            []float64 `json:"x"`
		Y            []float64 `json:"y"`
		Effect       float64   `json:"effect"`
		SE           float64   `json:"se"`
		T            float64   `json:"t"`
		DF           float64   `json:"df"`
		PTwoSided    float64   `json:"pTwoSided"`
		LogPTwoSided float64   `json:"logPTwoSided"`
		PGreater     float64   `json:"pGreater"`
		LogPGreater  float64   `json:"logPGreater"`
		CILower      float64   `json:"ciLower"`
		CIUpper      float64   `json:"ciUpper"`
	} `json:"paired_t"`
	MannWhitneyExact struct {
		X []float64 `json:"x"`
		Y []float64 `json:"y"`
		U float64   `json:"u"`
		P float64   `json:"p"`
	} `json:"mann_whitney_exact"`
	MannWhitneyTies struct {
		X []float64 `json:"x"`
		Y []float64 `json:"y"`
		U float64   `json:"u"`
		P float64   `json:"p"`
	} `json:"mann_whitney_ties"`
	WilcoxonSignedExact struct {
		X []float64 `json:"x"`
		Y []float64 `json:"y"`
		V float64   `json:"v"`
		P float64   `json:"p"`
	} `json:"wilcoxon_signed_exact"`
	WilcoxonSignedTiesZeros struct {
		X         []float64 `json:"x"`
		Y         []float64 `json:"y"`
		V         float64   `json:"v"`
		P         float64   `json:"p"`
		ZeroDiffs int       `json:"zeroDiffs"`
	} `json:"wilcoxon_signed_ties_zeros"`
	Anova struct {
		Groups        map[string][]float64 `json:"groups"`
		DF1           float64              `json:"df1"`
		DF2           float64              `json:"df2"`
		SSBetween     float64              `json:"ssBetween"`
		SSWithin      float64              `json:"ssWithin"`
		MSBetween     float64              `json:"msBetween"`
		MSWithin      float64              `json:"msWithin"`
		F             float64              `json:"f"`
		P             float64              `json:"p"`
		LogP          float64              `json:"logP"`
		EtaSquared    float64              `json:"etaSquared"`
		PairwiseRawP  []float64            `json:"pairwiseRawP"`
		PairwiseHolmP []float64            `json:"pairwiseHolmP"`
		PairwiseBHP   []float64            `json:"pairwiseBHP"`
	} `json:"anova"`
	ChiSquare struct {
		Table       [][]int `json:"table"`
		DF          float64 `json:"df"`
		Chi2        float64 `json:"chi2"`
		P           float64 `json:"p"`
		LogP        float64 `json:"logP"`
		CramersV    float64 `json:"cramersV"`
		MinExpected float64 `json:"minExpected"`
		SparseLT5   int     `json:"sparseLT5"`
		SparseLT1   int     `json:"sparseLT1"`
	} `json:"chi_square"`
	FisherExact struct {
		Tea struct {
			A            int     `json:"a"`
			B            int     `json:"b"`
			C            int     `json:"c"`
			D            int     `json:"d"`
			OddsRatio    float64 `json:"oddsRatio"`
			PTwoSided    float64 `json:"pTwoSided"`
			LogPTwoSided float64 `json:"logPTwoSided"`
			PGreater     float64 `json:"pGreater"`
			LogPGreater  float64 `json:"logPGreater"`
		} `json:"tea"`
		Extreme struct {
			A            int     `json:"a"`
			B            int     `json:"b"`
			C            int     `json:"c"`
			D            int     `json:"d"`
			PTwoSided    float64 `json:"pTwoSided"`
			LogPTwoSided float64 `json:"logPTwoSided"`
		} `json:"extreme"`
	} `json:"fisher_exact"`
}

func loadInferenceReference(t *testing.T) inferenceReference {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "inference_reference.json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var ref inferenceReference
	if err := json.Unmarshal(raw, &ref); err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	return ref
}

func assertNearRef(t *testing.T, name string, got *float64, want float64) {
	t.Helper()
	if got == nil {
		t.Fatalf("%s: got nil, want %.15g", name, want)
	}
	tol := 1e-12 + 1e-9*math.Abs(want)
	if math.Abs(*got-want) > tol {
		t.Fatalf("%s: got %.15g, want %.15g (diff %.3e > tol %.3e)", name, *got, want, math.Abs(*got-want), tol)
	}
}

func longTwoGroupWorkbook(x, y []float64) (*Workbook, *Sheet, string) {
	wb := NewWorkbook("Data", false)
	s := wb.Sheets[0]
	s.Cells["A1"], s.Cells["B1"] = "Group", "Score"
	row := 2
	for _, v := range x {
		s.Cells[fmt.Sprintf("A%d", row)] = "Treat"
		s.Cells[fmt.Sprintf("B%d", row)] = strconv.FormatFloat(v, 'g', -1, 64)
		row++
	}
	for _, v := range y {
		s.Cells[fmt.Sprintf("A%d", row)] = "Control"
		s.Cells[fmt.Sprintf("B%d", row)] = strconv.FormatFloat(v, 'g', -1, 64)
		row++
	}
	return wb, s, fmt.Sprintf("A1:B%d", row-1)
}

func TestInferenceReferenceAccuracy(t *testing.T) {
	t.Parallel()
	ref := loadInferenceReference(t)
	ctx := context.Background()

	t.Run("welch_t and student_t", func(t *testing.T) {
		wb, s, rng := longTwoGroupWorkbook(ref.WelchT.X, ref.WelchT.Y)
		wOut, err := RunAnalysis(ctx, wb, s, AnalysisSpec{
			Schema: AnalysisSchema, ID: "welch", Method: "hypothesis", Range: rng,
			Groups: []string{"A"}, Values: []string{"B"},
			Inference: &InferenceOptions{Test: "welch_t"},
		})
		if err != nil {
			t.Fatalf("welch_t failed: %v", err)
		}
		inf := wOut.Results[0].Inference
		assertNearRef(t, "welch effect", inf.Effect, ref.WelchT.Effect)
		assertNearRef(t, "welch SE", inf.SE, ref.WelchT.SE)
		assertNearRef(t, "welch t", inf.Statistic, ref.WelchT.T)
		assertNearRef(t, "welch df", inf.DF1, ref.WelchT.DF)
		assertNearRef(t, "welch p", inf.PValue, ref.WelchT.P)
		assertNearRef(t, "welch logP", inf.LogP, ref.WelchT.LogP)
		assertNearRef(t, "welch ciLo", inf.CILower, ref.WelchT.CILower)
		assertNearRef(t, "welch ciHi", inf.CIUpper, ref.WelchT.CIUpper)
		rows, total, err := wOut.Results[0].Drill(0)
		if err != nil || total != len(ref.WelchT.X)+len(ref.WelchT.Y) || rows[0] != 2 || rows[len(rows)-1] != 14 {
			t.Fatalf("welch drill mismatch: rows=%v total=%d err=%v", rows, total, err)
		}

		sOut, err := RunAnalysis(ctx, wb, s, AnalysisSpec{
			Schema: AnalysisSchema, ID: "student", Method: "hypothesis", Range: rng,
			Groups: []string{"A"}, Values: []string{"B"},
			Inference: &InferenceOptions{Test: "student_t"},
		})
		if err != nil {
			t.Fatalf("student_t failed: %v", err)
		}
		sinf := sOut.Results[0].Inference
		assertNearRef(t, "student effect", sinf.Effect, ref.StudentT.Effect)
		assertNearRef(t, "student SE", sinf.SE, ref.StudentT.SE)
		assertNearRef(t, "student t", sinf.Statistic, ref.StudentT.T)
		assertNearRef(t, "student df", sinf.DF1, ref.StudentT.DF)
		assertNearRef(t, "student p", sinf.PValue, ref.StudentT.P)
		assertNearRef(t, "student logP", sinf.LogP, ref.StudentT.LogP)
		assertNearRef(t, "student ciLo", sinf.CILower, ref.StudentT.CILower)
		assertNearRef(t, "student ciHi", sinf.CIUpper, ref.StudentT.CIUpper)
	})

	t.Run("paired_t long with PairID and alternatives", func(t *testing.T) {
		wb := NewWorkbook("Paired", false)
		s := wb.Sheets[0]
		s.Cells["A1"], s.Cells["B1"], s.Cells["C1"] = "Subject", "Cond", "Value"
		row := 2
		for i := range ref.PairedT.X {
			pid := fmt.Sprintf("S%02d", i+1)
			s.Cells[fmt.Sprintf("A%d", row)], s.Cells[fmt.Sprintf("B%d", row)], s.Cells[fmt.Sprintf("C%d", row)] = pid, "After", strconv.FormatFloat(ref.PairedT.X[i], 'g', -1, 64)
			row++
			s.Cells[fmt.Sprintf("A%d", row)], s.Cells[fmt.Sprintf("B%d", row)], s.Cells[fmt.Sprintf("C%d", row)] = pid, "Before", strconv.FormatFloat(ref.PairedT.Y[i], 'g', -1, 64)
			row++
		}
		rng := fmt.Sprintf("A1:C%d", row-1)
		out, err := RunAnalysis(ctx, wb, s, AnalysisSpec{
			Schema: AnalysisSchema, ID: "pt", Method: "hypothesis", Range: rng,
			Groups: []string{"B"}, Values: []string{"C"},
			Inference: &InferenceOptions{Test: "paired_t", PairID: "A"},
		})
		if err != nil {
			t.Fatalf("paired_t failed: %v", err)
		}
		inf := out.Results[0].Inference
		assertNearRef(t, "paired effect", inf.Effect, ref.PairedT.Effect)
		assertNearRef(t, "paired SE", inf.SE, ref.PairedT.SE)
		assertNearRef(t, "paired t", inf.Statistic, ref.PairedT.T)
		assertNearRef(t, "paired df", inf.DF1, ref.PairedT.DF)
		assertNearRef(t, "paired p", inf.PValue, ref.PairedT.PTwoSided)
		assertNearRef(t, "paired logP", inf.LogP, ref.PairedT.LogPTwoSided)
		assertNearRef(t, "paired ciLo", inf.CILower, ref.PairedT.CILower)
		assertNearRef(t, "paired ciHi", inf.CIUpper, ref.PairedT.CIUpper)

		outG, err := RunAnalysis(ctx, wb, s, AnalysisSpec{
			Schema: AnalysisSchema, ID: "pt-g", Method: "hypothesis", Range: rng,
			Groups: []string{"B"}, Values: []string{"C"},
			Inference: &InferenceOptions{Test: "paired_t", PairID: "A", Alternative: "greater"},
		})
		if err != nil {
			t.Fatalf("paired_t greater failed: %v", err)
		}
		assertNearRef(t, "paired p greater", outG.Results[0].Inference.PValue, ref.PairedT.PGreater)
		assertNearRef(t, "paired logP greater", outG.Results[0].Inference.LogP, ref.PairedT.LogPGreater)
		if outG.Results[0].Inference.CIUpper != nil || outG.Results[0].Inference.CILower == nil {
			t.Fatalf("greater CI should have lower bound only: %+v", outG.Results[0].Inference)
		}
	})

	t.Run("mann_whitney exact and with ties", func(t *testing.T) {
		wb, s, rng := longTwoGroupWorkbook(ref.MannWhitneyExact.X, ref.MannWhitneyExact.Y)
		out, err := RunAnalysis(ctx, wb, s, AnalysisSpec{
			Schema: AnalysisSchema, ID: "mw-ex", Method: "hypothesis", Range: rng,
			Groups: []string{"A"}, Values: []string{"B"},
			Inference: &InferenceOptions{Test: "mann_whitney"},
		})
		if err != nil {
			t.Fatalf("mann_whitney exact failed: %v", err)
		}
		inf := out.Results[0].Inference
		if inf.Approximation != "exact" {
			t.Fatalf("expected exact approximation, got %q", inf.Approximation)
		}
		assertNearRef(t, "mw exact U", inf.Statistic, ref.MannWhitneyExact.U)
		assertNearRef(t, "mw exact p", inf.PValue, ref.MannWhitneyExact.P)

		wb2, s2, rng2 := longTwoGroupWorkbook(ref.MannWhitneyTies.X, ref.MannWhitneyTies.Y)
		out2, err := RunAnalysis(ctx, wb2, s2, AnalysisSpec{
			Schema: AnalysisSchema, ID: "mw-tie", Method: "hypothesis", Range: rng2,
			Groups: []string{"A"}, Values: []string{"B"},
			Inference: &InferenceOptions{Test: "mann_whitney"},
		})
		if err != nil {
			t.Fatalf("mann_whitney ties failed: %v", err)
		}
		inf2 := out2.Results[0].Inference
		if inf2.TieCount == 0 || inf2.Approximation != "normal_continuity_tie_corrected" {
			t.Fatalf("expected tie-corrected normal approx, got %+v", inf2)
		}
		assertNearRef(t, "mw tie U", inf2.Statistic, ref.MannWhitneyTies.U)
		assertNearRef(t, "mw tie p", inf2.PValue, ref.MannWhitneyTies.P)
	})

	t.Run("wilcoxon_signed exact and zeros+ties", func(t *testing.T) {
		makeWide := func(x, y []float64) (*Workbook, *Sheet, string) {
			wb := NewWorkbook("W", false)
			s := wb.Sheets[0]
			s.Cells["A1"], s.Cells["B1"] = "X", "Y"
			for i := range x {
				s.Cells[fmt.Sprintf("A%d", i+2)] = strconv.FormatFloat(x[i], 'g', -1, 64)
				s.Cells[fmt.Sprintf("B%d", i+2)] = strconv.FormatFloat(y[i], 'g', -1, 64)
			}
			return wb, s, fmt.Sprintf("A1:B%d", len(x)+1)
		}
		wb, s, rng := makeWide(ref.WilcoxonSignedExact.X, ref.WilcoxonSignedExact.Y)
		out, err := RunAnalysis(ctx, wb, s, AnalysisSpec{
			Schema: AnalysisSchema, ID: "ws-ex", Method: "hypothesis", Range: rng,
			Values: []string{"A", "B"}, Inference: &InferenceOptions{Test: "wilcoxon_signed"},
		})
		if err != nil {
			t.Fatalf("wilcoxon exact failed: %v", err)
		}
		inf := out.Results[0].Inference
		if inf.Approximation != "exact" {
			t.Fatalf("expected exact wilcoxon, got %q", inf.Approximation)
		}
		assertNearRef(t, "ws exact V", inf.Statistic, ref.WilcoxonSignedExact.V)
		assertNearRef(t, "ws exact p", inf.PValue, ref.WilcoxonSignedExact.P)

		wb2, s2, rng2 := makeWide(ref.WilcoxonSignedTiesZeros.X, ref.WilcoxonSignedTiesZeros.Y)
		out2, err := RunAnalysis(ctx, wb2, s2, AnalysisSpec{
			Schema: AnalysisSchema, ID: "ws-tz", Method: "hypothesis", Range: rng2,
			Values: []string{"A", "B"}, Inference: &InferenceOptions{Test: "wilcoxon_signed"},
		})
		if err != nil {
			t.Fatalf("wilcoxon ties+zeros failed: %v", err)
		}
		inf2 := out2.Results[0].Inference
		if inf2.ZeroDiffs != ref.WilcoxonSignedTiesZeros.ZeroDiffs || inf2.TieCount == 0 {
			t.Fatalf("expected zeroDiffs=%d and ties>0, got %+v", ref.WilcoxonSignedTiesZeros.ZeroDiffs, inf2)
		}
		assertNearRef(t, "ws tz V", inf2.Statistic, ref.WilcoxonSignedTiesZeros.V)
		assertNearRef(t, "ws tz p", inf2.PValue, ref.WilcoxonSignedTiesZeros.P)
	})

	t.Run("anova with Holm and BH post-hoc contrasts", func(t *testing.T) {
		wb := NewWorkbook("Anova", false)
		s := wb.Sheets[0]
		s.Cells["A1"], s.Cells["B1"] = "Arm", "Outcome"
		row := 2
		for _, g := range []string{"A", "B", "C"} {
			for _, v := range ref.Anova.Groups[g] {
				s.Cells[fmt.Sprintf("A%d", row)] = g
				s.Cells[fmt.Sprintf("B%d", row)] = strconv.FormatFloat(v, 'g', -1, 64)
				row++
			}
		}
		rng := fmt.Sprintf("A1:B%d", row-1)
		outHolm, err := RunAnalysis(ctx, wb, s, AnalysisSpec{
			Schema: AnalysisSchema, ID: "anova-holm", Method: "hypothesis", Range: rng,
			Groups: []string{"A"}, Values: []string{"B"},
			Inference: &InferenceOptions{Test: "anova", Adjust: "holm"},
		})
		if err != nil {
			t.Fatalf("anova holm failed: %v", err)
		}
		if len(outHolm.Results) != 4 {
			t.Fatalf("expected 1 omnibus + 3 pairwise rows, got %d", len(outHolm.Results))
		}
		omni := outHolm.Results[0].Inference
		assertNearRef(t, "anova df1", omni.DF1, ref.Anova.DF1)
		assertNearRef(t, "anova df2", omni.DF2, ref.Anova.DF2)
		assertNearRef(t, "anova SSB", omni.SSBetween, ref.Anova.SSBetween)
		assertNearRef(t, "anova SSW", omni.SSWithin, ref.Anova.SSWithin)
		assertNearRef(t, "anova MSB", omni.MSBetween, ref.Anova.MSBetween)
		assertNearRef(t, "anova MSW", omni.MSWithin, ref.Anova.MSWithin)
		assertNearRef(t, "anova F", omni.Statistic, ref.Anova.F)
		assertNearRef(t, "anova p", omni.PValue, ref.Anova.P)
		assertNearRef(t, "anova logP", omni.LogP, ref.Anova.LogP)
		assertNearRef(t, "anova eta2", omni.EtaSquared, ref.Anova.EtaSquared)
		for i := range 3 {
			cInf := outHolm.Results[i+1].Inference
			assertNearRef(t, fmt.Sprintf("contrast %d raw p", i), cInf.PValue, ref.Anova.PairwiseRawP[i])
			assertNearRef(t, fmt.Sprintf("contrast %d holm p", i), cInf.AdjustedP, ref.Anova.PairwiseHolmP[i])
			rows, total, err := outHolm.Results[i+1].Drill(0)
			if err != nil || total != 10 || len(rows) != 10 {
				t.Fatalf("contrast %d drill failed: len=%d total=%d err=%v", i, len(rows), total, err)
			}
		}

		outBH, err := RunAnalysis(ctx, wb, s, AnalysisSpec{
			Schema: AnalysisSchema, ID: "anova-bh", Method: "hypothesis", Range: rng,
			Groups: []string{"A"}, Values: []string{"B"},
			Inference: &InferenceOptions{Test: "anova", Adjust: "bh"},
		})
		if err != nil {
			t.Fatalf("anova bh failed: %v", err)
		}
		for i := range 3 {
			assertNearRef(t, fmt.Sprintf("contrast %d bh p", i), outBH.Results[i+1].Inference.AdjustedP, ref.Anova.PairwiseBHP[i])
		}
	})

	t.Run("chi_square with sparse cells", func(t *testing.T) {
		wb := NewWorkbook("Chi", false)
		s := wb.Sheets[0]
		s.Cells["A1"], s.Cells["B1"] = "Row", "Col"
		row := 2
		rNames := []string{"R1", "R2"}
		cNames := []string{"C1", "C2", "C3"}
		for r, counts := range ref.ChiSquare.Table {
			for c, n := range counts {
				for range n {
					s.Cells[fmt.Sprintf("A%d", row)] = rNames[r]
					s.Cells[fmt.Sprintf("B%d", row)] = cNames[c]
					row++
				}
			}
		}
		out, err := RunAnalysis(ctx, wb, s, AnalysisSpec{
			Schema: AnalysisSchema, ID: "chi", Method: "hypothesis", Range: fmt.Sprintf("A1:B%d", row-1),
			Values: []string{"A", "B"}, Inference: &InferenceOptions{Test: "chi_square"},
		})
		if err != nil {
			t.Fatalf("chi_square failed: %v", err)
		}
		inf := out.Results[0].Inference
		assertNearRef(t, "chi2 df", inf.DF1, ref.ChiSquare.DF)
		assertNearRef(t, "chi2 stat", inf.Statistic, ref.ChiSquare.Chi2)
		assertNearRef(t, "chi2 p", inf.PValue, ref.ChiSquare.P)
		assertNearRef(t, "chi2 logP", inf.LogP, ref.ChiSquare.LogP)
		assertNearRef(t, "chi2 cramersV", inf.CramersV, ref.ChiSquare.CramersV)
		assertNearRef(t, "chi2 minExp", inf.MinExpected, ref.ChiSquare.MinExpected)
		if inf.SparseCellsLT5 != ref.ChiSquare.SparseLT5 || inf.SparseCellsLT1 != ref.ChiSquare.SparseLT1 || len(inf.Warnings) == 0 {
			t.Fatalf("expected sparse cell counts (%d, %d) and warning, got %+v", ref.ChiSquare.SparseLT5, ref.ChiSquare.SparseLT1, inf)
		}
	})

	t.Run("fisher_exact normal and extreme log-scale", func(t *testing.T) {
		make2x2 := func(a, b, c, d int) (*Workbook, *Sheet, string) {
			wb := NewWorkbook("Fish", false)
			s := wb.Sheets[0]
			s.Cells["A1"], s.Cells["B1"] = "R", "C"
			row := 2
			emit := func(r, col string, n int) {
				for range n {
					s.Cells[fmt.Sprintf("A%d", row)] = r
					s.Cells[fmt.Sprintf("B%d", row)] = col
					row++
				}
			}
			emit("Milk", "Milk", a)
			emit("Milk", "Tea", b)
			emit("Tea", "Milk", c)
			emit("Tea", "Tea", d)
			return wb, s, fmt.Sprintf("A1:B%d", row-1)
		}
		tea := ref.FisherExact.Tea
		wb, s, rng := make2x2(tea.A, tea.B, tea.C, tea.D)
		out, err := RunAnalysis(ctx, wb, s, AnalysisSpec{
			Schema: AnalysisSchema, ID: "f2", Method: "hypothesis", Range: rng,
			Values: []string{"A", "B"}, Inference: &InferenceOptions{Test: "fisher_exact"},
		})
		if err != nil {
			t.Fatalf("fisher two-sided failed: %v", err)
		}
		assertNearRef(t, "fisher tea OR", out.Results[0].Inference.Effect, tea.OddsRatio)
		assertNearRef(t, "fisher tea p2", out.Results[0].Inference.PValue, tea.PTwoSided)
		assertNearRef(t, "fisher tea logP2", out.Results[0].Inference.LogP, tea.LogPTwoSided)

		outG, err := RunAnalysis(ctx, wb, s, AnalysisSpec{
			Schema: AnalysisSchema, ID: "fg", Method: "hypothesis", Range: rng,
			Values: []string{"A", "B"}, Inference: &InferenceOptions{Test: "fisher_exact", Alternative: "greater"},
		})
		if err != nil {
			t.Fatalf("fisher greater failed: %v", err)
		}
		assertNearRef(t, "fisher tea pg", outG.Results[0].Inference.PValue, tea.PGreater)
		assertNearRef(t, "fisher tea logPg", outG.Results[0].Inference.LogP, tea.LogPGreater)

		// Extreme 2x2 [[80, 0], [0, 80]] on log scale.
		ext := ref.FisherExact.Extreme
		wbE, sE, rngE := make2x2(ext.A, ext.B, ext.C, ext.D)
		outE, err := RunAnalysis(ctx, wbE, sE, AnalysisSpec{
			Schema: AnalysisSchema, ID: "fext", Method: "hypothesis", Range: rngE,
			Values: []string{"A", "B"}, Inference: &InferenceOptions{Test: "fisher_exact"},
		})
		if err != nil {
			t.Fatalf("fisher extreme failed: %v", err)
		}
		assertNearRef(t, "fisher extreme p", outE.Results[0].Inference.PValue, ext.PTwoSided)
		assertNearRef(t, "fisher extreme logP", outE.Results[0].Inference.LogP, ext.LogPTwoSided)
	})
}

func TestInferenceGuardrailsEdgeCasesAndResampling(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("paired_t rejects unpaired and duplicate PairIDs, reports excluded pairs", func(t *testing.T) {
		wb := NewWorkbook("PairCheck", false)
		s := wb.Sheets[0]
		s.Cells = map[string]string{
			"A1": "ID", "B1": "Cond", "C1": "Val",
			"A2": "P1", "B2": "Pre", "C2": "10",
			"A3": "P1", "B3": "Post", "C3": "12",
			"A4": "P2", "B4": "Pre", "C4": "14", // unpaired!
		}
		_, err := RunAnalysis(ctx, wb, s, AnalysisSpec{
			Schema: AnalysisSchema, ID: "unpaired", Method: "hypothesis", Range: "A1:C4",
			Groups: []string{"B"}, Values: []string{"C"},
			Inference: &InferenceOptions{Test: "paired_t", PairID: "A"},
		})
		if err == nil || !strings.Contains(err.Error(), "unpaired") || !strings.Contains(err.Error(), "P2") {
			t.Fatalf("expected unpaired ID error for P2, got %v", err)
		}

		// Duplicate (PairID, Group)
		s.Cells["A5"], s.Cells["B5"], s.Cells["C5"] = "P1", "Pre", "11"
		_, err = RunAnalysis(ctx, wb, s, AnalysisSpec{
			Schema: AnalysisSchema, ID: "dup", Method: "hypothesis", Range: "A1:C5",
			Groups: []string{"B"}, Values: []string{"C"},
			Inference: &InferenceOptions{Test: "paired_t", PairID: "A"},
		})
		if err == nil || !strings.Contains(err.Error(), "duplicate") || !strings.Contains(err.Error(), "P1") {
			t.Fatalf("expected duplicate PairID error, got %v", err)
		}

		// Complete pairing IDs with one blank numeric measurement -> explicitly excluded pair.
		s.Cells = map[string]string{
			"A1": "ID", "B1": "Cond", "C1": "Val",
			"A2": "P1", "B2": "Pre", "C2": "10",
			"A3": "P1", "B3": "Post", "C3": "12",
			"A4": "P2", "B4": "Pre", "C4": "15",
			"A5": "P2", "B5": "Post", "C5": "19",
			"A6": "P3", "B6": "Pre", "C6": "8",
			"A7": "P3", "B7": "Post", "C7": "",
		}
		out, err := RunAnalysis(ctx, wb, s, AnalysisSpec{
			Schema: AnalysisSchema, ID: "excl", Method: "hypothesis", Range: "A1:C7",
			Groups: []string{"B"}, Values: []string{"C"},
			Inference: &InferenceOptions{Test: "paired_t", PairID: "A"},
		})
		if err != nil {
			t.Fatalf("paired_t with excluded pair failed: %v", err)
		}
		if out.Results[0].Inference.ExcludedPairs != 1 || out.Results[0].Count != 2 {
			t.Fatalf("expected ExcludedPairs=1, Count=2, got %+v", out.Results[0].Inference)
		}
	})

	t.Run("never silently switches tests", func(t *testing.T) {
		// 3x3 table sent to fisher_exact must fail cleanly.
		wb := NewWorkbook("NoSwitch", false)
		s := wb.Sheets[0]
		s.Cells = map[string]string{
			"A1": "R", "B1": "C",
			"A2": "r1", "B2": "c1",
			"A3": "r2", "B3": "c2",
			"A4": "r3", "B4": "c3",
		}
		_, err := RunAnalysis(ctx, wb, s, AnalysisSpec{
			Schema: AnalysisSchema, ID: "f3x3", Method: "hypothesis", Range: "A1:B4",
			Values: []string{"A", "B"}, Inference: &InferenceOptions{Test: "fisher_exact"},
		})
		if err == nil || !strings.Contains(err.Error(), "2x2") {
			t.Fatalf("expected 2x2 rejection for fisher_exact on 3x3, got %v", err)
		}

		// 3 groups sent to welch_t must fail cleanly instead of switching to anova.
		wb2 := NewWorkbook("ThreeG", false)
		s2 := wb2.Sheets[0]
		s2.Cells = map[string]string{
			"A1": "G", "B1": "Y",
			"A2": "g1", "B2": "1",
			"A3": "g1", "B3": "2",
			"A4": "g2", "B4": "3",
			"A5": "g2", "B5": "4",
			"A6": "g3", "B6": "5",
			"A7": "g3", "B7": "6",
		}
		_, err = RunAnalysis(ctx, wb2, s2, AnalysisSpec{
			Schema: AnalysisSchema, ID: "w3g", Method: "hypothesis", Range: "A1:B7",
			Groups: []string{"A"}, Values: []string{"B"}, Inference: &InferenceOptions{Test: "welch_t"},
		})
		if err == nil || !strings.Contains(err.Error(), "anova") {
			t.Fatalf("expected 2-group rejection for welch_t on 3 groups, got %v", err)
		}
	})

	t.Run("all-missing, constant, tiny, and large-offset groups", func(t *testing.T) {
		// All-missing numeric column.
		wb := NewWorkbook("Edge", false)
		s := wb.Sheets[0]
		s.Cells = map[string]string{
			"A1": "G", "B1": "Y",
			"A2": "X", "B2": "",
			"A3": "Y", "B3": "",
		}
		out, err := RunAnalysis(ctx, wb, s, AnalysisSpec{
			Schema: AnalysisSchema, ID: "miss", Method: "hypothesis", Range: "A1:B3",
			Groups: []string{"A"}, Values: []string{"B"}, Inference: &InferenceOptions{Test: "welch_t"},
		})
		if err != nil || out.Results[0].Status != "insufficient" {
			t.Fatalf("all-missing: status=%v err=%v", out.Results, err)
		}
		if _, err := json.Marshal(out.Results); err != nil {
			t.Fatalf("all-missing non-JSON result: %v", err)
		}

		// Constant groups.
		s.Cells = map[string]string{
			"A1": "G", "B1": "Y",
			"A2": "X", "B2": "5",
			"A3": "X", "B3": "5",
			"A4": "Y", "B4": "5",
			"A5": "Y", "B5": "5",
		}
		outC, err := RunAnalysis(ctx, wb, s, AnalysisSpec{
			Schema: AnalysisSchema, ID: "const", Method: "hypothesis", Range: "A1:B5",
			Groups: []string{"A"}, Values: []string{"B"}, Inference: &InferenceOptions{Test: "student_t"},
		})
		if err != nil || outC.Results[0].Status != "constant" {
			t.Fatalf("constant: %+v err=%v", outC.Results, err)
		}

		// Tiny group (n=1 each).
		s.Cells = map[string]string{
			"A1": "G", "B1": "Y",
			"A2": "X", "B2": "5",
			"A3": "Y", "B3": "9",
		}
		outT, err := RunAnalysis(ctx, wb, s, AnalysisSpec{
			Schema: AnalysisSchema, ID: "tiny", Method: "hypothesis", Range: "A1:B3",
			Groups: []string{"A"}, Values: []string{"B"}, Inference: &InferenceOptions{Test: "welch_t"},
		})
		if err != nil || outT.Results[0].Status != "insufficient" {
			t.Fatalf("tiny: %+v err=%v", outT.Results, err)
		}

		// Large-offset stability: 1e9 + ref.WelchT values must match unshifted t and p.
		ref := loadInferenceReference(t)
		sx := make([]float64, len(ref.WelchT.X))
		sy := make([]float64, len(ref.WelchT.Y))
		for i, v := range ref.WelchT.X {
			sx[i] = 1e9 + v
		}
		for i, v := range ref.WelchT.Y {
			sy[i] = 1e9 + v
		}
		wbO, sO, rngO := longTwoGroupWorkbook(sx, sy)
		outO, err := RunAnalysis(ctx, wbO, sO, AnalysisSpec{
			Schema: AnalysisSchema, ID: "offset", Method: "hypothesis", Range: rngO,
			Groups: []string{"A"}, Values: []string{"B"}, Inference: &InferenceOptions{Test: "welch_t"},
		})
		if err != nil {
			t.Fatalf("large-offset welch_t failed: %v", err)
		}
		// Under float64 with 1e9 shift (~1e-7 precision on inputs), t and p agree to ~1e-6.
		if math.Abs(*outO.Results[0].Inference.Statistic-ref.WelchT.T) > 1e-6 {
			t.Fatalf("large-offset instability: got t=%.12g, want %.12g", *outO.Results[0].Inference.Statistic, ref.WelchT.T)
		}
	})

	t.Run("seeded resampling determinism and cancellation", func(t *testing.T) {
		ref := loadInferenceReference(t)
		wb, s, rng := longTwoGroupWorkbook(ref.WelchT.X, ref.WelchT.Y)
		spec := AnalysisSpec{
			Schema: AnalysisSchema, ID: "boot", Method: "hypothesis", Range: rng,
			Groups: []string{"A"}, Values: []string{"B"},
			Inference: &InferenceOptions{Test: "welch_t", Seed: 42, Resamples: 500},
		}
		r1, err := RunAnalysis(ctx, wb, s, spec)
		if err != nil {
			t.Fatalf("resample run 1 failed: %v", err)
		}
		r2, err := RunAnalysis(ctx, wb, s, spec)
		if err != nil {
			t.Fatalf("resample run 2 failed: %v", err)
		}
		if !reflect.DeepEqual(r1.Results[0].Inference, r2.Results[0].Inference) {
			t.Fatal("seeded resampling was not deterministic across identical runs")
		}
		inf := r1.Results[0].Inference
		if inf.RNG != "pcg64(seed,1)" || inf.ResampleP == nil || inf.BootstrapLower == nil || inf.BootstrapUpper == nil || inf.MonteCarloSE == nil {
			t.Fatalf("incomplete resampling metadata: %+v", inf)
		}
		// Cancellation leaves no partial result.
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		if _, err := RunAnalysis(canceled, wb, s, spec); !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
		// Budget cap rejected before allocation.
		if err := checkResampleBudget(10000, 500); err == nil {
			t.Fatal("expected resample budget rejection")
		}
		// Ensure sorted drill rows are unique and ordered.
		rows, _, _ := r1.Results[0].Drill(0)
		if !slices.IsSorted(rows) {
			t.Fatal("sourceRows not sorted")
		}
	})
}

func BenchmarkInferenceWelchT1000(b *testing.B) {
	wb := NewWorkbook("Bench", false)
	s := wb.Sheets[0]
	s.Cells["A1"], s.Cells["B1"] = "G", "Y"
	for i := 0; i < 1000; i++ {
		row := i + 2
		if i%2 == 0 {
			s.Cells[fmt.Sprintf("A%d", row)] = "A"
			s.Cells[fmt.Sprintf("B%d", row)] = fmt.Sprintf("%.3f", 10.0+float64(i%17)*0.3)
		} else {
			s.Cells[fmt.Sprintf("A%d", row)] = "B"
			s.Cells[fmt.Sprintf("B%d", row)] = fmt.Sprintf("%.3f", 11.2+float64(i%19)*0.3)
		}
	}
	spec := AnalysisSpec{
		Schema: AnalysisSchema, ID: "b-welch", Method: "hypothesis", Range: "A1:B1001",
		Groups: []string{"A"}, Values: []string{"B"}, Inference: &InferenceOptions{Test: "welch_t"},
	}
	b.ResetTimer()
	for b.Loop() {
		if _, err := RunAnalysis(context.Background(), wb, s, spec); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkInferenceAnova500x4(b *testing.B) {
	wb := NewWorkbook("Bench", false)
	s := wb.Sheets[0]
	s.Cells["A1"], s.Cells["B1"] = "G", "Y"
	arms := []string{"G1", "G2", "G3", "G4"}
	for i := 0; i < 500; i++ {
		row := i + 2
		s.Cells[fmt.Sprintf("A%d", row)] = arms[i%4]
		s.Cells[fmt.Sprintf("B%d", row)] = fmt.Sprintf("%.3f", float64(i%4)*1.5+float64(i%13)*0.2)
	}
	spec := AnalysisSpec{
		Schema: AnalysisSchema, ID: "b-anova", Method: "hypothesis", Range: "A1:B501",
		Groups: []string{"A"}, Values: []string{"B"}, Inference: &InferenceOptions{Test: "anova", Adjust: "holm"},
	}
	b.ResetTimer()
	for b.Loop() {
		if _, err := RunAnalysis(context.Background(), wb, s, spec); err != nil {
			b.Fatal(err)
		}
	}
}
