package spreadsheets

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
)

type AnalysisProfile struct {
	Fingerprint string                    `json:"fingerprint"`
	Rows        int                       `json:"rows"`
	Header      bool                      `json:"header"`
	FirstRow    int                       `json:"firstRow"`
	Missing     map[string]int            `json:"missing"`
	Excluded    map[string]map[string]int `json:"excluded"`
}

type AnalysisOutput struct {
	data     *analysisData
	Warnings []string
	Spec     AnalysisSpec
	Profile  AnalysisProfile
	Results  []AnalysisRow
}

func (r AnalysisRow) Drill(offset int) ([]int, int, error) {
	n := len(r.sourceRows)
	if offset < 0 || offset > n {
		return nil, 0, fmt.Errorf("source offset outside the result")
	}
	return slices.Clone(r.sourceRows[offset:min(n, offset+200)]), n, nil
}

func analysisFields(s AnalysisSpec, r Range) ([]int, error) {
	selected := map[string]bool{}
	var fields []int
	add := func(name string, reusable bool) error {
		col := ColumnIndex(name)
		if col < r.Start.Col || col > r.End.Col || ColumnName(col) != name {
			return fmt.Errorf("field %q must be an uppercase column inside %s", name, r.String())
		}
		if selected[name] {
			if reusable {
				return nil
			}
			return fmt.Errorf("duplicate field %s", name)
		}
		selected[name] = true
		fields = append(fields, col)
		return nil
	}
	for _, list := range [][]string{s.Groups, s.Columns, s.Values} {
		for _, name := range list {
			if err := add(name, false); err != nil {
				return nil, err
			}
		}
	}
	if s.Model != nil && s.Model.Offset != "" {
		if err := add(s.Model.Offset, false); err != nil {
			return nil, err
		}
	}
	if s.Inference != nil && s.Inference.PairID != "" {
		if err := add(s.Inference.PairID, false); err != nil {
			return nil, err
		}
	}
	if s.Multivariate != nil && s.Multivariate.GroupFold != "" {
		if err := add(s.Multivariate.GroupFold, false); err != nil {
			return nil, err
		}
	}
	if s.Survival != nil {
		kmReusable := s.Survival.Task == "kaplan_meier"
		if s.Survival.Time != "" {
			if err := add(s.Survival.Time, kmReusable); err != nil {
				return nil, err
			}
		}
		if s.Survival.Event != "" {
			if err := add(s.Survival.Event, kmReusable); err != nil {
				return nil, err
			}
		}
	}
	if s.Mixed != nil && s.Mixed.Group != "" {
		if err := add(s.Mixed.Group, true); err != nil {
			return nil, err
		}
	}
	if s.Weight != "" {
		if err := add(s.Weight, false); err != nil {
			return nil, err
		}
	}
	for _, calc := range s.Calculations {
		if err := add(calc.Left, true); err != nil {
			return nil, err
		}
		if err := add(calc.Right, true); err != nil {
			return nil, err
		}
	}
	slices.Sort(fields)
	return fields, nil
}

func validateAnalysis(spec AnalysisSpec) (AnalysisSpec, Range, []int, error) {
	s, err := spec.normalized()
	if err != nil {
		return s, Range{}, nil, err
	}
	if s.Method == "pivot" {
		if err := validatePivot(s); err != nil {
			return s, Range{}, nil, err
		}
	}
	r, err := ParseRange(s.Range)
	if err != nil {
		return s, r, nil, err
	}
	if r.Rows() > MaxChartCells/r.Cols() {
		return s, r, nil, fmt.Errorf("analysis range exceeds %d cells", MaxChartCells)
	}
	s.Range = r.String()
	fields, err := analysisFields(s, r)
	return s, r, fields, err
}

