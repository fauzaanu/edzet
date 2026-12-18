package spreadsheets

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"unicode/utf8"

	"edzet/internal/spreadsheets/regressionfit"
)

type ModelOptions struct {
	Family       string             `json:"family" yaml:"family"`
	Factors      map[string]string  `json:"factors,omitempty" yaml:"factors,omitempty"`
	Interactions []ModelInteraction `json:"interactions,omitempty" yaml:"interactions,omitempty"`
	Offset       string             `json:"offset,omitempty" yaml:"offset,omitempty"`
}

type ModelInteraction struct {
	Left  string `json:"left" yaml:"left"`
	Right string `json:"right" yaml:"right"`
}

func validateModel(s AnalysisSpec) error {
	m := s.Model
	if m == nil || len(s.Values) < 2 || len(s.Values) > 16 || len(s.Groups) != 0 || s.Weight != "" {
		return errors.New("model requires options, an outcome and 1–15 predictors without groups or weights")
	}
	switch regressionfit.Family(m.Family) {
	case regressionfit.Linear, regressionfit.Binomial, regressionfit.Poisson:
	default:
		return errors.New("choose linear, binomial or poisson")
	}
	if m.Offset != "" && slices.Contains(s.Values, m.Offset) {
		return errors.New("use a distinct offset column")
	}
	predictors := s.Values[1:]
	if len(m.Factors) > len(predictors) || len(m.Interactions)+len(s.Values) > 64 {
		return errors.New("reduce model to declared predictors and at most 64 terms")
	}
	for name, ref := range m.Factors {
		if !slices.Contains(predictors, name) || len(ref) > 128 || !utf8.ValidString(ref) || strings.TrimSpace(ref) == "" {
			return errors.New("each factor must name a predictor and a reference label of 1–128 bytes")
		}
	}
	seen := map[[2]string]bool{}
	for _, pair := range m.Interactions {
		a, b := pair.Left, pair.Right
		key := [2]string{min(a, b), max(a, b)}
		if a == b || seen[key] || !slices.Contains(predictors, a) || !slices.Contains(predictors, b) {
			return errors.New("use unique interaction pairs of distinct predictors")
		}
		seen[key] = true
	}
	return nil
}

func modelFactorValue(v Value) bool {
	return v.Kind == KindBool || statsNumber(v) || (v.Kind == KindText && strings.TrimSpace(v.Text) != "")
}

// Levels follow complete rows in source order after the requested reference.
// Detect display collisions so a text label or rounded number cannot silently
// absorb another level.
func modelFactor(ctx context.Context, d *analysisData, rows []int, name, ref string) (regressionfit.Field, error) {
	f := regressionfit.Field{Name: name, Labels: make([]string, len(rows)), Levels: []string{ref}}
	seen := map[string]Value{}
	for i, row := range rows {
		if i%256 == 0 && ctx.Err() != nil {
			return f, ctx.Err()
		}
		v := d.fields[name][row-d.firstRow]
		label := v.String()
		if len(label) > 128 || !utf8.ValidString(label) {
			return f, fmt.Errorf("%s%d: use factor labels of 1–128 bytes", name, row)
		}
		if prev, ok := seen[label]; ok {
			if prev != v {
				return f, fmt.Errorf("%s%d: ambiguous factor label, use distinct labels", name, row)
			}
		} else {
			seen[label] = v
			if label != ref {
				if len(f.Levels) >= 64 {
					return f, fmt.Errorf("reduce factor %s to at most 64 levels", name)
				}
				f.Levels = append(f.Levels, label)
			}
		}
		f.Labels[i] = label
	}
	if _, ok := seen[ref]; !ok || len(f.Levels) < 2 {
		return f, fmt.Errorf("factor %s needs the reference and another level among complete rows", name)
	}
	return f, nil
}

func projectModel(ctx context.Context, s AnalysisSpec, d *analysisData) (regressionfit.Data, int, error) {
	var input regressionfit.Data
	m := s.Model
	cols := s.Values
	if m.Offset != "" {
		cols = slices.Concat(cols, []string{m.Offset})
	}
	if d.rows < 0 || d.rows > MaxChartCells/len(cols) {
		return input, 0, errors.New("model exceeds worksheet analysis limit")
	}
	for _, col := range cols {
		if len(d.fields[col]) != d.rows {
			return input, 0, fmt.Errorf("model field %s does not span the source", col)
		}
	}
	input.Rows = make([]int, 0, d.rows)
Rows:
	for i := range d.rows {
		if i%256 == 0 && ctx.Err() != nil {
			return input, 0, ctx.Err()
		}
		for _, col := range cols {
			v := d.fields[col][i]
			if !statsNumber(v) && (m.Factors[col] == "" || !modelFactorValue(v)) {
				continue Rows
			}
		}
		input.Rows = append(input.Rows, d.firstRow+i)
	}
	width := map[string]int{}
	p := 1
	for _, col := range cols {
		if err := ctx.Err(); err != nil {
			return input, 0, err
		}
		if ref := m.Factors[col]; ref != "" {
			f, err := modelFactor(ctx, d, input.Rows, col, ref)
			if err != nil {
				return input, 0, err
			}
			input.Fields = append(input.Fields, f)
			width[col] = len(f.Levels) - 1
		} else {
			values := make([]float64, len(input.Rows))
			for j, row := range input.Rows {
				values[j] = d.fields[col][row-d.firstRow].Num
			}
			switch col {
			case s.Values[0]:
				input.Y = values
			case m.Offset:
				input.Offset = values
			default:
				input.Fields = append(input.Fields, regressionfit.Field{Name: col, Values: values})
				width[col] = 1
			}
		}
		p += width[col]
	}
	for _, pair := range m.Interactions {
		input.Interactions = append(input.Interactions, regressionfit.Interaction(pair))
		p += width[pair.Left] * width[pair.Right]
	}
	return input, p, nil
}

