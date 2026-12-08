package desktop

import (
	"context"
	"edzet/internal/app"
	"edzet/internal/model"
)

type WritingService struct{ workspace *app.Workspace }

func NewWritingService(workspace *app.Workspace) *WritingService {
	return &WritingService{workspace: workspace}
}

func (s *WritingService) ListDocuments(ctx context.Context, projectID string, folderID *string) ([]model.Document, error) {
	return s.workspace.ListDocuments(ctx, projectID, folderID)
}

// ListProjectDocuments lists the root documents and every folder's documents
// of a project in one call, in sidebar order.
func (s *WritingService) ListProjectDocuments(ctx context.Context, projectID string) ([]model.Document, error) {
	return s.workspace.ListProjectDocuments(ctx, projectID)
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

// SearchDocuments searches titles and bodies in the open vault, optionally in one folder.
func (s *WritingService) SearchDocuments(ctx context.Context, query string, folderID *string, limit int) ([]model.DocumentMatch, error) {
	return s.workspace.SearchDocuments(ctx, query, folderID, limit)
}

// DuplicateDocument copies a document into its folder as "<Title> (Copy)".
func (s *WritingService) DuplicateDocument(ctx context.Context, id string) (model.Document, error) {
	return s.workspace.DuplicateDocument(ctx, id)
}

func (s *WritingService) MoveDocument(ctx context.Context, move model.DocumentMove) (model.Document, error) {
	return s.workspace.MoveDocument(ctx, move)
}

func (s *WritingService) ReorderDocuments(ctx context.Context, order model.SiblingOrder) ([]model.Document, error) {
	return s.workspace.ReorderDocuments(ctx, order)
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

func (s *WritingService) GetDocumentMeta(ctx context.Context, docID, namespace string) (map[string]any, error) {
	return s.workspace.GetDocumentMeta(ctx, docID, namespace)
}

func (s *WritingService) SetDocumentMeta(ctx context.Context, docID, namespace string, data map[string]any) (map[string]any, error) {
	return s.workspace.SetDocumentMeta(ctx, docID, namespace, data)
}

func (s *WritingService) ImportPluginDocument(ctx context.Context, folderID, title, content, kind string, meta map[string]any) (model.Document, error) {
	return s.workspace.ImportPluginDocument(ctx, folderID, title, content, kind, meta)
}
