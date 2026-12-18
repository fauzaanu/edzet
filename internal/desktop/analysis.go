package desktop

import (
	"context"

	"edzet/internal/app"
)

func (s *SpreadsheetService) RunAnalysis(ctx context.Context, request app.RunAnalysisRequest) (app.AnalysisResult, error) {
	if err := s.check(ctx); err != nil {
		return app.AnalysisResult{}, err
	}
	return s.workspace.RunAnalysis(ctx, request)
}

func (s *SpreadsheetService) GetAnalysis(ctx context.Context, request app.GetAnalysisRequest) (app.AnalysisResult, error) {
	if err := s.check(ctx); err != nil {
		return app.AnalysisResult{}, err
	}
	return s.workspace.GetAnalysis(ctx, request)
}

func (s *SpreadsheetService) ReadAnalysisVisual(ctx context.Context, in app.AnalysisVisualRequest) (app.AnalysisResult, error) {
	if err := s.check(ctx); err != nil {
		return app.AnalysisResult{}, err
	}
	return s.workspace.ReadAnalysisVisual(ctx, in)
}
