package app

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"edzet/internal/export"
	"edzet/internal/model"
	"edzet/internal/store"
	"edzet/internal/vault"
)

func (w *Workspace) ListDocuments(ctx context.Context, projectID string, folderID *string) ([]model.Document, error) {
	docs, err := w.store.ListDocuments(ctx, projectID, folderID)
	if err == nil {
		w.overlayCanvasDocs(docs, true)
	}
	return docs, err
}

// ListDocumentMeta lists visible documents in a folder without loading body,
// html_css, or layout blobs.
func (w *Workspace) ListDocumentMeta(ctx context.Context, projectID string, folderID *string) ([]model.Document, error) {
	docs, err := w.store.ListDocumentMeta(ctx, projectID, folderID)
	if err == nil {
		w.overlayCanvasDocs(docs, false)
	}
	return docs, err
}

// ListProjectDocuments lists the root documents and every top-level folder's
// documents of a project in one query, in sidebar order.
func (w *Workspace) ListProjectDocuments(ctx context.Context, projectID string) ([]model.Document, error) {
	docs, err := w.store.ListProjectDocuments(ctx, projectID)
	if err == nil {
		w.overlayCanvasDocs(docs, true)
	}
	return docs, err
}

// ListProjectDocumentMeta lists every sidebar document of a project without
// loading body, html_css, or layout blobs.
func (w *Workspace) ListProjectDocumentMeta(ctx context.Context, projectID string) ([]model.Document, error) {
	docs, err := w.store.ListProjectDocumentMeta(ctx, projectID)
	if err == nil {
		w.overlayCanvasDocs(docs, false)
	}
	return docs, err
}

// ListProjectDocumentSummaries lists every sidebar-visible document of a
// project without reading document bodies, layout JSON, or CSS payloads.
func (w *Workspace) ListProjectDocumentSummaries(ctx context.Context, projectID string) ([]model.Document, error) {
	docs, err := w.store.ListProjectDocumentSummaries(ctx, projectID)
	if err == nil {
		w.overlayCanvasDocs(docs, false)
	}
	return docs, err
}

// GetDocumentVersion returns lightweight document metadata without loading
// its body from SQLite.
func (w *Workspace) GetDocumentVersion(ctx context.Context, id string) (store.DocumentVersionInfo, error) {
	info, err := w.store.GetDocumentVersion(ctx, id)
	if err == nil {
		w.overlayCanvasVersionInfo(&info)
	}
	return info, err
}

