package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"

	"edzet/internal/spreadsheets"
)

type AnalysisPageRequest struct {
	Offset       int  `json:"offset,omitempty"`
	Limit        int  `json:"limit,omitempty"`
	ResultIndex  *int `json:"resultIndex,omitempty" jsonschema:"Zero-based absolute result index for drill-through to source row numbers"`
	SourceOffset int  `json:"sourceOffset,omitempty"`
}

type RunAnalysisRequest struct {
	visual *AnalysisVisualRequest
	ChartTarget
	AnalysisPageRequest
	Version int                       `json:"version"`
	Spec    spreadsheets.AnalysisSpec `json:"spec"`
}

type GetAnalysisRequest struct {
	ChartTarget
	AnalysisPageRequest
	AnalysisID string `json:"analysisId"`
	Version    int    `json:"version,omitempty"`
}

type AnalysisResult struct {
	Visual        *spreadsheets.AnalysisVisual        `json:"visual,omitempty"`
	Warnings      []string                            `json:"warnings,omitempty"`
	Diagnostics   []spreadsheets.RegressionDiagnostic `json:"diagnostics,omitempty"`
	ID            string                              `json:"id"`
	Sheet         string                              `json:"sheet"`
	Version       int                                 `json:"version"`
	Spec          spreadsheets.AnalysisSpec           `json:"spec"`
	Profile       spreadsheets.AnalysisProfile        `json:"profile"`
	Results       []spreadsheets.AnalysisRow          `json:"results"`
	Total         int                                 `json:"total"`
	Offset        int                                 `json:"offset"`
	PreviewHash   string                              `json:"previewHash"`
	SourceRows    []int                               `json:"sourceRows,omitempty"`
	SourceCount   int                                 `json:"sourceCount,omitempty"`
	SourceChanged bool                                `json:"sourceChanged,omitempty"`
}

func (w *Workspace) RunAnalysis(ctx context.Context, in RunAnalysisRequest) (AnalysisResult, error) {
	doc, wb, sheet, err := w.chartSource(ctx, in.ChartTarget)
	if err != nil {
		return AnalysisResult{}, err
	}
	if in.Version != doc.Version {
		return AnalysisResult{}, chartConflict()
	}
	return analysisPage(ctx, wb, sheet, in)
}

func (w *Workspace) GetAnalysis(ctx context.Context, in GetAnalysisRequest) (AnalysisResult, error) {
	doc, wb, sheet, err := w.chartSource(ctx, in.ChartTarget)
	if err != nil {
		return AnalysisResult{}, err
	}
	if in.Version != 0 && in.Version != doc.Version {
		return AnalysisResult{}, chartConflict()
	}
	i := analysisIndex(sheet, in.AnalysisID)
	if i < 0 {
		return AnalysisResult{}, invalid("unknown analysis ID")
	}
	return analysisPage(ctx, wb, sheet, RunAnalysisRequest{ChartTarget: in.ChartTarget, AnalysisPageRequest: in.AnalysisPageRequest, Version: doc.Version, Spec: sheet.Analyses[i]})
}

func analysisIndex(sheet *spreadsheets.Sheet, id string) int {
	return slices.IndexFunc(sheet.Analyses, func(s spreadsheets.AnalysisSpec) bool { return s.ID == id })
}

func analysisPage(ctx context.Context, wb *spreadsheets.Workbook, sheet *spreadsheets.Sheet, in RunAnalysisRequest) (AnalysisResult, error) {
	var empty AnalysisResult
	if in.Offset < 0 || in.Limit < 0 || in.Limit > 64 || in.SourceOffset < 0 || in.SourceOffset != 0 && in.ResultIndex == nil {
		return empty, invalid("use nonnegative offsets and at most 64 results per page")
	}
	if in.Limit == 0 {
		in.Limit = 50
	}
	computed, err := spreadsheets.RunAnalysis(ctx, wb, sheet, in.Spec)
	if err != nil {
		if ctx.Err() != nil {
			return empty, ctx.Err()
		}
		return empty, invalid("%s", err)
	}
	n := len(computed.Results)
	if in.Offset > n {
		return empty, invalid("result offset is outside this analysis")
	}
	computed.Spec.SourceVersion = in.Version
	out := AnalysisResult{Warnings: computed.Warnings, ID: in.ID, Sheet: sheet.Name, Version: in.Version, Spec: computed.Spec, Profile: computed.Profile, Offset: in.Offset, Total: n, SourceChanged: in.Spec.SourceHash != "" && in.Spec.SourceHash != computed.Profile.Fingerprint}
	// Hash the normalized recipe and evaluated input, independent of paging.
	raw, err := json.Marshal(struct {
		ID, Sheet string
		Spec      spreadsheets.AnalysisSpec
	}{in.ID, sheet.Name, computed.Spec})
	if err != nil {
		return empty, err
	}
	out.PreviewHash = fmt.Sprintf("%x", sha256.Sum256(raw))
	out.Results = computed.Results[in.Offset:min(in.Offset+in.Limit, n)]
	if req := in.visual; req != nil {
		if req.PreviewHash != out.PreviewHash {
			return empty, chartConflict()
		}
		out.Visual, err = computed.VisualPage(ctx, req.Index, req.Offset)
		if err != nil {
			if ctx.Err() != nil {
				return empty, ctx.Err()
			}
			return empty, invalid("%s", err)
		}
	}
	if in.ResultIndex != nil {
		index := *in.ResultIndex
		if index < 0 || index >= n {
			return empty, invalid("resultIndex is outside this analysis")
		}
		out.Diagnostics, err = computed.Results[index].RegressionPage(in.SourceOffset)
		if err != nil {
			return empty, invalid("%s", err)
		}
		out.SourceRows, out.SourceCount, err = computed.Results[index].Drill(in.SourceOffset)
		if err != nil {
			return empty, invalid("%s", err)
		}
	}
	if raw, err := json.Marshal(out); err != nil || len(raw) > maxChartResponse {
		return empty, invalid("analysis page too large, reduce the limit or shorten group labels")
	}
	return out, nil
}

// AnalysisVisualRequest is desktop-only. A visual is pinned to the exact
// preview, including the document version, field roles and evaluated inputs.
type AnalysisVisualRequest struct {
	ChartTarget
	Version     int                       `json:"version"`
	Spec        spreadsheets.AnalysisSpec `json:"spec"`
	PreviewHash string                    `json:"previewHash"`
	Index       int                       `json:"index"`
	Offset      int                       `json:"offset"`
}

func (w *Workspace) ReadAnalysisVisual(ctx context.Context, in AnalysisVisualRequest) (AnalysisResult, error) {
	if in.Spec.Method != "summary" && in.Spec.Method != "correlation" {
		return AnalysisResult{}, invalid("visuals require a summary or correlation")
	}
	return w.RunAnalysis(ctx, RunAnalysisRequest{ChartTarget: in.ChartTarget, Version: in.Version, Spec: in.Spec, AnalysisPageRequest: AnalysisPageRequest{Limit: 1}, visual: &in})
}
