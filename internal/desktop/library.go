package desktop

import (
	"context"
	"edzet/internal/app"
	"edzet/internal/model"
)

type LibraryService struct{ workspace *app.Workspace }

func NewLibraryService(workspace *app.Workspace) *LibraryService {
	return &LibraryService{workspace: workspace}
}

func (s *LibraryService) ListTemplates(ctx context.Context, projectID *string) ([]model.Template, error) {
	return s.workspace.ListTemplates(ctx, projectID)
}

func (s *LibraryService) GetTemplate(ctx context.Context, id string) (model.Template, error) {
	return s.workspace.GetTemplate(ctx, id)
}

func (s *LibraryService) CreateTemplate(ctx context.Context, item model.Template) (model.Template, error) {
	return s.workspace.CreateTemplate(ctx, item)
}

func (s *LibraryService) UpdateTemplate(ctx context.Context, item model.Template, version int) (model.Template, error) {
	return s.workspace.UpdateTemplate(ctx, item, version)
}

func (s *LibraryService) DeleteTemplate(ctx context.Context, id string, version int) error {
	return s.workspace.DeleteTemplate(ctx, id, version)
}

func (s *LibraryService) ApplyTemplate(ctx context.Context, request model.TemplateApplication) (model.Document, error) {
	return s.workspace.ApplyTemplate(ctx, request)
}
