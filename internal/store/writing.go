package store

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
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

// documentSummaryColumnsQualified mirrors documentColumnsQualified without
// reading body, layout, or full html_css payloads from SQLite. A non-NULL
// html_css is projected as an empty non-nil string so callers checking
// d.HTMLCSS != nil remain accurate.
const documentSummaryColumnsQualified = "d.id, d.version, d.created_at, d.updated_at, d.deleted_at, d.project_id, d.folder_id, d.kind, d.title, '', d.style_id, d.position, d.custom_type_id, CASE WHEN d.html_css IS NOT NULL THEN '' ELSE NULL END, d.direction, NULL"

// DocumentVersionInfo carries lightweight metadata for a single visible
// document without loading its body, CSS, or layout JSON.
type DocumentVersionInfo struct {
	ID         string
	ProjectID  string
	FolderID   *string
	Kind       model.DocumentKind
	Title      string
	Version    int
	UpdatedAt  string
	Direction  model.DocumentDirection
	HasHTMLCSS bool
}

const documentColumnsQualified = "d.id, d.version, d.created_at, d.updated_at, d.deleted_at, d.project_id, d.folder_id, d.kind, d.title, d.body, d.style_id, d.position, d.custom_type_id, d.html_css, d.direction, d.layout"
const documentMetaColumnsQualified = "d.id, d.version, d.created_at, d.updated_at, d.deleted_at, d.project_id, d.folder_id, d.kind, d.title, d.style_id, d.position, d.custom_type_id, d.direction"

// Folder visibility uses plain LEFT JOINs instead of per-row WITH RECURSIVE
// CTEs. Vault folders are strictly 1-level (parent_id IS NULL); the optional
// parent join preserves store-level 2-level folder visibility tests without
// recursion.
const documentVisibleJoin = `LEFT JOIN folders fld ON fld.id = d.folder_id AND fld.deleted_at IS NULL
	LEFT JOIN folders pfld ON pfld.id = fld.parent_id AND pfld.deleted_at IS NULL`

const documentVisibleWhere = `d.deleted_at IS NULL AND p.deleted_at IS NULL
	AND (d.folder_id IS NULL OR (fld.id IS NOT NULL AND (fld.parent_id IS NULL OR (pfld.id IS NOT NULL AND pfld.parent_id IS NULL))))`

const documentVisibleCondition = `d.deleted_at IS NULL AND p.deleted_at IS NULL
	AND (d.folder_id IS NULL OR EXISTS (
		SELECT 1 FROM folders fld
		LEFT JOIN folders pfld ON pfld.id = fld.parent_id AND pfld.deleted_at IS NULL
		WHERE fld.id = d.folder_id AND fld.deleted_at IS NULL
		AND (fld.parent_id IS NULL OR (pfld.id IS NOT NULL AND pfld.parent_id IS NULL))
	))`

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

func scanDocumentMeta(row scanner) (model.Document, error) {
	var d model.Document
	err := row.Scan(append(recordFields(&d.Record), &d.ProjectID, &d.FolderID, &d.Kind, &d.Title, &d.StyleID, &d.Position, &d.CustomTypeID, &d.Direction)...)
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
	return scanDocument(db.QueryRowContext(ctx, "SELECT "+documentColumnsQualified+
		" FROM documents d JOIN projects p ON p.id = d.project_id "+documentVisibleJoin+
		" WHERE d.id = ?1 AND "+documentVisibleWhere, id))
}

func (s *Store) GetDocument(ctx context.Context, id string) (model.Document, error) {
	return getDocument(ctx, s.reader(), id)
}

