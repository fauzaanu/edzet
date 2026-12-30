package plugins

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"edzet/internal/model"
)

func pluginSession(t *testing.T, m *Manager, id, permissions string, files map[string]string) *PluginSession {
	t.Helper()
	if files == nil {
		files = map[string]string{}
	}
	files["index.js"] = "export function activate() {}"
	dir := writePlugin(t, fmt.Sprintf(`{"id":%q,"name":%q,"permissions":[%s]}`, id, id, permissions), files)
	if _, err := m.AddLocal(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetEnabled(id, true); err != nil {
		t.Fatal(err)
	}
	s, err := m.IssueSession(id)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Sessions().RevokeToken(s.Token) })
	return s
}

func TestPluginDBLifecycle(t *testing.T) {
	t.Parallel()
	for _, scope := range []string{ScopeGlobal, ScopeVault} {
		t.Run(scope, func(t *testing.T) {
			m, _ := newManager(t)
			db, ctx := m.DB(), t.Context()
			s := pluginSession(t, m, "alpha", `"database"`, nil)
			opts := DBOptions{}
			dir := filepath.Join(m.dir, "plugins-data", "alpha", "db")
			if scope == ScopeVault {
				opts.Scope = ScopeVault
				if _, err := db.Info(ctx, s.Token, opts); err == nil {
					t.Fatal("no active vault")
				}
				root := t.TempDir()
				m.SetActiveVault(root)
				dir = filepath.Join(root, ".edzet", "plugins", "alpha", "db")
			}
			migrations := []DBMigration{
				{Version: 1, Name: "items", SQL: "CREATE TABLE items(id INTEGER PRIMARY KEY, value TEXT UNIQUE)"},
				{Version: 2, SQL: []any{"CREATE TABLE refs(item INTEGER REFERENCES items(id))", "CREATE INDEX by_item ON refs(item)"}},
			}
			for i := 0; i < 2; i++ {
				res, err := db.Migrate(ctx, s.Token, migrations, opts)
				if err != nil || res.SchemaVersion != 2 || len(res.Applied) != 2-i*2 {
					t.Fatalf("migrate %+v %v", res, err)
				}
			}
			if _, err := db.Migrate(ctx, s.Token, []DBMigration{{Version: 3, SQL: []string{"CREATE TABLE partial(x)", "INSERT INTO absent VALUES(1)"}}}, opts); err == nil {
				t.Fatal("migration did not roll back")
			}
			insert := func(v string) DBStatement { return DBStatement{"INSERT INTO items(value) VALUES(?)", []any{v}} }
			got, err := db.Exec(ctx, s.Token, insert("x'); DROP TABLE items;--"), opts)
			if err != nil || got.RowsAffected != 1 || got.LastInsertRowID != 1 {
				t.Fatal(got, err)
			}
			if _, err := db.Exec(ctx, s.Token, DBStatement{SQL: "INSERT INTO refs VALUES(99)"}, opts); err == nil {
				t.Fatal("foreign keys are disabled")
			}
			batch, err := db.Transaction(ctx, s.Token, []DBStatement{insert("two"), insert("three")}, opts)
			if err != nil || len(batch.Results) != 2 || batch.Results[1].LastInsertRowID != 3 {
				t.Fatal(batch, err)
			}
			if _, err = db.Transaction(ctx, s.Token, []DBStatement{insert("four"), insert("three")}, opts); err == nil {
				t.Fatal("committed failed batch")
			}
			if _, err = db.Transaction(ctx, s.Token, []DBStatement{insert("five"), {SQL: "COMMIT"}}, opts); err == nil {
				t.Fatal("permitted transaction control")
			}
			if _, err = db.Exec(ctx, s.Token, DBStatement{"UPDATE items SET value=? WHERE id=?", []any{"updated", 2}}, opts); err != nil {
				t.Fatal(err)
			}
			if _, err = db.Exec(ctx, s.Token, DBStatement{"DELETE FROM items WHERE id=?", []any{3}}, opts); err != nil {
				t.Fatal(err)
			}
			info, err := db.Info(ctx, s.Token, opts)
			if err != nil || info.Name != "main" || info.Scope != scope || info.SizeBytes <= 0 || info.SchemaVersion != 2 || !reflect.DeepEqual(info.Tables, []string{"items", "refs"}) {
				t.Fatal(info, err)
			}
			if err := db.Close(s.Token, opts); err != nil || len(db.handles) != 0 {
				t.Fatal("close", err)
			}
			if st, err := os.Stat(filepath.Join(dir, "main.sqlite")); err != nil || st.Size() != info.SizeBytes {
				t.Fatal(st, err)
			}
			m2 := NewManager(m.dir, nil)
			m2.SetActiveVault(m.activeVault())
			t.Cleanup(m2.Sessions().RevokeAll)
			next, err := m2.IssueSession("alpha")
			if err != nil {
				t.Fatal(err)
			}
			rows, err := m2.DB().Query(ctx, next.Token, DBStatement{"SELECT id,value FROM items WHERE id>? ORDER BY id", []any{0}}, opts)
			if err != nil || rows.Truncated || len(rows.Rows) != 2 || rows.Rows[0]["value"] != "x'); DROP TABLE items;--" || rows.Rows[1]["value"] != "updated" || !reflect.DeepEqual(rows.Columns, []string{"id", "value"}) {
				t.Fatal(rows, err)
			}
			if _, err := db.Info(ctx, s.Token, opts); err != nil {
				t.Fatal(err)
			}
			m.SetActiveVault(t.TempDir())
			if scope == ScopeVault && len(db.handles) != 0 {
				t.Fatal("stale vault handle")
			}
			info, err = db.Info(ctx, s.Token, opts)
			if err != nil || (len(info.Tables) == 0) != (scope == ScopeVault) {
				t.Fatal(info, err)
			}
			m.SetActiveVault("")
			if scope == ScopeVault && len(db.handles) != 0 {
				t.Fatal("vault handle still open")
			}
		})
	}
}

