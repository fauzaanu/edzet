package desktop

import (
	"context"

	"edzet/internal/academic"
	"edzet/internal/app"
	"edzet/internal/citations"
)

// CitationsService exposes document citation management, bibliography formatting,
// citation integrity audits, and offline local exact-phrase overlap checks to
// the desktop renderer behind CoreGate.
type CitationsService struct {
	core
	workspace *app.Workspace
}

func NewCitationsService(gate *CoreGate, workspace *app.Workspace) *CitationsService {
	return &CitationsService{core: core{gate}, workspace: workspace}
}

func (s *CitationsService) GetDocumentCitations(ctx context.Context, docID string) (app.DocumentCitations, error) {
	if err := s.check(ctx); err != nil {
		return app.DocumentCitations{}, err
	}
	return s.workspace.GetDocumentCitations(ctx, docID)
}

func (s *CitationsService) AddReference(ctx context.Context, docID string, version int, ref citations.Reference) (app.AddReferenceResult, error) {
	if err := s.check(ctx); err != nil {
		return app.AddReferenceResult{}, err
	}
	return s.workspace.AddReference(ctx, docID, version, ref)
}

func (s *CitationsService) UpdateReference(ctx context.Context, docID string, version int, key string, ref citations.Reference) (app.DocumentCitations, error) {
	if err := s.check(ctx); err != nil {
		return app.DocumentCitations{}, err
	}
	return s.workspace.UpdateReference(ctx, docID, version, key, ref)
}

func (s *CitationsService) RemoveReference(ctx context.Context, docID string, version int, key string, force bool) (app.DocumentCitations, error) {
	if err := s.check(ctx); err != nil {
		return app.DocumentCitations{}, err
	}
	return s.workspace.RemoveReference(ctx, docID, version, key, force)
}

func (s *CitationsService) ImportReferences(ctx context.Context, docID string, version int, format, raw string) (app.ImportReferencesResult, error) {
	if err := s.check(ctx); err != nil {
		return app.ImportReferencesResult{}, err
	}
	return s.workspace.ImportReferences(ctx, docID, version, format, raw)
}

func (s *CitationsService) ExportReferences(ctx context.Context, docID, format string) (string, error) {
	if err := s.check(ctx); err != nil {
		return "", err
	}
	return s.workspace.ExportReferences(ctx, docID, format)
}

func (s *CitationsService) SetCitationStyle(ctx context.Context, docID string, version int, style, locale string, insertBibliography bool) (app.DocumentCitations, error) {
	if err := s.check(ctx); err != nil {
		return app.DocumentCitations{}, err
	}
	return s.workspace.SetCitationStyle(ctx, docID, version, style, locale, insertBibliography)
}

func (s *CitationsService) AuditDocumentCitations(ctx context.Context, docID string) (academic.AuditReport, error) {
	if err := s.check(ctx); err != nil {
		return academic.AuditReport{}, err
	}
	return s.workspace.AuditDocumentCitations(ctx, docID)
}

func (s *CitationsService) CheckDocumentPhraseOverlap(ctx context.Context, req app.PhraseOverlapRequest) (academic.OverlapReport, error) {
	if err := s.check(ctx); err != nil {
		return academic.OverlapReport{}, err
	}
	return s.workspace.CheckDocumentPhraseOverlap(ctx, req)
}

func (s *CitationsService) ExtractDocumentExactPhrases(ctx context.Context, docID string, maxQueries int) ([]academic.ExactPhraseQuery, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.workspace.ExtractDocumentExactPhrases(ctx, docID, maxQueries)
}
