package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"strings"

	"fusedocs/internal/model"
)

// Library persists records that can be shared or scoped to a single project.
// Its table and column names are set by the resource constructors below.
type Library[T any] struct {
	store  *Store
	table  string
	fields []string
	values func(*T) (*model.Record, **string, []any)
	check  func(T) error
}

func (s *Store) Styles() Library[model.StyleProfile] {
	return Library[model.StyleProfile]{s, "style_profiles", []string{"name", "register", "instructions"},
		func(p *model.StyleProfile) (*model.Record, **string, []any) {
			return &p.Record, &p.ProjectID, []any{&p.Name, &p.Register, &p.Instructions}
		}, nil}
}

func (s *Store) Glossary() Library[model.GlossaryEntry] {
	return Library[model.GlossaryEntry]{s, "glossary_entries", []string{"term", "preferred_spelling", "definition", "example"},
		func(p *model.GlossaryEntry) (*model.Record, **string, []any) {
			return &p.Record, &p.ProjectID, []any{&p.Term, &p.PreferredSpelling, &p.Definition, &p.Example}
		}, nil}
}

func (s *Store) References() Library[model.ReferenceNote] {
	return Library[model.ReferenceNote]{s, "reference_notes", []string{"title", "source_label", "excerpt"},
		func(p *model.ReferenceNote) (*model.Record, **string, []any) {
			return &p.Record, &p.ProjectID, []any{&p.Title, &p.SourceLabel, &p.Excerpt}
		}, nil}
}

func (s *Store) Templates() Library[model.Template] {
	return Library[model.Template]{s, "templates", []string{"name", "kind", "content_json"},
		func(p *model.Template) (*model.Record, **string, []any) {
			return &p.Record, &p.ProjectID, []any{&p.Name, &p.Kind, jsonText{&p.Content}}
		}, validateTemplate}
}

func validateTemplate(template model.Template) error {
	var snapshot model.DocumentSnapshot
	if err := json.Unmarshal(template.Content, &snapshot); err != nil || snapshot.Kind != template.Kind {
		return failure(model.ErrValidation, "template content must match its document kind")
	}
	switch snapshot.Kind {
	case model.DocumentLetter:
		if snapshot.Letter == nil || (snapshot.Letter.Variant != model.LetterOfficial && snapshot.Letter.Variant != model.LetterPersonal) {
			return failure(model.ErrValidation, "letter templates require a letter variant")
		}
	case model.DocumentEssay, model.DocumentArticle, model.DocumentNote:
	case model.DocumentStory:
		for _, section := range snapshot.Sections {
			if section.Kind != model.SectionChapter && section.Kind != model.SectionPlain {
				return failure(model.ErrValidation, "invalid template section kind")
			}
		}
		if snapshot.Outline == nil {
			return failure(model.ErrValidation, "story templates require a story outline")
		}
	default:
		return failure(model.ErrValidation, "invalid template document kind")
	}
	if (snapshot.Kind != model.DocumentLetter && snapshot.Letter != nil) ||
		(snapshot.Kind != model.DocumentStory && (snapshot.Outline != nil || len(snapshot.Sections) != 0)) {
		return failure(model.ErrValidation, "template contains fields for another document kind")
	}
	return nil
}

const libraryVisibility = ` WHERE deleted_at IS NULL AND
	(project_id IS NULL OR project_id IN (SELECT id FROM projects WHERE deleted_at IS NULL))`

func (l Library[T]) selectVisible() string {
	return "SELECT " + recordColumns + ", project_id, " + strings.Join(l.fields, ", ") + " FROM " + l.table + libraryVisibility
}

func (l Library[T]) scan(row scanner) (T, error) {
	var item T
	record, projectID, values := l.values(&item)
	err := row.Scan(append(append(recordFields(record), projectID), values...)...)
	return item, classify(err)
}

func (l Library[T]) get(ctx context.Context, db reader, id string) (T, error) {
	return l.scan(db.QueryRowContext(ctx, l.selectVisible()+" AND id = ?", id))
}

func (l Library[T]) Get(ctx context.Context, id string) (T, error) {
	return l.get(ctx, l.store.reader(), id)
}