func RunAnalysis(ctx context.Context, wb *Workbook, sheet *Sheet, spec AnalysisSpec) (AnalysisOutput, error) {
	var out AnalysisOutput
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if wb == nil || sheet == nil {
		return out, fmt.Errorf("analysis needs a worksheet")
	}
	owner, index := wb.Sheet(sheet.Name)
	if sheet != owner {
		return out, fmt.Errorf("worksheet does not belong to workbook")
	}
	s, r, fields, err := validateAnalysis(spec)
	if err != nil {
		return out, err
	}
	eval := NewEvaluator(wb)
	read := func(row, col int) (string, Value) {
		cell := Cell{row, col}
		raw := sheet.Cells[cell.String()]
		if IsFormula(raw) {
			return raw, eval.Value(index, cell)
		}
		return raw, ParseInput(raw)
	}
	first := r.Start.Row
	header := s.Headers == "first"
	if s.Headers == "auto" && r.Rows() > 1 {
		header = true
		for _, col := range fields {
			_, v := read(first, col)
			if v.Kind != KindText || strings.TrimSpace(v.Text) == "" {
				header = false
				break
			}
		}
	}
	if header {
		first++
	}
	n := r.End.Row - first + 1
	if n == 0 {
		return out, fmt.Errorf("no observations after header")
	}
	p := AnalysisProfile{Rows: n, Header: header, FirstRow: first + 1, Missing: map[string]int{}, Excluded: map[string]map[string]int{}}
	data := analysisData{rows: n, firstRow: first + 1, fields: map[string][]Value{}}
	h := sha256.New()
	chartHashText(h, sheet.Name)
	chartHashText(h, s.Range)
	chartHashText(h, s.Headers)
	for _, col := range fields {
		name := ColumnName(col)
		chartHashText(h, name)
		values := make([]Value, n)
		data.fields[name] = values
		isGroup := slices.Contains(s.Groups, name) || slices.Contains(s.Columns, name)
		isCategory := (s.Method == "crosstab" ||
			(s.Method == "hypothesis" && s.Inference != nil && (s.Inference.Test == "chi_square" || s.Inference.Test == "fisher_exact")) ||
			(s.Method == "multivariate" && s.Multivariate != nil && s.Multivariate.Task == "classify" && len(s.Values) > 0 && s.Values[0] == name)) && slices.Contains(s.Values, name)
		isPairID := (s.Method == "hypothesis" && s.Inference != nil && s.Inference.PairID == name) ||
			(s.Method == "multivariate" && s.Multivariate != nil && s.Multivariate.GroupFold == name)
		isFactor := false
		if s.Model != nil {
			_, isFactor = s.Model.Factors[name]
		}
		for row := r.Start.Row; row <= r.End.Row; row++ {
			if (row-r.Start.Row)%128 == 0 {
				if err = ctx.Err(); err != nil {
					return out, err
				}
			}
			raw, v := read(row, col)
			chartHashText(h, raw)
			chartHashText(h, analysisLabel(v))
			if row < first {
				continue
			}
			if (isGroup || isCategory || isFactor || isPairID) && len(v.Text) > 256 {
				return out, fmt.Errorf("%s: use a group label no longer than 256 bytes", Cell{row, col})
			}
			values[row-first] = v
			missing := v.Kind != KindNumber
			if isCategory || isPairID {
				missing = statsCategory(v) == nil
			}
			if isFactor {
				missing = !modelFactorValue(v)
			}
			if !isGroup && missing {
				p.Missing[name]++
				if p.Excluded[name] == nil {
					p.Excluded[name] = map[string]int{}
				}
				p.Excluded[name][chartValueType(raw, v)]++
			}
		}
	}
	p.Fingerprint = hex.EncodeToString(h.Sum(nil))
	var results []AnalysisRow
	if s.Method == "pivot" {
		results, err = runPivot(ctx, s, &data, &p)
	} else if s.Method == "hypothesis" {
		results, out.Warnings, err = analyzeInference(ctx, s, &data)
	} else if s.Method == "forecast" {
		results, out.Warnings, err = analyzeForecast(ctx, s, &data)
	} else if s.Method == "model" {
		results, out.Warnings, err = analyzeModel(ctx, s, &data)
	} else if s.Method == "multivariate" {
		results, out.Warnings, err = analyzeMultivariate(ctx, s, &data)
	} else if s.Method == "survival" {
		results, out.Warnings, err = analyzeSurvival(ctx, s, &data)
	} else if s.Method == "mixed" {
		results, out.Warnings, err = analyzeMixed(ctx, s, &data)
	} else if s.Method == "regression" {
		results, err = analyzeRegression(ctx, s, &data)
	} else {
		results, err = analyzeStats(ctx, s, &data)
	}
	if err != nil {
		return out, err
	}
	if err = ctx.Err(); err != nil {
		return out, err
	}
	if len(results) > 1024 {
		return out, fmt.Errorf("reduce group cardinality to keep at most 1024 results")
	}
	s.SourceHash = p.Fingerprint
	return AnalysisOutput{data: &data, Spec: s, Profile: p, Results: results, Warnings: out.Warnings}, nil
}
