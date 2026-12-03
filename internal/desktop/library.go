package desktop

import (
	"context"
	"fusedocs/internal/app"
	"fusedocs/internal/model"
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

func (s *LibraryService) ListStyles(ctx context.Context, projectID *string) ([]model.StyleProfile, error) {
	return s.workspace.ListStyles(ctx, projectID)
}

func (s *LibraryService) GetStyle(ctx context.Context, id string) (model.StyleProfile, error) {
	return s.workspace.GetStyle(ctx, id)
}

func (s *LibraryService) CreateStyle(ctx context.Context, item model.StyleProfile) (model.StyleProfile, error) {
	return s.workspace.CreateStyle(ctx, item)
}

func (s *LibraryService) UpdateStyle(ctx context.Context, item model.StyleProfile, version int) (model.StyleProfile, error) {
	return s.workspace.UpdateStyle(ctx, item, version)
}

func (s *LibraryService) DeleteStyle(ctx context.Context, id string, version int) error {
	return s.workspace.DeleteStyle(ctx, id, version)
}

func (s *LibraryService) ApplyTemplate(ctx context.Context, request model.TemplateApplication) (model.Document, error) {
	return s.workspace.ApplyTemplate(ctx, request)
}
