package testutil

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestWorkspaceDBTemplateSeedsOnce(t *testing.T) {
	t.Parallel()
	var tpl WorkspaceDBTemplate
	var calls atomic.Int32
	seed := func(_ context.Context, dir string) error {
		calls.Add(1)
		return os.WriteFile(filepath.Join(dir, "workspace.sqlite"), []byte("sqlite-template-bytes"), 0600)
	}

	for range 3 {
		dir := t.TempDir()
		tpl.Seed(t, dir, seed)
		path := filepath.Join(dir, "workspace.sqlite")
		AssertPrivateFileMode(t, path, 0600)
		got, err := os.ReadFile(path)
		if err != nil || string(got) != "sqlite-template-bytes" {
			t.Fatalf("seeded bytes = %q, err = %v", got, err)
		}
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("seed called %d times, want 1", got)
	}
}
