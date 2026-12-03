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

func (w *Workspace) ApplyTemplate(ctx context.Context, request model.TemplateApplication) (model.Document, error) {
	var result model.Document
	err := w.mutate(ctx, "apply_template", func(tx *store.Store, event *changeSet) error {
		var err error

		result, err = tx.ApplyTemplate(ctx, request)
		if err != nil {
			return err
		}
		event.document(result)
		return nil
	})
	return result, err
}
