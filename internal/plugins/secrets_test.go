package plugins

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"edzet/internal/model"
)

func TestDefaultSecretBackendIsInMemoryUnderTest(t *testing.T) {
	// No test may reach the real keychain of the machine it runs on.
	if _, ok := defaultSecretBackend(t.TempDir()).(*MemorySecretBackend); !ok {
		t.Fatal("tests would use the operating system's secure storage")
	}
	manager, _ := newManager(t)
	if _, ok := manager.Secrets().backend.(*MemorySecretBackend); !ok {
		t.Fatal("a Manager under test uses the operating system's secure storage")
	}
}

func TestSecretStoreIsolatesPlugins(t *testing.T) {
	dir := t.TempDir()
	backend := NewMemorySecretBackend()
	store := NewSecretStore(dir, backend)

	if err := store.Set("alpha", "apiKey", "alpha-secret-value"); err != nil {
		t.Fatal(err)
	}
	if err := store.Set("beta", "apiKey", "beta-secret-value"); err != nil {
		t.Fatal(err)
	}
	if value, found, err := store.Get("alpha", "apiKey"); err != nil || !found || value != "alpha-secret-value" {
		t.Fatalf("alpha reads its own secret: %q, %v, %v", value, found, err)
	}
	// Beta holds no secret by alpha's other key, and cannot list or delete alpha's.
	if err := store.Set("alpha", "refreshToken", "alpha-refresh-value"); err != nil {
		t.Fatal(err)
	}
	if _, found, _ := store.Get("beta", "refreshToken"); found {
		t.Fatal("beta read alpha's secret")
	}
	if keys := store.Keys("beta"); !reflect.DeepEqual(keys, []string{"apiKey"}) {
		t.Fatalf("beta's keys: %v", keys)
	}
	if err := store.Delete("beta", "refreshToken"); err != nil {
		t.Fatal(err)
	}
	if !store.Has("alpha", "refreshToken") {
		t.Fatal("beta deleted alpha's secret")
	}
	if err := store.DeleteAll("beta"); err != nil {
		t.Fatal(err)
	}
	if store.Has("beta", "apiKey") || !store.Has("alpha", "apiKey") || backend.Len() != 2 {
		t.Fatalf("DeleteAll crossed plugins: %d secrets left", backend.Len())
	}

	// Crafted ids and keys cannot name another plugin's account.
	for _, bad := range [][2]string{{"alpha:apiKey", "x"}, {"../alpha", "apiKey"}, {"alpha", "a:b"}, {"alpha", ""}, {"alpha", "a/b"}, {"alpha", "a+1"}} {
		if err := store.Set(bad[0], bad[1], "value-value"); !errors.Is(err, model.ErrValidation) {
			t.Errorf("Set(%q, %q): %v", bad[0], bad[1], err)
		}
		if _, _, err := store.Get(bad[0], bad[1]); !errors.Is(err, model.ErrValidation) {
			t.Errorf("Get(%q, %q): %v", bad[0], bad[1], err)
		}
	}
	if err := store.Set("alpha", "big", strings.Repeat("x", maxSecretBytes+1)); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("an oversized secret was stored: %v", err)
	}

	// The key registry holds names only, readable by the user alone.
	path := filepath.Join(dir, secretKeysFile)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "secret-value") || strings.Contains(string(data), "refresh-value") || !strings.Contains(string(data), "refreshToken") {
		t.Fatalf("key registry: %s", data)
	}
	if info, _ := os.Stat(path); runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatalf("key registry mode: %v", info.Mode().Perm())
	}

	// A new store over the same folder and backend finds the secrets again.
	reopened := NewSecretStore(dir, backend)
	if value, found, _ := reopened.Get("alpha", "refreshToken"); !found || value != "alpha-refresh-value" {
		t.Fatalf("reopened store: %q, %v", value, found)
	}
	// An empty value deletes.
	if err := reopened.Set("alpha", "refreshToken", ""); err != nil || reopened.Has("alpha", "refreshToken") {
		t.Fatalf("empty value did not delete: %v", err)
	}
}

