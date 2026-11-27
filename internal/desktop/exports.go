package desktop

import (
	"context"

	"fusedocs/internal/app"
	"fusedocs/internal/model"
)

type ExportService struct {
	exports *app.Exports
	choose  app.SaveDialog
}

func NewExportService(exports *app.Exports, choose app.SaveDialog) *ExportService {
	return &ExportService{exports: exports, choose: choose}
}

func (s *ExportService) ExportDocument(ctx context.Context, request model.ExportRequest) (model.ExportResult, error) {
	return s.exports.ExportWithDialog(ctx, request, s.choose)
}

func (s *ExportService) PreviewHTML(ctx context.Context, documentID string, overrideCSS *string) (string, error) {
	return s.exports.PreviewHTML(ctx, documentID, overrideCSS)
}

func (s *ExportService) PrintDocument(ctx context.Context, documentID string) (bool, error) {
	return s.exports.PrintDocument(ctx, documentID)
}