// List includes shared records and, if specified, records for projectID.
func (l Library[T]) List(ctx context.Context, projectID *string) ([]T, error) {
	return list(ctx, l.store.reader(), l.scan, l.selectVisible()+" AND (project_id IS NULL OR project_id = ?) ORDER BY "+
		l.fields[0]+", id", projectID)
}

// jsonText keeps JSON columns in SQLite's TEXT storage class.
type jsonText struct{ raw *json.RawMessage }

func (j jsonText) Value() (driver.Value, error) { return string(*j.raw), nil }

func (j jsonText) Scan(src any) error {
	value, ok := src.(string)
	if !ok {
		return fmt.Errorf("expected SQLite text, got %T", src)
	}
	*j.raw = json.RawMessage(value)
	return nil
}

func (l Library[T]) Create(ctx context.Context, item T) (T, error) {
	record, projectID, values := l.values(&item)
	*record = newRecord()
	err := l.store.write(ctx, func(tx *sql.Tx) error {
		if l.check != nil {
			if err := l.check(item); err != nil {
				return err
			}
		}
		if *projectID != nil {
			if _, err := getProject(ctx, tx, **projectID); err != nil {
				return err
			}
		}
		args := append([]any{record.ID, *projectID, record.CreatedAt, record.UpdatedAt}, values...)
		_, err := tx.ExecContext(ctx, "INSERT INTO "+l.table+" (id, project_id, created_at, updated_at, version, "+
			strings.Join(l.fields, ", ")+") VALUES (?, ?, ?, ?, 1"+strings.Repeat(", ?", len(values))+")", args...)
		return err
	})
	return item, err
}

func (l Library[T]) Update(ctx context.Context, item T, expected int) (T, error) {
	record, _, values := l.values(&item)
	var updated T
	err := l.store.write(ctx, func(tx *sql.Tx) error {
		current, err := l.get(ctx, tx, record.ID)
		if err != nil {
			return err
		}
		currentRecord, _, _ := l.values(&current)
		if err := checkVersion(currentRecord.Version, expected); err != nil {
			return err
		}
		if l.check != nil {
			if err := l.check(item); err != nil {
				return err
			}
		}
		args := append(values, timestamp(), record.ID)
		_, err = tx.ExecContext(ctx, "UPDATE "+l.table+" SET "+strings.Join(l.fields, " = ?, ")+" = ?, "+
			"updated_at = ?, version = version + 1 WHERE id = ?", args...)
		if err != nil {
			return err
		}
		updated, err = l.get(ctx, tx, record.ID)
		return err
	})
	return updated, err
}

func (l Library[T]) Delete(ctx context.Context, id string, expected int) error {
	return l.store.write(ctx, func(tx *sql.Tx) error {
		item, err := l.get(ctx, tx, id)
		if err != nil {
			return err
		}
		record, _, _ := l.values(&item)
		return markDeleted(ctx, tx, l.table, id, record.Version, expected)
	})
}

// DeleteStyle clears active assignments so documents and project defaults remain
// editable. Snapshots retain their historical style ID.
func (s *Store) DeleteStyle(ctx context.Context, id string, version int) ([]model.Project, []model.Document, error) {
	var projects []model.Project
	var documents []model.Document
	err := s.write(ctx, func(tx *sql.Tx) error {
		scoped := &Store{tx: tx}
		if err := scoped.Styles().Delete(ctx, id, version); err != nil {
			return err
		}
		var err error
		projects, err = list(ctx, tx, scanProject, `UPDATE projects SET default_style_id = NULL,
   version = version + 1, updated_at = ? WHERE default_style_id = ? AND deleted_at IS NULL
   RETURNING `+projectColumns, timestamp(), id)
		if err != nil {
			return err
		}
		documents, err = list(ctx, tx, scanDocument, visibleDocuments+`UPDATE documents SET style_id = NULL,
   version = version + 1, updated_at = ? WHERE style_id = ? AND id IN (SELECT id FROM visible_documents)
   RETURNING `+documentColumns, timestamp(), id)
		return err
	})
	return projects, documents, err
}