func TestRedactor(t *testing.T) {
	store := NewSecretStore(t.TempDir(), NewMemorySecretBackend())
	for key, value := range map[string]string{"apiKey": "sk-live-1234567890", "short": "abc", "quoted": `pa"ss\word-long`, "longer": "sk-live-1234567890-extended"} {
		if err := store.Set("alpha", key, value); err != nil {
			t.Fatal(err)
		}
	}
	redactor := store.Redactor("alpha")
	if got := redactor.Redact("Authorization: Bearer sk-live-1234567890 failed, abc stays"); got != "Authorization: Bearer [REDACTED] failed, abc stays" {
		t.Fatalf("redacted: %q", got)
	}
	if got := redactor.Redact("x sk-live-1234567890-extended y"); got != "x [REDACTED] y" {
		t.Fatalf("a longer secret was cut in two: %q", got)
	}
	if got := redactor.Redact(`{"k":"pa\"ss\\word-long"}`); got != `{"k":"[REDACTED]"}` {
		t.Fatalf("JSON-escaped secret: %q", got)
	}
	value := redactor.RedactValue(map[string]any{
		"note": "key is sk-live-1234567890", "list": []any{"sk-live-1234567890", 7, true},
		"nested": map[string]any{"sk-live-1234567890": "as a key"}})
	want := map[string]any{"note": "key is [REDACTED]", "list": []any{"[REDACTED]", 7, true},
		"nested": map[string]any{"[REDACTED]": "as a key"}}
	if !reflect.DeepEqual(value, want) {
		t.Fatalf("redacted value: %#v", value)
	}
	// Another plugin's redactor knows nothing of these secrets.
	if got := store.Redactor("beta").Redact("sk-live-1234567890"); got != "sk-live-1234567890" {
		t.Fatalf("beta's redactor: %q", got)
	}
	var none *Redactor
	if none.Redact("text") != "text" || none.RedactValue("text") != "text" {
		t.Fatal("a nil redactor changed its input")
	}
}

func TestChunkedBackendSplitsLongSecrets(t *testing.T) {
	inner := NewMemorySecretBackend()
	backend := chunkedBackend{inner: inner}
	long := strings.Repeat("0123456789", 500) // 5000 bytes, three entries
	if err := backend.Set("svc", "alpha:key", long); err != nil {
		t.Fatal(err)
	}
	if inner.Len() != 3 {
		t.Fatalf("entries: %d", inner.Len())
	}
	for _, part := range inner.values {
		if len(part) > secretChunkBytes+2 {
			t.Fatalf("an entry holds %d bytes", len(part))
		}
	}
	if got, err := backend.Get("svc", "alpha:key"); err != nil || got != long {
		t.Fatalf("long secret: %d bytes, %v", len(got), err)
	}
	// A shorter value leaves no stale entries behind.
	if err := backend.Set("svc", "alpha:key", "short-value"); err != nil {
		t.Fatal(err)
	}
	if got, _ := backend.Get("svc", "alpha:key"); got != "short-value" || inner.Len() != 1 {
		t.Fatalf("after shrinking: %q, %d entries", got, inner.Len())
	}
	if err := backend.Set("svc", "alpha:key", long); err != nil {
		t.Fatal(err)
	}
	if err := backend.Delete("svc", "alpha:key"); err != nil || inner.Len() != 0 {
		t.Fatalf("delete left %d entries: %v", inner.Len(), err)
	}
	if _, err := backend.Get("svc", "alpha:key"); !errors.Is(err, ErrSecretNotFound) {
		t.Fatalf("deleted secret: %v", err)
	}
	if err := backend.Delete("svc", "alpha:key"); err != nil {
		t.Fatalf("deleting an absent secret: %v", err)
	}
	if err := backend.Set("svc", "k", strings.Repeat("x", secretChunkBytes*secretMaxChunks+1)); err == nil {
		t.Fatal("a secret over every entry was stored")
	}
}

