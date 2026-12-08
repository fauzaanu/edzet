package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// A workspace written before the rename opens in place with its rows, and the
// files beside it (such as the OpenRouter key) stay reachable.
func TestDefaultDirectoryKeepsEarlierWorkspace(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("APPDATA", home)
	t.Setenv("EDZET_DATA_DIR", "")
	t.Setenv("FUSEDOCS_DATA_DIR", "")
	config, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if rel, err := filepath.Rel(home, config); err != nil || !filepath.IsLocal(rel) {
			t.Skipf("config directory %s is outside the temporary home", config)
		}
	}
	old := filepath.Join(config, "Fusedocs")
	first, err := Open(t.Context(), old)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	wantVault, err := json.Marshal(filepath.Join(home, "writing"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := first.UpdateSetting(t.Context(), "vaultPath", wantVault, 0); err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(old, "openrouter.key"), []byte("test-placeholder"), 0600); err != nil {
		t.Fatal(err)
	}

	dir, err := DefaultDirectory()
	if err != nil || dir != old {
		t.Fatalf("data directory = %q, %v; want %q", dir, err, old)
	}
	again, err := Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	saved, err := again.GetSetting(t.Context(), "vaultPath")
	if err != nil || string(saved.Value) != string(wantVault) {
		t.Fatalf("saved setting = %s, %v", saved.Value, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "openrouter.key")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(config, "Edzet")); !os.IsNotExist(err) {
		t.Fatalf("a second data directory appeared: %v", err)
	}

	override := t.TempDir()
	t.Setenv("FUSEDOCS_DATA_DIR", override)
	if dir, err := DefaultDirectory(); err != nil || dir != override {
		t.Fatalf("earlier override = %q, %v", dir, err)
	}
}