func listDocumentsQuery(cols string, folderID *string) string {
	if folderID == nil {
		return "SELECT " + cols + ` FROM documents d JOIN projects p ON p.id = d.project_id
			WHERE d.project_id = ?1 AND d.folder_id IS NULL AND d.deleted_at IS NULL AND p.deleted_at IS NULL
			ORDER BY d.position, d.id`
	}
	return "SELECT " + cols + ` FROM documents d
		JOIN projects p ON p.id = d.project_id
		JOIN folders fld ON fld.id = d.folder_id AND fld.project_id = d.project_id AND fld.deleted_at IS NULL
		LEFT JOIN folders pfld ON pfld.id = fld.parent_id AND pfld.deleted_at IS NULL
		WHERE d.project_id = ?1 AND d.folder_id = ?2 AND d.deleted_at IS NULL AND p.deleted_at IS NULL
		AND (fld.parent_id IS NULL OR (pfld.id IS NOT NULL AND pfld.parent_id IS NULL))
		ORDER BY d.position, d.id`
}

func listProjectDocumentsQuery(cols string) string {
	return "SELECT " + cols + ` FROM documents d
		JOIN projects p ON p.id = d.project_id
		LEFT JOIN folders f ON f.id = d.folder_id AND f.project_id = ?1 AND f.parent_id IS NULL AND f.deleted_at IS NULL
		WHERE d.project_id = ?1 AND d.deleted_at IS NULL AND p.deleted_at IS NULL
		AND (d.folder_id IS NULL OR f.id IS NOT NULL)
		ORDER BY d.folder_id IS NOT NULL, f.position, d.folder_id, d.position, d.id`
}

func (s *Store) ListDocuments(ctx context.Context, projectID string, folderID *string) ([]model.Document, error) {
	if folderID == nil {
		return list(ctx, s.reader(), scanDocument, listDocumentsQuery(documentColumnsQualified, nil), projectID)
	}
	return list(ctx, s.reader(), scanDocument, listDocumentsQuery(documentColumnsQualified, folderID), projectID, *folderID)
}

// ListDocumentMeta lists visible documents in a folder without reading body,
// html_css, or layout blobs from SQLite.
func (s *Store) ListDocumentMeta(ctx context.Context, projectID string, folderID *string) ([]model.Document, error) {
	if folderID == nil {
		return list(ctx, s.reader(), scanDocumentMeta, listDocumentsQuery(documentMetaColumnsQualified, nil), projectID)
	}
	return list(ctx, s.reader(), scanDocumentMeta, listDocumentsQuery(documentMetaColumnsQualified, folderID), projectID, *folderID)
}

// ListProjectDocuments returns, in one query, every document a project shows
// in its sidebar: the documents at its root, then those of each top-level
// folder in folder order. It is ListDocuments for the root and for every
// folder, concatenated.
func (s *Store) ListProjectDocuments(ctx context.Context, projectID string) ([]model.Document, error) {
	return list(ctx, s.reader(), scanDocument, listProjectDocumentsQuery(documentColumnsQualified), projectID)
}

// ListProjectDocumentMeta lists every visible sidebar document of a project
// without reading body, html_css, or layout blobs from SQLite.
func (s *Store) ListProjectDocumentMeta(ctx context.Context, projectID string) ([]model.Document, error) {
	return list(ctx, s.reader(), scanDocumentMeta, listProjectDocumentsQuery(documentMetaColumnsQualified), projectID)
}

// ListProjectDocumentSummaries lists every sidebar-visible document of a
// project without loading document bodies, layout JSON, or CSS payloads, while
// preserving whether html_css is set (non-nil empty string).
func (s *Store) ListProjectDocumentSummaries(ctx context.Context, projectID string) ([]model.Document, error) {
	return list(ctx, s.reader(), scanDocument, listProjectDocumentsQuery(documentSummaryColumnsQualified), projectID)
}

