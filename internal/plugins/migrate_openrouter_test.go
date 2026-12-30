package plugins

import (
	"bytes"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const legacyKey = "sk-or-v1-edzet-test-only"

type failingBackend struct {
	SecretBackend
	set, lossy bool
}

func (b *failingBackend) Set(service, account, value string) error {
	if b.set {
		return errors.New("keychain locked: " + value)
	}
	if b.lossy {
		value = value[:4]
	}
	return b.SecretBackend.Set(service, account, value)
}

func TestMigrateOpenRouterKey(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() {
		slog.SetDefault(previous)
		if strings.Contains(logs.String(), "sk-or-") {
			t.Errorf("a key reached the logs: %s", logs.String())
		}
	})

	setup := func(t *testing.T, content string, backend SecretBackend) (*Manager, string) {
		t.Helper()
		dir := t.TempDir()
		path := filepath.Join(dir, openRouterKeyFile)
		if content != "" {
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		manager := NewManager(dir, nil)
		manager.SetSecretBackend(backend)
		return manager, path
	}
	stored := func(t *testing.T, manager *Manager) string {
		t.Helper()
		value, _, err := manager.Secrets().Get("openrouter", "apiKey")
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	exists := func(path string) bool { _, err := os.Lstat(path); return err == nil }

	t.Run("file moves to secure storage", func(t *testing.T) {
		backend := NewMemorySecretBackend()
		manager, path := setup(t, " "+legacyKey+"\n", backend)
		manager.MigrateOpenRouterKey()
		if stored(t, manager) != legacyKey || exists(path) {
			t.Fatal("key was not moved")
		}
		// A later start reads it from the same storage.
		next := NewManager(manager.dir, nil)
		next.SetSecretBackend(backend)
		next.MigrateOpenRouterKey()
		if stored(t, next) != legacyKey {
			t.Fatal("key was lost on the next start")
		}
	})
	t.Run("no file", func(t *testing.T) {
		manager, _ := setup(t, "", NewMemorySecretBackend())
		manager.MigrateOpenRouterKey()
		if manager.Secrets().Has("openrouter", "apiKey") {
			t.Fatal("invented a key")
		}
	})
	t.Run("an existing secret wins", func(t *testing.T) {
		manager, path := setup(t, legacyKey, NewMemorySecretBackend())
		if err := manager.Secrets().Set("openrouter", "apiKey", "sk-or-newer"); err != nil {
			t.Fatal(err)
		}
		manager.MigrateOpenRouterKey()
		if stored(t, manager) != "sk-or-newer" || !exists(path) {
			t.Fatal("overwrote the stored key or removed the file")
		}
	})
	t.Run("an invalid file is kept", func(t *testing.T) {
		manager, path := setup(t, legacyKey+"\nsecond line", NewMemorySecretBackend())
		manager.MigrateOpenRouterKey()
		if manager.Secrets().Has("openrouter", "apiKey") || !exists(path) {
			t.Fatal("migrated an invalid key")
		}
	})
	t.Run("unsafe files are kept", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("file modes and symlinks differ")
		}
		manager, path := setup(t, legacyKey, NewMemorySecretBackend())
		if err := os.Chmod(path, 0o644); err != nil {
			t.Fatal(err)
		}
		manager.MigrateOpenRouterKey()
		if manager.Secrets().Has("openrouter", "apiKey") || !exists(path) {
			t.Fatal("accepted a readable key file")
		}
		target := filepath.Join(t.TempDir(), "elsewhere")
		if err := os.WriteFile(target, []byte(legacyKey), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := errors.Join(os.Remove(path), os.Symlink(target, path)); err != nil {
			t.Fatal(err)
		}
		manager.MigrateOpenRouterKey()
		if manager.Secrets().Has("openrouter", "apiKey") || !exists(path) {
			t.Fatal("followed a symlink")
		}
	})
	for name, broken := range map[string]*failingBackend{"a failed write keeps the file": {set: true}, "a bad read back keeps the file": {lossy: true}} {
		t.Run(name, func(t *testing.T) {
			memory := NewMemorySecretBackend()
			broken.SecretBackend = memory
			manager, path := setup(t, legacyKey, broken)
			manager.MigrateOpenRouterKey()
			if manager.Secrets().Has("openrouter", "apiKey") || !exists(path) {
				t.Fatal("lost or half-saved the key")
			}
			// The next start succeeds.
			next := NewManager(manager.dir, nil)
			next.SetSecretBackend(memory)
			next.MigrateOpenRouterKey()
			if stored(t, next) != legacyKey || exists(path) {
				t.Fatal("retry did not migrate")
			}
		})
	}
}

func TestExistingRegistryEnablesOpenRouter(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, registryName), []byte(`{"version":1,"plugins":[{"plugin":{"id":"reading-stats","source":"bundled","enabled":true,"revision":2}}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	manager := NewManager(dir, nil)
	if !manager.IsEnabled("openrouter") {
		t.Fatal("an existing registry did not enable openrouter")
	}
	if _, err := manager.SetEnabled("openrouter", false); err != nil {
		t.Fatal(err)
	}
	if NewManager(dir, nil).IsEnabled("openrouter") {
		t.Fatal("turning openrouter off did not persist")
	}
}
