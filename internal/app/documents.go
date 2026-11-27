package app

import (
	"context"

	"fusedocs/internal/export"
	"fusedocs/internal/model"
	"fusedocs/internal/store"
)

func (w *Workspace) ListDocuments(ctx context.Context, projectID string, folderID *string) ([]model.Document, error) {
	return w.store.ListDocuments(ctx, projectID, folderID)
}

func (w *Workspace) ListDocumentsByType(ctx context.Context, projectID string, folderID, customTypeID *string) ([]model.Document, error) {
	return w.store.ListDocumentsByType(ctx, projectID, folderID, customTypeID)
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
		if err := event.sections(ctx, tx, current.ID); err != nil {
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

func (w *Workspace) GetLetter(ctx context.Context, id string) (model.LetterMetadata, error) {
	return w.store.GetLetter(ctx, id)
}

func (w *Workspace) UpdateLetter(ctx context.Context, item model.LetterMetadata, version int) (model.Document, error) {
	var result model.Document
	err := w.mutate(ctx, "update_letter", func(tx *store.Store, event *changeSet) error {
		var err error

		result, err = tx.UpdateLetter(ctx, item, version)
		if err != nil {
			return err
		}
		event.document(result)
		return nil
	})
	return result, err
}

func (w *Workspace) GetOutline(ctx context.Context, id string) (model.StoryOutline, error) {
	return w.store.GetOutline(ctx, id)
}

func (w *Workspace) UpdateOutline(ctx context.Context, item model.StoryOutline, version int) (model.Document, error) {
	var result model.Document
	err := w.mutate(ctx, "update_outline", func(tx *store.Store, event *changeSet) error {
		var err error

		result, err = tx.UpdateOutline(ctx, item, version)
		if err != nil {
			return err
		}
		event.document(result)
		return nil
	})
	return result, err
}

func (w *Workspace) ListSections(ctx context.Context, documentID string) ([]model.Section, error) {
	return w.store.ListSections(ctx, documentID)
}

func (w *Workspace) GetSection(ctx context.Context, id string) (model.Section, error) {
	return w.store.GetSection(ctx, id)
}

func (w *Workspace) CreateSection(ctx context.Context, item model.Section, version int) (model.SectionCreated, error) {

	var result model.SectionCreated
	err := w.mutate(ctx, "create_section", func(tx *store.Store, event *changeSet) error {
		section, document, err := tx.CreateSection(ctx, item, version)
		if err != nil {
			return err
		}
		result = model.SectionCreated{Section: section, Document: document}
		event.document(document)
		event.entity(section.ID, 0)
		return nil
	})
	return result, err
}

func (w *Workspace) UpdateSection(ctx context.Context, item model.Section, version int) (model.Document, error) {
	var result model.Document
	err := w.mutate(ctx, "update_section", func(tx *store.Store, event *changeSet) error {
		var err error

		result, err = tx.UpdateSection(ctx, item, version)
		if err != nil {
			return err
		}
		event.document(result)
		event.entity(item.ID, 0)
		return nil
	})
	return result, err
}

func (w *Workspace) DeleteSection(ctx context.Context, target model.SectionTarget) (model.Document, error) {
	var result model.Document
	err := w.mutate(ctx, "delete_section", func(tx *store.Store, event *changeSet) error {
		var err error

		result, err = tx.DeleteSection(ctx, target.DocumentID, target.ID, target.Version)
		if err != nil {
			return err
		}
		event.document(result)
		event.entity(target.ID, 0)
		return nil
	})
	return result, err
}

func (w *Workspace) MoveSection(ctx context.Context, move model.SectionMove) (model.Document, error) {
	var result model.Document
	err := w.mutate(ctx, "move_section", func(tx *store.Store, event *changeSet) error {
		var err error

		result, err = tx.MoveSection(ctx, move)
		if err != nil {
			return err
		}
		event.document(result)
		if err := event.sections(ctx, tx, result.ID); err != nil {
			return err
		}
		return nil
	})
	return result, err
}

func (w *Workspace) ReorderSections(ctx context.Context, order model.SectionOrder) (model.Document, error) {
	var result model.Document
	err := w.mutate(ctx, "reorder_sections", func(tx *store.Store, event *changeSet) error {
		var err error

		result, err = tx.ReorderSections(ctx, order)
		if err != nil {
			return err
		}
		event.document(result)
		for _, id := range order.IDs {
			event.entity(id, 0)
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
		if err := event.sections(ctx, tx, request.ID); err != nil {
			return err
		}
		var revisionIDs [2]string
		result, revisionIDs, err = tx.RestoreRevision(ctx, request)
		if err != nil {
			return err
		}
		event.document(result)
		if err := event.sections(ctx, tx, request.ID); err != nil {
			return err
		}
		for _, id := range revisionIDs {
			event.entity(id, 0)
		}
		return nil
	})
	return result, err
}
