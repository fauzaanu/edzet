package plugins

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"edzet/internal/legacy"
)

func benchPlugin(tb testing.TB, id string) string {
	tb.Helper()
	dir, err := filepath.EvalSymlinks(tb.TempDir())
	if err != nil {
		tb.Fatal(err)
	}
	manifest := `{"id":"` + id + `","name":"Plugin ` + id + `","version":"1.0.0","styles":["style.css"]}`
	for name, content := range map[string]string{ManifestName: manifest, "index.js": "export function activate() {}\n", "style.css": "p{}\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0644); err != nil {
			tb.Fatal(err)
		}
	}
	return dir
}

func TestLocalManifestEditsStillShowAtOnce(t *testing.T) {
	t.Parallel()
	manager, _ := newManager(t)
	dir := writePlugin(t, validManifest, nil)
	if _, err := manager.AddLocal(dir); err != nil {
		t.Fatal(err)
	}
	get := func() Plugin {
		t.Helper()
		plugin, err := manager.Get("hello-world")
		if err != nil {
			t.Fatal(err)
		}
		list, err := manager.List()
		if err != nil || len(list) != 1 || list[0].Name != plugin.Name || list[0].Error != plugin.Error {
			t.Fatalf("List = %+v, %v; Get = %+v", list, err, plugin)
		}
		return plugin
	}
	if plugin := get(); plugin.Name != "Hello World" || plugin.Error != "" {
		t.Fatalf("plugin = %+v", plugin)
	}
	manager.manifestMu.Lock()
	cached := len(manager.manifests[dir].files)
	manager.manifestMu.Unlock()
	if cached != 2 {
		t.Fatalf("cached manifest tracks %d files, want the manifest and its entry", cached)
	}

	// A caller cannot change the cached manifest through the slices it gets.
	first := get()
	first.Permissions = append(first.Permissions, "x")
	writeFiles(t, dir, `{"id":"hello-world","name":"Renamed By Hand","version":"2.0.0","styles":["a.css"]}`,
		map[string]string{"a.css": "p{}\n"})
	if plugin := get(); plugin.Name != "Renamed By Hand" || plugin.Version != "2.0.0" || len(plugin.Styles) != 1 || plugin.Error != "" {
		t.Fatalf("an edit by hand was not shown: %+v", plugin)
	}
	styles := get().Styles
	styles[0] = "changed.css"
	if plugin := get(); plugin.Styles[0] != "a.css" {
		t.Fatalf("a caller changed the cached manifest: %+v", plugin.Styles)
	}

	// A file the manifest names going missing, and coming back, both show.
	if err := os.Remove(filepath.Join(dir, "a.css")); err != nil {
		t.Fatal(err)
	}
	if plugin := get(); !strings.Contains(plugin.Error, "a.css") {
		t.Fatalf("a missing stylesheet was hidden by the cache: %+v", plugin)
	}
	writeFiles(t, dir, "", map[string]string{"a.css": "p{}\n"})
	if plugin := get(); plugin.Error != "" {
		t.Fatalf("a restored stylesheet still reports %q", plugin.Error)
	}

	// A manifest that now declares another id is reported, never cached over.
	writeFiles(t, dir, `{"id":"another-id","name":"Other","version":"1.0.0"}`, map[string]string{})
	if plugin := get(); !strings.Contains(plugin.Error, "another-id") {
		t.Fatalf("a changed id was not reported: %+v", plugin)
	}
}

func TestEarlierManifestNameIsCachedUntilReplaced(t *testing.T) {
	t.Parallel()
	manager, _ := newManager(t)
	dir := writePlugin(t, "", map[string]string{
		legacy.PluginManifest: `{"id":"hello-world","name":"Earlier","version":"1.0.0"}`,
		"index.js":            "export function activate() {}\n",
	})
	if _, err := manager.AddLocal(dir); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if plugin, err := manager.Get("hello-world"); err != nil || plugin.Name != "Earlier" || plugin.Error != "" {
			t.Fatalf("earlier manifest = %+v, %v", plugin, err)
		}
	}
	// A current manifest takes over as soon as it appears.
	writeFiles(t, dir, `{"id":"hello-world","name":"Current","version":"1.0.0"}`, map[string]string{})
	if plugin, err := manager.Get("hello-world"); err != nil || plugin.Name != "Current" {
		t.Fatalf("current manifest did not replace the earlier one: %+v, %v", plugin, err)
	}
}

