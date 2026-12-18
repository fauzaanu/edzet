package desktop

import (
	"context"

	"edzet/internal/app"
	"edzet/internal/spreadsheets"
)

// DesktopStoryExport carries the exported static SVG or HTML story file
// together with its explicit data audit report.
type DesktopStoryExport struct {
	File      SpreadsheetExport            `json:"file"`
	DataAudit spreadsheets.ExportDataAudit `json:"dataAudit"`
}

func (s *SpreadsheetService) ListDashboards(ctx context.Context, request app.DashboardListRequest) (app.DashboardList, error) {
	if err := s.check(ctx); err != nil {
		return app.DashboardList{}, err
	}
	return s.workspace.ListDashboards(ctx, request)
}

func (s *SpreadsheetService) EvaluateDashboard(ctx context.Context, request app.DashboardEvalRequest) (app.DashboardEvalResponse, error) {
	if err := s.check(ctx); err != nil {
		return app.DashboardEvalResponse{}, err
	}
	return s.workspace.EvaluateDashboard(ctx, request)
}

func (s *SpreadsheetService) PreviewDashboard(ctx context.Context, request app.DashboardPreviewRequest) (app.DashboardPlan, error) {
	if err := s.check(ctx); err != nil {
		return app.DashboardPlan{}, err
	}
	return s.workspace.PreviewDashboard(ctx, request)
}

func (s *SpreadsheetService) ApplyDashboardChanges(ctx context.Context, request app.DashboardApplyRequest) (app.DashboardApplied, error) {
	if err := s.check(ctx); err != nil {
		return app.DashboardApplied{}, err
	}
	return s.workspace.ApplyDashboardChanges(ctx, request)
}

func (s *SpreadsheetService) ExportStory(ctx context.Context, request app.StoryExportRequest) (DesktopStoryExport, error) {
	if err := s.check(ctx); err != nil {
		return DesktopStoryExport{}, err
	}
	file, audit, err := s.workspace.RenderStoryFile(ctx, request)
	if err != nil {
		return DesktopStoryExport{}, err
	}
	exported, err := spreadsheetExport(file)
	if err != nil {
		return DesktopStoryExport{}, err
	}
	return DesktopStoryExport{File: exported, DataAudit: audit}, nil
}
