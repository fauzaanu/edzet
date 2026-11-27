package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"fusedocs/internal/model"
	"github.com/google/uuid"
)

const visibleDocuments = visibleFolders + `, visible_documents AS (
	SELECT d.* FROM documents d JOIN projects p ON p.id = d.project_id
	WHERE d.deleted_at IS NULL AND p.deleted_at IS NULL
	AND (d.folder_id IS NULL OR EXISTS (SELECT 1 FROM visible_folders f WHERE f.id = d.folder_id))
) `

const documentColumns = recordColumns + ", project_id, folder_id, kind, title, body, style_id, position, custom_type_id, html_css"

func scanDocument(row scanner) (model.Document, error) {
	var d model.Document
	err := row.Scan(append(recordFields(&d.Record), &d.ProjectID, &d.FolderID, &d.Kind, &d.Title, &d.Body, &d.StyleID, &d.Position, &d.CustomTypeID, &d.HTMLCSS)...)
	return d, classify(err)
}

func getDocument(ctx context.Context, db reader, id string) (model.Document, error) {
	return scanDocument(db.QueryRowContext(ctx, visibleDocuments+"SELECT "+documentColumns+" FROM visible_documents WHERE id = ?", id))
}

func (s *Store) GetDocument(ctx context.Context, id string) (model.Document, error) {
	return getDocument(ctx, s.reader(), id)
}

func (s *Store) ListDocuments(ctx context.Context, projectID string, folderID *string) ([]model.Document, error) {
	return s.ListDocumentsByType(ctx, projectID, folderID, nil)
}

func (s *Store) ListDocumentsByType(ctx context.Context, projectID string, folderID, customTypeID *string) ([]model.Document, error) {
	return list(ctx, s.reader(), scanDocument, visibleDocuments+"SELECT "+documentColumns+
		" FROM visible_documents WHERE project_id = ? AND folder_id IS ? AND (? IS NULL OR custom_type_id = ?) ORDER BY position, id", projectID, folderID, customTypeID, customTypeID)
}