// GetDocumentVersion returns lightweight metadata for a single visible
// document without loading its body from SQLite.
func (s *Store) GetDocumentVersion(ctx context.Context, id string) (DocumentVersionInfo, error) {
	var info DocumentVersionInfo
	var hasCSS int
	err := s.reader().QueryRowContext(ctx,
		"SELECT d.id, d.project_id, d.folder_id, d.kind, d.title, d.version, d.updated_at, d.direction, CASE WHEN d.html_css IS NOT NULL THEN 1 ELSE 0 END FROM documents d JOIN projects p ON p.id = d.project_id "+documentVisibleJoin+" WHERE d.id = ?1 AND "+documentVisibleWhere,
		id).
		Scan(&info.ID, &info.ProjectID, &info.FolderID, &info.Kind, &info.Title, &info.Version, &info.UpdatedAt, &info.Direction, &hasCSS)
	if err == nil {
		info.HasHTMLCSS = hasCSS != 0
		if normalized, ok := model.NormalizeDirection(info.Direction); ok {
			info.Direction = normalized
		} else {
			info.Direction = model.DirectionAuto
		}
	}
	return info, classify(err)
}

// ListSiblingVersions returns the id -> version map for visible sibling
// documents in a folder without loading document bodies.
func (s *Store) ListSiblingVersions(ctx context.Context, projectID string, folderID *string) (map[string]int, error) {
	var rows *sql.Rows
	var err error
	if folderID == nil {
		rows, err = s.reader().QueryContext(ctx, listDocumentsQuery("d.id, d.version", nil), projectID)
	} else {
		rows, err = s.reader().QueryContext(ctx, listDocumentsQuery("d.id, d.version", folderID), projectID, *folderID)
	}
	if err != nil {
		return nil, classify(err)
	}
	defer rows.Close()
	versions := make(map[string]int)
	for rows.Next() {
		var id string
		var version int
		if err := rows.Scan(&id, &version); err != nil {
			return nil, classify(err)
		}
		versions[id] = version
	}
	return versions, classify(rows.Err())
}

