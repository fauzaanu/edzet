package desktop

import (
	"context"
	"strings"

	"edzet/internal/app"
	"edzet/internal/canvas"
	"edzet/internal/model"
)

// CanvasService is the desktop's Wails binding for Edzet Canvas boards.
// Every exported method enforces the CoreGate capability check.
type CanvasService struct {
	core
	workspace *app.Workspace
	exports   *app.Exports
	choose    app.SaveDialog
}

func NewCanvasService(gate *CoreGate, workspace *app.Workspace, exports *app.Exports, choose app.SaveDialog) *CanvasService {
	return &CanvasService{
		core:      core{gate},
		workspace: workspace,
		exports:   exports,
		choose:    choose,
	}
}

func (s *CanvasService) CreateCanvas(ctx context.Context, projectID string, folderID *string, title string) (app.CanvasDocument, error) {
	if err := s.check(ctx); err != nil {
		return app.CanvasDocument{}, err
	}
	return s.workspace.CreateCanvas(ctx, projectID, folderID, title)
}

func (s *CanvasService) GetCanvas(ctx context.Context, id string) (app.CanvasDocument, error) {
	if err := s.check(ctx); err != nil {
		return app.CanvasDocument{}, err
	}
	return s.workspace.GetCanvas(ctx, id)
}

func (s *CanvasService) SaveCanvas(ctx context.Context, id string, version int64, scene canvas.Scene) (app.CanvasSaved, error) {
	if err := s.check(ctx); err != nil {
		return app.CanvasSaved{}, err
	}
	return s.workspace.SaveCanvas(ctx, id, version, scene)
}

func (s *CanvasService) ApplyCanvasOps(ctx context.Context, id string, version int64, opID string, ops []canvas.Op) (app.CanvasOpResult, error) {
	if err := s.check(ctx); err != nil {
		return app.CanvasOpResult{}, err
	}
	return s.workspace.ApplyCanvasOps(ctx, id, version, opID, ops)
}

func (s *CanvasService) ResolveCardPreview(ctx context.Context, canvasID string, card canvas.Object) (app.CardPreview, error) {
	if err := s.check(ctx); err != nil {
		return app.CardPreview{}, err
	}
	return s.workspace.ResolveCardPreview(ctx, canvasID, card)
}

func (s *CanvasService) ListCardTargets(ctx context.Context, docID string) (app.CardTargetOptions, error) {
	if err := s.check(ctx); err != nil {
		return app.CardTargetOptions{}, err
	}
	return s.workspace.ListCardTargets(ctx, docID)
}

func (s *CanvasService) ImportJSONCanvas(ctx context.Context, projectID string, folderID *string, title string, rawJSON string) (app.JSONCanvasImportResult, error) {
	if err := s.check(ctx); err != nil {
		return app.JSONCanvasImportResult{}, err
	}
	return s.workspace.ImportJSONCanvas(ctx, projectID, folderID, title, rawJSON)
}

func (s *CanvasService) InspectJSONCanvasExport(ctx context.Context, id string) (canvas.JSONCanvasExportReport, error) {
	if err := s.check(ctx); err != nil {
		return canvas.JSONCanvasExportReport{}, err
	}
	return s.workspace.InspectJSONCanvasExport(ctx, id)
}

func (s *CanvasService) ExportJSONCanvas(ctx context.Context, id string, acceptLossy bool) (string, error) {
	if err := s.check(ctx); err != nil {
		return "", err
	}
	return s.workspace.ExportJSONCanvas(ctx, id, acceptLossy)
}

// ExportJSONCanvasFile exports a canvas board to JSON Canvas 1.0 and writes
// it to a user-selected path through the native save dialog.
func (s *CanvasService) ExportJSONCanvasFile(ctx context.Context, id string, acceptLossy bool) (model.ExportResult, error) {
	if err := s.check(ctx); err != nil {
		return model.ExportResult{}, err
	}
	doc, err := s.workspace.GetCanvas(ctx, id)
	if err != nil {
		return model.ExportResult{}, err
	}
	raw, err := s.workspace.ExportJSONCanvas(ctx, id, acceptLossy)
	if err != nil {
		return model.ExportResult{}, err
	}
	title := strings.TrimSpace(doc.Title)
	if title == "" {
		title = "canvas"
	}
	return s.exports.SaveCustom(title+".canvas", []byte(raw), s.choose)
}
