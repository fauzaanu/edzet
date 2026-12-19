package app

import (
	"context"
	"errors"
	"strings"

	"edzet/internal/export"
	"edzet/internal/model"
	"edzet/internal/store"
	"edzet/internal/vault"
)

func (w *Workspace) ListDocuments(ctx context.Context, projectID string, folderID *string) ([]model.Document, error) {
	return w.store.ListDocuments(ctx, projectID, folderID)
}

// ListDocumentMeta lists visible documents in a folder without loading body,
// html_css, or layout blobs.
func (w *Workspace) ListDocumentMeta(ctx context.Context, projectID string, folderID *string) ([]model.Document, error) {
	return w.store.ListDocumentMeta(ctx, projectID, folderID)
}

// ListProjectDocuments lists the root documents and every top-level folder's
// documents of a project in one query, in sidebar order.
func (w *Workspace) ListProjectDocuments(ctx context.Context, projectID string) ([]model.Document, error) {
	return w.store.ListProjectDocuments(ctx, projectID)
}

// ListProjectDocumentMeta lists every sidebar document of a project without
// loading body, html_css, or layout blobs.
func (w *Workspace) ListProjectDocumentMeta(ctx context.Context, projectID string) ([]model.Document, error) {
	return w.store.ListProjectDocumentMeta(ctx, projectID)
}

// ListProjectDocumentSummaries lists every sidebar-visible document of a
// project without reading document bodies, layout JSON, or CSS payloads.
func (w *Workspace) ListProjectDocumentSummaries(ctx context.Context, projectID string) ([]model.Document, error) {
	return w.store.ListProjectDocumentSummaries(ctx, projectID)
}

// GetDocumentVersion returns lightweight document metadata without loading
// its body from SQLite.
func (w *Workspace) GetDocumentVersion(ctx context.Context, id string) (store.DocumentVersionInfo, error) {
	return w.store.GetDocumentVersion(ctx, id)
}

func (w *Workspace) GetDocument(ctx context.Context, id string) (model.Document, error) {
	return w.store.GetDocument(ctx, id)
}

func (w *Workspace) CreateDocument(ctx context.Context, item model.Document) (model.Document, error) {
	item.Kind = model.NormalizeDocumentKind(string(item.Kind))
	if item.HTMLCSS != nil {
		if _, err := export.SanitizeCSS(*item.HTMLCSS); err != nil {
			return model.Document{}, err
		}
	}
	// New documents are written in dialect 2, optionally from a preset.
	layout, direction, err := newDocumentLayout(item, item.Preset)
	if err != nil {
		return model.Document{}, err
	}
	item.Layout, item.Direction, item.Preset = layout, direction, ""
	var result model.Document
	err = w.mutate(ctx, "create_document", func(tx *store.Store, event *changeSet) error {
		var err error

		result, err = tx.CreateDocument(ctx, item)
		if err != nil {
			return err
		}
		event.document(result)
		return nil
	})
	return result, err
}

func (w *Workspace) UpdateDocument(ctx context.Context, item model.Document, version int) (model.Document, error) {
	if item.Kind != "" {
		item.Kind = model.NormalizeDocumentKind(string(item.Kind))
	}
	// Legacy custom types cannot be assigned anymore. Switching a legacy
	// custom document to a built-in kind drops its type.
	if item.Kind != "" && item.Kind != model.DocumentKindCustom {
		item.CustomTypeID = nil
	}
	var result model.Document
	var plan autoSnapshotPlan
	err := w.mutate(ctx, "update_document", func(tx *store.Store, event *changeSet) error {
		current, err := tx.GetDocument(ctx, item.ID)
		if err != nil {
			return err
		}
		if current.Version != version {
			// Delegate to store so the conflict error format stays identical.
			_, err = tx.UpdateDocument(ctx, item, version)
			return err
		}
		if item.HTMLCSS != nil {
			if current.HTMLCSS == nil || *current.HTMLCSS != *item.HTMLCSS {
				if _, err := export.SanitizeCSS(*item.HTMLCSS); err != nil {
					return err
				}
			}
		}
		next := effectiveUpdatedDocument(current, item)
		plan, err = w.beforeDocumentMutation(ctx, tx, event, current, next, false)
		if err != nil {
			return err
		}
		if w.rollbacks != nil && len(plan.rollbacks) > 0 {
			*w.rollbacks = append(*w.rollbacks, plan.rollbacks...)
			plan.rollbacks = nil
		}
		result, err = tx.UpdateDocument(ctx, item, version)
		if err != nil {
			return err
		}
		if err := w.afterDocumentMutation(ctx, tx, event, result, plan); err != nil {
			return err
		}
		event.document(result)
		return nil
	})
	if err != nil {
		plan.rollback()
	}
	return result, err
}

