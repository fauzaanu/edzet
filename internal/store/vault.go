package store

import (
	"context"
	"errors"
	"time"

	"edzet/internal/model"
	"github.com/google/uuid"
)

type VaultEntry struct {
	ID, ProjectID, Path, Key, Hash, Direction string
	Directory, HTMLCSSIndexed, LayoutIndexed  bool
}

func (s *Store) VaultRoots(ctx context.Context) (map[string]string, error) {
	rows, err := s.reader().QueryContext(ctx, "SELECT project_id, path FROM vault_roots")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[string]string{}
	for rows.Next() {
		var id, path string
		if err := rows.Scan(&id, &path); err != nil {
			return nil, err
		}
		result[id] = path
	}
	return result, rows.Err()
}

func (s *Store) SetVaultRoot(ctx context.Context, id, path string, managed bool) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO vault_roots(project_id, path, managed) VALUES(?, ?, ?)
		ON CONFLICT(project_id) DO UPDATE SET path = excluded.path`, id, path, managed)
	return err
}

func (s *Store) IsManagedVaultRoot(ctx context.Context, id string) (bool, error) {
	var managed bool
	err := s.reader().QueryRowContext(ctx, "SELECT managed FROM vault_roots WHERE project_id=?", id).Scan(&managed)
	return managed, classify(err)
}

func (s *Store) RemoveVaultRoot(ctx context.Context, id string) error {
	_, err := s.tx.ExecContext(ctx, "DELETE FROM vault_roots WHERE project_id = ?", id)
	return err
}

// VaultRoot returns the vault folder path for a single project.
func (s *Store) VaultRoot(ctx context.Context, projectID string) (string, error) {
	var path string
	err := s.reader().QueryRowContext(ctx, "SELECT path FROM vault_roots WHERE project_id = ?", projectID).Scan(&path)
	return path, classify(err)
}

// VaultEntryByID returns the indexed vault entry for a single document or folder by primary key.
func (s *Store) VaultEntryByID(ctx context.Context, id string) (VaultEntry, error) {
	var e VaultEntry
	err := s.reader().QueryRowContext(ctx, "SELECT id, project_id, path, directory, file_key, hash FROM vault_entries WHERE id = ?", id).
		Scan(&e.ID, &e.ProjectID, &e.Path, &e.Directory, &e.Key, &e.Hash)
	return e, classify(err)
}

// VaultDocumentEntry returns the indexed file for a single live document.
func (s *Store) VaultDocumentEntry(ctx context.Context, project, id string) (VaultEntry, error) {
	e := VaultEntry{ID: id, ProjectID: project}
	err := s.reader().QueryRowContext(ctx, "SELECT path, file_key, hash FROM vault_entries WHERE project_id = ? AND id = ? AND directory = 0", project, id).Scan(&e.Path, &e.Key, &e.Hash)
	return e, err
}

func (s *Store) VaultEntries(ctx context.Context, project string) ([]VaultEntry, error) {
	return list(ctx, s.reader(), func(row scanner) (VaultEntry, error) {
		var e VaultEntry
		err := row.Scan(&e.ID, &e.ProjectID, &e.Path, &e.Directory, &e.Key, &e.Hash, &e.HTMLCSSIndexed, &e.Direction, &e.LayoutIndexed)
		return e, err
	}, `SELECT e.id, e.project_id, e.path, e.directory, e.file_key, e.hash, d.html_css IS NOT NULL, COALESCE(d.direction, 'auto'), d.layout IS NOT NULL
		FROM vault_entries e LEFT JOIN documents d ON d.id = e.id AND e.directory = 0
		WHERE e.project_id = ? ORDER BY e.path`, project)
}

func (s *Store) SetVaultEntry(ctx context.Context, e VaultEntry) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO vault_entries(id, project_id, path, directory, file_key, hash)
		VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT(id) DO UPDATE SET project_id=excluded.project_id,
		path=excluded.path, directory=excluded.directory, file_key=excluded.file_key, hash=excluded.hash`,
		e.ID, e.ProjectID, e.Path, e.Directory, e.Key, e.Hash)
	return err
}

func (s *Store) RemoveVaultEntry(ctx context.Context, id string) error {
	_, err := s.tx.ExecContext(ctx, "DELETE FROM vault_entries WHERE id = ?", id)
	return err
}

func (s *Store) ImportVaultFolder(ctx context.Context, f model.Folder) (model.Folder, error) {
	if f.ID == "" {
		return s.CreateFolder(ctx, f)
	}
	_, err := s.tx.ExecContext(ctx, `UPDATE folders SET parent_id = ?, name = ?, deleted_at = NULL,
		version = version + 1, updated_at = ? WHERE id = ? AND project_id = ?`,
		f.ParentID, f.Name, timestamp(), f.ID, f.ProjectID)
	if err != nil {
		return model.Folder{}, err
	}
	return s.GetFolder(ctx, f.ID)
}

func (s *Store) HideVaultEntry(ctx context.Context, e VaultEntry) error {
	table := "documents"
	if e.Directory {
		table = "folders"
	}
	now := timestamp()
	_, err := s.tx.ExecContext(ctx, "UPDATE "+table+" SET deleted_at=?, updated_at=?, version=version+1 WHERE id=? AND deleted_at IS NULL", now, now, e.ID)
	if err != nil {
		return err
	}
	return s.RemoveVaultEntry(ctx, e.ID)
}

