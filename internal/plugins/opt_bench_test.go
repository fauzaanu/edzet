package plugins

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

type barrierSecretBackend struct {
	inner     SecretBackend
	gateAcct  string
	entered   chan struct{}
	release   chan struct{}
	enterOnce *sync.Once
}

func (b barrierSecretBackend) maybeBlock(account string) {
	if account == b.gateAcct && b.entered != nil {
		b.enterOnce.Do(func() { close(b.entered) })
		<-b.release
	}
}

func (b barrierSecretBackend) Get(service, account string) (string, error) {
	return b.inner.Get(service, account)
}
func (b barrierSecretBackend) Set(service, account, value string) error {
	b.maybeBlock(account)
	return b.inner.Set(service, account, value)
}
func (b barrierSecretBackend) Delete(service, account string) error {
	b.maybeBlock(account)
	return b.inner.Delete(service, account)
}

func TestSecretStoreNonBlockingAcrossPlugins(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	backend := barrierSecretBackend{
		inner:     NewMemorySecretBackend(),
		gateAcct:  secretAccount("plugin-a", "apiKey"),
		entered:   entered,
		release:   release,
		enterOnce: &once,
	}
	store := NewSecretStore(dir, backend)
	if err := store.Set("plugin-b", "token", "secret-value-b-12345"); err != nil {
		t.Fatal(err)
	}
	// Prime redactor for plugin-b.
	if r := store.Redactor("plugin-b"); r.Redact("hello secret-value-b-12345") != "hello "+Redacted {
		t.Fatal("plugin-b redactor failed")
	}

	// Start a blocked Set on plugin-a.
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_ = store.Set("plugin-a", "apiKey", "secret-value-a-67890")
	}()
	<-entered

	// While plugin-a is blocked inside backend.Set, plugin-b Has and Redactor
	// must complete without waiting for release.
	done := make(chan struct{})
	go func() {
		if !store.Has("plugin-b", "token") {
			t.Error("expected plugin-b secret")
		}
		r := store.Redactor("plugin-b")
		if r.Redact("x secret-value-b-12345 y") != "x "+Redacted+" y" {
			t.Error("cached redactor failed")
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		close(release)
		t.Fatal("plugin-b blocked on plugin-a backend I/O")
	}
	close(release)
	wg.Wait()
}

func TestManagerRemoveDoesNotBlockIsEnabled(t *testing.T) {
	t.Parallel()
	mgr := NewManager(t.TempDir(), nil)
	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	backend := barrierSecretBackend{
		inner:     NewMemorySecretBackend(),
		gateAcct:  secretAccount("removable", "key"),
		entered:   entered,
		release:   release,
		enterOnce: &once,
	}
	mgr.SetSecretBackend(NewMemorySecretBackend())
	folder := writePlugin(t, `{"id":"removable","name":"Removable","permissions":["storage"]}`, nil)
	if _, err := mgr.AddLocal(folder); err != nil {
		t.Fatal(err)
	}
	// Install barrier backend after AddLocal, then store the secret directly in inner + registry.
	mgr.SetSecretBackend(backend.inner)
	if err := mgr.Secrets().Set("removable", "key", "secret-removable-12345"); err != nil {
		t.Fatal(err)
	}
	mgr.Secrets().backend = backend

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_ = mgr.Remove("removable")
	}()
	<-entered

	done := make(chan struct{})
	go func() {
		_ = mgr.IsEnabled(SlideDesign)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		close(release)
		t.Fatal("IsEnabled blocked during Manager.Remove")
	}
	close(release)
	wg.Wait()
}

func BenchmarkSecretStoreRedactor(b *testing.B) {
	store := NewSecretStore(b.TempDir(), NewMemorySecretBackend())
	if err := store.Set("openrouter", "apiKey", "sk-or-v1-0123456789abcdef0123456789abcdef"); err != nil {
		b.Fatal(err)
	}
	_ = store.Redactor("openrouter")
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		r := store.Redactor("openrouter")
		_ = r.Redact("hello sk-or-v1-0123456789abcdef0123456789abcdef world")
	}
}

func BenchmarkManagerListBundled(b *testing.B) {
	mgr := NewManager(b.TempDir(), nil)
	if _, err := mgr.List(); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := mgr.List(); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkManagerDeckDesigns(b *testing.B) {
	mgr := NewManager(b.TempDir(), nil)
	_ = mgr.DeckDesigns("")
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_ = mgr.DeckDesigns("")
	}
}

func BenchmarkManagerAllTools(b *testing.B) {
	mgr := NewManager(b.TempDir(), nil)
	_ = mgr.AllTools()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_ = mgr.AllTools()
	}
}

func BenchmarkDataStoreWriteWith1000Files(b *testing.B) {
	mgr := NewManager(b.TempDir(), nil)
	folder := filepath.Join(b.TempDir(), "alpha")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "edzet-plugin.json"), []byte(`{"id":"alpha","name":"Alpha","permissions":["storage"]}`), 0o600); err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "index.js"), []byte("export function activate() {}"), 0o600); err != nil {
		b.Fatal(err)
	}
	if _, err := mgr.AddLocal(folder); err != nil {
		b.Fatal(err)
	}
	session, err := mgr.IssueSession("alpha")
	if err != nil {
		b.Fatal(err)
	}
	store := mgr.Data()
	payload := []byte("hello world payload")
	for i := range 1000 {
		if _, err := store.Write(b.Context(), session, ScopeGlobal, fmt.Sprintf("f-%04d.txt", i), bytes.NewReader(payload), "", nil); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := store.Write(b.Context(), session, ScopeGlobal, "f-0000.txt", bytes.NewReader(payload), "", nil); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkRunWasmModule(b *testing.B) {
	mod := buildWasm(1, nil, "", echoRun)
	input := []byte(`{"hello":"world"}`)
	if _, err := runWasmModule(b.Context(), mod, input, wasmHost{}); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := runWasmModule(b.Context(), mod, input, wasmHost{}); err != nil {
			b.Fatal(err)
		}
	}
}