func (w *Workspace) DeleteDocument(ctx context.Context, id string, version int) (WorkspaceChangedEvent, error) {
	return w.mutateWithChange(ctx, "delete_document", func(tx *store.Store, event *changeSet) error {
		var err error
		current, err := tx.GetDocument(ctx, id)
		if err != nil {
			return err
		}
		err = tx.DeleteDocument(ctx, id, version)
		if err != nil {
			return err
		}
		current.Version++
		event.document(current)
		return nil
	})
}

func (w *Workspace) MoveDocument(ctx context.Context, move model.DocumentMove) (model.Document, error) {
	var result model.Document
	err := w.mutate(ctx, "move_document", func(tx *store.Store, event *changeSet) error {
		var err error
		current, err := tx.GetDocument(ctx, move.ID)
		if err != nil {
			return err
		}
		result, err = tx.MoveDocument(ctx, move)
		if err != nil {
			return err
		}
		event.project(current.ProjectID)
		event.document(result)
		return nil
	})
	return result, err
}

func (w *Workspace) ReorderDocuments(ctx context.Context, order model.SiblingOrder) ([]model.Document, error) {
	var result []model.Document
	err := w.mutate(ctx, "reorder_documents", func(tx *store.Store, event *changeSet) error {
		var err error

		result, err = tx.ReorderDocuments(ctx, order)
		if err != nil {
			return err
		}
		event.project(order.ProjectID)
		for _, document := range result {
			event.document(document)
		}
		return nil
	})
	return result, err
}

func (w *Workspace) ListRevisions(ctx context.Context, documentID string) ([]model.Revision, error) {
	return w.store.ListRevisions(ctx, documentID)
}

func (w *Workspace) ListRevisionSummaries(ctx context.Context, documentID string) ([]model.RevisionSummary, error) {
	return w.store.ListRevisionSummaries(ctx, documentID)
}

func (w *Workspace) ListRunRevisions(ctx context.Context, documentID string, runIDs []string) ([]model.RevisionSummary, error) {
	return w.store.ListRunRevisions(ctx, documentID, runIDs)
}

func (w *Workspace) GetRevision(ctx context.Context, id string) (model.Revision, error) {
	return w.store.GetRevision(ctx, id)
}

func (w *Workspace) CreateSnapshot(ctx context.Context, request model.SnapshotRequest) (model.Revision, error) {
	return w.createSnapshotWithMeta(ctx, request.ID, request.Version, model.RevisionMeta{
		Label:  request.Label,
		Source: request.Source,
		Kind:   model.RevisionKindManual,
	})
}

func (w *Workspace) createSnapshotWithMeta(ctx context.Context, id string, version int, meta model.RevisionMeta) (model.Revision, error) {
	var result model.Revision
	err := w.mutate(ctx, "create_snapshot", func(tx *store.Store, event *changeSet) error {
		var err error
		current, err := tx.GetDocument(ctx, id)
		if err != nil {
			return err
		}
		if meta.CreatedAt == "" {
			meta.CreatedAt = w.nowTimestamp()
		}
		result, err = tx.CreateSnapshotWithMeta(ctx, id, version, meta)
		if err != nil {
			return err
		}
		event.document(current)
		event.entity(result.ID, 0)
		return nil
	})
	return result, err
}

func (w *Workspace) RestoreRevision(ctx context.Context, request model.RestoreRequest) (model.Document, error) {
	var result model.Document
	err := w.mutate(ctx, "restore_revision", func(tx *store.Store, event *changeSet) error {
		var err error
		var revisionIDs [2]string
		result, revisionIDs, err = tx.RestoreRevision(ctx, request)
		if err != nil {
			return err
		}
		event.document(result)
		for _, id := range revisionIDs {
			if id != "" {
				event.entity(id, 0)
			}
		}
		return nil
	})
	return result, err
}

func cloneMetaValue(v any) any {
	switch val := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(val))
		for k, item := range val {
			out[k] = cloneMetaValue(item)
		}
		return out
	case []any:
		out := make([]any, len(val))
		for i, item := range val {
			out[i] = cloneMetaValue(item)
		}
		return out
	default:
		return v
	}
}

