package store

import (
	"context"
	"database/sql"
	"encoding/json"

	"edzet/internal/model"
)

const projectColumns = recordColumns + ", name, default_style_id"

func scanProject(row scanner) (model.Project, error) {
	var p model.Project
	err := row.Scan(append(recordFields(&p.Record), &p.Name, &p.DefaultStyleID)...)
	return p, classify(err)
}

func getProject(ctx context.Context, db reader, id string) (model.Project, error) {
	return scanProject(db.QueryRowContext(ctx, "SELECT "+projectColumns+" FROM projects WHERE id = ? AND deleted_at IS NULL", id))
}

func (s *Store) GetProject(ctx context.Context, id string) (model.Project, error) {
	return getProject(ctx, s.reader(), id)
}

func (s *Store) ListProjects(ctx context.Context) ([]model.Project, error) {
	return list(ctx, s.reader(), scanProject, "SELECT "+projectColumns+" FROM projects WHERE deleted_at IS NULL ORDER BY name, id")
}

// FileChatCounts applies the linked chat dialog's filters in one project-wide query.
func (s *Store) FileChatCounts(ctx context.Context, projectID string) (map[string]int, error) {
	rows, err := s.reader().QueryContext(ctx, `SELECT document_id, COUNT(*) FROM chat_threads
 WHERE project_id = ? AND document_id <> '' AND relation = 'chat' AND archived_at IS NULL
 GROUP BY document_id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := make(map[string]int)
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		counts[id] = n
	}
	return counts, rows.Err()
}

// ProjectCounts uses the same visibility rules as the file tree and chat history.
// Count chats separately so a project with N files and M chats never produces N*M rows.
func (s *Store) ProjectCounts(ctx context.Context, ids []string) (map[string]model.ProjectCounts, error) {
	result := make(map[string]model.ProjectCounts, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	data, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rows, err := s.reader().QueryContext(ctx, `WITH RECURSIVE requested AS (SELECT value AS id FROM json_each(?)),
        scoped_folders AS (
            SELECT f.id FROM folders f JOIN projects p ON p.id = f.project_id
            WHERE f.project_id IN (SELECT id FROM requested) AND f.parent_id IS NULL AND f.deleted_at IS NULL AND p.deleted_at IS NULL
            UNION ALL
            SELECT child.id FROM folders child JOIN scoped_folders parent ON child.parent_id = parent.id
            WHERE child.deleted_at IS NULL
        ),
        files AS (
            SELECT d.project_id,
                COUNT(*) FILTER (WHERE d.kind NOT IN ('presentation', 'spreadsheet', 'browser', 'canvas','design')) AS docs,
                COUNT(*) FILTER (WHERE d.kind = 'presentation') AS slides,
                COUNT(*) FILTER (WHERE d.kind = 'spreadsheet') AS sheets,
                COUNT(*) FILTER (WHERE d.kind = 'browser') AS browsers,
                COUNT(*) FILTER (WHERE d.kind = 'canvas') AS canvases, COUNT(*) FILTER (WHERE d.kind = 'design') AS designs
            FROM documents d JOIN projects p ON p.id = d.project_id
            WHERE d.project_id IN (SELECT id FROM requested) AND d.deleted_at IS NULL AND p.deleted_at IS NULL
              AND (d.folder_id IS NULL OR d.folder_id IN (SELECT id FROM scoped_folders))
            GROUP BY d.project_id
        )
        SELECT p.id, COALESCE(f.docs, 0), COALESCE(f.slides, 0), COALESCE(f.sheets, 0), COALESCE(f.browsers, 0), COALESCE(f.canvases, 0), COALESCE(f.designs,0),
            (SELECT COUNT(*) FROM chat_threads t WHERE t.project_id = p.id
                AND t.relation = 'chat' AND t.archived_at IS NULL)
        FROM projects p LEFT JOIN files f ON f.project_id = p.id
        WHERE p.deleted_at IS NULL AND p.id IN (SELECT id FROM requested)`, string(data))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var count model.ProjectCounts
		if err := rows.Scan(&id, &count.Documents, &count.Presentations, &count.Spreadsheets, &count.Browsers, &count.Canvases, &count.Designs, &count.Chats); err != nil {
			return nil, err
		}
		result[id] = count
	}
	return result, rows.Err()
}

func (s *Store) CreateProject(ctx context.Context, p model.Project) (model.Project, error) {
	p.Record = newRecord()
	p.DefaultStyleID = nil
	err := s.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO projects
			(id, name, version, created_at, updated_at) VALUES (?, ?, 1, ?, ?)`,
			p.ID, p.Name, p.CreatedAt, p.UpdatedAt)
		return err
	})
	return p, err
}

