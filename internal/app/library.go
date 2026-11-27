package app

import (
	"context"
	"fusedocs/internal/model"
	"fusedocs/internal/store"
)

func (w *Workspace) ListTemplates(ctx context.Context, projectID *string) ([]model.Template, error) {
	return w.store.Templates().List(ctx, projectID)
}

func (w *Workspace) GetTemplate(ctx context.Context, id string) (model.Template, error) {
	return w.store.Templates().Get(ctx, id)
}

func (w *Workspace) CreateTemplate(ctx context.Context, item model.Template) (model.Template, error) {
	var result model.Template
	err := w.mutate(ctx, "create_template", func(tx *store.Store, event *changeSet) error {
		var err error

		result, err = tx.Templates().Create(ctx, item)
		if err != nil {
			return err
		}
		event.scope(result.ProjectID)
		event.entity(result.ID, result.Version)
		return nil
	})
	return result, err
}

func (w *Workspace) UpdateTemplate(ctx context.Context, item model.Template, version int) (model.Template, error) {
	var result model.Template
	err := w.mutate(ctx, "update_template", func(tx *store.Store, event *changeSet) error {
		var err error

		result, err = tx.Templates().Update(ctx, item, version)
		if err != nil {
			return err
		}
		event.scope(result.ProjectID)
		event.entity(result.ID, result.Version)
		return nil
	})
	return result, err
}

func (w *Workspace) DeleteTemplate(ctx context.Context, id string, version int) error {
	err := w.mutate(ctx, "delete_template", func(tx *store.Store, event *changeSet) error {
		var err error
		current, err := tx.Templates().Get(ctx, id)
		if err != nil {
			return err
		}

		err = tx.Templates().Delete(ctx, id, version)
		if err != nil {
			return err
		}
		event.scope(current.ProjectID)
		event.entity(current.ID, current.Version+1)
		return nil
	})
	return err
}

func (w *Workspace) ListStyles(ctx context.Context, projectID *string) ([]model.StyleProfile, error) {
	return w.store.Styles().List(ctx, projectID)
}

func (w *Workspace) GetStyle(ctx context.Context, id string) (model.StyleProfile, error) {
	return w.store.Styles().Get(ctx, id)
}

func (w *Workspace) CreateStyle(ctx context.Context, item model.StyleProfile) (model.StyleProfile, error) {
	var result model.StyleProfile
	err := w.mutate(ctx, "create_style", func(tx *store.Store, event *changeSet) error {
		var err error

		result, err = tx.Styles().Create(ctx, item)
		if err != nil {
			return err
		}
		event.scope(result.ProjectID)
		event.entity(result.ID, result.Version)
		return nil
	})
	return result, err
}

func (w *Workspace) UpdateStyle(ctx context.Context, item model.StyleProfile, version int) (model.StyleProfile, error) {
	var result model.StyleProfile
	err := w.mutate(ctx, "update_style", func(tx *store.Store, event *changeSet) error {
		var err error

		result, err = tx.Styles().Update(ctx, item, version)
		if err != nil {
			return err
		}
		event.scope(result.ProjectID)
		event.entity(result.ID, result.Version)
		return nil
	})
	return result, err
}

func (w *Workspace) DeleteStyle(ctx context.Context, id string, version int) error {
	err := w.mutate(ctx, "delete_style", func(tx *store.Store, event *changeSet) error {
		var err error
		current, err := tx.Styles().Get(ctx, id)
		if err != nil {
			return err
		}

		projects, documents, err := tx.DeleteStyle(ctx, id, version)
		if err != nil {
			return err
		}
		event.scope(current.ProjectID)
		event.entity(current.ID, current.Version+1)
		for _, project := range projects {
			event.project(project.ID)
			event.entity(project.ID, project.Version)
		}
		for _, document := range documents {
			event.document(document)
		}
		return nil
	})
	return err
}

func (w *Workspace) ListGlossary(ctx context.Context, projectID *string) ([]model.GlossaryEntry, error) {
	return w.store.Glossary().List(ctx, projectID)
}

func (w *Workspace) GetGlossaryEntry(ctx context.Context, id string) (model.GlossaryEntry, error) {
	return w.store.Glossary().Get(ctx, id)
}

func (w *Workspace) CreateGlossaryEntry(ctx context.Context, item model.GlossaryEntry) (model.GlossaryEntry, error) {
	var result model.GlossaryEntry
	err := w.mutate(ctx, "create_glossary_entry", func(tx *store.Store, event *changeSet) error {
		var err error

		result, err = tx.Glossary().Create(ctx, item)
		if err != nil {
			return err
		}
		event.scope(result.ProjectID)
		event.entity(result.ID, result.Version)
		return nil
	})
	return result, err
}

