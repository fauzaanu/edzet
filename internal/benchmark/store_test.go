package benchmark

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"edzet/internal/model"
)

func TestStoreRoundTrip(t *testing.T) {
	dir := t.TempDir()
	s := storage{dir: joinBenchmarks(dir)}
	if ids, err := s.runIDs(); err != nil || len(ids) != 0 {
		t.Fatalf("empty: %v %v", ids, err)
	}
	run := &storedRun{ID: "abc-123", Status: StatusCompleted, Config: RunConfig{Name: "one"}}
	if err := s.saveRun(run); err != nil {
		t.Fatal(err)
	}
	run.Config.Name = "two"
	if err := s.saveRun(run); err != nil {
		t.Fatal(err)
	}
	loaded, err := s.loadRun("abc-123")
	if err != nil || loaded.Config.Name != "two" {
		t.Fatalf("load: %+v %v", loaded, err)
	}
	entries, _ := os.ReadDir(filepath.Join(dir, "benchmarks", "runs"))
	if len(entries) != 1 {
		t.Errorf("temporary files left: %v", entries)
	}
	if err := s.deleteRun("abc-123"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.loadRun("abc-123"); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("after delete: %v", err)
	}
}

func TestStoreRejectsTraversal(t *testing.T) {
	s := storage{dir: joinBenchmarks(t.TempDir())}
	for _, id := range []string{"", "..", "../x", "a/b", ".hidden"} {
		if _, err := s.loadRun(id); !errors.Is(err, model.ErrValidation) {
			t.Errorf("load %q: %v", id, err)
		}
		if err := s.deleteRun(id); !errors.Is(err, model.ErrValidation) {
			t.Errorf("delete %q: %v", id, err)
		}
		if _, _, err := s.workspace(id); err == nil {
			t.Errorf("workspace %q accepted", id)
		}
	}
	outside := t.TempDir()
	if err := os.MkdirAll(s.dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(s.dir, runsDir)); err != nil {
		t.Skip("symlinks unavailable")
	}
	if err := s.saveRun(&storedRun{ID: "abc"}); err == nil {
		t.Error("wrote through an escaping symlink")
	}
}
