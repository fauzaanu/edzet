// Package store owns the SQLite connection and persistence for a FuseDocs workspace.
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
	"time"

	"fusedocs/internal/model"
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

const schemaVersion = 6

type Store struct {
	db *sql.DB
	tx *sql.Tx
}

func (s *Store) reader() reader {
	if s.tx != nil {
		return s.tx
	}
	return s.db
}

// Atomic provides a transaction-scoped store. The callback must return any
// command error and must not retain the scoped store after returning.
func (s *Store) Atomic(ctx context.Context, fn func(*Store) error) error {
	if s.tx != nil {
		return failure(model.ErrValidation, "nested workspace transactions are unavailable")
	}
	return s.write(ctx, func(tx *sql.Tx) error { return fn(&Store{db: s.db, tx: tx}) })
}

func DefaultDirectory() (string, error) {
	if dir := os.Getenv("FUSEDOCS_DATA_DIR"); dir != "" {
		return dir, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "FuseDocs"), nil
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
	path := filepath.Join(dir, "workspace.sqlite")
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

	dsn := url.URL{Scheme: "file", Path: filepath.ToSlash(path)}
	query := dsn.Query()
	for _, pragma := range []string{"busy_timeout(3000)", "foreign_keys(1)", "journal_mode(WAL)"} {
		query.Add("_pragma", pragma)
	}
	dsn.RawQuery = query.Encode()
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	s := &Store{db: db}
	if err := s.migrate(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("open workspace: %w", err)
	}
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

func (s *Store) Close() error { return s.db.Close() }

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

func seed(ctx context.Context, tx *sql.Tx) error {
	// Keep the seed namespace stable so existing vault style IDs still resolve.
	const seedNamespace = "mv.dives.studio/"

	now := timestamp()
	styles := []struct {
		name     string
		register model.Register
	}{
		{"އެންމެ މާތް", model.RegisterHighest},
		{"މާތް", model.RegisterFormal},
		{"އާދައިގެ", model.RegisterOrdinary},
		{"އަދަބީ", model.RegisterLiterary},
	}
	for _, style := range styles {
		id := uuid.NewSHA1(uuid.NameSpaceOID, []byte(seedNamespace+"style/"+string(style.register))).String()
		if _, err := tx.ExecContext(ctx, `INSERT INTO style_profiles
			(id, name, register, instructions, version, created_at, updated_at)
			VALUES (?, ?, ?, '', 1, ?, ?)`, id, style.name, style.register, now, now); err != nil {
			return err
		}
	}
	templates := []struct {
		key, name string
		kind      model.DocumentKind
		variant   model.LetterVariant
	}{
		{"official-letter", "ރަސްމީ ސިޓީ", model.DocumentLetter, model.LetterOfficial},
		{"personal-letter", "އަމިއްލަ ސިޓީ", model.DocumentLetter, model.LetterPersonal},
		{"story", "ވާހަކަ", model.DocumentStory, ""},
		{"essay", "މަޒުމޫނު", model.DocumentEssay, ""},
		{"article", "ލިޔުން", model.DocumentArticle, ""},
		{"note", "ނޯޓު", model.DocumentNote, ""},
	}
	for _, template := range templates {
		snapshot := model.DocumentSnapshot{Kind: template.kind, Sections: []model.Section{}}
		switch template.kind {
		case model.DocumentLetter:
			snapshot.Letter = &model.LetterMetadata{Variant: template.variant}
		case model.DocumentStory:
			snapshot.Outline = &model.StoryOutline{}
		}
		content, err := json.Marshal(snapshot)
		if err != nil {
			return err
		}
		id := uuid.NewSHA1(uuid.NameSpaceOID, []byte(seedNamespace+"template/"+template.key)).String()
		if _, err := tx.ExecContext(ctx, `INSERT INTO templates
			(id, name, kind, content_json, version, created_at, updated_at)
			VALUES (?, ?, ?, ?, 1, ?, ?)`, id, template.name, template.kind, string(content), now, now); err != nil {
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