func (s *Store) UpdateProject(ctx context.Context, p model.Project, expected int) (model.Project, error) {
	var updated model.Project
	err := s.write(ctx, func(tx *sql.Tx) error {
		current, err := getProject(ctx, tx, p.ID)
		if err != nil {
			return err
		}
		if err := checkVersion(current.Version, expected); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE projects SET name = ?,
			version = version + 1, updated_at = ? WHERE id = ?`, p.Name, timestamp(), p.ID); err != nil {
			return err
		}
		updated, err = getProject(ctx, tx, p.ID)
		return err
	})
	return updated, err
}

// Only internal table constants are passed to markDeleted.
func markDeleted(ctx context.Context, tx *sql.Tx, table, id string, version, expected int) error {
	if err := checkVersion(version, expected); err != nil {
		return err
	}
	now := timestamp()
	_, err := tx.ExecContext(ctx, "UPDATE "+table+" SET deleted_at = ?, updated_at = ?, version = version + 1 WHERE id = ?", now, now, id)
	return err
}

// A folder is visible only if the project and every ancestor are visible.
// All reads of folders and folder-scoped documents use this same definition.
const visibleFolders = `WITH RECURSIVE visible_folders AS (
	SELECT f.* FROM folders f JOIN projects p ON p.id = f.project_id
	WHERE f.parent_id IS NULL AND f.deleted_at IS NULL AND p.deleted_at IS NULL
	UNION ALL
	SELECT child.* FROM folders child JOIN visible_folders parent ON child.parent_id = parent.id
	WHERE child.deleted_at IS NULL
) `

const folderColumns = recordColumns + ", project_id, parent_id, name, position"
const folderColumnsQualified = "f.id, f.version, f.created_at, f.updated_at, f.deleted_at, f.project_id, f.parent_id, f.name, f.position"

func scanFolder(row scanner) (model.Folder, error) {
	var f model.Folder
	err := row.Scan(append(recordFields(&f.Record), &f.ProjectID, &f.ParentID, &f.Name, &f.Position)...)
	return f, classify(err)
}

func getFolder(ctx context.Context, db reader, id string) (model.Folder, error) {
	return scanFolder(db.QueryRowContext(ctx, "SELECT "+folderColumnsQualified+`
		FROM folders f JOIN projects p ON p.id = f.project_id
		WHERE f.id = ?1 AND f.deleted_at IS NULL AND p.deleted_at IS NULL
		AND (f.parent_id IS NULL OR EXISTS (
			WITH RECURSIVE anc(id, parent_id) AS (
				SELECT id, parent_id FROM folders WHERE id = f.parent_id AND deleted_at IS NULL
				UNION ALL
				SELECT pf.id, pf.parent_id FROM folders pf JOIN anc a ON pf.id = a.parent_id WHERE pf.deleted_at IS NULL
			)
			SELECT 1 FROM anc WHERE parent_id IS NULL
		))`, id))
}

func (s *Store) GetFolder(ctx context.Context, id string) (model.Folder, error) {
	return getFolder(ctx, s.reader(), id)
}

func (s *Store) ListFolders(ctx context.Context, projectID string, parentID *string) ([]model.Folder, error) {
	if parentID == nil {
		return list(ctx, s.reader(), scanFolder, "SELECT "+folderColumnsQualified+`
			FROM folders f JOIN projects p ON p.id = f.project_id
			WHERE f.project_id = ?1 AND f.parent_id IS NULL AND f.deleted_at IS NULL AND p.deleted_at IS NULL
			ORDER BY f.position, f.id`, projectID)
	}
	return list(ctx, s.reader(), scanFolder, `WITH RECURSIVE anc(id, parent_id) AS (
			SELECT f.id, f.parent_id FROM folders f JOIN projects p ON p.id = f.project_id
			WHERE f.id = ?2 AND f.project_id = ?1 AND f.deleted_at IS NULL AND p.deleted_at IS NULL
			UNION ALL
			SELECT pf.id, pf.parent_id FROM folders pf JOIN anc a ON pf.id = a.parent_id WHERE pf.deleted_at IS NULL
		)
		SELECT `+folderColumnsQualified+` FROM folders f
		WHERE f.project_id = ?1 AND f.parent_id = ?2 AND f.deleted_at IS NULL
		AND EXISTS (SELECT 1 FROM anc WHERE parent_id IS NULL)
		ORDER BY f.position, f.id`, projectID, *parentID)
}

func validateFolder(ctx context.Context, db reader, projectID string, folderID *string) error {
	if folderID == nil {
		_, err := getProject(ctx, db, projectID)
		return err
	}
	folder, err := getFolder(ctx, db, *folderID)
	if err != nil {
		return err
	}
	if folder.ProjectID != projectID {
		return failure(model.ErrValidation, "folder must belong to the project")
	}
	return nil
}

func (s *Store) CreateFolder(ctx context.Context, f model.Folder) (model.Folder, error) {
	f.Record = newRecord()
	err := s.write(ctx, func(tx *sql.Tx) error {
		if err := validateFolder(ctx, tx, f.ProjectID, f.ParentID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO folders
			(id, project_id, parent_id, name, position, version, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, 1, ?, ?)`, f.ID, f.ProjectID, f.ParentID, f.Name, f.Position, f.CreatedAt, f.UpdatedAt)
		return err
	})
	return f, err
}

