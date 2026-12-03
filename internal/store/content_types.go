package store

import (
	"context"
	"errors"
	"strings"

	"fusedocs/internal/model"
)

// ContentTypes reads legacy custom document types. Older custom documents and
// revisions still validate against them; FuseDocs no longer edits them.
func (s *Store) ContentTypes() Library[model.ContentType] {
	return Library[model.ContentType]{s, "content_types", []string{"name", "description"},
		func(item *model.ContentType) (*model.Record, **string, []any) {
			return &item.Record, &item.ProjectID, []any{&item.Name, &item.Description}
		}, func(item model.ContentType) error {
			if strings.TrimSpace(item.Name) == "" {
				return failure(model.ErrValidation, "content type name is required")
			}
			return nil
		}}
}

func getContentType(ctx context.Context, db reader, id string) (model.ContentType, error) {
	var s Store
	return s.ContentTypes().get(ctx, db, id)
}

func validateContentType(ctx context.Context, db reader, projectID string, kind model.DocumentKind, id *string) error {
	if kind != model.DocumentKindCustom {
		if id != nil {
			return failure(model.ErrValidation, "only custom documents can specify a content type")
		}
		return nil
	}
	if id == nil {
		return failure(model.ErrValidation, "custom documents require a content type")
	}
	item, err := getContentType(ctx, db, *id)
	var domain *model.Error
	if errors.As(err, &domain) && domain.Code == model.ErrNotFound ||
		err == nil && item.ProjectID != nil && *item.ProjectID != projectID {
		return failure(model.ErrValidation, "content type must be shared or belong to the project")
	}
	return err
}