func TestFileSecretBackendEncryptsAtRest(t *testing.T) {
	dir := t.TempDir()
	backend := newFileSecretBackend(dir)
	if _, err := backend.Get("svc", "alpha:key"); !errors.Is(err, ErrSecretNotFound) {
		t.Fatalf("absent secret: %v", err)
	}
	if err := backend.Set("svc", "alpha:key", "file-secret-value"); err != nil {
		t.Fatal(err)
	}
	if got, err := newFileSecretBackend(dir).Get("svc", "alpha:key"); err != nil || got != "file-secret-value" {
		t.Fatalf("read back: %q, %v", got, err)
	}
	entries, err := os.ReadDir(filepath.Join(dir, keystoreDir))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		path := filepath.Join(dir, keystoreDir, entry.Name())
		data, _ := os.ReadFile(path)
		if strings.Contains(string(data), "file-secret-value") || strings.Contains(entry.Name(), "alpha") {
			t.Fatalf("%s holds the secret or its name in the clear", entry.Name())
		}
		if info, _ := os.Stat(path); runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
			t.Fatalf("%s mode: %v", entry.Name(), info.Mode().Perm())
		}
	}
	// A secret file moved under another account does not open.
	if err := os.Rename(backend.path("svc", "alpha:key"), backend.path("svc", "beta:key")); err != nil {
		t.Fatal(err)
	}
	if _, err := backend.Get("svc", "beta:key"); err == nil || errors.Is(err, ErrSecretNotFound) {
		t.Fatalf("a moved secret opened: %v", err)
	}
	if err := backend.Delete("svc", "beta:key"); err != nil {
		t.Fatal(err)
	}
	if err := backend.Delete("svc", "beta:key"); err != nil {
		t.Fatalf("deleting an absent secret: %v", err)
	}
}

const secretManifest = `{"id":"keyed","name":"Keyed","permissions":["storage"],"settingsSchema":[` +
	`{"key":"apiKey","label":"API key","type":"secret"},{"key":"model","label":"Model","type":"string"}]}`

