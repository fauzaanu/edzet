package testutil

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// WorkspaceDBTemplate caches a freshly migrated workspace.sqlite file once per
// test binary so subsequent tests can seed an isolated workspace directory via
// an in-memory file copy instead of re-running all SQLite schema migrations.
type WorkspaceDBTemplate struct {
	once sync.Once
	data []byte
	err  error
}

// Seed copies the cached template workspace.sqlite into dir (creating dir with
// 0700 and the database file with 0600). The seed callback is invoked at most
// once per process on a temporary directory and must leave a cleanly closed,
// WAL-checkpointed workspace.sqlite file in that directory.
func (tpl *WorkspaceDBTemplate) Seed(t testing.TB, dir string, seed func(context.Context, string) error) {
	t.Helper()
	tpl.once.Do(func() {
		tmp, err := os.MkdirTemp("", "edzet-test-db-tpl-*")
		if err != nil {
			tpl.err = err
			return
		}
		defer os.RemoveAll(tmp)
		if err := seed(context.Background(), tmp); err != nil {
			tpl.err = err
			return
		}
		tpl.data, tpl.err = os.ReadFile(filepath.Join(tmp, "workspace.sqlite"))
	})
	if tpl.err != nil {
		t.Fatalf("seed workspace db template: %v", tpl.err)
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "workspace.sqlite"), tpl.data, 0600); err != nil {
		t.Fatalf("write seeded workspace.sqlite: %v", err)
	}
}