func TestPluginDBSecurity(t *testing.T) {
	t.Parallel()
	m, _ := newManager(t)
	db, ctx := m.DB(), t.Context()
	s := pluginSession(t, m, "alpha", `"database","storage"`, nil)
	other := pluginSession(t, m, "beta", `"database"`, nil)
	denied := pluginSession(t, m, "denied", `"storage"`, nil)
	opts := DBOptions{}
	core := filepath.Join(m.dir, "edzet.db")
	coreDB, err := sql.Open("sqlite", core)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := coreDB.Exec("CREATE TABLE private_core(secret)"); err != nil {
		t.Fatal(err)
	}
	coreDB.Close()
	for _, token := range []string{"bogus", denied.Token} {
		_, err := db.Query(ctx, token, DBStatement{SQL: "SELECT 1"}, opts)
		wantCode(t, err, model.ErrUnauthorized)
		if err := db.Close(token, opts); !errors.Is(err, model.ErrUnauthorized) {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(ctx, s.Token, DBStatement{SQL: "CREATE TABLE mine(x)"}, opts); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ token, name string }{{s.Token, "private_core"}, {other.Token, "mine"}} {
		if _, err := db.Query(ctx, test.token, DBStatement{SQL: "SELECT * FROM " + test.name}, opts); err == nil {
			t.Fatalf("read %s", test.name)
		}
	}
	for _, q := range []string{
		"ATTACH DATABASE '" + core + "' AS core", "/* comment */ AttAch ':memory:' AS x", "-- comment\nDETACH DATABASE main",
		"SELECT 1; /* c */ ATTACH ':memory:' AS x", "VACUUM /* c */ INTO '" + core + "'", "SELECT LOAD_EXTENSION('no')",
		"SELECT \"load_extension\"('no')", "SELECT [load_extension]('no')", "SELECT 'load_extension'('no')",
		"pragma writable_schema = 1", "PRAGMA main.trusted_schema(1)", "PRAGMA 'writable_schema'=ON", "PRAGMA hard_heap_limit=5",
		"PRAGMA case_sensitive_like=ON", "PRAGMA legacy_file_format=ON", "pragma temp_store_directory='/tmp'", "pragma data_store_directory",
		"pragma page_size(65536)", "PRAGMA user_version=1", "pragma journal_mode=OFF", "pragma database_list", "select * from pragma_database_list",
		"SELECT 1; SELECT 2", "BEGIN", "END", "ROLLBACK", "SAVEPOINT x", "select :foo", "select ?1", "select ?", "select 1\x00; attach",
		"SELECT " + strings.Repeat("1", maxSQLBytes),
	} {
		if _, err := db.Query(ctx, s.Token, DBStatement{SQL: q}, opts); err == nil {
			t.Errorf("allowed %s", q[:min(len(q), 80)])
		}
	}
	for _, q := range []string{"/* attach */ SELECT 'ATTACH; ?''s' AS \"detach\"; -- tail", "pragma table_info('mine')", "PRAGMA table_list", "PRAGMA index_list(mine)", "PRAGMA foreign_key_list(mine)", "pragma user_version", "PRAGMA page_size", "pragma page_count"} {
		if _, err := db.Query(ctx, s.Token, DBStatement{SQL: q}, opts); err != nil {
			t.Errorf("%s: %v", q, err)
		}
	}
	for _, name := range []string{"../foo", "../edzet.db", "edzet.db", "A", "foo/bar", "foo\\bar", "file:xyz", strings.Repeat("a", 33)} {
		if _, err := db.Info(ctx, s.Token, DBOptions{Name: name}); err == nil {
			t.Errorf("allowed %s", name)
		}
	}
	if _, err := m.Data().Stat(s, ScopeGlobal, "DB/main.sqlite"); err == nil {
		t.Fatal("storage exposed database")
	}
	if err := m.Data().Remove(s, ScopeGlobal, "db", true); err == nil {
		t.Fatal("storage deleted database")
	}
	for i := 1; i <= 4; i++ {
		_, err := db.Info(ctx, s.Token, DBOptions{Name: fmt.Sprintf("other%d", i)})
		if (err == nil) != (i < 4) {
			t.Fatal(i, err)
		}
	}
	m.Sessions().RevokeToken(s.Token)
	if _, err := db.Info(ctx, s.Token, opts); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatal(err)
	}
	for k := range db.handles {
		if k.plugin == s.PluginID {
			t.Fatal("revoked session retained handle")
		}
	}
}