func (w *Workspace) UpdateGlossaryEntry(ctx context.Context, item model.GlossaryEntry, version int) (model.GlossaryEntry, error) {
	var result model.GlossaryEntry
	err := w.mutate(ctx, "update_glossary_entry", func(tx *store.Store, event *changeSet) error {
		var err error

		result, err = tx.Glossary().Update(ctx, item, version)
		if err != nil {
			return err
		}
		event.scope(result.ProjectID)
		event.entity(result.ID, result.Version)
		return nil
	})
	return result, err
}

func (w *Workspace) DeleteGlossaryEntry(ctx context.Context, id string, version int) error {
	err := w.mutate(ctx, "delete_glossary_entry", func(tx *store.Store, event *changeSet) error {
		var err error
		current, err := tx.Glossary().Get(ctx, id)
		if err != nil {
			return err
		}

		err = tx.Glossary().Delete(ctx, id, version)
		if err != nil {
			return err
		}
		event.scope(current.ProjectID)
		event.entity(current.ID, current.Version+1)
		return nil
	})
	return err
}

func (w *Workspace) ListReferences(ctx context.Context, projectID *string) ([]model.ReferenceNote, error) {
	return w.store.References().List(ctx, projectID)
}

func (w *Workspace) GetReference(ctx context.Context, id string) (model.ReferenceNote, error) {
	return w.store.References().Get(ctx, id)
}

func (w *Workspace) CreateReference(ctx context.Context, item model.ReferenceNote) (model.ReferenceNote, error) {
	var result model.ReferenceNote
	err := w.mutate(ctx, "create_reference", func(tx *store.Store, event *changeSet) error {
		var err error

		result, err = tx.References().Create(ctx, item)
		if err != nil {
			return err
		}
		event.scope(result.ProjectID)
		event.entity(result.ID, result.Version)
		return nil
	})
	return result, err
}

func (w *Workspace) UpdateReference(ctx context.Context, item model.ReferenceNote, version int) (model.ReferenceNote, error) {
	var result model.ReferenceNote
	err := w.mutate(ctx, "update_reference", func(tx *store.Store, event *changeSet) error {
		var err error

		result, err = tx.References().Update(ctx, item, version)
		if err != nil {
			return err
		}
		event.scope(result.ProjectID)
		event.entity(result.ID, result.Version)
		return nil
	})
	return result, err
}

func (w *Workspace) DeleteReference(ctx context.Context, id string, version int) error {
	err := w.mutate(ctx, "delete_reference", func(tx *store.Store, event *changeSet) error {
		var err error
		current, err := tx.References().Get(ctx, id)
		if err != nil {
			return err
		}

		err = tx.References().Delete(ctx, id, version)
		if err != nil {
			return err
		}
		event.scope(current.ProjectID)
		event.entity(current.ID, current.Version+1)
		return nil
	})
	return err
}

func (w *Workspace) ApplyTemplate(ctx context.Context, request model.TemplateApplication) (model.Document, error) {
	var result model.Document
	err := w.mutate(ctx, "apply_template", func(tx *store.Store, event *changeSet) error {
		var err error

		result, err = tx.ApplyTemplate(ctx, request)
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

func (w *Workspace) ListContentTypes(ctx context.Context, projectID *string) ([]model.ContentType, error) {
	return w.store.ContentTypes().List(ctx, projectID)
}

func (w *Workspace) GetContentType(ctx context.Context, id string) (model.ContentType, error) {
	return w.store.ContentTypes().Get(ctx, id)
}

func (w *Workspace) CreateContentType(ctx context.Context, item model.ContentType) (model.ContentType, error) {
	var result model.ContentType
	err := w.mutate(ctx, "create_content_type", func(tx *store.Store, event *changeSet) error {
		var err error

		result, err = tx.ContentTypes().Create(ctx, item)
		if err != nil {
			return err
		}
		event.scope(result.ProjectID)
		event.entity(result.ID, result.Version)
		return nil
	})
	return result, err
}

func (w *Workspace) UpdateContentType(ctx context.Context, item model.ContentType, version int) (model.ContentType, error) {
	var result model.ContentType
	err := w.mutate(ctx, "update_content_type", func(tx *store.Store, event *changeSet) error {
		var err error

		current, err := tx.ContentTypes().Get(ctx, item.ID)
		if err != nil {
			return err
		}
		result, err = tx.UpdateContentType(ctx, item, version)
		if err != nil {
			return err
		}
		event.scope(current.ProjectID)
		event.scope(result.ProjectID)
		event.entity(result.ID, result.Version)
		return nil
	})
	return result, err
}

func (w *Workspace) DeleteContentType(ctx context.Context, id string, version int) error {
	err := w.mutate(ctx, "delete_content_type", func(tx *store.Store, event *changeSet) error {
		var err error
		current, err := tx.ContentTypes().Get(ctx, id)
		if err != nil {
			return err
		}

		err = tx.DeleteContentType(ctx, id, version)
		if err != nil {
			return err
		}
		event.scope(current.ProjectID)
		event.entity(current.ID, current.Version+1)
		return nil
	})
	return err
}