// NextDocumentPosition returns max(position)+1 (or 0 if empty) for visible
// sibling documents without loading document bodies.
func (s *Store) NextDocumentPosition(ctx context.Context, projectID string, folderID *string) (int, error) {
	var next int
	var err error
	if folderID == nil {
		err = s.reader().QueryRowContext(ctx, `SELECT COALESCE(MAX(d.position) + 1, 0)
			FROM documents d JOIN projects p ON p.id = d.project_id
			WHERE d.project_id = ?1 AND d.folder_id IS NULL AND d.deleted_at IS NULL AND p.deleted_at IS NULL`, projectID).Scan(&next)
	} else {
		err = s.reader().QueryRowContext(ctx, `SELECT COALESCE(MAX(d.position) + 1, 0)
			FROM documents d
			JOIN projects p ON p.id = d.project_id
			JOIN folders fld ON fld.id = d.folder_id AND fld.project_id = d.project_id AND fld.deleted_at IS NULL
			LEFT JOIN folders pfld ON pfld.id = fld.parent_id AND pfld.deleted_at IS NULL
			WHERE d.project_id = ?1 AND d.folder_id = ?2 AND d.deleted_at IS NULL AND p.deleted_at IS NULL
			AND (fld.parent_id IS NULL OR (pfld.id IS NOT NULL AND pfld.parent_id IS NULL))`, projectID, *folderID).Scan(&next)
	}
	return next, classify(err)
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

// NowTimestamp returns a canonical UTC store timestamp for callers preparing
// serialized vault payloads outside a write transaction.
func NowTimestamp() string { return timestamp() }

func updateDocumentTx(ctx context.Context, tx *sql.Tx, current, d model.Document, expected int, now string) (model.Document, error) {
	if err := validateFolder(ctx, tx, current.ProjectID, d.FolderID); err != nil {
		return model.Document{}, err
	}
	if d.Kind == "" {
		d.Kind = current.Kind
	} else if !model.IsValidDocumentKind(string(d.Kind)) {
		return model.Document{}, failure(model.ErrValidation, "invalid document kind")
	}
	if d.Direction == "" {
		d.Direction = current.Direction
	} else {
		direction, ok := model.NormalizeDirection(d.Direction)
		if !ok {
			return model.Document{}, failure(model.ErrValidation, "direction must be auto, rtl, or ltr")
		}
		d.Direction = direction
	}
	if err := validateContentType(ctx, tx, current.ProjectID, d.Kind, d.CustomTypeID); err != nil {
		return model.Document{}, err
	}
	// A nil layout keeps the current one; an empty one removes it.
	layout := current.Layout
	if d.Layout != nil {
		layout = d.Layout
	}
	row, err := scanDocument(tx.QueryRowContext(ctx, `UPDATE documents SET folder_id = ?, title = ?, body = ?,
		position = ?, kind = ?, custom_type_id = ?, html_css = NULLIF(COALESCE(?, html_css), ''), direction = ?, layout = ?,
		version = version + 1, updated_at = ? WHERE id = ? AND version = ? RETURNING `+documentColumns,
		d.FolderID, d.Title, d.Body, d.Position, d.Kind, d.CustomTypeID, d.HTMLCSS, d.Direction, layoutString(layout), now, d.ID, expected))
	if err != nil || current.Kind == d.Kind {
		return row, err
	}
	if err := initializeDocumentKind(ctx, tx, d.ID, d.Kind); err != nil {
		return model.Document{}, err
	}
	return row, nil
}

func (s *Store) UpdateDocument(ctx context.Context, d model.Document, expected int) (model.Document, error) {
	var updated model.Document
	err := s.editDocument(ctx, d.ID, expected, func(tx *sql.Tx, current model.Document, now string) (model.Document, error) {
		return updateDocumentTx(ctx, tx, current, d, expected, now)
	}, &updated)
	return updated, err
}

// UpdateDocumentFrom updates a document using an already-loaded current row,
// eliminating a duplicate GetDocument SELECT inside the write transaction.
// When updatedAt is non-empty it is stored verbatim so pre-serialized vault
// files match SQLite's updated_at timestamp.
func (s *Store) UpdateDocumentFrom(ctx context.Context, current, d model.Document, expected int, updatedAt string) (model.Document, error) {
	if err := checkVersion(current.Version, expected); err != nil {
		return model.Document{}, err
	}
	if updatedAt == "" {
		updatedAt = timestamp()
	}
	var updated model.Document
	err := s.write(ctx, func(tx *sql.Tx) error {
		row, err := updateDocumentTx(ctx, tx, current, d, expected, updatedAt)
		if errors.Is(err, model.ErrNotFound) {
			// A concurrent writer outside the caller's lock may have bumped the
			// version or soft-deleted the row; resolve the exact error.
			fresh, readErr := getDocument(ctx, tx, d.ID)
			if readErr != nil {
				return readErr
			}
			return checkVersion(fresh.Version, expected)
		}
		if err != nil {
			return err
		}
		updated = row
		return nil
	})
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

func (s *Store) editDocument(ctx context.Context, id string, expected int, edit func(*sql.Tx, model.Document, string) (model.Document, error), updated *model.Document) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		current, err := getDocument(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := checkVersion(current.Version, expected); err != nil {
			return err
		}
		*updated, err = edit(tx, current, timestamp())
		return err
	})
}

func getLetter(ctx context.Context, db reader, id string) (model.LetterMetadata, error) {
	var m model.LetterMetadata
	err := db.QueryRowContext(ctx, `SELECT l.document_id, l.variant, l.sender, l.recipient, l.letter_date, l.subject, l.closing
		FROM letter_metadata l JOIN documents d ON d.id = l.document_id JOIN projects p ON p.id = d.project_id `+documentVisibleJoin+`
		WHERE l.document_id = ?1 AND `+documentVisibleWhere, id).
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
	err := db.QueryRowContext(ctx, `SELECT o.document_id, o.plot, o.outline
		FROM story_outlines o JOIN documents d ON d.id = o.document_id JOIN projects p ON p.id = d.project_id `+documentVisibleJoin+`
		WHERE o.document_id = ?1 AND `+documentVisibleWhere, id).Scan(&o.DocumentID, &o.Plot, &o.Outline)
	return o, classify(err)
}

