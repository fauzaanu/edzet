package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"edzet/internal/model"
	"github.com/google/uuid"
)

const visibleDocuments = visibleFolders + `, visible_documents AS (
	SELECT d.* FROM documents d JOIN projects p ON p.id = d.project_id
	WHERE d.deleted_at IS NULL AND p.deleted_at IS NULL
	AND (d.folder_id IS NULL OR EXISTS (SELECT 1 FROM visible_folders f WHERE f.id = d.folder_id))
) `

const documentColumns = recordColumns + ", project_id, folder_id, kind, title, body, style_id, position, custom_type_id, html_css, direction, layout"

// layoutColumn scans the nullable layout JSON column.
type layoutColumn struct{ dest *map[string]any }

func (c layoutColumn) Scan(value any) error {
	var raw []byte
	switch v := value.(type) {
	case nil:
		*c.dest = nil
		return nil
	case string:
		raw = []byte(v)
	case []byte:
		raw = v
	default:
		return failure(model.ErrValidation, "unexpected layout column type %T", value)
	}
	layout, err := model.LayoutFromJSON(raw)
	if err != nil {
		// The column holds only JSON objects; anything else reads as none.
		layout = nil
	}
	*c.dest = layout
	return nil
}

// layoutString is a layout as a column value: NULL for none.
func layoutString(layout map[string]any) any {
	if data := model.LayoutJSON(layout); data != nil {
		return string(data)
	}
	return nil
}

func scanDocument(row scanner) (model.Document, error) {
	var d model.Document
	err := row.Scan(append(recordFields(&d.Record), &d.ProjectID, &d.FolderID, &d.Kind, &d.Title, &d.Body, &d.StyleID, &d.Position, &d.CustomTypeID, &d.HTMLCSS, &d.Direction, layoutColumn{&d.Layout})...)
	if err == nil {
		if normalized, ok := model.NormalizeDirection(d.Direction); ok {
			d.Direction = normalized
		} else {
			d.Direction = model.DirectionAuto
		}
	}
	return d, classify(err)
}

func getDocument(ctx context.Context, db reader, id string) (model.Document, error) {
	return scanDocument(db.QueryRowContext(ctx, visibleDocuments+"SELECT "+documentColumns+" FROM visible_documents WHERE id = ?", id))
}

func (s *Store) GetDocument(ctx context.Context, id string) (model.Document, error) {
	return getDocument(ctx, s.reader(), id)
}

func (s *Store) ListDocuments(ctx context.Context, projectID string, folderID *string) ([]model.Document, error) {
	return list(ctx, s.reader(), scanDocument, visibleDocuments+"SELECT "+documentColumns+
		" FROM visible_documents WHERE project_id = ? AND folder_id IS ? ORDER BY position, id", projectID, folderID)
}

// ListProjectDocuments returns, in one query, every document a project shows
// in its sidebar: the documents at its root, then those of each top-level
// folder in folder order. It is ListDocuments for the root and for every
// folder, concatenated.
func (s *Store) ListProjectDocuments(ctx context.Context, projectID string) ([]model.Document, error) {
	return list(ctx, s.reader(), scanDocument, visibleDocuments+"SELECT "+documentColumns+` FROM visible_documents d
		WHERE project_id = ?1 AND (folder_id IS NULL OR folder_id IN
			(SELECT id FROM visible_folders WHERE project_id = ?1 AND parent_id IS NULL))
		ORDER BY folder_id IS NOT NULL, (SELECT position FROM folders WHERE id = d.folder_id), folder_id, position, id`, projectID)
}

