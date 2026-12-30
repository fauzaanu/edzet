// Package store owns the SQLite connection and persistence for an Edzet workspace.
package store

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"edzet/internal/legacy"
	"edzet/internal/model"
	"github.com/google/uuid"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

//go:embed migrations/001_initial.sql
var initialMigration string

//go:embed migrations/002_custom_types.sql
var customTypesMigration string

//go:embed migrations/003_vault.sql
var vaultMigration string

//go:embed migrations/004_template_starters.sql
var templateStartersMigration string

//go:embed migrations/005_ai_usage.sql
var aiUsageMigration string

//go:embed migrations/006_html_design.sql
var htmlDesignMigration string

//go:embed migrations/007_document_direction.sql
var documentDirectionMigration string

//go:embed migrations/009_document_kinds.sql
var documentKindsMigration string

//go:embed migrations/010_extensible_kinds.sql
var extensibleKindsMigration string

//go:embed migrations/011_chat_threads.sql
var chatThreadsMigration string

//go:embed migrations/012_document_layout.sql
var documentLayoutMigration string

//go:embed migrations/013_revision_metadata.sql
var revisionMetadataMigration string

//go:embed migrations/014_chat_schedules.sql
var chatSchedulesMigration string

//go:embed migrations/015_schedule_document.sql
var scheduleDocumentMigration string

//go:embed migrations/017_performance_indexes.sql
var performanceIndexesMigration string

//go:embed migrations/019_chat_schedules_v2.sql
var chatSchedulesV2Migration string

//go:embed migrations/020_unlinked_chats.sql
var unlinkedChatsMigration string

const (
	schemaVersion = 20
	databaseName  = "workspace.sqlite"
)

type Store struct {
	db     *sql.DB
	readDB *sql.DB
	tx     *sql.Tx
	dir    string
}

// Dir returns the absolute app-data directory that backs this store.
func (s *Store) Dir() string {
	if s == nil {
		return ""
	}
	return s.dir
}

func (s *Store) reader() reader {
	if s.tx != nil {
		return s.tx
	}
	if s.readDB != nil {
		return s.readDB
	}
	return s.db
}

// Atomic provides a transaction-scoped store. The callback must return any
// command error and must not retain the scoped store after returning.
func (s *Store) Atomic(ctx context.Context, fn func(*Store) error) error {
	if s.tx != nil {
		return failure(model.ErrValidation, "nested workspace transactions are unavailable")
	}
	return s.write(ctx, func(tx *sql.Tx) error { return fn(&Store{db: s.db, readDB: s.readDB, tx: tx, dir: s.dir}) })
}

func readPoolMaxOpenConns() int {
	return min(max(runtime.NumCPU(), 4), 12)
}

func DefaultDirectory() (string, error) {
	if dir := legacy.Getenv("DATA_DIR"); dir != "" {
		return dir, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return legacy.Directory(dir, databaseName), nil
}

// Open takes a dedicated workspace directory, creating it if needed. The
// workspace owner holds the returned store for its entire lifetime.
func Open(ctx context.Context, dir string) (*Store, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	if err := restrictMode(dir, true); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, databaseName)
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		if err := restrictMode(path+suffix, false); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := file.Close(); err != nil {
		return nil, err
	}

	writeQuery := url.Values{}
	writeQuery.Set("_txlock", "immediate")
	for _, pragma := range []string{
		"busy_timeout(5000)",
		"foreign_keys(1)",
		"journal_mode(WAL)",
		"synchronous(NORMAL)",
		"temp_store(MEMORY)",
		"cache_size(-16000)",
	} {
		writeQuery.Add("_pragma", pragma)
	}
	db, err := sql.Open("sqlite", sqliteFileURI(path, writeQuery))
	if err != nil {
		return nil, err
	}
	// Serialize in-process writes through one connection so concurrent writers
	// queue cleanly in Go rather than contending on SQLite locks.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	s := &Store{db: db, dir: dir}
	if err := s.migrate(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("open workspace: %w", err)
	}
	if err := repairSearchIndex(ctx, db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("open workspace: %w", err)
	}

	// Open a dedicated concurrent read-only WAL connection pool after migrations
	// and WAL initialization finish. Intentionally omit journal_mode(WAL) here
	// so opening new pooled reader connections never contends for a write lock.
	readQuery := url.Values{}
	readQuery.Set("_query_only", "1")
	for _, pragma := range []string{
		"busy_timeout(5000)",
		"foreign_keys(1)",
		"temp_store(MEMORY)",
		"cache_size(-4000)",
	} {
		readQuery.Add("_pragma", pragma)
	}
	readDB, err := sql.Open("sqlite", sqliteFileURI(path, readQuery))
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("open workspace reader pool: %w", err)
	}
	maxReaders := readPoolMaxOpenConns()
	readDB.SetMaxOpenConns(maxReaders)
	readDB.SetMaxIdleConns(min(maxReaders, 4))
	if err := readDB.PingContext(ctx); err != nil {
		_ = readDB.Close()
		_ = db.Close()
		return nil, fmt.Errorf("open workspace reader pool: %w", err)
	}
	s.readDB = readDB
	return s, nil
}