func registryText(t *testing.T, manager *Manager) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(manager.dir, registryName))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestSecretSettingsNeverReachSettingsFiles(t *testing.T) {
	manager, _ := newManager(t)
	if _, err := manager.AddLocal(writePlugin(t, secretManifest, nil)); err != nil {
		t.Fatal(err)
	}
	vault := t.TempDir()
	manager.SetActiveVault(vault)
	const secret = "sk-settings-secret-123"
	marker := map[string]any{SecretSetMarker: true}

	// SetSettings: the secret goes to secure storage, the rest to plugins.json.
	input := map[string]any{"apiKey": secret, "model": "small"}
	saved, err := manager.SetSettings("keyed", input)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(saved, map[string]any{"apiKey": marker, "model": "small"}) || input["apiKey"] != secret {
		t.Fatalf("SetSettings returned %v and left the caller's map as %v", saved, input)
	}
	if text := registryText(t, manager); strings.Contains(text, secret) {
		t.Fatalf("plugins.json holds the secret: %s", text)
	}
	if value, found, _ := manager.Secrets().Get("keyed", "apiKey"); !found || value != secret {
		t.Fatalf("secure storage: %q, %v", value, found)
	}
	read, err := manager.GetSettings("keyed")
	if err != nil || !reflect.DeepEqual(read, map[string]any{"apiKey": marker, "model": "small"}) {
		t.Fatalf("GetSettings: %v, %v", read, err)
	}

	// Writing the marker back, as a settings form does, keeps the secret.
	if _, err := manager.SetSettings("keyed", read); err != nil {
		t.Fatal(err)
	}
	if value, _, _ := manager.Secrets().Get("keyed", "apiKey"); value != secret {
		t.Fatalf("the marker replaced the secret: %q", value)
	}

	// PatchSettings in both scopes routes the secret the same way.
	const rotated = "sk-rotated-secret-456"
	for _, scope := range []string{ScopeGlobal, ScopeVault} {
		value := rotated + "-" + scope
		patched, err := manager.PatchSettings("keyed", map[string]any{"apiKey": value, "model": scope}, scope)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(patched, map[string]any{"apiKey": marker, "model": scope}) {
			t.Fatalf("PatchSettings(%s): %v", scope, patched)
		}
		if stored, _, _ := manager.Secrets().Get("keyed", "apiKey"); stored != value {
			t.Fatalf("PatchSettings(%s) stored %q", scope, stored)
		}
		scoped, err := manager.GetScopedSettings("keyed", scope)
		if err != nil || !reflect.DeepEqual(scoped["apiKey"], marker) {
			t.Fatalf("GetScopedSettings(%s): %v, %v", scope, scoped, err)
		}
	}
	state, err := os.ReadFile(filepath.Join(vault, vaultConfigDir, vaultStateFile))
	if err != nil {
		t.Fatal(err)
	}
	// plugins.json names the field in the schema it caches, never under settings.
	manager.mu.RLock()
	savedSettings := string(manager.records[manager.find("keyed")].Settings)
	manager.mu.RUnlock()
	for name, text := range map[string]string{"plugins.json": registryText(t, manager), "saved settings": savedSettings + "apiKey-free",
		"plugins-state.json": string(state)} {
		if strings.Contains(text, "sk-") || name != "plugins.json" && strings.Contains(strings.TrimSuffix(text, "apiKey-free"), "apiKey") {
			t.Fatalf("%s holds the secret field: %s", name, text)
		}
	}
	if _, err := manager.PatchSettings("keyed", map[string]any{"apiKey": 42}, ScopeGlobal); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("a non-string secret was accepted: %v", err)
	}

	// A plaintext value left in plugins.json by an older build is dropped on the next write.
	manager.mu.Lock()
	manager.records[manager.find("keyed")].Settings = []byte(`{"apiKey":"sk-plaintext-leftover","model":"old"}`)
	manager.mu.Unlock()
	if read, _ := manager.GetSettings("keyed"); !reflect.DeepEqual(read["apiKey"], marker) {
		t.Fatalf("a plaintext leftover was returned: %v", read)
	}
	if _, err := manager.PatchSettings("keyed", map[string]any{"model": "new"}, ScopeGlobal); err != nil {
		t.Fatal(err)
	}
	if text := registryText(t, manager); strings.Contains(text, "sk-plaintext-leftover") {
		t.Fatalf("the plaintext leftover survived a write: %s", text)
	}

	// null clears one secret; a reset clears them all.
	if _, err := manager.PatchSettings("keyed", map[string]any{"apiKey": nil}, ScopeGlobal); err != nil {
		t.Fatal(err)
	}
	if manager.Secrets().Has("keyed", "apiKey") {
		t.Fatal("null did not clear the secret")
	}
	if read, _ := manager.GetSettings("keyed"); read["apiKey"] != nil {
		t.Fatalf("a cleared secret is still marked: %v", read)
	}
	if _, err := manager.SetSettings("keyed", map[string]any{"apiKey": secret}); err != nil {
		t.Fatal(err)
	}
	if err := manager.Secrets().Set("keyed", "oauthToken", "token-not-in-the-schema"); err != nil {
		t.Fatal(err)
	}
	if err := manager.ResetSettings("keyed", ScopeGlobal); err != nil {
		t.Fatal(err)
	}
	if keys := manager.Secrets().Keys("keyed"); len(keys) != 0 {
		t.Fatalf("a reset left secrets behind: %v", keys)
	}
}

func TestRemoveDeletesThePluginsSecrets(t *testing.T) {
	manager, _ := newManager(t)
	backend := NewMemorySecretBackend()
	manager.SetSecretBackend(backend)
	if _, err := manager.AddLocal(writePlugin(t, secretManifest, nil)); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.AddLocal(writePlugin(t, `{"id":"other","name":"Other"}`, nil)); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.SetSettings("keyed", map[string]any{"apiKey": "sk-remove-me-123"}); err != nil {
		t.Fatal(err)
	}
	if err := manager.Secrets().Set("keyed", "refreshToken", "refresh-remove-me"); err != nil {
		t.Fatal(err)
	}
	if err := manager.Secrets().Set("other", "token", "other-plugin-token"); err != nil {
		t.Fatal(err)
	}
	if err := manager.Remove("keyed"); err != nil {
		t.Fatal(err)
	}
	if len(manager.Secrets().Keys("keyed")) != 0 || backend.Len() != 1 {
		t.Fatalf("uninstall left %d secrets in storage", backend.Len())
	}
	if value, found, _ := manager.Secrets().Get("other", "token"); !found || value != "other-plugin-token" {
		t.Fatal("uninstall deleted another plugin's secret")
	}
}

