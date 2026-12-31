package desktop

import (
	"context"
	"net/http"

	"edzet/internal/app"
	"edzet/internal/canvas"
	"edzet/internal/design"
	"edzet/internal/design/masking"
	"edzet/internal/model"
)

type DesignService struct {
	core
	workspace *app.Workspace
	exports   *app.Exports
	choose    app.SaveDialog
	saved     *ExportService
}

func NewDesignService(gate *CoreGate, w *app.Workspace, e *app.Exports, choose app.SaveDialog, saved ...*ExportService) *DesignService {
	var exp *ExportService
	if len(saved) > 0 {
		exp = saved[0]
	}
	return &DesignService{core{gate}, w, e, choose, exp}
}

func (s *DesignService) CreateDesign(ctx context.Context, project string, folder *string, title, preset string, width, height float64) (app.DesignDocument, error) {
	if err := s.check(ctx); err != nil {
		return app.DesignDocument{}, err
	}
	return s.workspace.CreateDesign(ctx, project, folder, title, design.NewScene(preset, width, height))
}

func (s *DesignService) GetDesign(ctx context.Context, id string) (app.DesignDocument, error) {
	if err := s.check(ctx); err != nil {
		return app.DesignDocument{}, err
	}
	return s.workspace.GetDesign(ctx, id)
}

func (s *DesignService) ListDesigns(ctx context.Context, project string) ([]app.DesignSummary, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.workspace.ListDesigns(ctx, project)
}

func (s *DesignService) ApplyDesignOps(ctx context.Context, id string, version int, ops []design.Op) (app.DesignDocument, error) {
	if err := s.check(ctx); err != nil {
		return app.DesignDocument{}, err
	}
	return s.workspace.ApplyDesignOps(ctx, id, version, ops)
}

func (s *DesignService) ResizeDesign(ctx context.Context, id string, version int, preset string, width, height float64) (app.DesignDocument, error) {
	if err := s.check(ctx); err != nil {
		return app.DesignDocument{}, err
	}
	return s.workspace.ResizeDesign(ctx, id, version, preset, width, height)
}

func (s *DesignService) SetDesignContextDocs(ctx context.Context, id string, version int, ids []string) (app.DesignDocument, error) {
	if err := s.check(ctx); err != nil {
		return app.DesignDocument{}, err
	}
	return s.workspace.SetDesignContextDocs(ctx, id, version, ids)
}

func (s *DesignService) LintDesign(ctx context.Context, id string) ([]design.Finding, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.workspace.LintDesign(ctx, id)
}

func (s *DesignService) ExportDesignFile(ctx context.Context, id, format, data string, width, height int, transparent bool) (model.ExportResult, error) {
	if err := s.check(ctx); err != nil {
		return model.ExportResult{}, err
	}
	d, err := s.workspace.GetDesign(ctx, id)
	if err != nil {
		return model.ExportResult{}, err
	}
	var raw []byte
	if format == "webp" && data == "" {
		raw, err = s.workspace.RenderDesignWebP(ctx, d, width/int(d.Scene.Artboard.Width), transparent)
	} else {
		raw, err = decodeCanvasImageBase64(data)
	}
	if err != nil {
		return model.ExportResult{}, err
	}
	if format == "pdf" {
		raw, err = canvas.BuildImagePDF(raw, width, height, "canvas")
		if err != nil {
			return model.ExportResult{}, err
		}
	} else if (format != "png" && format != "jpeg" && format != "webp") || http.DetectContentType(raw) != "image/"+format {
		return model.ExportResult{}, &model.Error{Code: model.ErrValidation, Message: "invalid design snapshot"}
	}
	result, err := s.exports.SaveCustomMax(ctx, canvas.SanitizeExportFilename(d.Title, "."+format), raw, canvas.MaxExportImageBytes+65536, s.choose)
	if s.saved != nil {
		return s.saved.remember(result, err)
	}
	return result, err
}

func (s *DesignService) TakeRenderRequest(ctx context.Context, callID string) (string, error) {
	if err := s.check(ctx); err != nil {
		return "", err
	}
	return s.workspace.DesignRenderer().Take(callID)
}

func (s *DesignService) ResolveRenderRequest(ctx context.Context, callID, resultBase64, mimeType, failure string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	return s.workspace.DesignRenderer().Resolve(callID, resultBase64, mimeType, failure)
}

func (s *DesignService) DetectMaskTargets(ctx context.Context, id string, layerID string) (app.MaskTargets, error) {
	if err := s.check(ctx); err != nil {
		return app.MaskTargets{}, err
	}
	return s.workspace.DetectMaskTargets(ctx, id, layerID)
}

func (s *DesignService) MaskLayer(ctx context.Context, id string, version int, layerID string, req app.MaskRequest) (app.MaskResult, error) {
	if err := s.check(ctx); err != nil {
		return app.MaskResult{}, err
	}
	return s.workspace.MaskLayer(ctx, id, version, layerID, req)
}

func (s *DesignService) RefineMaskEdge(ctx context.Context, id string, version int, layerID string, expand int, feather int, contrast float64) (app.DesignDocument, error) {
	if err := s.check(ctx); err != nil {
		return app.DesignDocument{}, err
	}
	return s.workspace.RefineMaskEdge(ctx, id, version, layerID, expand, feather, contrast)
}

func (s *DesignService) RefineMaskBrush(ctx context.Context, id string, version int, layerID string, strokes []masking.BrushStroke) (app.DesignDocument, error) {
	if err := s.check(ctx); err != nil {
		return app.DesignDocument{}, err
	}
	return s.workspace.RefineMaskBrush(ctx, id, version, layerID, strokes)
}

func (s *DesignService) GenerateDesignImages(ctx context.Context, id, layerID string, version int, req app.DesignImageRequest) (app.DesignImagePreview, error) {
	if err := s.check(ctx); err != nil {
		return app.DesignImagePreview{}, err
	}
	return s.workspace.GenerateDesignImages(ctx, id, layerID, version, req)
}

func (s *DesignService) ApplyDesignImages(ctx context.Context, id, layerID string, version int, output app.DesignImageOutput) (app.DesignDocument, error) {
	if err := s.check(ctx); err != nil {
		return app.DesignDocument{}, err
	}
	return s.workspace.ApplyDesignImages(ctx, id, layerID, version, output)
}
