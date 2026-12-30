package app

import (
	"context"
	"fmt"
	"strings"

	"edzet/internal/model"
	"edzet/internal/store"
)

// SearchDocuments searches document titles and bodies in the open vault. A
// non-empty folderID limits the search to that folder. Without an open vault
// it searches every workspace.
func (w *Workspace) SearchDocuments(ctx context.Context, query string, folderID *string, limit int) ([]model.DocumentMatch, error) {
	w.vaultMu.Lock()
	project := w.activeProject
	w.vaultMu.Unlock()
	return w.SearchProjectDocuments(ctx, project, query, folderID, limit)
}

// SearchProjectDocuments searches document titles and bodies in a specific
// project. A non-empty folderID limits the search to that folder.
func (w *Workspace) SearchProjectDocuments(ctx context.Context, projectID, query string, folderID *string, limit int) ([]model.DocumentMatch, error) {
	if cs := w.getCanvasSync(); cs != nil && cs.hasDirty() {
		_ = w.FlushAllCanvases(ctx)
	}
	if folderID != nil && *folderID == "" {
		folderID = nil
	}
	matches, err := w.store.SearchDocuments(ctx, projectID, folderID, query, limit)
	if matches == nil && err == nil {
		matches = []model.DocumentMatch{}
	}
	return matches, err
}

// DuplicateDocument copies a document into the same folder with the title
// "<Title> (Copy)". The copy keeps the body, kind, style, publication CSS and,
// in a vault, the source file's other frontmatter such as tags.
func (w *Workspace) DuplicateDocument(ctx context.Context, id string) (model.Document, error) {
	return w.duplicateDocument(ctx, id, "", 0)
}

// DuplicateProjectDocument checks the paired phone's project and revision
// inside the transaction that reads the original and creates its copy.
func (w *Workspace) DuplicateProjectDocument(ctx context.Context, projectID, id string, version int) (model.Document, error) {
	if projectID == "" || version < 1 {
		return model.Document{}, invalid("project and revision are required")
	}
	return w.duplicateDocument(ctx, id, projectID, version)
}

func (w *Workspace) duplicateDocument(ctx context.Context, id, projectID string, version int) (model.Document, error) {
	if strings.TrimSpace(id) == "" {
		return model.Document{}, invalid("document id is required")
	}
	if cs := w.getCanvasSync(); cs != nil && cs.hasState(id) {
		if err := w.FlushCanvas(ctx, id); err != nil {
			return model.Document{}, err
		}
		if version > 0 {
			version = cs.translateExpectedDBVersion(id, version)
		}
	}
	var result model.Document
	err := w.mutate(ctx, "duplicate_document", func(tx *store.Store, event *changeSet) error {
		source, err := tx.GetDocument(ctx, id)
		if err != nil {
			return err
		}
		if projectID != "" && (w.activeProject != projectID || source.ProjectID != projectID || source.Version != version || source.DeletedAt != nil) {
			return invalid("source changed")
		}
		siblings, err := tx.ListDocuments(ctx, source.ProjectID, source.FolderID)
		if err != nil {
			return err
		}
		position, titles := 0, make(map[string]bool, len(siblings))
		for _, sibling := range siblings {
			position = max(position, sibling.Position+1)
			titles[sibling.Title] = true
		}
		result, err = tx.CreateDocument(ctx, model.Document{ProjectID: source.ProjectID, FolderID: source.FolderID,
			Kind: source.Kind, CustomTypeID: source.CustomTypeID, Title: copyTitle(source.Title, titles), Body: source.Body,
			HTMLCSS: source.HTMLCSS, Direction: source.Direction, Layout: source.Layout, Position: position})
		if err != nil {
			return err
		}
		if err := tx.CopyDetails(ctx, source.ID, result.ID); err != nil {
			return err
		}
		event.duplicateOf = source.ID
		event.document(result)
		return nil
	})
	return result, err
}

func copyTitle(title string, taken map[string]bool) string {
	base := strings.TrimSpace(title)
	if base == "" {
		base = "Untitled"
	}
	candidate := base + " (Copy)"
	for n := 2; taken[candidate]; n++ {
		candidate = fmt.Sprintf("%s (Copy %d)", base, n)
	}
	return candidate
}
