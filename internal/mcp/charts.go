package mcp

import (
	"context"

	"edzet/internal/app"
	"edzet/internal/model"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerChartTools(cat *toolCatalog, w *app.Workspace, e *app.Exports) {
	tool(cat, "spreadsheets", "list_charts", "List saved analysis IDs and editable charts in sheet order with their IDs, bindings and spreadsheet version. Omit sheet for the active sheet, or set allSheets to list chart summaries across all sheets (for inspecting or linking onto a Canvas board).", func(ctx context.Context, _ *sdk.CallToolRequest, in app.ChartListRequest) (app.ChartList, error) {
		return w.ListCharts(ctx, in)
	})
	tool(cat, "spreadsheets", "get_chart", "Read one chart's current specification, position and spreadsheet version, including broken bindings.", func(ctx context.Context, _ *sdk.CallToolRequest, in app.ChartRef) (app.ChartDetail, error) {
		return w.GetChart(ctx, in)
	})
	tool(cat, "spreadsheets", "profile_range", "Profile an A1 range before charting, including distribution (histogram, pareto, box), graph (network, sankey, alluvial, chord), hierarchy (treemap, sunburst), or offline map (geomap, markermap, arcmap) summaries. Returns types, counts, inferred headers, gaps and diagnostic cell references without raw rows.", func(ctx context.Context, _ *sdk.CallToolRequest, in app.ChartProfileRequest) (app.ChartProfile, error) {
		return w.ProfileRange(ctx, in)
	})
	tool(cat, "spreadsheets", "run_analysis", "Preview a schema 1 summary, correlation, crosstab, regression (predictor then outcome), model (outcome then predictors, explicit linear, binomial or poisson family), forecast (time then outcome, explicit forecast settings), hypothesis (welch_t, student_t, paired_t, mann_whitney, wilcoxon_signed, anova, chi_square, fisher_exact with explicit inference settings), multivariate (pca, kmeans, hclust, classify with explicit multivariate settings and optional groupFold), survival (kaplan_meier or cox with explicit time, event, timeOrigin and ties), mixed (random-intercept REML/ML linear mixed model with clustering group in groups[0] and outcome then predictors in values), or pivot using a stable spec.id, A1 range and uppercase values column letters. Optional groups and pivot columns use separate fields. Use offset and limit (max 64) for estimates and resultIndex with sourceOffset for source row numbers. Save the returned spec and previewHash in preview_chart analyses.", func(ctx context.Context, _ *sdk.CallToolRequest, in app.RunAnalysisRequest) (app.AnalysisResult, error) {
		return w.RunAnalysis(ctx, in)
	})
	tool(cat, "spreadsheets", "get_analysis", "Recompute a saved recipe by analysisId from list_charts. Returns sourceChanged and paged results. Supply version for consistent paging.", func(ctx context.Context, _ *sdk.CallToolRequest, in app.GetAnalysisRequest) (app.AnalysisResult, error) {
		return w.GetAnalysis(ctx, in)
	})
	tool(cat, "spreadsheets", "preview_chart", "Validate chart changes and saved analyses without writing. Use analyses with op create or replace, analysisId, spec and previewHash from run_analysis. Delete takes only op and analysisId. Chart creation requires type and range (graph bindings for network, sankey, alluvial or chord; hierarchy bindings for treemap or sunburst; map options and role bindings for geomap, markermap or arcmap). Pie uses the first value series. Returns normalized changes, profiles, diagnostics and the previewHash required to apply.", func(ctx context.Context, _ *sdk.CallToolRequest, in app.ChartPreviewRequest) (app.ChartPlan, error) {
		return w.PreviewChart(ctx, in)
	})
	tool(cat, "spreadsheets", "apply_chart_changes", "Apply the exact preview_chart request with its previewHash and a fresh idempotencyKey. One atomic edit with a restore revision. On conflict re-read and preview again.", func(ctx context.Context, _ *sdk.CallToolRequest, in app.ChartApplyRequest) (app.ChartApplied, error) {
		return w.ApplyChartChanges(ctx, in)
	})
	tool(cat, "spreadsheets", "export_chart", "Export a saved chart with its displayed labels and summary. SVG is self-contained. PNG and PDF require local Chromium. Returns inline text or base64 unless destination is supplied.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		app.ChartExportRequest
		Destination string `json:"destination,omitempty" jsonschema:"New relative filename matching the requested format in the workspace exports folder"`
	}) (model.ExportResult, error) {
		return e.ExportChart(ctx, in.ChartExportRequest, in.Destination)
	})
	registerDashboardTools(cat, w, e)
}