func TestPluginDBPaths(t *testing.T) {
	t.Parallel()
	for _, part := range []string{"plugins-data", "alpha", "db", "main.sqlite", "main.sqlite-wal", "main.sqlite-shm", "main.sqlite-journal", "hardlink", "directory", "oversize"} {
		t.Run(part, func(t *testing.T) {
			m, _ := newManager(t)
			s := pluginSession(t, m, "alpha", `"database"`, nil)
			dir := m.dir
			for _, name := range []string{"plugins-data", "alpha", "db"} {
				dir = filepath.Join(dir, name)
				if name == part {
					break
				}
				if err := os.Mkdir(dir, 0700); err != nil {
					t.Fatal(err)
				}
			}
			main := filepath.Join(dir, "main.sqlite")
			var err error
			switch part {
			case "plugins-data", "alpha", "db":
				err = os.Symlink(t.TempDir(), dir)
			case "directory":
				err = os.Mkdir(main, 0700)
			case "oversize":
				if err = os.WriteFile(main, nil, 0600); err == nil {
					err = os.Truncate(main, maxGlobalDBBytes+1)
				}
			default:
				core := filepath.Join(m.dir, "edzet.db")
				if err = os.WriteFile(core, nil, 0600); err != nil {
					t.Fatal(err)
				}
				if part == "hardlink" {
					err = os.Link(core, main)
				} else {
					err = os.Symlink(core, filepath.Join(dir, part))
				}
			}
			if err != nil {
				t.Skip(err)
			}
			if _, err := m.DB().Info(t.Context(), s.Token, DBOptions{}); err == nil {
				t.Fatal("unsafe path accepted")
			}
		})
	}
}

