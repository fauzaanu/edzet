package app

import (
	"context"
	"slices"

	"edzet/internal/spreadsheets"
)

type AnalysisChange struct {
	Op          string                     `json:"op" jsonschema:"create, replace or delete a saved recipe"`
	AnalysisID  string                     `json:"analysisId"`
	Spec        *spreadsheets.AnalysisSpec `json:"spec,omitempty" jsonschema:"The normalized recipe returned by run_analysis. Omit on delete."`
	PreviewHash string                     `json:"previewHash,omitempty" jsonschema:"The run_analysis result hash for this document revision. Omit on delete."`
}

type AnalysisDelta struct {
	Op          string                     `json:"op"`
	AnalysisID  string                     `json:"analysisId"`
	Before      *spreadsheets.AnalysisSpec `json:"before,omitempty"`
	After       *spreadsheets.AnalysisSpec `json:"after,omitempty"`
	ResultCount int                        `json:"resultCount"`
}

func planAnalysisChanges(ctx context.Context, wb *spreadsheets.Workbook, sheet *spreadsheets.Sheet, in ChartPreviewRequest, out *ChartPlan) error {
	seen := map[string]bool{}
	for _, change := range in.Analyses {
		id := change.AnalysisID
		if seen[id] || id == "" {
			return invalid("supply one operation per nonempty analysis ID")
		}
		seen[id] = true
		i := analysisIndex(sheet, id)
		delta := AnalysisDelta{AnalysisID: id, Op: change.Op}
		if i >= 0 {
			prev := sheet.Analyses[i]
			delta.Before = &prev
		}
		switch change.Op {
		case "create", "replace":
			if (i < 0) != (change.Op == "create") {
				return invalid("analysis ID conflicts with existing recipes, reread the sheet")
			}
			if change.Spec == nil || change.Spec.ID != id || len(change.PreviewHash) != 64 {
				return invalid("provide a matching analysis spec and its run_analysis previewHash")
			}
			req := RunAnalysisRequest{ChartTarget: in.ChartTarget, Version: in.Version, Spec: *change.Spec, AnalysisPageRequest: AnalysisPageRequest{Limit: 1}}
			result, err := analysisPage(ctx, wb, sheet, req)
			if err != nil {
				return err
			}
			if change.PreviewHash != result.PreviewHash {
				return chartConflict()
			}
			delta.After = &result.Spec
			delta.ResultCount = result.Total
			r, err := spreadsheets.ParseRange(result.Spec.Range)
			if err != nil {
				return err
			}
			out.EstimatedCells += r.Rows() * r.Cols()
			if i < 0 {
				sheet.Analyses = append(sheet.Analyses, result.Spec)
			} else {
				sheet.Analyses[i] = result.Spec
			}
		case "delete":
			if i < 0 || change.Spec != nil || change.PreviewHash != "" {
				return invalid("delete requires only an existing analysis ID")
			}
			sheet.Analyses = slices.Delete(sheet.Analyses, i, i+1)
		default:
			return invalid("unknown analysis operation %q", change.Op)
		}
		out.Analyses = append(out.Analyses, delta)
	}
	if len(sheet.Analyses) > 64 {
		return invalid("at most 64 saved analyses per sheet")
	}
	return nil
}
