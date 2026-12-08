package plugins

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"edzet/internal/model"
)

func TestCanonicalPermissionsAndManifestHardening(t *testing.T) {
	perms := CanonicalPermissions()
	if len(perms) != 12 {
		t.Fatalf("expected 12 canonical permissions, got %d", len(perms))
	}
	if !HasPermission(perms, "editor:read") || HasPermission(perms, "bogus:perm") {
		t.Fatalf("HasPermission check failed")
	}

	// Unknown permission rejected
	_, err := parseManifest([]byte(`{"id":"p1","name":"P1","permissions":["editor:read","not:real"]}`))
	wantCode(t, err, model.ErrValidation)

	// Unsupported apiVersion rejected
	_, err = parseManifest([]byte(`{"apiVersion":2,"id":"p1","name":"P1"}`))
	wantCode(t, err, model.ErrValidation)

	// Future minEdzetVersion rejected
	_, err = parseManifest([]byte(`{"id":"p1","name":"P1","minEdzetVersion":"99.0.0"}`))
	wantCode(t, err, model.ErrValidation)

	// Compatible minEdzetVersion accepted + unknown keys produce Warnings
	m, err := parseManifest([]byte(`{
		"apiVersion": 1,
		"minEdzetVersion": "0.1.0",
		"id": "p1",
		"name": "P1",
		"icon": "Palette",
		"kind": "theme",
		"isolation": "sandbox",
		"permissions": ["ui:css"],
		"settingsSchema": [{"key":"wpm","label":"WPM","type":"number","default":200,"min":60,"max":600}],
		"documentKinds": [{"id":"deck","label":"Slide Deck","icon":"Presentation"}],
		"theme": {"label":"Warm","tokens":{"--accent":"#b45309"}},
		"headlessTools": [{"name":"count_words","description":"Counts words","handler":"word_count"}],
		"extraKey": 123
	}`))
	if err != nil {
		t.Fatalf("valid extended manifest failed: %v", err)
	}
	if len(m.Warnings) != 1 || !strings.Contains(m.Warnings[0], "extraKey") {
		t.Fatalf("expected unknown key warning, got %v", m.Warnings)
	}

	// Bad theme token rejected
	_, err = parseManifest([]byte(`{"id":"p1","name":"P1","theme":{"tokens":{"accent":"#000"}}}`))
	wantCode(t, err, model.ErrValidation)
}

func TestValidateToolInput(t *testing.T) {
	schema := map[string]any{
		"type":                 "object",
		"required":             []any{"title", "count"},
		"additionalProperties": false,
		"properties": map[string]any{
			"title": map[string]any{"type": "string", "minLength": 2, "maxLength": 10},
			"count": map[string]any{"type": "integer", "minimum": 1, "maximum": 5},
			"mode":  map[string]any{"type": "string", "enum": []any{"fast", "slow"}},
			"tags":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
		},
	}

	if err := ValidateToolInput(schema, map[string]any{
		"title": "hello",
		"count": 3,
		"mode":  "fast",
		"tags":  []any{"a", "b"},
	}); err != nil {
		t.Fatalf("valid input rejected: %v", err)
	}

	// Missing required
	wantCode(t, ValidateToolInput(schema, map[string]any{"title": "hello"}), model.ErrValidation)
	// Additional property
	wantCode(t, ValidateToolInput(schema, map[string]any{"title": "hello", "count": 2, "extra": true}), model.ErrValidation)
	// Below minimum
	wantCode(t, ValidateToolInput(schema, map[string]any{"title": "hello", "count": 0}), model.ErrValidation)
	// Bad enum
	wantCode(t, ValidateToolInput(schema, map[string]any{"title": "hello", "count": 2, "mode": "medium"}), model.ErrValidation)
	// Bad array item
	wantCode(t, ValidateToolInput(schema, map[string]any{"title": "hello", "count": 2, "tags": []any{123}}), model.ErrValidation)
}