// Bound simultaneous solver work across workbooks. The worksheet cell cap
// separately bounds projected inputs. Each fit shares one diagnostic series.
const modelWorkspaceLimit = 128 << 20

var modelWorkspace atomic.Int64

func analyzeModel(ctx context.Context, s AnalysisSpec, d *analysisData) ([]AnalysisRow, []string, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if err := validateModel(s); err != nil {
		return nil, nil, err
	}
	input, p, err := projectModel(ctx, s, d)
	if err != nil {
		return nil, nil, err
	}
	if p*4+6 > statsMaxRows {
		return nil, nil, errors.New("reduce expanded model terms to fit analysis output")
	}
	n := len(input.Rows)
	bytes, err := regressionfit.Workspace(n, p)
	if err != nil {
		return nil, nil, err
	}
	// Include the adapter's pointers and status per included observation.
	bytes += 128 * int64(n)
	reserved := modelWorkspace.Add(bytes)
	defer modelWorkspace.Add(-bytes)
	if reserved > modelWorkspaceLimit {
		return nil, nil, errors.New("model workspace busy, retry after another analysis finishes")
	}
	fit, err := regressionfit.Fit(ctx, input, regressionfit.Options{Family: regressionfit.Family(s.Model.Family)})
	if errors.Is(err, regressionfit.ErrSeparation) {
		return nil, nil, fmt.Errorf("heuristic separation check: %w", err)
	}
	if err != nil {
		return nil, nil, err
	}
	diagnostics := make([]RegressionDiagnostic, n)
	for i := range fit.Diagnostics {
		if i%256 == 0 && ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		z := &fit.Diagnostics[i]
		r := RegressionDiagnostic{Row: z.Row, Fitted: &z.Fitted, Residual: &z.Residual, Leverage: &z.Leverage, MeanLower95: &z.Mean95.Lower, MeanUpper95: &z.Mean95.Upper, Status: "ok"}
		if v := z.Prediction95; v != nil {
			r.PredictionLower95, r.PredictionUpper95 = &v.Lower, &v.Upper
		}
		if v := z.Influence; v != nil {
			r.Standardized, r.CookDistance = &v.Standardized, &v.Cook
			r.ScaleLocation, r.QQNormal = &v.ScaleLocation, &v.QQNormal
		} else if 1-z.Leverage <= 1e-12 {
			r.Status = "leverageOne"
		} else {
			r.Status = "perfectFit"
		}
		diagnostics[i] = r
	}
	out := make([]AnalysisRow, 0, p*4+6)
	b := statsBlock{AnalysisRow{Other: s.Values[0], Count: n, Missing: d.rows - n, sourceRows: input.Rows, diagnostics: diagnostics}, &out}
	for _, c := range fit.Coefficients {
		b.base.Field = c.Term
		b.emit("coefficient", c.Estimate, "ok")
		b.emit("coefficientSE", c.SE, "ok")
		b.emit("coefficientLower95", c.Confidence95.Lower, "ok")
		b.emit("coefficientUpper95", c.Confidence95.Upper, "ok")
	}
	b.base.Field, b.base.Other = s.Values[0], ""
	b.emit("rank", float64(fit.Rank), "ok")
	b.emit("residualDF", float64(fit.ResidualDF), "ok")
	b.emit("deviance", fit.Deviance, "ok")
	b.emit("pearson", fit.Pearson, "ok")
	b.emit("dispersion", fit.Dispersion, "ok")
	if fit.Family == regressionfit.Linear {
		if fit.RSquared == nil {
			b.emit("rSquared", 0, "constantOutcome")
		} else {
			b.emit("rSquared", *fit.RSquared, "ok")
		}
	} else {
		b.emit("iterations", float64(fit.Iterations), "ok")
		if fit.Family == regressionfit.Binomial {
			fit.Warnings = append(fit.Warnings, "Separation detection is heuristic. Use individual 0/1 outcomes only.")
		}
	}
	return out, fit.Warnings, nil
}
