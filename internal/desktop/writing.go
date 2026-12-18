package desktop

import (
	"context"
	"edzet/internal/app"
	"edzet/internal/docmodel"
	"edzet/internal/model"
)

type WritingService struct {
	core
	workspace *app.Workspace
}

func NewWritingService(gate *CoreGate, workspace *app.Workspace) *WritingService {
	return &WritingService{core: core{gate}, workspace: workspace}
}

func (s *WritingService) ListDocuments(ctx context.Context, projectID string, folderID *string) ([]model.Document, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.workspace.ListDocuments(ctx, projectID, folderID)
}

// ListDocumentMeta lists visible documents in a folder without loading body,
// html_css, or layout payloads.
func (s *WritingService) ListDocumentMeta(ctx context.Context, projectID string, folderID *string) ([]model.Document, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.workspace.ListDocumentMeta(ctx, projectID, folderID)
}

// ListProjectDocuments lists the root documents and every folder's documents
// of a project in one call, in sidebar order.
func (s *WritingService) ListProjectDocuments(ctx context.Context, projectID string) ([]model.Document, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.workspace.ListProjectDocuments(ctx, projectID)
}

// ListProjectDocumentMeta lists every visible sidebar document of a project
// without loading body, html_css, or layout payloads.
func (s *WritingService) ListProjectDocumentMeta(ctx context.Context, projectID string) ([]model.Document, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.workspace.ListProjectDocumentMeta(ctx, projectID)
}

func (s *WritingService) GetDocument(ctx context.Context, id string) (model.Document, error) {
	if err := s.check(ctx); err != nil {
		return model.Document{}, err
	}
	return s.workspace.GetDocument(ctx, id)
}

func (s *WritingService) CreateDocument(ctx context.Context, item model.Document) (model.Document, error) {
	if err := s.check(ctx); err != nil {
		return model.Document{}, err
	}
	return s.workspace.CreateDocument(ctx, item)
}

func (s *WritingService) UpdateDocument(ctx context.Context, item model.Document, version int) (model.Document, error) {
	if err := s.check(ctx); err != nil {
		return model.Document{}, err
	}
	return s.workspace.UpdateDocument(ctx, item, version)
}

// UpdateDocumentLayout applies a JSON merge patch to a document's layout.
func (s *WritingService) UpdateDocumentLayout(ctx context.Context, id string, version int, patch map[string]any) (app.DocumentEdit, error) {
	if err := s.check(ctx); err != nil {
		return app.DocumentEdit{}, err
	}
	return s.workspace.UpdateDocumentLayout(ctx, id, version, patch)
}

// EditDocumentBlocks applies block operations addressed by block refs.
func (s *WritingService) EditDocumentBlocks(ctx context.Context, id string, version int, ops []docmodel.EditOp) (app.DocumentEdit, error) {
	if err := s.check(ctx); err != nil {
		return app.DocumentEdit{}, err
	}
	return s.workspace.EditDocumentBlocks(ctx, id, version, ops)
}

// GetDocumentBlocks lists a page of a document's blocks with their refs.
func (s *WritingService) GetDocumentBlocks(ctx context.Context, id string, from, limit int) (app.DocumentBlocks, error) {
	if err := s.check(ctx); err != nil {
		return app.DocumentBlocks{}, err
	}
	return s.workspace.GetDocumentBlocks(ctx, id, from, limit)
}

// GetDocumentReport reports a document's formatting problems and outline.
func (s *WritingService) GetDocumentReport(ctx context.Context, id string) (app.DocumentReport, error) {
	if err := s.check(ctx); err != nil {
		return app.DocumentReport{}, err
	}
	return s.workspace.GetDocumentReport(ctx, id)
}

func (s *WritingService) DeleteDocument(ctx context.Context, id string, version int) (model.WorkspaceChangedEvent, error) {
	if err := s.check(ctx); err != nil {
		return model.WorkspaceChangedEvent{}, err
	}
	return s.workspace.DeleteDocument(ctx, id, version)
}

// SearchDocuments searches titles and bodies in the open vault, optionally in one folder.
func (s *WritingService) SearchDocuments(ctx context.Context, query string, folderID *string, limit int) ([]model.DocumentMatch, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.workspace.SearchDocuments(ctx, query, folderID, limit)
}

// DuplicateDocument copies a document into its folder as "<Title> (Copy)".
func (s *WritingService) DuplicateDocument(ctx context.Context, id string) (model.Document, error) {
	if err := s.check(ctx); err != nil {
		return model.Document{}, err
	}
	return s.workspace.DuplicateDocument(ctx, id)
}

