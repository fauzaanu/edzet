package plugins

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

const (
	maxDBRows        = 10_000
	maxDBResponse    = 8 << 20
	maxSQLBytes      = 512 << 10
	maxDBStatements  = 1000
	maxGlobalDBBytes = 512 << 20
	maxVaultDBBytes  = 128 << 20
)

var dbName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

type DBOptions struct {
	Scope     string `json:"scope,omitempty"`
	Name      string `json:"name,omitempty"`
	TimeoutMs int    `json:"timeoutMs,omitempty"`
	MaxRows   int    `json:"maxRows,omitempty"`
}

type DBStatement struct {
	SQL    string `json:"sql"`
	Params []any  `json:"params,omitempty"`
}

type DBMigration struct {
	Version int    `json:"version"`
	Name    string `json:"name,omitempty"`
	SQL     any    `json:"sql"` // a single statement or an array of statements
}

type DBQueryResult struct {
	Columns   []string         `json:"columns"`
	Rows      []map[string]any `json:"rows"`
	Truncated bool             `json:"truncated"`
}

type DBExecResult struct {
	RowsAffected    int64 `json:"rowsAffected"`
	LastInsertRowID int64 `json:"lastInsertRowId"`
}

type DBTransactionResult struct {
	Results []DBExecResult `json:"results"`
}

type DBMigrateResult struct {
	Applied       []int `json:"applied"`
	SchemaVersion int   `json:"schemaVersion"`
}

type DBInfo struct {
	Name          string   `json:"name"`
	Scope         string   `json:"scope"`
	SizeBytes     int64    `json:"sizeBytes"`
	Tables        []string `json:"tables"`
	SchemaVersion int      `json:"schemaVersion"`
}

type dbKey struct{ plugin, scope, vault, name string }

// Each handle pins one physical connection. No operation can run on a fresh
// pool connection missing the authorizer, limits or connection-local pragmas.
type dbHandle struct {
	db     *sql.DB
	conn   *sql.Conn
	file   os.FileInfo
	ctx    context.Context
	cancel context.CancelFunc
	busy   chan struct{}
}

type DatabaseStore struct {
	sessions *SessionManager
	appData  string
	mu       sync.Mutex
	vault    string
	handles  map[dbKey]*dbHandle
}

func newDatabaseStore(sessions *SessionManager, dir string) *DatabaseStore {
	return &DatabaseStore{sessions: sessions, appData: dir, handles: make(map[dbKey]*dbHandle)}
}

func (m *Manager) DB() *DatabaseStore { return m.db }

func (d *DatabaseStore) closeLocked(key dbKey) error {
	h := d.handles[key]
	if h == nil {
		return nil
	}
	delete(d.handles, key)
	h.cancel()
	// Wait for the interrupted operation to release its rows or transaction.
	h.busy <- struct{}{}
	defer func() { <-h.busy }()
	if h.conn == nil {
		return nil
	}
	return errors.Join(h.conn.Close(), h.db.Close())
}

func (d *DatabaseStore) closePlugin(id string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for k := range d.handles {
		if k.plugin == id {
			_ = d.closeLocked(k)
		}
	}
}

func (d *DatabaseStore) setVault(root string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.vault = root
	for k := range d.handles {
		if k.scope == ScopeVault && k.vault != root {
			_ = d.closeLocked(k)
		}
	}
}

func (d *DatabaseStore) keyLocked(s *PluginSession, opts DBOptions) (dbKey, error) {
	if err := s.Ctx.Err(); err != nil {
		return dbKey{}, err
	}
	k := dbKey{plugin: s.PluginID, scope: opts.Scope, name: opts.Name}
	if k.name == "" {
		k.name = "main"
	}
	if !dbName.MatchString(k.name) || windowsDevices[k.name] {
		return dbKey{}, invalid("invalid plugin database name")
	}
	switch k.scope {
	case "", ScopeGlobal:
		k.scope = ScopeGlobal
	case ScopeVault:
		if d.vault == "" {
			return dbKey{}, invalid("a vault database needs an open vault")
		}
		k.vault = d.vault
	default:
		return dbKey{}, invalid("database scope must be global or vault")
	}
	return k, nil
}

func (d *DatabaseStore) Close(token string, opts DBOptions) error {
	s, err := d.sessions.RequirePermission(token, "database")
	if err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	k, err := d.keyLocked(s, opts)
	if err != nil {
		return err
	}
	return d.closeLocked(k)
}

