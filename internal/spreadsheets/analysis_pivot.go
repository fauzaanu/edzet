package spreadsheets

import (
	"context"
	"fmt"

	"edzet/internal/spreadsheets/pivotengine"
)

const pivotOther = pivotengine.Other

func pivotRecipeSpec(s AnalysisSpec) pivotengine.Spec {
	r := pivotengine.Spec{Groups: s.Groups, Columns: s.Columns, Values: s.Values, Measures: s.Measures, DateBins: s.DateBins, ShowAs: s.ShowAs, Sort: s.Sort, Top: s.Top, Totals: s.Totals}
	for _, c := range s.Calculations {
		r.Calculations = append(r.Calculations, pivotengine.Calculation(c))
	}
	return r
}

func validatePivot(s AnalysisSpec) error {
	for _, c := range s.Calculations {
		for _, field := range []string{c.Left, c.Right} {
			if field == "" || ColumnName(ColumnIndex(field)) != field {
				return fmt.Errorf("pivot calculation %q needs source column letters", c.Name)
			}
		}
	}
	return pivotengine.Validate(pivotRecipeSpec(s))
}

// Columns are read-only views over the same evaluated snapshot used to
// fingerprint this revision. SourceRows shares immutable storage across metrics.
func runPivot(ctx context.Context, s AnalysisSpec, d *analysisData, p *AnalysisProfile) ([]AnalysisRow, error) {
	src := pivotengine.Source{FirstRow: d.firstRow, Rows: d.rows, Fields: make(map[string]pivotengine.Column, len(d.fields))}
	for name, values := range d.fields {
		src.Fields[name] = pivotengine.Column{Len: len(values), At: func(i int) pivotengine.Value {
			v := values[i]
			return pivotengine.Value{Kind: pivotengine.Kind(v.Kind), Num: v.Num, Text: v.Text, Bool: v.Bool}
		}}
	}
	result, err := pivotengine.Run(ctx, pivotRecipeSpec(s), src)
	if err != nil {
		return nil, err
	}
	if p.Missing == nil {
		p.Missing = map[string]int{}
	}
	if p.Excluded == nil {
		p.Excluded = map[string]map[string]int{}
	}
	for _, c := range s.Calculations {
		reasons := result.Excluded[c.Name]
		if len(reasons) == 0 {
			continue
		}
		p.Excluded[c.Name] = reasons
		for _, n := range reasons {
			p.Missing[c.Name] += n
		}
	}
	out := make([]AnalysisRow, len(result.Rows))
	for i, r := range result.Rows {
		out[i] = AnalysisRow{Group: r.Group, Column: r.Column, Field: r.Field, Metric: r.Metric, Estimate: r.Estimate, Raw: r.Raw, Denominator: r.Denominator, Status: r.Status, Count: r.Count, Missing: r.Missing, sourceRows: r.SourceRows()}
	}
	return out, nil
}
