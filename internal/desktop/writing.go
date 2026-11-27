package desktop

import (
	"context"
	"fusedocs/internal/app"
	"fusedocs/internal/model"
)

type WritingService struct{ workspace *app.Workspace }

func NewWritingService(workspace *app.Workspace) *WritingService {
	return &WritingService{workspace: workspace}
}

func (s *WritingService) ListDocuments(ctx context.Context, projectID string, folderID *string) ([]model.Document, error) {
	return s.workspace.ListDocuments(ctx, projectID, folderID)
}

func (s *WritingService) GetDocument(ctx context.Context, id string) (model.Document, error) {
	return s.workspace.GetDocument(ctx, id)
}

func (s *WritingService) CreateDocument(ctx context.Context, item model.Document) (model.Document, error) {
	return s.workspace.CreateDocument(ctx, item)
}

func (s *WritingService) UpdateDocument(ctx context.Context, item model.Document, version int) (model.Document, error) {
	return s.workspace.UpdateDocument(ctx, item, version)
}

func (s *WritingService) DeleteDocument(ctx context.Context, id string, version int) (model.WorkspaceChangedEvent, error) {
	return s.workspace.DeleteDocument(ctx, id, version)
}

func (s *WritingService) MoveDocument(ctx context.Context, move model.DocumentMove) (model.Document, error) {
	return s.workspace.MoveDocument(ctx, move)
}

func (s *WritingService) ReorderDocuments(ctx context.Context, order model.SiblingOrder) ([]model.Document, error) {
	return s.workspace.ReorderDocuments(ctx, order)
}

func (s *WritingService) GetLetter(ctx context.Context, id string) (model.LetterMetadata, error) {
	return s.workspace.GetLetter(ctx, id)
}

func (s *WritingService) UpdateLetter(ctx context.Context, item model.LetterMetadata, version int) (model.Document, error) {
	return s.workspace.UpdateLetter(ctx, item, version)
}

func (s *WritingService) GetOutline(ctx context.Context, id string) (model.StoryOutline, error) {
	return s.workspace.GetOutline(ctx, id)
}

func (s *WritingService) UpdateOutline(ctx context.Context, item model.StoryOutline, version int) (model.Document, error) {
	return s.workspace.UpdateOutline(ctx, item, version)
}

func (s *WritingService) ListSections(ctx context.Context, documentID string) ([]model.Section, error) {
	return s.workspace.ListSections(ctx, documentID)
}

func (s *WritingService) GetSection(ctx context.Context, id string) (model.Section, error) {
	return s.workspace.GetSection(ctx, id)
}

func (s *WritingService) CreateSection(ctx context.Context, item model.Section, version int) (model.SectionCreated, error) {
	return s.workspace.CreateSection(ctx, item, version)
}

func (s *WritingService) UpdateSection(ctx context.Context, item model.Section, version int) (model.Document, error) {
	return s.workspace.UpdateSection(ctx, item, version)
}

func (s *WritingService) DeleteSection(ctx context.Context, target model.SectionTarget) (model.Document, error) {
	return s.workspace.DeleteSection(ctx, target)
}

func (s *WritingService) MoveSection(ctx context.Context, move model.SectionMove) (model.Document, error) {
	return s.workspace.MoveSection(ctx, move)
}

func (s *WritingService) ReorderSections(ctx context.Context, order model.SectionOrder) (model.Document, error) {
	return s.workspace.ReorderSections(ctx, order)
}

func (s *WritingService) ListRevisions(ctx context.Context, documentID string) ([]model.Revision, error) {
	return s.workspace.ListRevisions(ctx, documentID)
}

func (s *WritingService) GetRevision(ctx context.Context, id string) (model.Revision, error) {
	return s.workspace.GetRevision(ctx, id)
}

func (s *WritingService) CreateSnapshot(ctx context.Context, request model.SnapshotRequest) (model.Revision, error) {
	return s.workspace.CreateSnapshot(ctx, request)
}

func (s *WritingService) RestoreRevision(ctx context.Context, request model.RestoreRequest) (model.Document, error) {
	return s.workspace.RestoreRevision(ctx, request)
}