func restrictMode(path string, directory bool) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if directory && info.IsDir() {
		return os.Chmod(path, 0700)
	}
	if !directory && info.Mode().IsRegular() {
		return os.Chmod(path, 0600)
	}
	return fmt.Errorf("unexpected workspace file type: %s", path)
}

// sqliteFileURI builds a SQLite URI DSN per https://www.sqlite.org/uri.html.
// Windows drive paths require a leading slash (file:///C:/...) so SQLite does
// not parse the drive letter as a URI authority, and UNC paths require an
// empty authority (file:////server/share/...) because SQLite rejects any
// authority other than "" or "localhost".
func sqliteFileURI(path string, query url.Values) string {
	rawQuery := query.Encode()
	if path == ":memory:" {
		return (&url.URL{Scheme: "file", Opaque: ":memory:", RawQuery: rawQuery}).String()
	}
	slashed := filepath.ToSlash(path)
	if hasWindowsDrivePrefix(slashed) || strings.HasPrefix(slashed, `\\`) {
		slashed = strings.ReplaceAll(slashed, `\`, "/")
	}
	u := url.URL{Scheme: "file", RawQuery: rawQuery}
	switch {
	case strings.HasPrefix(slashed, "//"):
		u.Path = slashed
	case strings.HasPrefix(slashed, "/"):
		u.Path = slashed
	case hasWindowsDrivePrefix(slashed):
		u.Path = "/" + slashed
	default:
		u.OmitHost = true
		u.Path = slashed
	}
	return u.String()
}

func hasWindowsDrivePrefix(path string) bool {
	if len(path) < 2 {
		return false
	}
	drive := path[0]
	isAlpha := (drive >= 'A' && drive <= 'Z') || (drive >= 'a' && drive <= 'z')
	if !isAlpha || path[1] != ':' {
		return false
	}
	return len(path) == 2 || path[2] == '/' || path[2] == '\\'
}

func (s *Store) Close() error {
	var err error
	// Close readers before the writer so SQLite can cleanly checkpoint WAL on
	// the final read-write connection close.
	if s.readDB != nil {
		err = errors.Join(err, s.readDB.Close())
	}
	if s.db != nil {
		err = errors.Join(err, s.db.Close())
	}
	return err
}

func (s *Store) GetWorkspace(ctx context.Context) (model.Workspace, error) {
	var workspace model.Workspace
	err := s.reader().QueryRowContext(ctx, "PRAGMA user_version").Scan(&workspace.SchemaVersion)
	workspace.Ready = err == nil && workspace.SchemaVersion == schemaVersion
	return workspace, err
}

func (s *Store) migrate(ctx context.Context) (result error) {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	// Rebuilding documents must leave the child tables and their references intact.
	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
		return err
	}
	defer func() {
		_, restoreErr := conn.ExecContext(context.WithoutCancel(ctx), "PRAGMA foreign_keys = ON")
		result = errors.Join(result, restoreErr)
	}()
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	return migrateSchema(ctx, tx)
}

func migrateSchema(ctx context.Context, tx *sql.Tx) error {
	var version int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	switch version {
	case schemaVersion:
		if err := ensureScheduleV2Columns(ctx, tx); err != nil {
			return err
		}
		return tx.Commit()
	case 0:
		if _, err := tx.ExecContext(ctx, initialMigration); err != nil {
			return err
		}
		if err := seed(ctx, tx); err != nil {
			return err
		}
		fallthrough
	case 1:
		if _, err := tx.ExecContext(ctx, customTypesMigration); err != nil {
			return err
		}
		fallthrough
	case 2:
		if _, err := tx.ExecContext(ctx, vaultMigration); err != nil {
			return err
		}
		fallthrough
	case 3:
		if _, err := tx.ExecContext(ctx, templateStartersMigration); err != nil {
			return err
		}
		fallthrough
	case 4:
		if _, err := tx.ExecContext(ctx, aiUsageMigration); err != nil {
			return err
		}
		fallthrough
	case 5:
		if _, err := tx.ExecContext(ctx, htmlDesignMigration); err != nil {
			return err
		}
		fallthrough
	case 6:
		if err := migrateEnglishSeeds(ctx, tx); err != nil {
			return err
		}
		fallthrough
	case 7:
		hasDirection, err := hasColumn(ctx, tx, "documents", "direction")
		if err != nil {
			return err
		}
		if !hasDirection {
			if _, err := tx.ExecContext(ctx, documentDirectionMigration); err != nil {
				return err
			}
		}
		fallthrough
	case 8:
		if _, err := tx.ExecContext(ctx, documentSearchMigration); err != nil {
			return err
		}
		fallthrough
	case 9:
		// The rebuild drops the search triggers with the old table, so the
		// search migration runs again to restore and repopulate them.
		for _, migration := range []string{documentKindsMigration, documentSearchMigration} {
			if _, err := tx.ExecContext(ctx, migration); err != nil {
				return err
			}
		}
		fallthrough
	case 10:
		if _, err := tx.ExecContext(ctx, extensibleKindsMigration); err != nil {
			return err
		}
		fallthrough
	case 11:
		if _, err := tx.ExecContext(ctx, chatThreadsMigration); err != nil {
			return err
		}
		fallthrough
	case 12:
		hasLayout, err := hasColumn(ctx, tx, "documents", "layout")
		if err != nil {
			return err
		}
		if !hasLayout {
			if _, err := tx.ExecContext(ctx, documentLayoutMigration); err != nil {
				return err
			}
		}
		fallthrough
	case 13:
		hasKind, err := hasColumn(ctx, tx, "revisions", "kind")
		if err != nil {
			return err
		}
		if !hasKind {
			if _, err := tx.ExecContext(ctx, revisionMetadataMigration); err != nil {
				return err
			}
		}
		fallthrough
	case 14:
		if _, err := tx.ExecContext(ctx, chatSchedulesMigration); err != nil {
			return err
		}
		fallthrough
	case 15:
		hasDocument, err := hasColumn(ctx, tx, "chat_schedules", "document_id")
		if err != nil {
			return err
		}
		if !hasDocument {
			if _, err := tx.ExecContext(ctx, scheduleDocumentMigration); err != nil {
				return err
			}
		}
		fallthrough
	case 16:
		if _, err := tx.ExecContext(ctx, canvasSearchMigration); err != nil {
			return err
		}
		fallthrough
	case 17:
		if _, err := tx.ExecContext(ctx, performanceIndexesMigration); err != nil {
			return err
		}
		fallthrough
	case 18:
		if _, err := tx.ExecContext(ctx, chatSchedulesV2Migration); err != nil {
			return err
		}
		if err := ensureScheduleV2Columns(ctx, tx); err != nil {
			return err
		}
		fallthrough
	case 19:
		if err := ensureScheduleV2Columns(ctx, tx); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, unlinkedChatsMigration); err != nil {
			return err
		}
	default:
		return failure(model.ErrUnavailable, "unsupported workspace schema version %d", version)
	}
	rows, err := tx.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return err
	}
	if rows.Next() {
		_ = rows.Close()
		return failure(model.ErrValidation, "workspace migration found invalid foreign keys")
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", schemaVersion)); err != nil {
		return err
	}
	return tx.Commit()
}

func hasColumn(ctx context.Context, tx *sql.Tx, table, column string) (bool, error) {
	rows, err := tx.QueryContext(ctx, "PRAGMA table_info("+table+")")
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, colType string
		var notNull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			return false, err
		}
		if name == column {
			return true, nil
		}
	}
	return false, rows.Err()
}

func ensureScheduleV2Columns(ctx context.Context, tx *sql.Tx) error {
	cols := []struct {
		table  string
		column string
		ddl    string
	}{
		{"chat_threads", "scheduled_chain_depth", "ALTER TABLE chat_threads ADD COLUMN scheduled_chain_depth INTEGER NOT NULL DEFAULT 0"},
		{"chat_schedules", "chain_depth", "ALTER TABLE chat_schedules ADD COLUMN chain_depth INTEGER NOT NULL DEFAULT 0"},
		{"chat_schedules", "source_thread_id", "ALTER TABLE chat_schedules ADD COLUMN source_thread_id TEXT NOT NULL DEFAULT ''"},
	}
	for _, c := range cols {
		exists, err := hasColumn(ctx, tx, c.table, c.column)
		if err != nil {
			return err
		}
		if !exists {
			if _, err := tx.ExecContext(ctx, c.ddl); err != nil {
				return err
			}
		}
	}
	return nil
}

// Keep the seed namespace stable so existing vault style and template IDs still resolve.
const seedNamespace = "mv.dives.studio/"

func seedID(kind, key string) string {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte(seedNamespace+kind+"/"+key)).String()
}

type seedStyle struct {
	name, legacyName string
	register         model.Register
}

var seedStyles = []seedStyle{
	{"Formal", "އެންމެ މާތް", model.RegisterHighest},
	{"Professional", "މާތް", model.RegisterFormal},
	{"Casual", "އާދައިގެ", model.RegisterOrdinary},
	{"Editorial", "އަދަބީ", model.RegisterLiterary},
}

type seedTemplate struct{ key, name, body string }

// The keys predate the English starters; they only derive stable IDs.
var seedTemplates = []seedTemplate{
	{"personal-letter", "Meeting notes", "# Meeting notes\n\n**Date:** \n**Attendees:** \n\n## Agenda\n\n- \n\n## Discussion\n\n## Decisions\n\n- \n\n## Action items\n\n- [ ] Owner — task — due date\n"},
	{"story", "Project brief", "# Project brief\n\n## Summary\n\nOne paragraph on what this project is and why it matters.\n\n## Goals\n\n- \n\n## Scope\n\n### In scope\n\n- \n\n### Out of scope\n\n- \n\n## Timeline\n\n| Milestone | Date |\n| --- | --- |\n|  |  |\n\n## Risks\n\n- \n"},
	{"article", "Article", "# Article title\n\n*A one-line standfirst that tells readers what they will learn.*\n\n## Introduction\n\n## Main points\n\n## Conclusion\n"},
	{"essay", "Essay", "# Essay title\n\n## Introduction\n\nState the question and your position.\n\n## Argument\n\n## Counterpoints\n\n## Conclusion\n"},
	{"official-letter", "Letter", "# Subject\n\n**From:** \n**To:** \n**Date:** \n\nDear ,\n\nOpening paragraph.\n\nMain paragraph.\n\nKind regards,\n\nName\n"},
	{"note", "Notes", "# Notes\n\n## Key points\n\n- \n\n## To do\n\n- [ ] \n"},
}

func (t seedTemplate) content() (string, error) {
	content, err := json.Marshal(model.DocumentSnapshot{Kind: model.DocumentNote, Body: t.body, Sections: []model.Section{}})
	return string(content), err
}

func seed(ctx context.Context, tx *sql.Tx) error {
	now := timestamp()
	for _, style := range seedStyles {
		if _, err := tx.ExecContext(ctx, `INSERT INTO style_profiles
			(id, name, register, instructions, version, created_at, updated_at)
			VALUES (?, ?, ?, '', 1, ?, ?)`, seedID("style", string(style.register)), style.name, style.register, now, now); err != nil {
			return err
		}
	}
	for _, template := range seedTemplates {
		content, err := template.content()
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO templates
			(id, name, kind, content_json, version, created_at, updated_at)
			VALUES (?, ?, ?, ?, 1, ?, ?)`, seedID("template", template.key), template.name, model.DocumentNote, content, now, now); err != nil {
			return err
		}
	}
	return nil
}