const sectionColumns = "id, document_id, kind, title, body, position, created_at, updated_at, deleted_at"
const sectionColumnsQualified = "s.id, s.document_id, s.kind, s.title, s.body, s.position, s.created_at, s.updated_at, s.deleted_at"

func scanSection(row scanner) (model.Section, error) {
	var s model.Section
	err := row.Scan(&s.ID, &s.DocumentID, &s.Kind, &s.Title, &s.Body, &s.Position, &s.CreatedAt, &s.UpdatedAt, &s.DeletedAt)
	return s, classify(err)
}

func listSections(ctx context.Context, db reader, id string) ([]model.Section, error) {
	return list(ctx, db, scanSection, "SELECT "+sectionColumnsQualified+` FROM sections s
		JOIN documents d ON d.id = s.document_id JOIN projects p ON p.id = d.project_id `+documentVisibleJoin+`
		WHERE s.deleted_at IS NULL AND s.document_id = ?1 AND `+documentVisibleWhere+` ORDER BY s.position, s.id`, id)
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

// Snapshot retention limits per document.
const (
	MaxManualRevisions       = 100
	MaxAutoRevisions         = 60
	MinRetainedAutoRevisions = 6
	MaxRevisionBytesDefault  = 16 << 20
	MaxRevisionBytesSheet    = 64 << 20
	MaxRevisionBytesCanvas   = 64 << 20
)

// snapshotGzipPrefix marks gzip-compressed revision snapshots stored inside the
// TEXT CHECK (json_valid(snapshot_json)) column as a valid UTF-8 JSON string
// ("edzet:gz:<base64>"). Legacy uncompressed rows are JSON objects ("{...}")
// and read back transparently.
const snapshotGzipPrefix = `"edzet:gz:`

func encodeSnapshotJSON(raw []byte) string {
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	if _, err := gw.Write(raw); err != nil {
		return string(raw)
	}
	if err := gw.Close(); err != nil {
		return string(raw)
	}
	b64Len := base64.StdEncoding.EncodedLen(buf.Len())
	encodedLen := len(snapshotGzipPrefix) + b64Len + 1
	if encodedLen >= len(raw) {
		return string(raw)
	}
	encoded := make([]byte, encodedLen)
	copy(encoded, snapshotGzipPrefix)
	base64.StdEncoding.Encode(encoded[len(snapshotGzipPrefix):], buf.Bytes())
	encoded[encodedLen-1] = '"'
	return string(encoded)
}

func decodeSnapshotJSON(raw []byte) ([]byte, error) {
	if len(raw) > len(snapshotGzipPrefix)+1 &&
		bytes.HasPrefix(raw, []byte(snapshotGzipPrefix)) &&
		raw[len(raw)-1] == '"' {
		b64 := raw[len(snapshotGzipPrefix) : len(raw)-1]
		gzBytes := make([]byte, base64.StdEncoding.DecodedLen(len(b64)))
		n, err := base64.StdEncoding.Decode(gzBytes, b64)
		if err != nil {
			return nil, err
		}
		gr, err := gzip.NewReader(bytes.NewReader(gzBytes[:n]))
		if err != nil {
			return nil, err
		}
		defer gr.Close()
		return io.ReadAll(gr)
	}
	if len(raw) >= 2 && raw[0] == 0x1f && raw[1] == 0x8b {
		gr, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			return nil, err
		}
		defer gr.Close()
		return io.ReadAll(gr)
	}
	return raw, nil
}

