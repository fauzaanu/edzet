package store

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNamedDirectory(t *testing.T) {
	parent := t.TempDir()
	if got, want := NamedDirectory(parent), filepath.Join(parent, "Fusedocs"); got != want {
		t.Fatalf("new folder = %q, want %q", got, want)
	}
	legacy := filepath.Join(parent, legacyName)
	if err := os.Mkdir(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	if got := NamedDirectory(parent); got != legacy {
		t.Fatalf("existing folder = %q, want %q", got, legacy)
	}
}
