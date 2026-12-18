package desktop

import (
	"context"

	"edzet/internal/app"
	"edzet/internal/spreadsheets"
)

// Cancelling the Wails promise cancels the extraction through its context.
func (s *SpreadsheetService) OpenChartJob(ctx context.Context, request app.ChartJobRequest) (app.ChartJobInfo, error) {
	if err := s.check(ctx); err != nil {
		return app.ChartJobInfo{}, err
	}
	return s.chartJobs.Open(ctx, request)
}

func (s *SpreadsheetService) ReadChartPage(ctx context.Context, request app.ChartPageRequest) (spreadsheets.ChartPage, error) {
	if err := s.check(ctx); err != nil {
		return spreadsheets.ChartPage{}, err
	}
	return s.chartJobs.Page(ctx, request)
}

func (s *SpreadsheetService) ReadChartGraphPage(ctx context.Context, request app.ChartGraphPageRequest) (spreadsheets.GraphScenePage, error) {
	if err := s.check(ctx); err != nil {
		return spreadsheets.GraphScenePage{}, err
	}
	return s.chartJobs.GraphPage(ctx, request)
}

func (s *SpreadsheetService) ReadChartMapPage(ctx context.Context, request app.ChartMapPageRequest) (spreadsheets.MapScenePage, error) {
	if err := s.check(ctx); err != nil {
		return spreadsheets.MapScenePage{}, err
	}
	return s.chartJobs.MapPage(ctx, request)
}

func (s *SpreadsheetService) ReadChartHierarchyPage(ctx context.Context, request app.ChartHierarchyPageRequest) (spreadsheets.HierarchyScenePage, error) {
	if err := s.check(ctx); err != nil {
		return spreadsheets.HierarchyScenePage{}, err
	}
	return s.chartJobs.HierarchyPage(ctx, request)
}

func (s *SpreadsheetService) ReleaseChartJob(ctx context.Context, ref app.ChartJobRef) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	return s.chartJobs.Release(ref)
}
