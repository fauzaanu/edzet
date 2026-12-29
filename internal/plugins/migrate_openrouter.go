package plugins

// Earlier versions kept the OpenRouter key in an owner-only file in the app
// data folder. It now belongs to the built-in openrouter plugin's secrets.

import (
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

const (
	openRouterPlugin   = "openrouter"
	openRouterSecret   = "apiKey"
	openRouterKeyFile  = "openrouter.key"
	openRouterKeyLimit = 4096
)

func validOpenRouterKey(key string) bool {
	return key != "" && len(key) <= openRouterKeyLimit &&
		!strings.ContainsFunc(key, func(r rune) bool { return r < '!' || r > '~' })
}

// MigrateOpenRouterKey moves the key file of an earlier version into secure
// storage. Call it once, before plugins load. A stored secret is never
// overwritten, and the file is removed only after the stored value reads back
// unchanged, so any failure leaves it for the next start. The key itself is
// never logged or returned.
func (m *Manager) MigrateOpenRouterKey() {
	path := filepath.Join(m.dir, openRouterKeyFile)
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return
	}
	keep := func(reason string) {
		slog.Warn("OpenRouter key file was not migrated", "reason", reason)
	}
	if plugin, err := m.Get(openRouterPlugin); err != nil || plugin.Source != SourceBundled {
		keep("the built-in plugin is not available")
		return
	}
	store := m.Secrets()
	if _, found, err := store.Get(openRouterPlugin, openRouterSecret); err != nil {
		keep("secure storage could not be read")
		return
	} else if found {
		return
	}
	key, ok := readOpenRouterKeyFile(path)
	if !ok {
		keep("the file is not a private file holding a valid key")
		return
	}
	if err := store.Set(openRouterPlugin, openRouterSecret, key); err != nil {
		// Set records the name first; drop it so no key reads as saved.
		_ = store.Delete(openRouterPlugin, openRouterSecret)
		keep("secure storage could not be written")
		return
	}
	// Read the backend itself: the store answers from its cache.
	if saved, err := store.backend.Get(secretServiceName(), secretAccount(openRouterPlugin, openRouterSecret)); err != nil || saved != key {
		_ = store.Delete(openRouterPlugin, openRouterSecret)
		keep("the saved key did not read back")
		return
	}
	if err := os.Remove(path); err != nil {
		slog.Warn("OpenRouter key was migrated but its old file could not be removed")
	}
}

func readOpenRouterKeyFile(path string) (string, bool) {
	file, err := openKeyFile(path)
	if err != nil {
		return "", false
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !privateKeyFile(info) || info.Size() > openRouterKeyLimit {
		return "", false
	}
	data, err := io.ReadAll(io.LimitReader(file, openRouterKeyLimit+1))
	key := strings.TrimSpace(string(data))
	return key, err == nil && validOpenRouterKey(key)
}