// SnapshotDigest encodes snapshot to canonical JSON and returns its SHA-256
// hex digest and byte length.
func SnapshotDigest(snapshot model.DocumentSnapshot) (string, int64, []byte, error) {
	raw, err := json.Marshal(snapshot)
	if err != nil {
		return "", 0, nil, err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), int64(len(raw)), raw, nil
}

// DocumentSnapshotHash computes the canonical snapshot SHA-256 hash for d
// without creating a revision row.
func (s *Store) DocumentSnapshotHash(ctx context.Context, d model.Document) (string, error) {
	snapshot, err := captureSnapshot(ctx, s.reader(), d)
	if err != nil {
		return "", err
	}
	hash, _, _, err := SnapshotDigest(snapshot)
	return hash, err
}

func normalizeTools(tools []string) ([]string, string, error) {
	var clean []string
	for _, t := range tools {
		t = strings.TrimSpace(t)
		if t == "" || slices.Contains(clean, t) {
			continue
		}
		clean = append(clean, t)
	}
	if len(clean) == 0 {
		return nil, "[]", nil
	}
	raw, err := json.Marshal(clean)
	if err != nil {
		return nil, "[]", err
	}
	return clean, string(raw), nil
}

func (s *Store) CreateSnapshot(ctx context.Context, id string, expected int, label string, source model.RevisionSource) (model.Revision, error) {
	return s.CreateSnapshotWithMeta(ctx, id, expected, model.RevisionMeta{
		Label:  label,
		Source: source,
		Kind:   model.RevisionKindManual,
	})
}

func (s *Store) CreateSnapshotWithMeta(ctx context.Context, id string, expected int, meta model.RevisionMeta) (model.Revision, error) {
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
		hash, byteSize, raw, err := SnapshotDigest(snapshot)
		if err != nil {
			return err
		}
		source := meta.Source
		if source == "" {
			source = model.RevisionUser
		}
		kind := meta.Kind
		if kind == "" {
			kind = model.RevisionKindManual
		}
		tools, toolsJSON, err := normalizeTools(meta.Tools)
		if err != nil {
			return err
		}
		createdAt := meta.CreatedAt
		if createdAt == "" {
			createdAt = timestamp()
		}
		revision = model.Revision{
			ID:          uuid.NewString(),
			DocumentID:  id,
			Version:     d.Version,
			Label:       meta.Label,
			Source:      source,
			Kind:        kind,
			RunID:       meta.RunID,
			ThreadID:    meta.ThreadID,
			ParentRunID: meta.ParentRunID,
			Harness:     meta.Harness,
			Model:       meta.Model,
			Summary:     meta.Summary,
			Tools:       tools,
			ContentHash: hash,
			ByteSize:    byteSize,
			Snapshot:    snapshot,
			CreatedAt:   createdAt,
		}
		storedSnapshot := encodeSnapshotJSON(raw)
		_, err = tx.ExecContext(ctx, "INSERT INTO revisions ("+revisionColumns+") VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
			revision.ID, revision.DocumentID, revision.Version, revision.Label, revision.Source, storedSnapshot, revision.CreatedAt,
			revision.Kind, revision.RunID, revision.ThreadID, revision.ParentRunID, revision.Harness, revision.Model, revision.Summary,
			toolsJSON, revision.ContentHash, revision.ByteSize)
		if err != nil {
			return err
		}
		return pruneRevisions(ctx, tx, id, d.Kind)
	})
	return revision, err
}