func (w *Workspace) GetDocument(ctx context.Context, id string) (model.Document, error) {
	doc, err := w.store.GetDocument(ctx, id)
	if err == nil {
		w.overlayCanvasDoc(&doc, true)
	}
	return doc, err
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
	// Inside a Batch transaction w.store is already transaction-scoped and
	// w.vaultMu is already held by the caller.
	if w.pending != nil {
		var result model.Document
		var plan autoSnapshotPlan
		err := w.mutate(ctx, "update_document", func(tx *store.Store, event *changeSet) error {
			current, err := tx.GetDocument(ctx, item.ID)
			if err != nil {
				return err
			}
			if current.Version != version {
				return &model.Error{Code: model.ErrConflict, Message: fmt.Sprintf("expected version %d, found %d", version, current.Version)}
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
			result, err = tx.UpdateDocumentFrom(ctx, current, item, version, "")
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

	// Standalone update: flush any dirty in-memory canvas state for this ID
	// before persisting metadata or body updates, and translate expected version.
	canvasManaged := false
	if cs := w.getCanvasSync(); cs != nil && cs.hasState(item.ID) {
		if err := w.FlushCanvas(ctx, item.ID); err != nil {
			return model.Document{}, err
		}
		version = cs.translateExpectedDBVersion(item.ID, version)
		canvasManaged = true
	}

	// Standalone update: prepare validation, CSS sanitization, .edzet
	// serialization, SHA-256 hashing, and temp-file fsync OUTSIDE SQLite's
	// BEGIN IMMEDIATE write transaction so SQLite write locks are only held
	// for the metadata/row update and atomic rename.
	event := change("update_document")
	var result model.Document
	var plan autoSnapshotPlan
	var syncedSnapshot bool
	var bodyChanged bool

	err := func() error {
		w.vaultMu.Lock()
		defer w.vaultMu.Unlock()

		current, err := w.store.GetDocument(ctx, item.ID)
		if err != nil {
			return err
		}
		if current.Version != version {
			return &model.Error{Code: model.ErrConflict, Message: fmt.Sprintf("expected version %d, found %d", version, current.Version)}
		}
		bodyChanged = item.Body != current.Body
		if item.Kind != "" && !model.IsValidDocumentKind(string(item.Kind)) {
			return invalid("invalid document kind")
		}
		if item.Direction != "" {
			if _, ok := model.NormalizeDirection(item.Direction); !ok {
				return invalid("direction must be auto, rtl, or ltr")
			}
		}
		if item.HTMLCSS != nil {
			if current.HTMLCSS == nil || *current.HTMLCSS != *item.HTMLCSS {
				if _, err := export.SanitizeCSS(*item.HTMLCSS); err != nil {
					return err
				}
			}
		}
		updatedAt := store.NowTimestamp()
		next := effectiveUpdatedDocument(current, item)
		next.UpdatedAt = updatedAt
		next.Version = current.Version + 1

		var files *fileChanges
		if w.opened != "" {
			files = newFileChanges()
			defer files.close()
		} else if paths, err := readVaultSetting[[]string](ctx, w.store, openVaultsKey); err == nil && len(paths) > 0 {
			files = newFileChanges()
			defer files.close()
		}

		var prepared *preparedDocumentWrite
		if files != nil {
			prepared, err = files.prepareDocumentWrite(ctx, w.store, next, current)
			if err != nil {
				return vaultFailure(err)
			}
			defer prepared.abort()
		}

		txErr := w.store.Atomic(ctx, func(tx *store.Store) error {
			// Re-verify version inside the write tx using a lightweight metadata
			// lookup (never re-reading body/layout/css unless a raw store writer
			// bypassed vaultMu).
			verInfo, err := tx.GetDocumentVersion(ctx, item.ID)
			if err != nil {
				return err
			}
			if verInfo.Version != current.Version {
				if verInfo.Version != version {
					return &model.Error{Code: model.ErrConflict, Message: fmt.Sprintf("expected version %d, found %d", version, verInfo.Version)}
				}
				prepared.abort()
				prepared = nil
				current, err = tx.GetDocument(ctx, item.ID)
				if err != nil {
					return err
				}
				if item.HTMLCSS != nil {
					if current.HTMLCSS == nil || *current.HTMLCSS != *item.HTMLCSS {
						if _, err := export.SanitizeCSS(*item.HTMLCSS); err != nil {
							return err
						}
					}
				}
				next = effectiveUpdatedDocument(current, item)
				next.UpdatedAt = updatedAt
				next.Version = current.Version + 1
			}
			plan, err = w.beforeDocumentMutation(ctx, tx, &event, current, next, false)
			if err != nil {
				return err
			}
			result, err = tx.UpdateDocumentFrom(ctx, current, item, version, updatedAt)
			if err != nil {
				return err
			}
			if err := w.afterDocumentMutation(ctx, tx, &event, result, plan); err != nil {
				return err
			}
			event.document(result)
			if files == nil {
				return nil
			}
			if prepared != nil {
				prepared.doc = result
				return vaultFailure(files.publishPreparedDocument(ctx, tx, w.activeProject, prepared, &event))
			}
			return vaultFailure(files.sync(ctx, tx, w.activeProject, &event))
		})
		if txErr != nil {
			plan.rollback()
			if files != nil {
				return files.rollback(txErr)
			}
			return txErr
		}
		if files != nil {
			files.commit()
			for root := range files.disks {
				w.invalidateFolderCardCache(root)
			}
			if len(files.pendingFolders) > 0 && w.pendingFolders == nil {
				w.pendingFolders = make(map[string]bool)
			}
			for _, id := range files.pendingFolders {
				w.pendingFolders[id] = true
			}
			for _, id := range files.populatedFolders {
				delete(w.pendingFolders, id)
			}
			if w.applyWrittenToSnapshot(files) {
				w.changes.Add(1)
				w.snapshot.changes = w.changes.Load()
				syncedSnapshot = true
			}
		}
		return nil
	}()
	if err != nil {
		return model.Document{}, err
	}
	if canvasManaged || result.Kind == model.DocumentCanvas {
		effVersion := w.canvasSyncAfterExternalWrite(result, bodyChanged)
		result.Version = effVersion
		event.Versions[result.ID] = effVersion
		if d, ok := event.docs[result.ID]; ok {
			d.Version = effVersion
			event.docs[result.ID] = d
		}
	}
	if syncedSnapshot {
		w.publish(event)
	} else {
		w.emit(event)
	}
	return result, nil
}

func (w *Workspace) DeleteDocument(ctx context.Context, id string, version int) (WorkspaceChangedEvent, error) {
	if cs := w.getCanvasSync(); cs != nil && cs.hasState(id) {
		if err := w.FlushCanvas(ctx, id); err != nil {
			return WorkspaceChangedEvent{}, err
		}
		version = cs.translateExpectedDBVersion(id, version)
	}
	event, err := w.mutateWithChange(ctx, "delete_document", func(tx *store.Store, event *changeSet) error {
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
	if err == nil {
		if eff := w.canvasSyncAfterDelete(id, event.Versions[id]); eff > 0 {
			event.Versions[id] = eff
		}
	}
	return event, err
}

func (w *Workspace) MoveDocument(ctx context.Context, move model.DocumentMove) (model.Document, error) {
	if cs := w.getCanvasSync(); cs != nil && cs.hasState(move.ID) {
		if err := w.FlushCanvas(ctx, move.ID); err != nil {
			return model.Document{}, err
		}
		move.Version = cs.translateExpectedDBVersion(move.ID, move.Version)
	}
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
		effVersion := result.Version
		if result.Kind == model.DocumentCanvas {
			effVersion = w.canvasSyncAfterExternalWrite(result, false)
			result.Version = effVersion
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
	if cs := w.getCanvasSync(); cs != nil && cs.hasState(id) {
		if err := w.FlushCanvas(ctx, id); err != nil {
			return model.Revision{}, err
		}
		version = cs.translateExpectedDBVersion(id, version)
	}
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
		if cs := w.getCanvasSync(); cs != nil && current.Kind == model.DocumentCanvas {
			current.Version = int(cs.effectiveVersionForDB(current.ID, int64(current.Version)))
		}
		event.document(current)
		event.entity(result.ID, 0)
		return nil
	})
	return result, err
}

func (w *Workspace) RestoreRevision(ctx context.Context, request model.RestoreRequest) (model.Document, error) {
	if cs := w.getCanvasSync(); cs != nil && cs.hasState(request.ID) {
		if err := w.FlushCanvas(ctx, request.ID); err != nil {
			return model.Document{}, err
		}
		request.Version = cs.translateExpectedDBVersion(request.ID, request.Version)
	}
	var result model.Document
	err := w.mutate(ctx, "restore_revision", func(tx *store.Store, event *changeSet) error {
		var err error
		var revisionIDs [2]string
		result, revisionIDs, err = tx.RestoreRevision(ctx, request)
		if err != nil {
			return err
		}
		if result.Kind == model.DocumentCanvas {
			result.Version = w.canvasSyncAfterExternalWrite(result, true)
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
	err := func() error {
		w.vaultMu.Lock()
		defer w.vaultMu.Unlock()

		// Prepare read, parse, frontmatter update, serialization, hashing, and
		// temp-file fsync outside SQLite's BEGIN IMMEDIATE write transaction.
		doc, err := w.store.GetDocument(ctx, docID)
		if err != nil {
			return err
		}
		root, err := w.store.VaultRoot(ctx, doc.ProjectID)
		if err != nil {
			if errors.Is(err, model.ErrNotFound) {
				return invalid("document has no vault folder")
			}
			return err
		}
		entry, err := w.store.VaultEntryByID(ctx, docID)
		if err != nil || entry.Directory || entry.ProjectID != doc.ProjectID {
			if err != nil && !errors.Is(err, model.ErrNotFound) {
				return err
			}
			return invalid("document is missing from the vault index")
		}
		files := newFileChanges()
		defer files.close()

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
		nextHash := vault.Hash(nextBytes)
		staged, err := disk.StageWrite(entry.Path, nextBytes, false)
		if err != nil {
			return vaultFailure(err)
		}
		defer staged.Abort()

		txErr := w.store.Atomic(ctx, func(tx *store.Store) error {
			if err := staged.Publish(); err != nil {
				return vaultFailure(err)
			}
			files.undo = append(files.undo, func() error {
				return disk.Write(entry.Path, prior, false)
			})
			key, err := disk.Key(entry.Path)
			if err != nil {
				return vaultFailure(err)
			}
			entry.Key = key
			entry.Hash = nextHash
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
		if txErr != nil {
			return files.rollback(txErr)
		}
		files.commit()
		for r := range files.disks {
			w.invalidateFolderCardCache(r)
		}
		if w.applyWrittenToSnapshot(files) {
			w.changes.Add(1)
			w.snapshot.changes = w.changes.Load()
			syncedSnapshot = true
		}
		return nil
	}()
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