// The plugin cannot supply a path or DSN. Verify every component, including
// the files SQLite opens itself. A hard link could otherwise alias edzet.db.
func (d *DatabaseStore) prepareFile(k dbKey) (string, os.FileInfo, int64, error) {
	base, dirs, limit := d.appData, []string{globalDataDirectory}, int64(maxGlobalDBBytes)
	if k.scope == ScopeVault {
		base, dirs, limit = k.vault, []string{vaultConfigDir, vaultPluginsDir}, maxVaultDBBytes
	}
	refused := invalid("plugin database path is unavailable or unsafe")
	if base == "" || !ValidID(k.plugin) {
		return "", nil, 0, refused
	}
	if info, err := os.Lstat(base); err != nil || !info.IsDir() {
		return "", nil, 0, refused
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return "", nil, 0, refused
	}
	for _, part := range append(dirs, k.plugin, "db") {
		next, e := enterDir(root, part, true)
		root.Close()
		if e != nil {
			return "", nil, 0, e
		}
		root = next
	}
	defer root.Close()
	name := k.name + ".sqlite"
	if _, err := root.Lstat(name); errors.Is(err, os.ErrNotExist) {
		entries, e := fs.ReadDir(root.FS(), ".")
		if e != nil {
			return "", nil, 0, refused
		}
		count := 0
		for _, entry := range entries {
			if strings.EqualFold(filepath.Ext(entry.Name()), ".sqlite") {
				count++
			}
		}
		if count >= 4 {
			return "", nil, 0, invalid("at most four plugin databases are allowed per scope")
		}
		f, e := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return "", nil, 0, refused
		}
		f.Close()
	}
	var main os.FileInfo
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		path := name + suffix
		info, e := root.Lstat(path)
		if suffix != "" && errors.Is(e, os.ErrNotExist) {
			continue
		}
		if e != nil || !info.Mode().IsRegular() {
			return "", nil, 0, refused
		}
		if !databaseSingleLink(root, path, info) {
			return "", nil, 0, refused
		}
		if suffix == "" {
			main = info
		}
	}
	if main.Size() > limit {
		return "", nil, 0, invalid("plugin database exceeds its size limit")
	}
	path, err := filepath.Abs(filepath.Join(root.Name(), name))
	if err != nil {
		return "", nil, 0, refused
	}
	return path, main, limit, nil
}

func (h *dbHandle) open(ctx context.Context, path string, info os.FileInfo, limit int64) error {
	if h.conn != nil {
		if !os.SameFile(h.file, info) {
			return invalid("plugin database was replaced; close it before reopening")
		}
		return nil
	}
	path = filepath.ToSlash(path)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	u := url.URL{Scheme: "file", Path: path, RawQuery: "mode=rw"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return err
	}
	db.SetMaxOpenConns(1)
	conn, err := db.Conn(ctx)
	if err != nil {
		db.Close()
		return err
	}
	defer func() {
		if h.conn == nil {
			conn.Close()
			db.Close()
		}
	}()
	if _, err = conn.ExecContext(ctx, `PRAGMA busy_timeout=5000; PRAGMA trusted_schema=OFF; PRAGMA foreign_keys=ON; PRAGMA temp_store=MEMORY`); err != nil {
		return err
	}
	var mode string
	if err = conn.QueryRowContext(ctx, "PRAGMA journal_mode=WAL").Scan(&mode); err != nil {
		return err
	}
	if mode != "wal" {
		return invalid("plugin database requires WAL mode")
	}
	var pageSize, pages int64
	if err = conn.QueryRowContext(ctx, "PRAGMA page_size").Scan(&pageSize); err != nil {
		return err
	}
	if pageSize <= 0 {
		return invalid("invalid database page size")
	}
	if err = conn.QueryRowContext(ctx, fmt.Sprintf("PRAGMA max_page_count=%d", limit/pageSize)).Scan(&pages); err != nil {
		return err
	}
	if pages > limit/pageSize {
		return invalid("plugin database exceeds its size limit")
	}
	for id, n := range map[int]int{sqlite3.SQLITE_LIMIT_LENGTH: maxDBResponse, sqlite3.SQLITE_LIMIT_SQL_LENGTH: maxSQLBytes, sqlite3.SQLITE_LIMIT_ATTACHED: 0} {
		if _, err = sqlite.Limit(conn, id, n); err != nil {
			return err
		}
	}
	if err = conn.Raw(func(c any) error {
		return c.(sqlite.AuthorizerRegisterer).RegisterAuthorizer(authorizePluginSQL)
	}); err != nil {
		return err
	}
	h.db, h.conn, h.file = db, conn, info
	return nil
}