func pruneRevisions(ctx context.Context, tx *sql.Tx, documentID string, docKind model.DocumentKind) error {
	type revRow struct {
		id       string
		kind     model.RevisionKind
		byteSize int64
	}
	rows, err := tx.QueryContext(ctx, `SELECT id, kind, byte_size FROM revisions WHERE document_id = ? ORDER BY created_at DESC, id DESC`, documentID)
	if err != nil {
		return err
	}
	var manuals, autos []revRow
	for rows.Next() {
		var r revRow
		if err := rows.Scan(&r.id, &r.kind, &r.byteSize); err != nil {
			_ = rows.Close()
			return err
		}
		if r.kind == model.RevisionKindManual {
			manuals = append(manuals, r)
		} else {
			autos = append(autos, r)
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	_ = rows.Close()

	var drop []string
	if len(manuals) > MaxManualRevisions {
		for _, r := range manuals[MaxManualRevisions:] {
			drop = append(drop, r.id)
		}
		manuals = manuals[:MaxManualRevisions]
	}
	if len(autos) > MaxAutoRevisions {
		for _, r := range autos[MaxAutoRevisions:] {
			drop = append(drop, r.id)
		}
		autos = autos[:MaxAutoRevisions]
	}
	byteCap := int64(MaxRevisionBytesDefault)
	switch docKind {
	case model.DocumentSpreadsheet:
		byteCap = MaxRevisionBytesSheet
	case model.DocumentCanvas, model.DocumentDesign:
		byteCap = MaxRevisionBytesCanvas
	}
	var totalBytes int64
	for _, r := range manuals {
		totalBytes += r.byteSize
	}
	for _, r := range autos {
		totalBytes += r.byteSize
	}
	for len(autos) > MinRetainedAutoRevisions && totalBytes > byteCap {
		oldest := autos[len(autos)-1]
		autos = autos[:len(autos)-1]
		totalBytes -= oldest.byteSize
		drop = append(drop, oldest.id)
	}
	if len(drop) == 0 {
		return nil
	}
	placeholders := make([]string, len(drop))
	args := make([]any, len(drop))
	for i, id := range drop {
		placeholders[i] = "?"
		args[i] = id
	}
	_, err = tx.ExecContext(ctx, "DELETE FROM revisions WHERE id IN ("+strings.Join(placeholders, ",")+")", args...)
	return err
}

const revisionColumns = "id, document_id, version, label, source, snapshot_json, created_at, kind, run_id, thread_id, parent_run_id, harness, model, summary, tools_json, content_hash, byte_size"
const revisionSummaryColumns = "id, document_id, version, label, source, created_at, kind, run_id, thread_id, parent_run_id, harness, model, summary, tools_json, content_hash, byte_size"

func decodeToolsJSON(raw string) []string {
	if raw == "" || raw == "[]" {
		return nil
	}
	var tools []string
	if err := json.Unmarshal([]byte(raw), &tools); err != nil || len(tools) == 0 {
		return nil
	}
	return tools
}

func scanRevision(row scanner) (model.Revision, error) {
	var revision model.Revision
	var raw []byte
	var toolsRaw string
	if err := row.Scan(
		&revision.ID, &revision.DocumentID, &revision.Version, &revision.Label, &revision.Source, &raw, &revision.CreatedAt,
		&revision.Kind, &revision.RunID, &revision.ThreadID, &revision.ParentRunID, &revision.Harness, &revision.Model, &revision.Summary,
		&toolsRaw, &revision.ContentHash, &revision.ByteSize,
	); err != nil {
		return revision, classify(err)
	}
	revision.Tools = decodeToolsJSON(toolsRaw)
	if revision.Kind == "" {
		revision.Kind = model.RevisionKindManual
	}
	decoded, err := decodeSnapshotJSON(raw)
	if err != nil {
		return revision, err
	}
	return revision, json.Unmarshal(decoded, &revision.Snapshot)
}

func scanRevisionSummary(row scanner) (model.RevisionSummary, error) {
	var summary model.RevisionSummary
	var toolsRaw string
	if err := row.Scan(
		&summary.ID, &summary.DocumentID, &summary.Version, &summary.Label, &summary.Source, &summary.CreatedAt,
		&summary.Kind, &summary.RunID, &summary.ThreadID, &summary.ParentRunID, &summary.Harness, &summary.Model, &summary.Summary,
		&toolsRaw, &summary.ContentHash, &summary.ByteSize,
	); err != nil {
		return summary, classify(err)
	}
	summary.Tools = decodeToolsJSON(toolsRaw)
	if summary.Kind == "" {
		summary.Kind = model.RevisionKindManual
	}
	return summary, nil
}

func (s *Store) GetRevision(ctx context.Context, id string) (model.Revision, error) {
	return scanRevision(s.reader().QueryRowContext(ctx, "SELECT "+revisionColumns+" FROM revisions WHERE id = ?", id))
}

func (s *Store) ListRevisions(ctx context.Context, documentID string) ([]model.Revision, error) {
	return list(ctx, s.reader(), scanRevision, "SELECT "+revisionColumns+" FROM revisions WHERE document_id = ? ORDER BY created_at, rowid", documentID)
}

// ListRevisionSummaries lists a document's revisions newest-first without
// reading snapshot_json from SQLite.
func (s *Store) ListRevisionSummaries(ctx context.Context, documentID string) ([]model.RevisionSummary, error) {
	return list(ctx, s.reader(), scanRevisionSummary, "SELECT "+revisionSummaryColumns+" FROM revisions WHERE document_id = ? ORDER BY created_at DESC, rowid DESC", documentID)
}

// LatestRevisionSummary returns the most recent revision metadata for a
// document without loading snapshot_json.
func (s *Store) LatestRevisionSummary(ctx context.Context, documentID string) (model.RevisionSummary, bool, error) {
	summary, err := scanRevisionSummary(s.reader().QueryRowContext(ctx, "SELECT "+revisionSummaryColumns+" FROM revisions WHERE document_id = ? ORDER BY created_at DESC, rowid DESC LIMIT 1", documentID))
	if errors.Is(err, model.ErrNotFound) {
		return model.RevisionSummary{}, false, nil
	}
	if err != nil {
		return model.RevisionSummary{}, false, err
	}
	return summary, true, nil
}

// ListRunRevisions returns revision summaries associated with any of runIDs
// (matching run_id or parent_run_id). When documentID is non-empty, results
// are scoped to that document.
func (s *Store) ListRunRevisions(ctx context.Context, documentID string, runIDs []string) ([]model.RevisionSummary, error) {
	clean := make([]string, 0, len(runIDs))
	for _, id := range runIDs {
		id = strings.TrimSpace(id)
		if id != "" && !slices.Contains(clean, id) {
			clean = append(clean, id)
		}
	}
	if len(clean) == 0 {
		return []model.RevisionSummary{}, nil
	}
	placeholders := make([]string, len(clean))
	for i := range clean {
		placeholders[i] = "?"
	}
	inClause := strings.Join(placeholders, ",")
	args := make([]any, 0, 2+2*len(clean))
	var query string
	if documentID != "" {
		query = "SELECT " + revisionSummaryColumns + " FROM revisions WHERE run_id <> '' AND run_id IN (" + inClause + ") AND document_id = ?" +
			" UNION SELECT " + revisionSummaryColumns + " FROM revisions WHERE parent_run_id <> '' AND parent_run_id IN (" + inClause + ") AND document_id = ?" +
			" ORDER BY created_at ASC, id ASC"
		for _, id := range clean {
			args = append(args, id)
		}
		args = append(args, documentID)
		for _, id := range clean {
			args = append(args, id)
		}
		args = append(args, documentID)
	} else {
		query = "SELECT " + revisionSummaryColumns + " FROM revisions WHERE run_id <> '' AND run_id IN (" + inClause + ")" +
			" UNION SELECT " + revisionSummaryColumns + " FROM revisions WHERE parent_run_id <> '' AND parent_run_id IN (" + inClause + ")" +
			" ORDER BY created_at ASC, id ASC"
		for _, id := range clean {
			args = append(args, id)
		}
		for _, id := range clean {
			args = append(args, id)
		}
	}
	return list(ctx, s.reader(), scanRevisionSummary, query, args...)
}