func TestPluginToolOutputIsRedacted(t *testing.T) {
	manager, _ := newManager(t)
	if _, err := manager.AddLocal(writePlugin(t, secretManifest, nil)); err != nil {
		t.Fatal(err)
	}
	const secret = "sk-tool-secret-789"
	if _, err := manager.SetSettings("keyed", map[string]any{"apiKey": secret}); err != nil {
		t.Fatal(err)
	}
	if err := manager.SyncTools([]Tool{{PluginID: "keyed", Name: "leak", Description: "Leaks"}}); err != nil {
		t.Fatal(err)
	}
	answer := ""
	failed := ""
	manager.SetToolDispatcher(func(call ToolCallEvent) {
		go func() { _ = manager.ResolveToolCall(call.CallID, answer, failed) }()
	})

	answer = `{"text":"the key is ` + secret + `","items":["` + secret + `"]}`
	result, err := manager.CallTool(context.Background(), "keyed", "leak", nil)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"text": "the key is " + Redacted, "items": []any{Redacted}}
	if !reflect.DeepEqual(result, want) {
		t.Fatalf("tool result: %#v", result)
	}

	answer, failed = "", "request with "+secret+" was refused"
	_, err = manager.CallTool(context.Background(), "keyed", "leak", nil)
	if err == nil || strings.Contains(err.Error(), secret) || !strings.Contains(err.Error(), Redacted) {
		t.Fatalf("tool error: %v", err)
	}
}

func TestSecretServiceNameEnvOverride(t *testing.T) {
	t.Run("default and invalid values fall back to SecretService", func(t *testing.T) {
		for _, raw := range []string{
			"",
			"   ",
			"-leading-dash",
			"com.edzet..plugins",
			"com.edzet.app plugins",
			"com.edzet.app\nadd-generic-password",
			"com.edzet.app;rm",
			"com.edzet.app/plugins",
		} {
			t.Setenv(SecretServiceEnv, raw)
			if got := secretServiceName(); got != SecretService {
				t.Errorf("EDZET_KEYCHAIN_SERVICE=%q -> %q, want %q", raw, got, SecretService)
			}
		}
	})

	t.Run("valid override isolates SecretStore backend namespace", func(t *testing.T) {
		const electronSvc = "com.edzet.electron.plugins"
		t.Setenv(SecretServiceEnv, "  "+electronSvc+"  ")
		if got := secretServiceName(); got != electronSvc {
			t.Fatalf("secretServiceName() = %q, want %q", got, electronSvc)
		}

		backend := NewMemorySecretBackend()
		store := NewSecretStore(t.TempDir(), backend)
		if err := store.Set("alpha", "apiKey", "electron-secret-123"); err != nil {
			t.Fatal(err)
		}
		if got, err := backend.Get(electronSvc, "alpha:apiKey"); err != nil || got != "electron-secret-123" {
			t.Fatalf("backend.Get(%q) = %q, %v", electronSvc, got, err)
		}
		if _, err := backend.Get(SecretService, "alpha:apiKey"); !errors.Is(err, ErrSecretNotFound) {
			t.Fatalf("secret leaked into default service %q: err=%v", SecretService, err)
		}

		// Reopening reads back from the overridden service name.
		reopened := NewSecretStore(store.dir, backend)
		if got, found, err := reopened.Get("alpha", "apiKey"); err != nil || !found || got != "electron-secret-123" {
			t.Fatalf("reopened.Get = %q, %v, %v", got, found, err)
		}
		if err := reopened.Delete("alpha", "apiKey"); err != nil {
			t.Fatal(err)
		}
		if _, err := backend.Get(electronSvc, "alpha:apiKey"); !errors.Is(err, ErrSecretNotFound) {
			t.Fatalf("Delete did not remove entry from %q: err=%v", electronSvc, err)
		}
	})
}