// GetDocumentMeta returns the namespaced YAML frontmatter metadata stored under
// meta.<namespace> for the given document.
func (w *Workspace) GetDocumentMeta(ctx context.Context, docID, namespace string) (map[string]any, error) {
	namespace = strings.TrimSpace(namespace)
	if namespace == "" {
		return nil, invalid("metadata namespace is required")
	}
	// Fast path: serve directly from the in-memory VaultIndex for the active vault.
	w.index.mu.RLock()
	if entry := w.index.docs[docID]; entry != nil {
		var out map[string]any
		if nsMap := entry.doc.Meta[namespace]; nsMap != nil {
			out = cloneMetaValue(nsMap).(map[string]any)
		} else {
			out = map[string]any{}
		}
		w.index.mu.RUnlock()
		return out, nil
	}
	w.index.mu.RUnlock()

	doc, err := w.store.GetDocument(ctx, docID)
	if err != nil {
		return nil, err
	}
	w.vaultMu.Lock()
	defer w.vaultMu.Unlock()
	root, err := w.store.VaultRoot(ctx, doc.ProjectID)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return map[string]any{}, nil
		}
		return nil, err
	}
	entry, err := w.store.VaultDocumentEntry(ctx, doc.ProjectID, docID)
	if err != nil {
		return map[string]any{}, nil
	}
	disk, err := vault.Open(root)
	if err != nil {
		return nil, vaultFailure(err)
	}
	defer disk.Close()
	raw, err := disk.Read(entry.Path)
	if err != nil {
		return nil, vaultFailure(err)
	}
	file, err := vault.Parse(entry.Path, raw)
	if err != nil {
		return nil, vaultFailure(err)
	}
	meta := file.Meta(namespace)
	if meta == nil {
		return map[string]any{}, nil
	}
	return meta, nil
}

// SetDocumentMeta updates the namespaced YAML frontmatter metadata stored under
// meta.<namespace> for the given document and emits workspace:changed.
func (w *Workspace) SetDocumentMeta(ctx context.Context, docID, namespace string, data map[string]any) (map[string]any, error) {
	namespace = strings.TrimSpace(namespace)
	if namespace == "" {
		return nil, invalid("metadata namespace is required")
	}
	event := change("set_document_meta")
	var result map[string]any
	var syncedSnapshot bool
	err := w.atomicSync(ctx, &syncedSnapshot, func(tx *store.Store, files *fileChanges) error {
		doc, err := tx.GetDocument(ctx, docID)
		if err != nil {
			return err
		}
		root, err := tx.VaultRoot(ctx, doc.ProjectID)
		if err != nil {
			if errors.Is(err, model.ErrNotFound) {
				return invalid("document has no vault folder")
			}
			return err
		}
		entry, err := tx.VaultEntryByID(ctx, docID)
		if err != nil || entry.Directory || entry.ProjectID != doc.ProjectID {
			if err != nil && !errors.Is(err, model.ErrNotFound) {
				return err
			}
			return invalid("document is missing from the vault index")
		}
		disk, err := files.open(root)
		if err != nil {
			return vaultFailure(err)
		}
		prior, err := checkedBytes(disk, entry)
		if err != nil {
			return err
		}
		file, err := vault.Parse(entry.Path, prior)
		if err != nil {
			return vaultFailure(err)
		}
		if err := file.SetMeta(namespace, data); err != nil {
			return invalid("%s", err)
		}
		nextBytes, err := file.Bytes()
		if err != nil {
			return vaultFailure(err)
		}
		if err := files.write(disk, entry.Path, nextBytes, prior); err != nil {
			return vaultFailure(err)
		}
		key, err := disk.Key(entry.Path)
		if err != nil {
			return vaultFailure(err)
		}
		entry.Key = key
		entry.Hash = vault.Hash(nextBytes)
		if err := tx.SetVaultEntry(ctx, entry); err != nil {
			return err
		}
		files.written = append(files.written, writtenFile{
			root:      disk.Path,
			path:      entry.Path,
			oldPath:   entry.Path,
			hash:      entry.Hash,
			key:       entry.Key,
			hasCSS:    doc.HTMLCSS != nil,
			hasLayout: len(doc.Layout) > 0,
			direction: doc.Direction,
		})
		result = file.Meta(namespace)
		if result == nil {
			result = map[string]any{}
		}
		event.document(doc)
		event.parsedFile(doc.ID, file)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if syncedSnapshot {
		w.publish(event)
	} else {
		w.emit(event)
	}
	return result, nil
}