// migrateEnglishSeeds replaces the original Dhivehi starters only where the user never edited them.
func migrateEnglishSeeds(ctx context.Context, tx *sql.Tx) error {
	for _, style := range seedStyles {
		if _, err := tx.ExecContext(ctx, `UPDATE style_profiles SET name = ?
			WHERE id = ? AND name = ? AND version = 1 AND deleted_at IS NULL`,
			style.name, seedID("style", string(style.register)), style.legacyName); err != nil {
			return err
		}
	}
	for _, template := range seedTemplates {
		content, err := template.content()
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE templates SET name = ?, kind = ?, content_json = ?
			WHERE id = ? AND version = 1 AND deleted_at IS NULL`,
			template.name, model.DocumentNote, content, seedID("template", template.key)); err != nil {
			return err
		}
	}
	return nil
}

type reader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type scanner interface{ Scan(...any) error }

func list[T any](ctx context.Context, db reader, scan func(scanner) (T, error), query string, args ...any) ([]T, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, classify(err)
	}
	defer rows.Close()
	result := []T{}
	for rows.Next() {
		item, err := scan(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, classify(rows.Err())
}

func (s *Store) write(ctx context.Context, fn func(*sql.Tx) error) error {
	if s.tx != nil {
		return classify(fn(s.tx))
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return classify(err)
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return classify(err)
	}
	return classify(tx.Commit())
}

// readTx runs a multi-statement read inside a single WAL snapshot on the
// reader pool without contending on the writer connection.
func (s *Store) readTx(ctx context.Context, fn func(*sql.Tx) error) error {
	if s.tx != nil {
		return classify(fn(s.tx))
	}
	db := s.readDB
	if db == nil {
		db = s.db
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return classify(err)
	}
	defer tx.Rollback()
	return classify(fn(tx))
}

const timestampFormat = "2006-01-02T15:04:05.000000000Z"

func timestamp() string { return time.Now().UTC().Format(timestampFormat) }

func newRecord() model.Record {
	now := timestamp()
	return model.Record{ID: uuid.NewString(), Version: 1, CreatedAt: now, UpdatedAt: now}
}

func failure(code model.ErrorCode, format string, args ...any) error {
	return &model.Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

func classify(err error) error {
	var sqliteError *sqlite.Error
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return failure(model.ErrNotFound, "workspace record not found")
	case errors.As(err, &sqliteError):
		switch sqliteError.Code() & 0xff {
		case sqlite3.SQLITE_BUSY, sqlite3.SQLITE_LOCKED:
			return failure(model.ErrBusy, "workspace is busy")
		case sqlite3.SQLITE_CONSTRAINT:
			return failure(model.ErrValidation, "workspace data violates a storage constraint")
		}
	}
	return err
}

func checkVersion(actual, expected int) error {
	if actual != expected {
		return failure(model.ErrConflict, "expected version %d, found %d", expected, actual)
	}
	return nil
}

const recordColumns = "id, version, created_at, updated_at, deleted_at"

func recordFields(r *model.Record) []any {
	return []any{&r.ID, &r.Version, &r.CreatedAt, &r.UpdatedAt, &r.DeletedAt}
}
