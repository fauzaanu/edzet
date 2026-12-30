package desktop

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"edzet/internal/store"
	"edzet/internal/testutil"
)

var desktopDBTemplate testutil.WorkspaceDBTemplate

func openSeededDesktopStore(t testing.TB, ctx context.Context, dir string) *store.Store {
	t.Helper()
	if _, err := os.Stat(filepath.Join(dir, "workspace.sqlite")); os.IsNotExist(err) {
		desktopDBTemplate.Seed(t, dir, func(seedCtx context.Context, d string) error {
			s, err := store.Open(seedCtx, d)
			if err != nil {
				return err
			}
			return s.Close()
		})
	}
	s, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
