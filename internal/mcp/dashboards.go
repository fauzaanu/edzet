package mcp

import (
	"context"

	"edzet/internal/app"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerDashboardTools(cat *toolCatalog, w *app.Workspace, e *app.Exports) {
	tool(cat, "spreadsheets", "list_dashboards", "List saved dashboards and stories on a sheet with the current spreadsheet version. Omit sheet for the active sheet.", func(ctx context.Context, _ *sdk.CallToolRequest, in app.DashboardListRequest) (app.DashboardList, error) {
		return w.ListDashboards(ctx, in)
	})
	tool(cat, "spreadsheets", "evaluate_dashboard", "Evaluate a saved dashboard with optional typed selection overrides (slicers, timelines, numeric ranges, measures, cross-filter brushes, table sort/paging) or reset=true without mutating cells or saved defaults.", func(ctx context.Context, _ *sdk.CallToolRequest, in app.DashboardEvalRequest) (app.DashboardEvalResponse, error) {
		return w.EvaluateDashboard(ctx, in)
	})
	tool(cat, "spreadsheets", "preview_dashboard", "Validate dashboard and story changes (create, replace, patch, delete) including cross-filter feedback-loop cycle checks without writing. Returns normalized deltas and the previewHash required to apply.", func(ctx context.Context, _ *sdk.CallToolRequest, in app.DashboardPreviewRequest) (app.DashboardPlan, error) {
		return w.PreviewDashboard(ctx, in)
	})
	tool(cat, "spreadsheets", "apply_dashboard_changes", "Apply the exact preview_dashboard request with its previewHash and a fresh idempotencyKey. One atomic edit with a restore revision. On conflict re-read and preview again.", func(ctx context.Context, _ *sdk.CallToolRequest, in app.DashboardApplyRequest) (app.DashboardApplied, error) {
		return w.ApplyDashboardChanges(ctx, in)
	})
	tool(cat, "spreadsheets", "export_story", "Export a saved story as a safe, self-contained offline static SVG sequence or HTML bundle with zero scripts, zero remote URLs, and an explicit dataAudit report confirming unselected and hidden columns were stripped.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		app.StoryExportRequest
		Destination string `json:"destination,omitempty" jsonschema:"New relative filename matching the requested format in the workspace exports folder"`
	}) (app.StoryExportResult, error) {
		return e.ExportStory(ctx, in.StoryExportRequest, in.Destination)
	})
}