func TestManagedManifestIsReadOncePerChange(t *testing.T) {
	t.Parallel()
	manager, _ := newManager(t)
	created, err := manager.Create(CreateInput{ID: "made-here", Name: "Made Here", EntryCode: "export function activate() {}\n", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if plugin, err := manager.Get("made-here"); err != nil || plugin.Name != "Made Here" || plugin.Error != "" {
		t.Fatalf("created plugin = %+v, %v", plugin, err)
	}
	manager.manifestMu.Lock()
	_, cached := manager.manifests[created.Path]
	manager.manifestMu.Unlock()
	if !cached {
		t.Fatal("the manifest of a managed plugin was not cached")
	}
	// Writing through Edzet, and reloading, read the manifest again.
	manifest := `{"id":"made-here","name":"Written","version":"1.0.1","entry":"index.js"}`
	if written, err := manager.WriteFile("made-here", ManifestName, manifest); err != nil || written.Name != "Written" {
		t.Fatalf("WriteFile = %+v, %v", written, err)
	}
	if plugin, _ := manager.Get("made-here"); plugin.Name != "Written" || plugin.Version != "1.0.1" {
		t.Fatalf("a written manifest was hidden by the cache: %+v", plugin)
	}
	path := filepath.Join(created.Path, ManifestName)
	if err := os.WriteFile(path, []byte(`{"id":"made-here","name":"By Hand","version":"1.0.2","entry":"index.js"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := manager.Reload("made-here"); err != nil {
		t.Fatal(err)
	}
	if plugin, _ := manager.Get("made-here"); plugin.Name != "By Hand" {
		t.Fatalf("reload did not read the manifest again: %+v", plugin)
	}
	if _, err := manager.SetEnabled("made-here", false); err != nil {
		t.Fatal(err)
	}
	if err := manager.Remove("made-here"); err != nil {
		t.Fatal(err)
	}
	manager.manifestMu.Lock()
	left := len(manager.manifests)
	manager.manifestMu.Unlock()
	if left != 0 {
		t.Fatal("a removed plugin left its manifest cached")
	}
}

func TestToolsFollowEnabledState(t *testing.T) {
	t.Parallel()
	manager, _ := newManager(t)
	for _, id := range []string{"plugin-a", "plugin-b"} {
		if _, err := manager.AddLocal(benchPlugin(t, id)); err != nil {
			t.Fatal(err)
		}
	}
	if err := manager.SyncTools([]Tool{{PluginID: "plugin-a", Name: "one", Description: "One"}, {PluginID: "plugin-b", Name: "two", Description: "Two"}}); err != nil {
		t.Fatal(err)
	}
	if tools := manager.Tools(); len(tools) != 2 {
		t.Fatalf("tools = %+v", tools)
	}
	if _, err := manager.SetEnabled("plugin-b", false); err != nil {
		t.Fatal(err)
	}
	if tools := manager.Tools(); len(tools) != 1 || tools[0].PluginID != "plugin-a" {
		t.Fatalf("tools of a disabled plugin still listed: %+v", tools)
	}
	if !manager.hasTool("plugin-a", "one") || manager.hasTool("plugin-b", "two") || manager.hasTool("plugin-a", "two") {
		t.Fatal("hasTool disagrees with the enabled catalog")
	}
}

// Enabled checks and asset requests must not wait while List reads manifests.
func TestListAndEnabledChecksRunConcurrently(t *testing.T) {
	t.Parallel()
	manager, _ := newManager(t)
	for i := range 4 {
		if _, err := manager.AddLocal(benchPlugin(t, fmt.Sprintf("plugin-%d", i))); err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for range 50 {
				if list, err := manager.List(); err != nil || len(list) != 4 {
					t.Errorf("List = %d, %v", len(list), err)
					return
				}
			}
		})
		wg.Go(func() {
			for range 200 {
				if !manager.IsEnabled("plugin-0") {
					t.Error("plugin-0 reported disabled")
					return
				}
				manager.Tools()
			}
		})
	}
	wg.Go(func() {
		for i := range 20 {
			if _, err := manager.SetEnabled("plugin-3", i%2 == 0); err != nil {
				t.Error(err)
				return
			}
		}
	})
	wg.Wait()
}

func benchManager(b *testing.B, source SourceKind) *Manager {
	dir, err := filepath.EvalSymlinks(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	manager := withoutBundled(NewManager(dir, nil))
	var tools []Tool
	for i := range 16 {
		id := fmt.Sprintf("plugin-%02d", i)
		if source == SourceLocal {
			if _, err := manager.AddLocal(benchPlugin(b, id)); err != nil {
				b.Fatal(err)
			}
		} else if _, err := manager.Create(CreateInput{ID: id, Name: "Plugin " + id, EntryCode: "export function activate() {}\n", StylesCSS: "p{}\n", Enabled: true, Confirmed: true}); err != nil {
			b.Fatal(err)
		}
		for j := range 8 {
			tools = append(tools, Tool{PluginID: id, Name: fmt.Sprintf("tool_%d", j), Description: "A tool"})
		}
	}
	if err := manager.SyncTools(tools); err != nil {
		b.Fatal(err)
	}
	return manager
}

func BenchmarkManagerList(b *testing.B) {
	for _, source := range []SourceKind{SourceCustom, SourceLocal} {
		b.Run(string(source), func(b *testing.B) {
			manager := benchManager(b, source)
			b.ReportAllocs()
			b.RunParallel(func(pb *testing.PB) {
				for pb.Next() {
					if list, err := manager.List(); err != nil || len(list) != len(starterPlugins) {
						b.Fatalf("List = %d, %v", len(list), err)
					}
					manager.IsEnabled("plugin-00")
				}
			})
		})
	}
}

func BenchmarkManagerTools(b *testing.B) {
	manager := benchManager(b, SourceCustom)
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if tools := manager.Tools(); len(tools) != 128 {
				b.Fatalf("Tools = %d", len(tools))
			}
			manager.IsEnabled("plugin-00")
		}
	})
}
