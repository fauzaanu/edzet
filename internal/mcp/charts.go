package mcp

import (
	"context"

	"edzet/internal/app"
	"edzet/internal/model"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerChartTools(cat *toolCatalog, w *app.Workspace, e *app.Exports) {
	tool(cat, "spreadsheets", "list_charts", "List editable charts in sheet order with their IDs, bindings and spreadsheet version. Omit sheet for the active sheet.", func(ctx context.Context, _ *sdk.CallToolRequest, in app.ChartListRequest) (app.ChartList, error) {
		return w.ListCharts(ctx, in)
	})
	tool(cat, "spreadsheets", "get_chart", "Read one chart's current specification, position and spreadsheet version, including broken bindings.", func(ctx context.Context, _ *sdk.CallToolRequest, in app.ChartRef) (app.ChartDetail, error) {
		return w.GetChart(ctx, in)
	})
	tool(cat, "spreadsheets", "profile_range", "Profile an A1 range before charting. Returns types, counts, inferred headers, gaps and diagnostic cell references without raw rows.", func(ctx context.Context, _ *sdk.CallToolRequest, in app.ChartProfileRequest) (app.ChartProfile, error) {
		return w.ProfileRange(ctx, in)
	})
	tool(cat, "spreadsheets", "preview_chart", "Validate changes without writing. Create requires type and range. Pie uses the first value series. Returns normalized changes, profiles, diagnostics and the previewHash required to apply.", func(ctx context.Context, _ *sdk.CallToolRequest, in app.ChartPreviewRequest) (app.ChartPlan, error) {
		return w.PreviewChart(ctx, in)
	})
	tool(cat, "spreadsheets", "apply_chart_changes", "Apply the exact preview_chart request with its previewHash and a fresh idempotencyKey. One atomic edit with a restore revision. On conflict re-read and preview again.", func(ctx context.Context, _ *sdk.CallToolRequest, in app.ChartApplyRequest) (app.ChartApplied, error) {
		return w.ApplyChartChanges(ctx, in)
	})
	tool(cat, "spreadsheets", "export_chart", "Export one saved chart as self-contained SVG with its displayed labels, summary and warnings. Returns inline SVG unless destination is supplied.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		app.ChartRef
		Destination string `json:"destination,omitempty" jsonschema:"New relative .svg filename in the workspace exports folder"`
	}) (model.ExportResult, error) {
		return e.ExportChart(ctx, in.ChartRef, in.Destination)
	})
}
