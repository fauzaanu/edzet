package app

import (
	"context"
	"encoding/json"
	"strings"

	"edzet/internal/model"
	"edzet/internal/store"
)

// SetPluginPacks registers the provider of read-only templates bundled by
// enabled plugins.
func (w *Workspace) SetPluginPacks(templatesFn func() []model.Template) {
	w.vaultMu.Lock()
	w.pluginTemplates = templatesFn
	w.vaultMu.Unlock()
}

func (w *Workspace) readPluginTemplates() []model.Template {
	w.vaultMu.Lock()
	fn := w.pluginTemplates
	w.vaultMu.Unlock()
	if fn == nil {
		return nil
	}
	return fn()
}

func (w *Workspace) ListTemplates(ctx context.Context, projectID *string) ([]model.Template, error) {
	list, err := w.store.Templates().List(ctx, projectID)
	if err != nil {
		return nil, err
	}
	extra := w.readPluginTemplates()
	if len(extra) == 0 {
		return list, nil
	}
	return append(list, extra...), nil
}

func (w *Workspace) GetTemplate(ctx context.Context, id string) (model.Template, error) {
	if strings.HasPrefix(id, "plugin:") {
		for _, item := range w.readPluginTemplates() {
			if item.ID == id {
				return item, nil
			}
		}
		return model.Template{}, &model.Error{Code: model.ErrNotFound, Message: "plugin template not found"}
	}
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
	if strings.HasPrefix(item.ID, "plugin:") {
		return model.Template{}, invalid("plugin-bundled templates are read-only")
	}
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
	if strings.HasPrefix(id, "plugin:") {
		return invalid("plugin-bundled templates are read-only")
	}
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

func (w *Workspace) ApplyTemplate(ctx context.Context, request model.TemplateApplication) (model.Document, error) {
	if strings.HasPrefix(request.TemplateID, "plugin:") {
		tmpl, err := w.GetTemplate(ctx, request.TemplateID)
		if err != nil {
			return model.Document{}, err
		}
		var snap model.DocumentSnapshot
		if len(tmpl.Content) > 0 {
			_ = json.Unmarshal(tmpl.Content, &snap)
		}
		title := ""
		if request.Title != nil {
			title = strings.TrimSpace(*request.Title)
		}
		if title == "" {
			title = strings.TrimSpace(snap.Title)
		}
		if title == "" {
			title = tmpl.Name
		}
		kind := tmpl.Kind
		if kind == "" {
			kind = snap.Kind
		}
		doc := model.Document{
			ProjectID: request.ProjectID,
			FolderID:  request.FolderID,
			Title:     title,
			Kind:      model.NormalizeDocumentKind(string(kind)),
			Body:      snap.Body,
			HTMLCSS:   snap.HTMLCSS,
			Direction: snap.Direction,
			Layout:    snap.Layout,
			Position:  request.Position,
		}
		var result model.Document
		err = w.mutate(ctx, "apply_template", func(tx *store.Store, event *changeSet) error {
			var err error
			result, err = tx.CreateDocument(ctx, doc)
			if err != nil {
				return err
			}
			event.document(result)
			return nil
		})
		return result, err
	}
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