func TestPluginDBLimitsAndCleanup(t *testing.T) {
	t.Parallel()
	m, _ := newManager(t)
	s := pluginSession(t, m, "alpha", `"database"`, nil)
	db, ctx := m.DB(), t.Context()
	for _, n := range []int{3, 0, 20_000} {
		res, err := db.Query(ctx, s.Token, DBStatement{SQL: `WITH RECURSIVE n(x) AS (VALUES(1) UNION ALL SELECT x+1 FROM n WHERE x<10001) SELECT x FROM n`}, DBOptions{MaxRows: n})
		if n == 0 {
			n = maxDBRows
		}
		if err != nil || !res.Truncated || len(res.Rows) != min(n, maxDBRows) {
			t.Fatal(len(res.Rows), err)
		}
	}
	res, err := db.Query(ctx, s.Token, DBStatement{SQL: "SELECT zeroblob(7000000)"}, DBOptions{})
	if err != nil || !res.Truncated || len(res.Rows) > 0 {
		t.Fatal("payload limit", err)
	}
	_, err = db.Query(ctx, s.Token, DBStatement{SQL: "WITH RECURSIVE n(x) AS (VALUES(0) UNION ALL SELECT x+1 FROM n) SELECT sum(x) FROM n"}, DBOptions{TimeoutMs: 10})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("timeout", err)
	}
	if pluginTimeout(0) != 5*time.Second || pluginTimeout(1<<30) != 30*time.Second {
		t.Fatal("timeout bounds")
	}
	for _, operation := range []string{"reload", "disable", "safe", "remove"} {
		s, err = m.IssueSession("alpha")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = db.Info(ctx, s.Token, DBOptions{}); err != nil {
			t.Fatal(err)
		}
		switch operation {
		case "reload":
			err = m.Reload("alpha")
		case "disable":
			if _, err = m.SetEnabled("alpha", false); err == nil {
				_, err = m.SetEnabled("alpha", true)
			}
		case "safe":
			m.SetSafeMode(true)
			m.SetSafeMode(false)
		case "remove":
			err = m.Remove("alpha")
			if _, e := os.Stat(filepath.Join(m.dir, "plugins-data", "alpha")); !os.IsNotExist(e) {
				t.Fatal("global data not removed")
			}
		}
		if err != nil || len(db.handles) != 0 || s.Ctx.Err() == nil {
			t.Fatal(operation, err, len(db.handles))
		}
	}
}

func TestPluginDBRevokeInFlight(t *testing.T) {
	t.Parallel()
	m, _ := newManager(t)
	s := pluginSession(t, m, "running", `"database"`, nil)
	db := m.DB()
	started, done := make(chan struct{}), make(chan error, 1)
	go func() {
		done <- db.run(t.Context(), s.Token, DBOptions{}, func(ctx context.Context, c *sql.Conn, _ dbKey) error {
			close(started)
			var sum int
			return c.QueryRowContext(ctx, "WITH RECURSIVE n(x) AS (VALUES(0) UNION ALL SELECT x+1 FROM n) SELECT sum(x) FROM n").Scan(&sum)
		})
	}()
	select {
	case <-started:
	case err := <-done:
		t.Fatal(err)
	case <-time.After(3 * time.Second):
		t.Fatal("database was not opened")
	}
	m.Sessions().RevokeToken(s.Token)
	if err := <-done; !errors.Is(err, context.Canceled) || len(db.handles) != 0 {
		t.Fatal("query was not cancelled and closed", err)
	}
}