func (s *Store) UpdateFolder(ctx context.Context, f model.Folder, expected int) (model.Folder, error) {
	var updated model.Folder
	err := s.write(ctx, func(tx *sql.Tx) error {
		current, err := getFolder(ctx, tx, f.ID)
		if err != nil {
			return err
		}
		if err := checkVersion(current.Version, expected); err != nil {
			return err
		}
		if err := validateFolder(ctx, tx, current.ProjectID, f.ParentID); err != nil {
			return err
		}
		if f.ParentID != nil {
			var cycle bool
			err := tx.QueryRowContext(ctx, `WITH RECURSIVE ancestors AS (
				SELECT id, parent_id FROM folders WHERE id = ?
				UNION ALL SELECT f.id, f.parent_id FROM folders f JOIN ancestors a ON f.id = a.parent_id
			) SELECT EXISTS(SELECT 1 FROM ancestors WHERE id = ?)`, *f.ParentID, f.ID).Scan(&cycle)
			if err != nil {
				return err
			}
			if cycle {
				return failure(model.ErrValidation, "folder move would create a cycle")
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE folders SET parent_id = ?, name = ?, position = ?,
			version = version + 1, updated_at = ? WHERE id = ?`, f.ParentID, f.Name, f.Position, timestamp(), f.ID); err != nil {
			return err
		}
		updated, err = getFolder(ctx, tx, f.ID)
		return err
	})
	return updated, err
}

func (s *Store) DeleteFolder(ctx context.Context, id string, expected int) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		f, err := getFolder(ctx, tx, id)
		if err != nil {
			return err
		}
		return markDeleted(ctx, tx, "folders", id, f.Version, expected)
	})
}

// DescendantIDs reports visible descendants before a folder or project is hidden.
// A nil root includes the entire project.
func (s *Store) DescendantIDs(ctx context.Context, projectID string, root *string) ([]string, []string, error) {
	const subtree = `WITH RECURSIVE project_folders AS (
		SELECT f.id, f.parent_id FROM folders f JOIN projects p ON p.id = f.project_id
		WHERE f.project_id = ?1 AND f.parent_id IS NULL AND f.deleted_at IS NULL AND p.deleted_at IS NULL
		UNION ALL
		SELECT child.id, child.parent_id FROM folders child JOIN project_folders parent ON child.parent_id = parent.id
		WHERE child.deleted_at IS NULL
	), subtree(id) AS (
		SELECT id FROM project_folders WHERE (?2 IS NULL OR id = ?2)
		UNION SELECT f.id FROM project_folders f JOIN subtree parent ON f.parent_id = parent.id
	) `
	scanID := func(row scanner) (string, error) { var id string; err := row.Scan(&id); return id, err }
	var folders, documents []string
	err := s.readTx(ctx, func(tx *sql.Tx) error {
		var err error
		folders, err = list(ctx, tx, scanID, subtree+"SELECT id FROM subtree ORDER BY id", projectID, root)
		if err != nil {
			return err
		}
		documents, err = list(ctx, tx, scanID, subtree+`SELECT d.id FROM documents d JOIN projects p ON p.id = d.project_id
			WHERE d.project_id = ?1 AND d.deleted_at IS NULL AND p.deleted_at IS NULL
			AND ((?2 IS NULL AND d.folder_id IS NULL) OR d.folder_id IN (SELECT id FROM subtree))
			ORDER BY d.id`, projectID, root)
		return err
	})
	return folders, documents, err
}