func (s *Store) CreateDocument(ctx context.Context, d model.Document) (model.Document, error) {
	d.Record = newRecord()
	err := s.write(ctx, func(tx *sql.Tx) error {
		if err := validateFolder(ctx, tx, d.ProjectID, d.FolderID); err != nil {
			return err
		}
		if err := validateStyle(ctx, tx, d.ProjectID, d.StyleID); err != nil {
			return err
		}
		if err := validateContentType(ctx, tx, d.ProjectID, d.Kind, d.CustomTypeID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO documents
			(id, project_id, folder_id, kind, title, body, style_id, position, version, created_at, updated_at, custom_type_id, html_css)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?, ?, NULLIF(?, ''))`,
			d.ID, d.ProjectID, d.FolderID, d.Kind, d.Title, d.Body, d.StyleID, d.Position, d.CreatedAt, d.UpdatedAt, d.CustomTypeID, d.HTMLCSS); err != nil {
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
	err := s.editDocument(ctx, d.ID, expected, "", func(tx *sql.Tx, current model.Document) error {
		if err := validateFolder(ctx, tx, current.ProjectID, d.FolderID); err != nil {
			return err
		}
		if err := validateStyle(ctx, tx, current.ProjectID, d.StyleID); err != nil {
			return err
		}
		if d.Kind == "" {
			d.Kind = current.Kind
		}
		if err := validateContentType(ctx, tx, current.ProjectID, d.Kind, d.CustomTypeID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE documents SET folder_id = ?, title = ?, body = ?, style_id = ?,
			position = ?, kind = ?, custom_type_id = ?, html_css = NULLIF(COALESCE(?, html_css), '') WHERE id = ?`,
			d.FolderID, d.Title, d.Body, d.StyleID, d.Position, d.Kind, d.CustomTypeID, d.HTMLCSS, d.ID)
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

func (s *Store) editDocument(ctx context.Context, id string, expected int, kind model.DocumentKind, edit func(*sql.Tx, model.Document) error, updated *model.Document) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		current, err := getDocument(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := checkVersion(current.Version, expected); err != nil {
			return err
		}
		if kind != "" && current.Kind != kind {
			return failure(model.ErrValidation, "operation requires a %s document", kind)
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

func (s *Store) GetLetter(ctx context.Context, id string) (model.LetterMetadata, error) {
	return getLetter(ctx, s.reader(), id)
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

func (s *Store) UpdateLetter(ctx context.Context, m model.LetterMetadata, expected int) (model.Document, error) {
	var updated model.Document
	err := s.editDocument(ctx, m.DocumentID, expected, model.DocumentLetter,
		func(tx *sql.Tx, _ model.Document) error { return saveLetter(ctx, tx, m) }, &updated)
	return updated, err
}

func getOutline(ctx context.Context, db reader, id string) (model.StoryOutline, error) {
	var o model.StoryOutline
	err := db.QueryRowContext(ctx, visibleDocuments+`SELECT document_id, plot, outline FROM story_outlines
		WHERE document_id IN (SELECT id FROM visible_documents WHERE id = ?)`, id).Scan(&o.DocumentID, &o.Plot, &o.Outline)
	return o, classify(err)
}

func (s *Store) GetOutline(ctx context.Context, id string) (model.StoryOutline, error) {
	return getOutline(ctx, s.reader(), id)
}

func (s *Store) UpdateOutline(ctx context.Context, o model.StoryOutline, expected int) (model.Document, error) {
	var updated model.Document
	err := s.editDocument(ctx, o.DocumentID, expected, model.DocumentStory, func(tx *sql.Tx, _ model.Document) error {
		_, err := tx.ExecContext(ctx, "UPDATE story_outlines SET plot = ?, outline = ? WHERE document_id = ?", o.Plot, o.Outline, o.DocumentID)
		return err
	}, &updated)
	return updated, err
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

func (s *Store) ListSections(ctx context.Context, id string) ([]model.Section, error) {
	return listSections(ctx, s.reader(), id)
}

func (s *Store) GetSection(ctx context.Context, id string) (model.Section, error) {
	return scanSection(s.reader().QueryRowContext(ctx, visibleDocuments+"SELECT "+sectionColumns+` FROM sections
		WHERE id = ? AND deleted_at IS NULL AND document_id IN (SELECT id FROM visible_documents)`, id))
}

func (s *Store) CreateSection(ctx context.Context, item model.Section, expected int) (model.Section, model.Document, error) {
	now := timestamp()
	item.ID, item.CreatedAt, item.UpdatedAt, item.DeletedAt = uuid.NewString(), now, now, nil
	var updated model.Document
	err := s.editDocument(ctx, item.DocumentID, expected, model.DocumentStory, func(tx *sql.Tx, _ model.Document) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO sections ("+sectionColumns+") VALUES (?, ?, ?, ?, ?, ?, ?, ?, NULL)",
			item.ID, item.DocumentID, item.Kind, item.Title, item.Body, item.Position, now, now)
		return err
	}, &updated)
	return item, updated, err
}

func (s *Store) UpdateSection(ctx context.Context, item model.Section, expected int) (model.Document, error) {
	var updated model.Document
	err := s.editDocument(ctx, item.DocumentID, expected, model.DocumentStory, func(tx *sql.Tx, _ model.Document) error {
		result, err := tx.ExecContext(ctx, `UPDATE sections SET kind = ?, title = ?, body = ?, position = ?, updated_at = ?
			WHERE id = ? AND document_id = ? AND deleted_at IS NULL`,
			item.Kind, item.Title, item.Body, item.Position, timestamp(), item.ID, item.DocumentID)
		return requireRow(result, err)
	}, &updated)
	return updated, err
}

func (s *Store) DeleteSection(ctx context.Context, documentID, id string, expected int) (model.Document, error) {
	var updated model.Document
	err := s.editDocument(ctx, documentID, expected, model.DocumentStory, func(tx *sql.Tx, _ model.Document) error {
		now := timestamp()
		result, err := tx.ExecContext(ctx, `UPDATE sections SET deleted_at = ?, updated_at = ?
			WHERE id = ? AND document_id = ? AND deleted_at IS NULL`, now, now, id, documentID)
		return requireRow(result, err)
	}, &updated)
	return updated, err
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
	snapshot := model.DocumentSnapshot{CustomTypeID: d.CustomTypeID, Kind: d.Kind, Title: d.Title, Body: d.Body, HTMLCSS: d.HTMLCSS, StyleID: d.StyleID, Sections: []model.Section{}}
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