func TestHeadlessToolsAndPacksAndDocumentKinds(t *testing.T) {
	manager, _ := newManager(t)
	dir := writePlugin(t, `{
		"apiVersion": 1,
		"id": "pack-demo",
		"name": "Pack Demo",
		"version": "1.0.0",
		"permissions": ["ai:tools"],
		"documentKinds": [{"id": "slides", "label": "Slides"}],
		"headlessTools": [
			{
				"name": "greet",
				"description": "Greets someone",
				"handler": "template",
				"template": "Hello, {{name}}!",
				"inputSchema": {
					"type": "object",
					"required": ["name"],
					"properties": {"name": {"type": "string"}}
				}
			},
			{
				"name": "wc",
				"description": "Word count",
				"handler": "word_count"
			}
		]
	}`, map[string]string{
		"index.js":           "export function activate() {}\n",
		"templates/deck.md":  "---\nname: Pitch Deck\nkind: slides\ntitle: Untitled Deck\n---\n# Slide 1\n",
		"styles/formal.json": `{"name":"Formal Pack","register":"formal","instructions":"Use formal tone."}`,
	})

	if _, err := manager.AddLocal(dir); err != nil {
		t.Fatal(err)
	}

	// DocumentKinds
	kinds := manager.ListDocumentKinds()
	if len(kinds) != 1 || kinds[0].ID != "slides" {
		t.Fatalf("expected slides document kind, got %+v", kinds)
	}

	// Packs
	templates := manager.PluginTemplates()
	if len(templates) != 1 || templates[0].ID != "plugin:pack-demo:deck" || templates[0].Kind != "slides" {
		t.Fatalf("unexpected plugin templates: %+v", templates)
	}
	styles := manager.PluginStyles()
	if len(styles) != 1 || styles[0].ID != "plugin:pack-demo:formal" || styles[0].Register != model.RegisterFormal {
		t.Fatalf("unexpected plugin styles: %+v", styles)
	}

	// AllTools + headless CallTool without webview dispatcher
	all := manager.AllTools()
	if len(all) != 2 {
		t.Fatalf("expected 2 headless tools in AllTools, got %+v", all)
	}
	res, err := manager.CallTool(context.Background(), "pack-demo", "greet", map[string]any{"name": "Edzet"})
	if err != nil {
		t.Fatalf("headless greet failed: %v", err)
	}
	m, _ := res.(map[string]any)
	if m["output"] != "Hello, Edzet!" {
		t.Fatalf("unexpected greet result: %+v", res)
	}
	// Schema validation enforced
	_, err = manager.CallTool(context.Background(), "pack-demo", "greet", map[string]any{})
	wantCode(t, err, model.ErrValidation)

	// Disabling hides packs, document kinds, and headless tools
	if _, err := manager.SetEnabled("pack-demo", false); err != nil {
		t.Fatal(err)
	}
	if len(manager.PluginTemplates()) != 0 || len(manager.PluginStyles()) != 0 || len(manager.ListDocumentKinds()) != 0 || len(manager.AllTools()) != 0 {
		t.Fatalf("disabled plugin should not expose packs, kinds, or tools")
	}
}

func TestVaultScopeOverridesAndScopedSettings(t *testing.T) {
	manager, _ := newManager(t)
	globalDir := writePlugin(t, `{"id":"global-one","name":"Global One"}`, nil)
	if _, err := manager.AddLocal(globalDir); err != nil {
		t.Fatal(err)
	}

	vaultRoot := t.TempDir()
	vaultPluginDir := filepath.Join(vaultRoot, ".edzet", "plugins", "vault-helper")
	writeFiles(t, vaultPluginDir, `{"id":"vault-helper","name":"Vault Helper","permissions":["editor:read"]}`, map[string]string{
		"index.js": "export function activate() {}\n",
	})

	revBefore := manager.ToolsRevision()
	manager.SetActiveVault(vaultRoot)
	if manager.ToolsRevision() <= revBefore {
		t.Fatalf("expected ToolsRevision to bump on SetActiveVault")
	}

	// Vault plugin starts disabled with PendingReview: true
	vp, err := manager.Get("vault-helper")
	if err != nil || vp.Enabled || !vp.PendingReview || vp.VaultScope != ScopeVault {
		t.Fatalf("unexpected vault plugin initial state: %+v, %v", vp, err)
	}

	// Enable vault plugin
	vp, err = manager.SetEnabled("vault-helper", true)
	if err != nil || !vp.Enabled || vp.PendingReview {
		t.Fatalf("enabling vault plugin failed: %+v, %v", vp, err)
	}

	// Per-vault override on global plugin
	disabled := false
	gp, err := manager.SetVaultEnabled("global-one", &disabled)
	if err != nil || gp.Enabled || gp.VaultOverride == nil || *gp.VaultOverride != false {
		t.Fatalf("vault override failed: %+v, %v", gp, err)
	}
	if manager.IsEnabled("global-one") {
		t.Fatalf("global-one should be disabled in this vault")
	}
	// Clear override
	gp, err = manager.SetVaultEnabled("global-one", nil)
	if err != nil || !gp.Enabled || gp.VaultOverride != nil {
		t.Fatalf("clearing vault override failed: %+v, %v", gp, err)
	}

	// Scoped PatchSettings & ResetSettings
	patched, err := manager.PatchSettings("global-one", map[string]any{"a": 1, "b": "two"}, ScopeVault)
	if err != nil || patched["b"] != "two" {
		t.Fatalf("vault PatchSettings failed: %+v, %v", patched, err)
	}
	patched, err = manager.PatchSettings("global-one", map[string]any{"b": nil, "c": true}, ScopeVault)
	if err != nil || patched["b"] != nil || patched["c"] != true {
		t.Fatalf("vault PatchSettings delete failed: %+v, %v", patched, err)
	}
	// Global settings remain untouched
	globalSettings, err := manager.GetScopedSettings("global-one", ScopeGlobal)
	if err != nil || len(globalSettings) != 0 {
		t.Fatalf("global settings should be empty, got %+v, %v", globalSettings, err)
	}
	if err := manager.ResetSettings("global-one", ScopeVault); err != nil {
		t.Fatal(err)
	}
	vaultSettings, err := manager.GetScopedSettings("global-one", ScopeVault)
	if err != nil || len(vaultSettings) != 0 {
		t.Fatalf("vault settings should be empty after reset, got %+v, %v", vaultSettings, err)
	}
}

