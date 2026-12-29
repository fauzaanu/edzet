package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"edzet/internal/model"
)

// SavedSnapshotForDocument builds a snapshot from an already-loaded document
// without re-fetching the document row. Non-letter/story/custom kinds require
// zero SQLite queries.
func (s *Store) SavedSnapshotForDocument(ctx context.Context, d model.Document) (model.DocumentSnapshot, error) {
	return captureSnapshot(ctx, s.reader(), d)
}

// SavedSnapshot reads the complete aggregate inside one read-only SQLite
// WAL snapshot so it never blocks on or contends with concurrent writers.
func (s *Store) SavedSnapshot(ctx context.Context, id string) (model.DocumentSnapshot, error) {
	var snapshot model.DocumentSnapshot
	err := s.readTx(ctx, func(tx *sql.Tx) error {
		d, err := getDocument(ctx, tx, id)
		if err != nil {
			return err
		}
		snapshot, err = captureSnapshot(ctx, tx, d)
		return err
	})
	return snapshot, err
}

func (s *Store) ApplyTemplate(ctx context.Context, request model.TemplateApplication) (model.Document, error) {
	var result model.Document
	err := s.write(ctx, func(tx *sql.Tx) error {
		scoped := &Store{tx: tx}
		template, err := scoped.Templates().Get(ctx, request.TemplateID)
		if err != nil {
			return err
		}
		if template.ProjectID != nil && *template.ProjectID != request.ProjectID {
			return failure(model.ErrValidation, "template must be shared or belong to the project")
		}
		var snapshot model.DocumentSnapshot
		if err := json.Unmarshal(template.Content, &snapshot); err != nil {
			return err
		}
		if request.Title != nil {
			snapshot.Title = *request.Title
		}
		result, err = scoped.CreateDocument(ctx, model.Document{
			ProjectID: request.ProjectID, FolderID: request.FolderID, Position: request.Position,
			Kind: snapshot.Kind, Title: snapshot.Title, Body: snapshot.Body, HTMLCSS: snapshot.HTMLCSS, Direction: snapshot.Direction, Layout: snapshot.Layout,
		})
		if err != nil {
			return err
		}
		return applySnapshotDetails(ctx, tx, result.ID, snapshot, false)
	})
	return result, err
}

func (s *Store) RestoreRevision(ctx context.Context, request model.RestoreRequest) (model.Document, [2]string, error) {
	var result model.Document
	var revisionIDs [2]string
	err := s.write(ctx, func(tx *sql.Tx) error {
		scoped := &Store{tx: tx}
		revision, err := scoped.GetRevision(ctx, request.RevisionID)
		if err != nil {
			return err
		}
		if revision.DocumentID != request.ID {
			return failure(model.ErrValidation, "revision belongs to a different document")
		}
		currentDoc, err := getDocument(ctx, tx, request.ID)
		if err != nil {
			return err
		}
		if err := checkVersion(currentDoc.Version, request.Version); err != nil {
			return err
		}
		currentSnap, err := captureSnapshot(ctx, tx, currentDoc)
		if err != nil {
			return err
		}
		currentHash, _, _, err := SnapshotDigest(currentSnap)
		if err != nil {
			return err
		}
		var exists int
		err = tx.QueryRowContext(ctx, "SELECT 1 FROM revisions WHERE document_id = ? AND content_hash = ? LIMIT 1", request.ID, currentHash).Scan(&exists)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if errors.Is(err, sql.ErrNoRows) {
			before, err := scoped.CreateSnapshotWithMeta(ctx, request.ID, request.Version, model.RevisionMeta{
				Label:  "Before restore",
				Source: model.RevisionRestore,
				Kind:   model.RevisionKindRestoreBefore,
			})
			if err != nil {
				return err
			}
			revisionIDs[0] = before.ID
		}
		err = scoped.editDocument(ctx, request.ID, request.Version, func(tx *sql.Tx, current model.Document, now string) (model.Document, error) {
			snapshot := revision.Snapshot
			if err := validateContentType(ctx, tx, current.ProjectID, snapshot.Kind, snapshot.CustomTypeID); err != nil {
				return model.Document{}, err
			}
			direction, ok := model.NormalizeDirection(snapshot.Direction)
			if !ok {
				direction = model.DirectionAuto
			}
			// Revisions from before layouts restore without one.
			layout := snapshot.Layout
			row, err := scanDocument(tx.QueryRowContext(ctx,
				"UPDATE documents SET title = ?, body = ?, kind = ?, custom_type_id = ?, html_css = NULLIF(?, ''), direction = ?, layout = ?, version = version + 1, updated_at = ? WHERE id = ? RETURNING "+documentColumns,
				snapshot.Title, snapshot.Body, snapshot.Kind, snapshot.CustomTypeID, snapshot.HTMLCSS, direction, layoutString(layout), now, current.ID))
			if err != nil {
				return model.Document{}, err
			}
			if err := initializeDocumentKind(ctx, tx, current.ID, snapshot.Kind); err != nil {
				return model.Document{}, err
			}
			if err := applySnapshotDetails(ctx, tx, current.ID, snapshot, true); err != nil {
				return model.Document{}, err
			}
			return row, nil
		}, &result)
		return err
	})
	return result, revisionIDs, err
}

func applySnapshotDetails(ctx context.Context, tx *sql.Tx, id string, snapshot model.DocumentSnapshot, restore bool) error {
	switch snapshot.Kind {
	case model.DocumentLetter:
		letter := *snapshot.Letter
		letter.DocumentID = id
		return saveLetter(ctx, tx, letter)
	case model.DocumentStory:
		if _, err := tx.ExecContext(ctx, "UPDATE story_outlines SET plot = ?, outline = ? WHERE document_id = ?", snapshot.Outline.Plot, snapshot.Outline.Outline, id); err != nil {
			return err
		}
		now := timestamp()
		if restore {
			if _, err := tx.ExecContext(ctx, "UPDATE sections SET deleted_at = ?, updated_at = ? WHERE document_id = ? AND deleted_at IS NULL", now, now, id); err != nil {
				return err
			}
		}
		for position, section := range snapshot.Sections {
			if restore {
				result, err := tx.ExecContext(ctx, `UPDATE sections SET kind = ?, title = ?, body = ?, position = ?,
     updated_at = ?, deleted_at = NULL WHERE id = ? AND document_id = ?`,
					section.Kind, section.Title, section.Body, position, now, section.ID, id)
				if err := requireRow(result, err); err != nil {
					return err
				}
			} else {
				record := newRecord()
				if _, err := tx.ExecContext(ctx, "INSERT INTO sections ("+sectionColumns+") VALUES (?, ?, ?, ?, ?, ?, ?, ?, NULL)",
					record.ID, id, section.Kind, section.Title, section.Body, position, now, now); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// CopyDetails copies the legacy letter, outline and section rows of one
// document to another, so a duplicate keeps everything its source holds.
func (s *Store) CopyDetails(ctx context.Context, from, to string) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		source, err := getDocument(ctx, tx, from)
		if err != nil {
			return err
		}
		snapshot, err := captureSnapshot(ctx, tx, source)
		if err != nil {
			return err
		}
		return applySnapshotDetails(ctx, tx, to, snapshot, false)
	})
}
