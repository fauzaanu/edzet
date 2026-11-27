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

func (s *LibraryService) ListGlossary(ctx context.Context, projectID *string) ([]model.GlossaryEntry, error) {
	return s.workspace.ListGlossary(ctx, projectID)
}

func (s *LibraryService) GetGlossaryEntry(ctx context.Context, id string) (model.GlossaryEntry, error) {
	return s.workspace.GetGlossaryEntry(ctx, id)
}

func (s *LibraryService) CreateGlossaryEntry(ctx context.Context, item model.GlossaryEntry) (model.GlossaryEntry, error) {
	return s.workspace.CreateGlossaryEntry(ctx, item)
}

func (s *LibraryService) UpdateGlossaryEntry(ctx context.Context, item model.GlossaryEntry, version int) (model.GlossaryEntry, error) {
	return s.workspace.UpdateGlossaryEntry(ctx, item, version)
}

func (s *LibraryService) DeleteGlossaryEntry(ctx context.Context, id string, version int) error {
	return s.workspace.DeleteGlossaryEntry(ctx, id, version)
}

func (s *LibraryService) ListReferences(ctx context.Context, projectID *string) ([]model.ReferenceNote, error) {
	return s.workspace.ListReferences(ctx, projectID)
}

func (s *LibraryService) GetReference(ctx context.Context, id string) (model.ReferenceNote, error) {
	return s.workspace.GetReference(ctx, id)
}

func (s *LibraryService) CreateReference(ctx context.Context, item model.ReferenceNote) (model.ReferenceNote, error) {
	return s.workspace.CreateReference(ctx, item)
}

func (s *LibraryService) UpdateReference(ctx context.Context, item model.ReferenceNote, version int) (model.ReferenceNote, error) {
	return s.workspace.UpdateReference(ctx, item, version)
}

func (s *LibraryService) DeleteReference(ctx context.Context, id string, version int) error {
	return s.workspace.DeleteReference(ctx, id, version)
}

func (s *LibraryService) ApplyTemplate(ctx context.Context, request model.TemplateApplication) (model.Document, error) {
	return s.workspace.ApplyTemplate(ctx, request)
}

func (s *LibraryService) ListContentTypes(ctx context.Context, projectID *string) ([]model.ContentType, error) {
	return s.workspace.ListContentTypes(ctx, projectID)
}

func (s *LibraryService) GetContentType(ctx context.Context, id string) (model.ContentType, error) {
	return s.workspace.GetContentType(ctx, id)
}

func (s *LibraryService) CreateContentType(ctx context.Context, item model.ContentType) (model.ContentType, error) {
	return s.workspace.CreateContentType(ctx, item)
}

func (s *LibraryService) UpdateContentType(ctx context.Context, item model.ContentType, version int) (model.ContentType, error) {
	return s.workspace.UpdateContentType(ctx, item, version)
}

func (s *LibraryService) DeleteContentType(ctx context.Context, id string, version int) error {
	return s.workspace.DeleteContentType(ctx, id, version)
}
