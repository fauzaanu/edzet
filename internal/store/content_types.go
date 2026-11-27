package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"fusedocs/internal/model"
)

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

func (s *Store) UpdateContentType(ctx context.Context, item model.ContentType, version int) (model.ContentType, error) {
	var updated model.ContentType
	err := s.write(ctx, func(tx *sql.Tx) error {
		scoped := &Store{tx: tx}
		var err error
		updated, err = scoped.ContentTypes().Update(ctx, item, version)
		if err != nil {
			return err
		}
		if item.ProjectID != nil {
			if _, err := getProject(ctx, tx, *item.ProjectID); err != nil {
				return err
			}
			if err := checkContentTypeUse(ctx, tx, item.ID, item.ProjectID); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, "UPDATE content_types SET project_id = ? WHERE id = ?", item.ProjectID, item.ID); err != nil {
			return err
		}
		updated.ProjectID = item.ProjectID
		return nil
	})
	return updated, err
}

func (s *Store) DeleteContentType(ctx context.Context, id string, version int) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		if err := (&Store{tx: tx}).ContentTypes().Delete(ctx, id, version); err != nil {
			return err
		}
		return checkContentTypeUse(ctx, tx, id, nil)
	})
}

// Restrict scope changes and deletion while a visible document needs the type.
func checkContentTypeUse(ctx context.Context, tx *sql.Tx, id string, allowedProject *string) error {
	var used bool
	err := tx.QueryRowContext(ctx, visibleDocuments+
		"SELECT EXISTS (SELECT 1 FROM visible_documents WHERE custom_type_id = ? AND project_id IS NOT ?)",
		id, allowedProject).Scan(&used)
	if err != nil {
		return err
	}
	if used {
		return failure(model.ErrValidation, "content type is in use by a document")
	}
	return nil
}