func TestDependenciesCheckedOnEnable(t *testing.T) {
	manager, _ := newManager(t)
	depDir := writePlugin(t, `{"id":"base-lib","name":"Base Lib"}`, nil)
	if _, err := manager.AddLocal(depDir); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.SetEnabled("base-lib", false); err != nil {
		t.Fatal(err)
	}
	childDir := writePlugin(t, `{"id":"child-ext","name":"Child","dependencies":["base-lib"]}`, nil)
	if _, err := manager.AddLocal(childDir); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.SetEnabled("child-ext", false); err != nil {
		t.Fatal(err)
	}
	// Enabling child-ext fails while base-lib is disabled
	_, err := manager.SetEnabled("child-ext", true)
	wantCode(t, err, model.ErrValidation)

	// Enable base-lib, then child-ext succeeds
	if _, err := manager.SetEnabled("base-lib", true); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.SetEnabled("child-ext", true); err != nil {
		t.Fatalf("child-ext should enable once dependency is enabled: %v", err)
	}
}

func TestAllBundledManifestsHaveIconsAndCanonicalPermissions(t *testing.T) {
	manager := NewManager(t.TempDir(), nil)
	list, err := manager.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 9 {
		t.Fatalf("expected 9 bundled plugins, got %d", len(list))
	}
	for _, p := range list {
		if p.Error != "" {
			t.Errorf("bundled plugin %s has error: %s", p.ID, p.Error)
		}
		if p.APIVersion != 1 {
			t.Errorf("bundled plugin %s apiVersion=%d, want 1", p.ID, p.APIVersion)
		}
		if p.Icon == "" {
			t.Errorf("bundled plugin %s missing icon", p.ID)
		}
		raw, _ := json.Marshal(p)
		if len(raw) == 0 {
			t.Errorf("bundled plugin %s failed to marshal", p.ID)
		}
	}
}

func TestPreviewUpdateAndPinRef(t *testing.T) {
	fixtures := t.TempDir()
	bare := filepath.Join(fixtures, "hello.git")
	work := filepath.Join(fixtures, "work")
	git(t, fixtures, "init", "--bare", "--initial-branch=main", bare)
	git(t, fixtures, "init", "--initial-branch=main", work)
	git(t, work, "remote", "add", "origin", bare)
	commit := func(manifest, entry, message string) string {
		t.Helper()
		writeFiles(t, work, manifest, map[string]string{"index.js": entry})
		git(t, work, "add", "-A")
		git(t, work, "commit", "-m", message)
		git(t, work, "push", "origin", "main")
		return git(t, work, "rev-parse", "HEAD")
	}
	first := commit(validManifest, "export const v = 1\n", "initial")

	manager, _ := newManager(t)
	manager.remoteURL = func(owner, repo string) string { return "file://" + bare }

	installed, err := manager.InstallFromGitHub(context.Background(), "acme/hello", "")
	if err != nil {
		t.Fatal(err)
	}
	if installed.Commit != first || installed.Enabled || !installed.PendingReview {
		t.Fatalf("unexpected installed plugin: %+v", installed)
	}

	// No updates yet
	preview, err := manager.PreviewUpdate(context.Background(), "hello-world")
	if err != nil || preview.HasUpdates {
		t.Fatalf("expected no updates, got %+v, %v", preview, err)
	}

	// Push second commit
	second := commit(strings.Replace(validManifest, "1.0.0", "2.0.0", 1), "export const v = 2\n", "bump to v2")
	preview, err = manager.PreviewUpdate(context.Background(), "hello-world")
	if err != nil || !preview.HasUpdates || preview.TargetCommit != second || len(preview.Commits) == 0 {
		t.Fatalf("expected update preview with commit, got %+v, %v", preview, err)
	}
	// Installed copy must remain untouched after preview
	afterPreview, _ := manager.Get("hello-world")
	if afterPreview.Commit != first || afterPreview.Version != "1.0.0" {
		t.Fatalf("PreviewUpdate mutated installed plugin: %+v", afterPreview)
	}

	// PinRef
	pinned, err := manager.PinRef("hello-world", "main")
	if err != nil || pinned.PinnedRef != "main" {
		t.Fatalf("PinRef failed: %+v, %v", pinned, err)
	}
	// Verify file on disk still v1
	if data, err := os.ReadFile(filepath.Join(manager.pluginsDir(), "hello-world", "index.js")); err != nil || !strings.Contains(string(data), "v = 1") {
		t.Fatalf("installed file was unexpectedly changed: %q, %v", string(data), err)
	}
}
