package legacy

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestDirectory(t *testing.T) {
	parent := t.TempDir()
	if got, want := Directory(parent, ""), filepath.Join(parent, "Edzet"); got != want {
		t.Fatalf("new folder = %q, want %q", got, want)
	}
	for _, old := range []string{"Fuse" + "Docs", "Fusedocs"} {
		parent := t.TempDir()
		dir := filepath.Join(parent, old)
		write(t, filepath.Join(dir, "workspace.sqlite"), "db")
		for _, marker := range []string{"", "workspace.sqlite"} {
			if got := Directory(parent, marker); got != dir {
				t.Fatalf("existing %s folder = %q", old, got)
			}
		}
		// An empty new folder does not hide the workspace.
		if err := os.Mkdir(filepath.Join(parent, "Edzet"), 0700); err != nil {
			t.Fatal(err)
		}
		if got := Directory(parent, "workspace.sqlite"); got != dir {
			t.Fatalf("workspace folder beside an empty Edzet = %q", got)
		}
		write(t, filepath.Join(parent, "Edzet", "workspace.sqlite"), "newer")
		if got := Directory(parent, "workspace.sqlite"); got != filepath.Join(parent, "Edzet") {
			t.Fatalf("Edzet workspace = %q", got)
		}
	}
}

func TestGetenv(t *testing.T) {
	t.Setenv("EDZET_DATA_DIR", "")
	t.Setenv("FUSEDOCS_DATA_DIR", "/old")
	if got := Getenv("DATA_DIR"); got != "/old" {
		t.Fatalf("fallback = %q", got)
	}
	t.Setenv("EDZET_DATA_DIR", "/new")
	if got := Getenv("DATA_DIR"); got != "/new" {
		t.Fatalf("current = %q", got)
	}
}

func TestAdoptDirectory(t *testing.T) {
	parent := t.TempDir()
	if err := AdoptDirectory(parent, BundleID, "com.edzet.app"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(parent, "com.edzet.app")); !os.IsNotExist(err) {
		t.Fatalf("created storage without a source: %v", err)
	}
	stored := filepath.Join("WebsiteData", "Default", "origin", "localstorage.sqlite3")
	write(t, filepath.Join(parent, BundleID, stored), "history")
	if err := AdoptDirectory(parent, BundleID, "com.edzet.app"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{BundleID, "com.edzet.app"} {
		if data, err := os.ReadFile(filepath.Join(parent, name, stored)); err != nil || string(data) != "history" {
			t.Fatalf("%s = %q, %v", name, data, err)
		}
	}
	// Storage the new app already owns is never overwritten.
	write(t, filepath.Join(parent, "com.edzet.app", stored), "newer")
	if err := AdoptDirectory(parent, BundleID, "com.edzet.app"); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(parent, "com.edzet.app", stored)); string(data) != "newer" {
		t.Fatalf("overwrote current storage with %q", data)
	}
	if entries, _ := os.ReadDir(parent); len(entries) != 2 {
		t.Fatalf("staging left behind: %v", entries)
	}
}
