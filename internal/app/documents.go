package app

import (
	"context"

	"edzet/internal/export"
	"edzet/internal/model"
	"edzet/internal/store"
)

func (w *Workspace) ListDocuments(ctx context.Context, projectID string, folderID *string) ([]model.Document, error) {
	return w.store.ListDocuments(ctx, projectID, folderID)
}

// ListProjectDocuments lists the root documents and every top-level folder's
// documents of a project in one query, in sidebar order.
func (w *Workspace) ListProjectDocuments(ctx context.Context, projectID string) ([]model.Document, error) {
	return w.store.ListProjectDocuments(ctx, projectID)
}

func (w *Workspace) GetDocument(ctx context.Context, id string) (model.Document, error) {
	return w.store.GetDocument(ctx, id)
}

func (w *Workspace) CreateDocument(ctx context.Context, item model.Document) (model.Document, error) {
	if item.HTMLCSS != nil {
		if _, err := export.SanitizeCSS(*item.HTMLCSS); err != nil {
			return model.Document{}, err
		}
	}
	var result model.Document
	err := w.mutate(ctx, "create_document", func(tx *store.Store, event *changeSet) error {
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
	// Legacy custom types cannot be assigned anymore. Switching a legacy
	// custom document to a built-in kind drops its type.
	if item.Kind != "" && item.Kind != model.DocumentKindCustom {
		item.CustomTypeID = nil
	}
	var result model.Document
	err := w.mutate(ctx, "update_document", func(tx *store.Store, event *changeSet) error {
		if item.HTMLCSS != nil {
			current, err := tx.GetDocument(ctx, item.ID)
			if err != nil {
				return err
			}
			if current.HTMLCSS == nil || *current.HTMLCSS != *item.HTMLCSS {
				if _, err := export.SanitizeCSS(*item.HTMLCSS); err != nil {
					return err
				}
			}
		}
		var err error

		result, err = tx.UpdateDocument(ctx, item, version)
		if err != nil {
			return err
		}
		event.document(result)
		return nil
	})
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

func (w *Workspace) GetRevision(ctx context.Context, id string) (model.Revision, error) {
	return w.store.GetRevision(ctx, id)
}

func (w *Workspace) CreateSnapshot(ctx context.Context, request model.SnapshotRequest) (model.Revision, error) {
	var result model.Revision
	err := w.mutate(ctx, "create_snapshot", func(tx *store.Store, event *changeSet) error {
		var err error
		current, err := tx.GetDocument(ctx, request.ID)
		if err != nil {
			return err
		}
		result, err = tx.CreateSnapshot(ctx, request.ID, request.Version, request.Label, request.Source)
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
			event.entity(id, 0)
		}
		return nil
	})
	return result, err
}