// ImportVaultDocument takes its identity and timestamps from the file when
// possible. Copies with a UUID already used elsewhere receive a local identity.
func (s *Store) ImportVaultDocument(ctx context.Context, d model.Document, preferredID string, details *model.DocumentSnapshot) (model.Document, error) {
	var current model.Document
	if d.ID == "" {
		if id, err := uuid.Parse(preferredID); err == nil {
			d.ID = id.String()
		}
	}
	if d.ID != "" {
		var err error
		current, err = scanDocument(s.tx.QueryRowContext(ctx, "SELECT "+documentColumns+" FROM documents WHERE id = ?", d.ID))
		if err != nil && !errors.Is(err, model.ErrNotFound) {
			return model.Document{}, err
		}
		if current.ID != "" && (current.ProjectID != d.ProjectID || (d.Version == 0 && current.DeletedAt == nil)) {
			d.ID, current = "", model.Document{}
		}
	}
	if d.ID == "" {
		d.ID = uuid.NewString()
	}
	// Writing styles are retired. Mirror a legacy style_id only while its row
	// exists, as the foreign key requires; the file keeps its value either way.
	if d.StyleID != nil {
		var found bool
		if err := s.tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM style_profiles WHERE id = ?)", *d.StyleID).Scan(&found); err != nil {
			return model.Document{}, err
		}
		if !found {
			d.StyleID = nil
		}
	}
	d.Kind = model.NormalizeDocumentKind(string(d.Kind))
	if err := validateContentType(ctx, s.tx, d.ProjectID, d.Kind, d.CustomTypeID); err != nil {
		if !errors.Is(err, model.ErrValidation) {
			return model.Document{}, err
		}
		d.Kind, d.CustomTypeID = model.DocumentNote, nil
	}
	d.CreatedAt = vaultTime(d.CreatedAt, current.CreatedAt)
	d.UpdatedAt = vaultTime(d.UpdatedAt, "")
	if current.ID != "" {
		d.Position = current.Position
	}
	direction, ok := model.NormalizeDirection(d.Direction)
	if !ok {
		direction = model.DirectionAuto
	}
	d.Direction = direction
	layout := d.Layout
	_, err := s.tx.ExecContext(ctx, `INSERT INTO documents
		(id, project_id, folder_id, kind, title, body, style_id, position, version, created_at, updated_at, custom_type_id, html_css, direction, layout)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?, ?, NULLIF(?, ''), ?, ?)
		ON CONFLICT(id) DO UPDATE SET folder_id=excluded.folder_id, kind=excluded.kind, title=excluded.title,
		body=excluded.body, style_id=excluded.style_id, custom_type_id=excluded.custom_type_id, html_css=excluded.html_css,
		direction=excluded.direction, layout=excluded.layout, version=documents.version+1, created_at=excluded.created_at, updated_at=excluded.updated_at, deleted_at=NULL`,
		d.ID, d.ProjectID, d.FolderID, d.Kind, d.Title, d.Body, d.StyleID, d.Position, d.CreatedAt, d.UpdatedAt, d.CustomTypeID, d.HTMLCSS, d.Direction, layoutString(layout))
	if err != nil {
		return model.Document{}, err
	}
	if err := initializeDocumentKind(ctx, s.tx, d.ID, d.Kind); err != nil {
		return model.Document{}, err
	}
	if details != nil {
		details.Kind = d.Kind
		if err := s.importVaultDetails(ctx, d.ID, *details); err != nil {
			return model.Document{}, err
		}
	}
	return s.GetDocument(ctx, d.ID)
}

func (s *Store) importVaultDetails(ctx context.Context, id string, details model.DocumentSnapshot) error {
	if details.Kind == model.DocumentLetter && details.Letter != nil {
		return applySnapshotDetails(ctx, s.tx, id, details, false)
	}
	if details.Kind != model.DocumentStory || details.Outline == nil {
		return nil
	}
	if _, err := s.tx.ExecContext(ctx, "UPDATE story_outlines SET plot=?, outline=? WHERE document_id=?", details.Outline.Plot, details.Outline.Outline, id); err != nil {
		return err
	}
	now := timestamp()
	if _, err := s.tx.ExecContext(ctx, "UPDATE sections SET deleted_at=?, updated_at=? WHERE document_id=? AND deleted_at IS NULL", now, now, id); err != nil {
		return err
	}
	for position, item := range details.Sections {
		result, err := s.tx.ExecContext(ctx, `UPDATE sections SET kind=?, title=?, body=?, position=?, updated_at=?, deleted_at=NULL
			WHERE id=? AND document_id=?`, item.Kind, item.Title, item.Body, position, now, item.ID, id)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if count == 0 {
			if _, err := s.tx.ExecContext(ctx, "INSERT INTO sections ("+sectionColumns+") VALUES (?, ?, ?, ?, ?, ?, ?, ?, NULL)",
				uuid.NewString(), id, item.Kind, item.Title, item.Body, position, now, now); err != nil {
				return err
			}
		}
	}
	return nil
}

func vaultTime(value, fallback string) string {
	if _, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return value
	}
	if fallback != "" {
		return fallback
	}
	return timestamp()
}

func (s *Store) SetVaultFolderName(ctx context.Context, id, name string) error {
	_, err := s.tx.ExecContext(ctx, "UPDATE folders SET name=? WHERE id=?", name, id)
	return err
}