func (s *Store) CreateDocument(ctx context.Context, d model.Document) (model.Document, error) {
	if !model.IsValidDocumentKind(string(d.Kind)) {
		return model.Document{}, failure(model.ErrValidation, "invalid document kind")
	}
	direction, ok := model.NormalizeDirection(d.Direction)
	if !ok {
		return model.Document{}, failure(model.ErrValidation, "direction must be auto, rtl, or ltr")
	}
	d.Direction = direction
	if len(d.Layout) == 0 {
		d.Layout = nil
	}
	d.Record = newRecord()
	d.StyleID = nil // legacy column; only vault imports mirror it
	err := s.write(ctx, func(tx *sql.Tx) error {
		if err := validateFolder(ctx, tx, d.ProjectID, d.FolderID); err != nil {
			return err
		}
		if err := validateContentType(ctx, tx, d.ProjectID, d.Kind, d.CustomTypeID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO documents
			(id, project_id, folder_id, kind, title, body, position, version, created_at, updated_at, custom_type_id, html_css, direction, layout)
			VALUES (?, ?, ?, ?, ?, ?, ?, 1, ?, ?, ?, NULLIF(?, ''), ?, ?)`,
			d.ID, d.ProjectID, d.FolderID, d.Kind, d.Title, d.Body, d.Position, d.CreatedAt, d.UpdatedAt, d.CustomTypeID, d.HTMLCSS, d.Direction, layoutString(d.Layout)); err != nil {
			return err
		}
		return initializeDocumentKind(ctx, tx, d.ID, d.Kind)
	})
	return d, err
}

func initializeDocumentKind(ctx context.Context, tx *sql.Tx, id string, kind model.DocumentKind) error {
	switch kind {
	case model.DocumentLetter:
		_, err := tx.ExecContext(ctx, `INSERT INTO letter_metadata
			(document_id, variant, sender, recipient, letter_date, subject, closing)
			VALUES (?, 'official', '', '', '', '', '') ON CONFLICT(document_id) DO NOTHING`, id)
		return err
	case model.DocumentStory:
		_, err := tx.ExecContext(ctx, `INSERT INTO story_outlines (document_id, plot, outline)
			VALUES (?, '', '') ON CONFLICT(document_id) DO NOTHING`, id)
		return err
	}
	return nil
}

func (s *Store) UpdateDocument(ctx context.Context, d model.Document, expected int) (model.Document, error) {
	var updated model.Document
	err := s.editDocument(ctx, d.ID, expected, func(tx *sql.Tx, current model.Document) error {
		if err := validateFolder(ctx, tx, current.ProjectID, d.FolderID); err != nil {
			return err
		}
		if d.Kind == "" {
			d.Kind = current.Kind
		} else if !model.IsValidDocumentKind(string(d.Kind)) {
			return failure(model.ErrValidation, "invalid document kind")
		}
		if d.Direction == "" {
			d.Direction = current.Direction
		} else {
			direction, ok := model.NormalizeDirection(d.Direction)
			if !ok {
				return failure(model.ErrValidation, "direction must be auto, rtl, or ltr")
			}
			d.Direction = direction
		}
		if err := validateContentType(ctx, tx, current.ProjectID, d.Kind, d.CustomTypeID); err != nil {
			return err
		}
		// A nil layout keeps the current one; an empty one removes it.
		layout := current.Layout
		if d.Layout != nil {
			layout = d.Layout
		}
		_, err := tx.ExecContext(ctx, `UPDATE documents SET folder_id = ?, title = ?, body = ?,
			position = ?, kind = ?, custom_type_id = ?, html_css = NULLIF(COALESCE(?, html_css), ''), direction = ?, layout = ? WHERE id = ?`,
			d.FolderID, d.Title, d.Body, d.Position, d.Kind, d.CustomTypeID, d.HTMLCSS, d.Direction, layoutString(layout), d.ID)
		if err != nil || current.Kind == d.Kind {
			return err
		}
		return initializeDocumentKind(ctx, tx, d.ID, d.Kind)
	}, &updated)
	return updated, err
}

func (s *Store) DeleteDocument(ctx context.Context, id string, expected int) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		d, err := getDocument(ctx, tx, id)
		if err != nil {
			return err
		}
		return markDeleted(ctx, tx, "documents", id, d.Version, expected)
	})
}

func (s *Store) editDocument(ctx context.Context, id string, expected int, edit func(*sql.Tx, model.Document) error, updated *model.Document) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		current, err := getDocument(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := checkVersion(current.Version, expected); err != nil {
			return err
		}
		if err := edit(tx, current); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE documents SET version = version + 1, updated_at = ? WHERE id = ?", timestamp(), id); err != nil {
			return err
		}
		*updated, err = getDocument(ctx, tx, id)
		return err
	})
}

func getLetter(ctx context.Context, db reader, id string) (model.LetterMetadata, error) {
	var m model.LetterMetadata
	err := db.QueryRowContext(ctx, visibleDocuments+`SELECT document_id, variant, sender, recipient, letter_date, subject, closing
		FROM letter_metadata WHERE document_id IN (SELECT id FROM visible_documents WHERE id = ?)`, id).
		Scan(&m.DocumentID, &m.Variant, &m.Sender, &m.Recipient, &m.LetterDate, &m.Subject, &m.Closing)
	return m, classify(err)
}

func saveLetter(ctx context.Context, tx *sql.Tx, m model.LetterMetadata) error {
	if m.LetterDate != "" {
		if _, err := time.Parse(time.DateOnly, m.LetterDate); err != nil {
			return failure(model.ErrValidation, "letter date must use YYYY-MM-DD")
		}
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO letter_metadata
		(document_id, variant, sender, recipient, letter_date, subject, closing) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(document_id) DO UPDATE SET variant = excluded.variant, sender = excluded.sender,
		recipient = excluded.recipient, letter_date = excluded.letter_date,
		subject = excluded.subject, closing = excluded.closing`,
		m.DocumentID, m.Variant, m.Sender, m.Recipient, m.LetterDate, m.Subject, m.Closing)
	return err
}

func getOutline(ctx context.Context, db reader, id string) (model.StoryOutline, error) {
	var o model.StoryOutline
	err := db.QueryRowContext(ctx, visibleDocuments+`SELECT document_id, plot, outline FROM story_outlines
		WHERE document_id IN (SELECT id FROM visible_documents WHERE id = ?)`, id).Scan(&o.DocumentID, &o.Plot, &o.Outline)
	return o, classify(err)
}

const sectionColumns = "id, document_id, kind, title, body, position, created_at, updated_at, deleted_at"

func scanSection(row scanner) (model.Section, error) {
	var s model.Section
	err := row.Scan(&s.ID, &s.DocumentID, &s.Kind, &s.Title, &s.Body, &s.Position, &s.CreatedAt, &s.UpdatedAt, &s.DeletedAt)
	return s, classify(err)
}

func listSections(ctx context.Context, db reader, id string) ([]model.Section, error) {
	return list(ctx, db, scanSection, visibleDocuments+"SELECT "+sectionColumns+` FROM sections
		WHERE deleted_at IS NULL AND document_id IN (SELECT id FROM visible_documents WHERE id = ?) ORDER BY position, id`, id)
}

func requireRow(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count == 0 {
		return classify(sql.ErrNoRows)
	}
	return err
}

func captureSnapshot(ctx context.Context, db reader, d model.Document) (model.DocumentSnapshot, error) {
	direction, ok := model.NormalizeDirection(d.Direction)
	if !ok {
		direction = model.DirectionAuto
	}
	snapshot := model.DocumentSnapshot{CustomTypeID: d.CustomTypeID, Kind: d.Kind, Title: d.Title, Body: d.Body, HTMLCSS: d.HTMLCSS, Direction: direction, Layout: d.Layout, StyleID: d.StyleID, Sections: []model.Section{}}
	switch d.Kind {
	case model.DocumentKindCustom:
		item, err := getContentType(ctx, db, *d.CustomTypeID)
		snapshot.CustomTypeName = item.Name
		return snapshot, err
	case model.DocumentLetter:
		letter, err := getLetter(ctx, db, d.ID)
		snapshot.Letter = &letter
		return snapshot, err
	case model.DocumentStory:
		outline, err := getOutline(ctx, db, d.ID)
		if err != nil {
			return snapshot, err
		}
		snapshot.Outline = &outline
		snapshot.Sections, err = listSections(ctx, db, d.ID)
		return snapshot, err
	}
	return snapshot, nil
}

func (s *Store) CreateSnapshot(ctx context.Context, id string, expected int, label string, source model.RevisionSource) (model.Revision, error) {
	var revision model.Revision
	err := s.write(ctx, func(tx *sql.Tx) error {
		d, err := getDocument(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := checkVersion(d.Version, expected); err != nil {
			return err
		}
		snapshot, err := captureSnapshot(ctx, tx, d)
		if err != nil {
			return err
		}
		raw, err := json.Marshal(snapshot)
		if err != nil {
			return err
		}
		revision = model.Revision{ID: uuid.NewString(), DocumentID: id, Version: d.Version,
			Label: label, Source: source, Snapshot: snapshot, CreatedAt: timestamp()}
		_, err = tx.ExecContext(ctx, "INSERT INTO revisions ("+revisionColumns+") VALUES (?, ?, ?, ?, ?, ?, ?)",
			revision.ID, revision.DocumentID, revision.Version, revision.Label, revision.Source, string(raw), revision.CreatedAt)
		return err
	})
	return revision, err
}

const revisionColumns = "id, document_id, version, label, source, snapshot_json, created_at"

func scanRevision(row scanner) (model.Revision, error) {
	var revision model.Revision
	var raw string
	if err := row.Scan(&revision.ID, &revision.DocumentID, &revision.Version, &revision.Label, &revision.Source, &raw, &revision.CreatedAt); err != nil {
		return revision, classify(err)
	}
	return revision, json.Unmarshal([]byte(raw), &revision.Snapshot)
}

func (s *Store) GetRevision(ctx context.Context, id string) (model.Revision, error) {
	return scanRevision(s.reader().QueryRowContext(ctx, "SELECT "+revisionColumns+" FROM revisions WHERE id = ?", id))
}

func (s *Store) ListRevisions(ctx context.Context, documentID string) ([]model.Revision, error) {
	return list(ctx, s.reader(), scanRevision, "SELECT "+revisionColumns+" FROM revisions WHERE document_id = ? ORDER BY created_at, id", documentID)
}