func pluginTimeout(ms int) time.Duration {
	if ms <= 0 {
		ms = 5000
	}
	return time.Duration(min(ms, 30_000)) * time.Millisecond
}

// Only the registry and session locks may precede d.mu. Once a call owns
// h.busy it never needs another lock, so revocation can drain it synchronously.
func (d *DatabaseStore) run(ctx context.Context, token string, opts DBOptions, fn func(context.Context, *sql.Conn, dbKey) error) error {
	s, err := d.sessions.RequirePermission(token, "database")
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, pluginTimeout(opts.TimeoutMs))
	defer cancel()
	defer context.AfterFunc(s.Ctx, cancel)()
	d.mu.Lock()
	k, err := d.keyLocked(s, opts)
	if err != nil {
		d.mu.Unlock()
		return err
	}
	path, info, limit, err := d.prepareFile(k)
	if err != nil {
		d.mu.Unlock()
		return err
	}
	h := d.handles[k]
	if h == nil {
		h = &dbHandle{busy: make(chan struct{}, 1)}
		h.ctx, h.cancel = context.WithCancel(context.Background())
		d.handles[k] = h
	}
	d.mu.Unlock()
	defer context.AfterFunc(h.ctx, cancel)()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case h.busy <- struct{}{}:
	}
	defer func() { <-h.busy }()
	if h.ctx.Err() != nil || s.Ctx.Err() != nil {
		return context.Canceled
	}
	if err := h.open(ctx, path, info, limit); err != nil {
		return err
	}
	return fn(ctx, h.conn, k)
}

func (d *DatabaseStore) Query(ctx context.Context, token string, stmt DBStatement, opts DBOptions) (result DBQueryResult, err error) {
	err = d.run(ctx, token, opts, func(ctx context.Context, c *sql.Conn, _ dbKey) error {
		if err := validateSQL(stmt); err != nil {
			return err
		}
		rows, err := c.QueryContext(ctx, stmt.SQL, stmt.Params...)
		if err != nil {
			return err
		}
		defer rows.Close()
		if result.Columns, err = rows.Columns(); err != nil {
			return err
		}
		result.Rows = []map[string]any{}
		limit := opts.MaxRows
		if limit <= 0 || limit > maxDBRows {
			limit = maxDBRows
		}
		header, _ := json.Marshal(result)
		remaining := maxDBResponse - len(header)
		if remaining < 0 {
			return invalid("query column names exceed the 8 MiB response limit")
		}
		values := make([]any, len(result.Columns))
		dest := make([]any, len(values))
		for i := range dest {
			dest[i] = &values[i]
		}
		for rows.Next() {
			if len(result.Rows) == limit {
				result.Truncated = true
				break
			}
			if err := rows.Scan(dest...); err != nil {
				return err
			}
			row := make(map[string]any, len(values))
			for i, col := range result.Columns {
				row[col] = values[i]
			}
			raw, err := json.Marshal(row)
			if err != nil {
				return invalid("query returned a value that cannot be encoded as JSON")
			}
			remaining -= len(raw) + 1
			if remaining < 0 {
				result.Truncated = true
				break
			}
			result.Rows = append(result.Rows, row)
		}
		return rows.Err()
	})
	return
}

type sqlExecutor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func execStatement(ctx context.Context, db sqlExecutor, stmt DBStatement) (DBExecResult, error) {
	if err := validateSQL(stmt); err != nil {
		return DBExecResult{}, err
	}
	res, err := db.ExecContext(ctx, stmt.SQL, stmt.Params...)
	if err != nil {
		return DBExecResult{}, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return DBExecResult{}, err
	}
	id, err := res.LastInsertId()
	return DBExecResult{RowsAffected: affected, LastInsertRowID: id}, err
}

func (d *DatabaseStore) Exec(ctx context.Context, token string, stmt DBStatement, opts DBOptions) (result DBExecResult, err error) {
	err = d.run(ctx, token, opts, func(ctx context.Context, c *sql.Conn, _ dbKey) error {
		var e error
		result, e = execStatement(ctx, c, stmt)
		return e
	})
	return
}