func (s *WritingService) MoveDocument(ctx context.Context, move model.DocumentMove) (model.Document, error) {
	if err := s.check(ctx); err != nil {
		return model.Document{}, err
	}
	return s.workspace.MoveDocument(ctx, move)
}

func (s *WritingService) ReorderDocuments(ctx context.Context, order model.SiblingOrder) ([]model.Document, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.workspace.ReorderDocuments(ctx, order)
}

// ListRevisions returns revision metadata as []model.Revision without loading
// snapshot_json from SQLite (use GetRevision or PreviewRevision for content).
func (s *WritingService) ListRevisions(ctx context.Context, documentID string) ([]model.Revision, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	summaries, err := s.workspace.ListRevisionSummaries(ctx, documentID)
	if err != nil {
		return nil, err
	}
	revisions := make([]model.Revision, len(summaries))
	for i, item := range summaries {
		revisions[i] = model.Revision{
			ID:          item.ID,
			DocumentID:  item.DocumentID,
			Version:     item.Version,
			Label:       item.Label,
			Source:      item.Source,
			Kind:        item.Kind,
			RunID:       item.RunID,
			ThreadID:    item.ThreadID,
			ParentRunID: item.ParentRunID,
			Harness:     item.Harness,
			Model:       item.Model,
			Summary:     item.Summary,
			Tools:       item.Tools,
			ContentHash: item.ContentHash,
			ByteSize:    item.ByteSize,
			CreatedAt:   item.CreatedAt,
		}
	}
	return revisions, nil
}

// ListRevisionSummaries returns lightweight revision metadata newest-first
// without loading snapshot payloads.
func (s *WritingService) ListRevisionSummaries(ctx context.Context, documentID string) ([]model.RevisionSummary, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.workspace.ListRevisionSummaries(ctx, documentID)
}

// ListRunRevisions returns revision checkpoints associated with any of runIDs
// (matching run_id or parent_run_id).
func (s *WritingService) ListRunRevisions(ctx context.Context, documentID string, runIDs []string) ([]model.RevisionSummary, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.workspace.ListRunRevisions(ctx, documentID, runIDs)
}

func (s *WritingService) GetRevision(ctx context.Context, id string) (model.Revision, error) {
	if err := s.check(ctx); err != nil {
		return model.Revision{}, err
	}
	return s.workspace.GetRevision(ctx, id)
}

// PreviewRevision returns a bounded, mode-aware preview of a revision.
func (s *WritingService) PreviewRevision(ctx context.Context, revisionID string) (model.RevisionPreview, error) {
	if err := s.check(ctx); err != nil {
		return model.RevisionPreview{}, err
	}
	return s.workspace.PreviewRevision(ctx, revisionID)
}

// CompareRevisionWithCurrent returns a mode-aware diff between a revision and
// the current live document.
func (s *WritingService) CompareRevisionWithCurrent(ctx context.Context, documentID, revisionID string) (model.RevisionDiff, error) {
	if err := s.check(ctx); err != nil {
		return model.RevisionDiff{}, err
	}
	return s.workspace.CompareRevisionWithCurrent(ctx, documentID, revisionID)
}

// CompareRevisions returns a mode-aware diff between two revisions (or between
// fromRevID and the current document when toRevID is empty).
func (s *WritingService) CompareRevisions(ctx context.Context, documentID, fromRevID, toRevID string) (model.RevisionDiff, error) {
	if err := s.check(ctx); err != nil {
		return model.RevisionDiff{}, err
	}
	return s.workspace.CompareRevisions(ctx, documentID, fromRevID, toRevID)
}

func (s *WritingService) CreateSnapshot(ctx context.Context, request model.SnapshotRequest) (model.Revision, error) {
	if err := s.check(ctx); err != nil {
		return model.Revision{}, err
	}
	return s.workspace.CreateSnapshot(ctx, request)
}

func (s *WritingService) RestoreRevision(ctx context.Context, request model.RestoreRequest) (model.Document, error) {
	if err := s.check(ctx); err != nil {
		return model.Document{}, err
	}
	return s.workspace.RestoreRevision(ctx, request)
}

func (s *WritingService) GetDocumentMeta(ctx context.Context, docID, namespace string) (map[string]any, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.workspace.GetDocumentMeta(ctx, docID, namespace)
}

func (s *WritingService) SetDocumentMeta(ctx context.Context, docID, namespace string, data map[string]any) (map[string]any, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.workspace.SetDocumentMeta(ctx, docID, namespace, data)
}

func (s *WritingService) ImportPluginDocument(ctx context.Context, folderID, title, content, kind string, meta map[string]any) (model.Document, error) {
	if err := s.check(ctx); err != nil {
		return model.Document{}, err
	}
	return s.workspace.ImportPluginDocument(ctx, folderID, title, content, kind, meta)
}