func (d *DatabaseStore) batch(ctx context.Context, token string, opts DBOptions, fn func(context.Context, *sql.Tx) error) error {
	return d.run(ctx, token, opts, func(ctx context.Context, c *sql.Conn, _ dbKey) error {
		tx, err := c.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if err := fn(ctx, tx); err != nil {
			return err
		}
		return tx.Commit()
	})
}

func (d *DatabaseStore) Transaction(ctx context.Context, token string, stmts []DBStatement, opts DBOptions) (result DBTransactionResult, err error) {
	err = d.batch(ctx, token, opts, func(ctx context.Context, tx *sql.Tx) error {
		if len(stmts) > maxDBStatements {
			return invalid("too many statements")
		}
		result.Results = make([]DBExecResult, 0, len(stmts))
		for _, stmt := range stmts {
			r, err := execStatement(ctx, tx, stmt)
			if err != nil {
				return err
			}
			result.Results = append(result.Results, r)
		}
		return nil
	})
	if err != nil {
		return DBTransactionResult{}, err
	}
	return result, nil
}

func migrationSQL(value any) ([]string, error) {
	switch v := value.(type) {
	case string:
		return []string{v}, nil
	case []string:
		return v, nil
	case []any:
		out := make([]string, len(v))
		for i, item := range v {
			sql, ok := item.(string)
			if !ok {
				return nil, invalid("migration statements must be strings")
			}
			out[i] = sql
		}
		return out, nil
	}
	return nil, invalid("migration sql must be a string or an array of strings")
}

func (d *DatabaseStore) Migrate(ctx context.Context, token string, migrations []DBMigration, opts DBOptions) (result DBMigrateResult, err error) {
	err = d.batch(ctx, token, opts, func(ctx context.Context, tx *sql.Tx) error {
		if len(migrations) > maxDBStatements {
			return invalid("too many migrations")
		}
		if _, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS _edzet_migrations(version INTEGER PRIMARY KEY, name TEXT NOT NULL)`); err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, "SELECT coalesce(max(version),0) FROM _edzet_migrations").Scan(&result.SchemaVersion); err != nil {
			return err
		}
		result.Applied = []int{}
		previous, count := 0, 0
		for _, m := range migrations {
			if m.Version <= previous {
				return invalid("migration versions must be positive and strictly increasing")
			}
			previous = m.Version
			if m.Version <= result.SchemaVersion {
				continue
			}
			sqls, err := migrationSQL(m.SQL)
			if err != nil {
				return err
			}
			count += len(sqls)
			if len(sqls) == 0 || count > maxDBStatements {
				return invalid("invalid migration statement count")
			}
			for _, q := range sqls {
				if _, err := execStatement(ctx, tx, DBStatement{SQL: q}); err != nil {
					return err
				}
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO _edzet_migrations(version,name) VALUES(?,?)", m.Version, m.Name); err != nil {
				return err
			}
			result.Applied = append(result.Applied, m.Version)
			result.SchemaVersion = m.Version
		}
		return nil
	})
	if err != nil {
		return DBMigrateResult{}, err
	}
	return result, nil
}

func (d *DatabaseStore) Info(ctx context.Context, token string, opts DBOptions) (result DBInfo, err error) {
	err = d.run(ctx, token, opts, func(ctx context.Context, c *sql.Conn, k dbKey) error {
		result.Name, result.Scope, result.Tables = k.name, k.scope, []string{}
		var pages, size int64
		if err := c.QueryRowContext(ctx, "PRAGMA page_count").Scan(&pages); err != nil {
			return err
		}
		if err := c.QueryRowContext(ctx, "PRAGMA page_size").Scan(&size); err != nil {
			return err
		}
		result.SizeBytes = pages * size
		rows, err := c.QueryContext(ctx, `SELECT name FROM sqlite_schema WHERE type='table' AND name NOT GLOB 'sqlite_*' ORDER BY name`)
		if err != nil {
			return err
		}
		defer rows.Close()
		hasMigrations := false
		remaining := maxDBResponse - 256
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				return err
			}
			if name == "_edzet_migrations" {
				hasMigrations = true
				continue
			}
			raw, _ := json.Marshal(name)
			remaining -= len(raw) + 1
			if remaining < 0 || len(result.Tables) >= maxDBRows {
				return invalid("too many tables to list")
			}
			result.Tables = append(result.Tables, name)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if hasMigrations {
			return c.QueryRowContext(ctx, "SELECT coalesce(max(version),0) FROM _edzet_migrations").Scan(&result.SchemaVersion)
		}
		return nil
	})
	return
}
