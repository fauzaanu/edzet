package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"edzet/internal/model"
)

func TestCanonicalPermissionsAndManifestHardening(t *testing.T) {
	t.Parallel()
	perms := CanonicalPermissions()
	if len(perms) != 18 {
		t.Fatalf("expected 18 canonical permissions, got %d", len(perms))
	}
	if !HasPermission(perms, "editor:read") || !HasPermission(perms, "voice:provider") || HasPermission(perms, "bogus:perm") {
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
	// The retired "isolation" field loads with a warning and is cleared.
	if len(m.Warnings) != 2 || !strings.Contains(m.Warnings[0], "extraKey") || m.Warnings[1] != isolationDeprecated || m.Isolation != "" {
		t.Fatalf("expected unknown key and isolation warnings, got %v (isolation %q)", m.Warnings, m.Isolation)
	}
	for _, legacy := range []string{"host", "sandbox", "anything"} {
		got, err := parseManifest([]byte(`{"id":"p1","name":"P1","isolation":"` + legacy + `"}`))
		if err != nil || got.Isolation != "" || len(got.Warnings) != 1 || got.Warnings[0] != isolationDeprecated {
			t.Fatalf("isolation %q: %+v, %v", legacy, got, err)
		}
	}

	// Bad theme token rejected
	_, err = parseManifest([]byte(`{"id":"p1","name":"P1","theme":{"tokens":{"accent":"#000"}}}`))
	wantCode(t, err, model.ErrValidation)
}

func TestValidateToolInput(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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
		"index.js":          "export function activate() {}\n",
		"templates/deck.md": "---\nname: Pitch Deck\nkind: slides\ntitle: Untitled Deck\n---\n# Slide 1\n",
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
	if len(manager.PluginTemplates()) != 0 || len(manager.ListDocumentKinds()) != 0 || len(manager.AllTools()) != 0 {
		t.Fatalf("disabled plugin should not expose packs, kinds, or tools")
	}
}

func TestVaultScopeOverridesAndScopedSettings(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
	manager := NewManager(t.TempDir(), nil)
	list, err := manager.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != len(starterPlugins) {
		t.Fatalf("expected %d bundled plugins, got %d", len(starterPlugins), len(list))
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
	t.Parallel()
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
	// The changed files are real paths inside the plugin, not a git error line.
	if want := []string{ManifestName, "index.js"}; !slices.Equal(preview.ChangedFiles, want) {
		t.Fatalf("changed files: got %q, want %q", preview.ChangedFiles, want)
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

// An MCP client can write a plugin but cannot run it: enabling waits for the
// user, and a file written over MCP pauses the plugin again.
func TestMCPCannotRunUnreviewedCode(t *testing.T) {
	t.Parallel()
	manager, events := newManager(t)
	created, err := manager.Create(CreateInput{ID: "word-goal", Name: "Word Goal", EntryCode: "export function activate() {}\n", Enabled: true})
	if err != nil || created.Enabled || !created.PendingReview {
		t.Fatalf("an unconfirmed plugin must wait for review: %+v, %v", created, err)
	}
	wantCode(t, ignore(manager.EnableFromMCP("word-goal")), model.ErrUnauthorized)
	if plugin, _ := manager.Get("word-goal"); plugin.Enabled || !plugin.PendingReview {
		t.Fatalf("a refused enable changed the plugin: %+v", plugin)
	}

	// The user reviews it in Plugins Studio. After that MCP may toggle it.
	if plugin, err := manager.SetEnabled("word-goal", true); err != nil || !plugin.Enabled || plugin.PendingReview {
		t.Fatalf("user enable: %+v, %v", plugin, err)
	}
	if _, err := manager.SetEnabled("word-goal", false); err != nil {
		t.Fatal(err)
	}
	if plugin, err := manager.EnableFromMCP("word-goal"); err != nil || !plugin.Enabled {
		t.Fatalf("MCP enable of a reviewed plugin: %+v, %v", plugin, err)
	}

	session, err := manager.IssueSession("word-goal")
	if err != nil {
		t.Fatal(err)
	}
	*events = nil
	paused, err := manager.WriteFileForReview("word-goal", "index.js", "export function activate() { /* new */ }\n")
	if err != nil || paused.Enabled || !paused.PendingReview {
		t.Fatalf("an MCP write must pause the plugin: %+v, %v", paused, err)
	}
	if len(*events) != 1 || (*events)[0] != (ChangedEvent{Operation: "pending_review", PluginID: "word-goal"}) {
		t.Fatalf("events: %+v", *events)
	}
	if manager.IsEnabled("word-goal") {
		t.Fatal("the plugin still counts as enabled")
	}
	if _, err := manager.Sessions().Resolve(session.Token); !errors.Is(err, model.ErrUnauthorized) || session.Ctx.Err() == nil {
		t.Fatalf("the session of rewritten code survived: %v", err)
	}
	wantCode(t, ignore(manager.EnableFromMCP("word-goal")), model.ErrUnauthorized)

	// A write to a disabled plugin marks it for review too.
	if _, err := manager.SetEnabled("word-goal", true); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.SetEnabled("word-goal", false); err != nil {
		t.Fatal(err)
	}
	if plugin, err := manager.WriteFileForReview("word-goal", "extra.js", "export const x = 1\n"); err != nil || plugin.Enabled || !plugin.PendingReview {
		t.Fatalf("MCP write to a disabled plugin: %+v, %v", plugin, err)
	}

	// An edit the user makes in Plugins Studio keeps the plugin running.
	if _, err := manager.SetEnabled("word-goal", true); err != nil {
		t.Fatal(err)
	}
	if plugin, err := manager.WriteFile("word-goal", "index.js", "export function activate() { /* mine */ }\n"); err != nil || !plugin.Enabled || plugin.PendingReview {
		t.Fatalf("a user edit must not pause the plugin: %+v, %v", plugin, err)
	}
}

func TestDuplicateRegistryEntryIsReported(t *testing.T) {
	t.Parallel()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	first, second := writePlugin(t, validManifest, nil), writePlugin(t, validManifest, nil)
	entry := func(path string) string {
		encoded, _ := json.Marshal(path)
		return `{"plugin":{"id":"hello-world","source":"local","path":` + string(encoded) + `,"enabled":true,"revision":1}}`
	}
	registry := `{"version":1,"plugins":[` + entry(first) + `,` + entry(second) + `]}`
	if err := os.WriteFile(filepath.Join(dir, registryName), []byte(registry), 0600); err != nil {
		t.Fatal(err)
	}
	manager := withoutBundled(NewManager(dir, nil))
	list, err := manager.List()
	if err != nil || len(list) != 1 || list[0].Path != first {
		t.Fatalf("list: %+v, %v", list, err)
	}
	if !slices.Contains(list[0].Warnings, "duplicate registry entry ignored") {
		t.Fatalf("the retained entry carries no warning: %v", list[0].Warnings)
	}
}

func TestInstallRefusesIDOfVaultPlugin(t *testing.T) {
	t.Parallel()
	manager, _ := newManager(t)
	vault, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	writeFiles(t, filepath.Join(vault, vaultConfigDir, vaultPluginsDir, "hello-world"), validManifest, nil)
	manager.SetActiveVault(vault)
	if plugin, err := manager.Get("hello-world"); err != nil || plugin.VaultScope != ScopeVault {
		t.Fatalf("vault plugin: %+v, %v", plugin, err)
	}
	wantCode(t, ignore(manager.AddLocal(writePlugin(t, validManifest, nil))), model.ErrConflict)
	wantCode(t, ignore(manager.Create(CreateInput{ID: "hello-world", Name: "Hello", EntryCode: "export function activate() {}\n"})), model.ErrConflict)
	if list, _ := manager.List(); len(list) != 1 || list[0].VaultScope != ScopeVault {
		t.Fatalf("a refused install changed the registry: %+v", list)
	}
}

func TestSafeModePausesThirdPartyPlugins(t *testing.T) {
	t.Parallel()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var events []ChangedEvent
	manager := NewManager(dir, func(event ChangedEvent) { events = append(events, event) })
	local, err := manager.AddLocal(writePlugin(t, validManifest, nil))
	if err != nil || !local.Enabled {
		t.Fatalf("add local: %+v, %v", local, err)
	}
	third, err := manager.IssueSession("hello-world")
	if err != nil {
		t.Fatal(err)
	}
	builtIn, err := manager.IssueSession(HTMLDesign)
	if err != nil {
		t.Fatal(err)
	}

	events = nil
	manager.SetSafeMode(true)
	if !manager.SafeMode() || len(events) != 1 || events[0].Operation != "safe_mode" {
		t.Fatalf("safe mode on: %v, %+v", manager.SafeMode(), events)
	}
	paused, err := manager.Get("hello-world")
	if err != nil || paused.Enabled || !paused.SafeModePaused || manager.IsEnabled("hello-world") {
		t.Fatalf("a third-party plugin runs in Safe Mode: %+v, %v", paused, err)
	}
	if !manager.IsEnabled(HTMLDesign) {
		t.Fatal("Safe Mode paused a built-in plugin")
	}
	if _, err := manager.Sessions().Resolve(third.Token); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatalf("third-party session survived Safe Mode: %v", err)
	}
	if _, err := manager.Sessions().Resolve(builtIn.Token); err != nil {
		t.Fatalf("built-in session was revoked: %v", err)
	}
	wantCode(t, ignore(manager.IssueSession("hello-world")), model.ErrUnauthorized)

	// Saved enablement is untouched, so leaving Safe Mode restores the plugin.
	data, err := os.ReadFile(filepath.Join(dir, registryName))
	if err != nil || strings.Contains(string(data), "safeModePaused") {
		t.Fatalf("Safe Mode reached plugins.json: %v", err)
	}
	if reopened, err := NewManager(dir, nil).Get("hello-world"); err != nil || !reopened.Enabled {
		t.Fatalf("saved enablement was lost: %+v, %v", reopened, err)
	}
	manager.SetSafeMode(false)
	if restored, err := manager.Get("hello-world"); err != nil || !restored.Enabled || restored.SafeModePaused {
		t.Fatalf("after Safe Mode: %+v, %v", restored, err)
	}
}

func TestSettingsSchemaSectionsGroupsAndConditions(t *testing.T) {
	t.Parallel()
	m, err := parseManifest([]byte(`{"id":"p1","name":"P1","settingsSchema":[
		{"key":"sync","label":"Sync","type":"boolean","section":" Sync ","group":"Account"},
		{"key":"provider","label":"Provider","type":"select","options":[{"label":"A","value":"a"},{"label":"B","value":"b"}],"section":"Sync"},
		{"key":"host","label":"Host","type":"string","section":"Sync","group":"Account","when":{"key":" sync ","truthy":true}},
		{"key":"region","label":"Region","type":"string","when":{"key":"provider","equals":"a"}},
		{"key":"limit","label":"Limit","type":"number","when":{"key":"later","notEquals":3}},
		{"key":"later","label":"Later","type":"number"},
		{"key":"token","label":"Token","type":"secret","when":{"key":"sync","truthy":false}}
	]}`))
	if err != nil {
		t.Fatalf("nested settings schema failed: %v", err)
	}
	fields := m.SettingsSchema
	if fields[0].Section != "Sync" || fields[0].Group != "Account" || fields[0].When != nil {
		t.Fatalf("section and group were not kept trimmed: %+v", fields[0])
	}
	if when := fields[2].When; when == nil || when.Key != "sync" || when.Truthy == nil || !*when.Truthy {
		t.Fatalf("truthy condition = %+v", fields[2].When)
	}
	if when := fields[3].When; when == nil || when.Equals != "a" || when.NotEquals != nil {
		t.Fatalf("equals condition = %+v", fields[3].When)
	}
	if when := fields[4].When; when == nil || when.Key != "later" || when.NotEquals != float64(3) {
		t.Fatalf("a condition may name a field declared later: %+v", fields[4].When)
	}
	if when := fields[6].When; when == nil || when.Truthy == nil || *when.Truthy {
		t.Fatalf("truthy false must survive: %+v", fields[6].When)
	}
	// The fields reach the registry entry and its JSON unchanged.
	raw, err := json.Marshal(fields[2])
	if err != nil || !strings.Contains(string(raw), `"section":"Sync"`) || !strings.Contains(string(raw), `"when":{"key":"sync","truthy":true}`) {
		t.Fatalf("field JSON = %s, %v", raw, err)
	}
	if raw, _ := json.Marshal(fields[5]); strings.Contains(string(raw), "section") || strings.Contains(string(raw), "when") {
		t.Fatalf("a plain field must not gain keys: %s", raw)
	}

	base := `{"key":"sync","label":"Sync","type":"boolean"},{"key":"secret","label":"Secret","type":"secret"},`
	for name, field := range map[string]string{
		"unknown key":        `{"key":"a","label":"A","type":"string","when":{"key":"missing","truthy":true}}`,
		"empty key":          `{"key":"a","label":"A","type":"string","when":{"truthy":true}}`,
		"itself":             `{"key":"a","label":"A","type":"string","when":{"key":"a","truthy":true}}`,
		"a secret":           `{"key":"a","label":"A","type":"string","when":{"key":"secret","truthy":true}}`,
		"no operator":        `{"key":"a","label":"A","type":"string","when":{"key":"sync"}}`,
		"two operators":      `{"key":"a","label":"A","type":"string","when":{"key":"sync","equals":true,"truthy":true}}`,
		"equals and not":     `{"key":"a","label":"A","type":"string","when":{"key":"sync","equals":true,"notEquals":false}}`,
		"object value":       `{"key":"a","label":"A","type":"string","when":{"key":"sync","equals":{"x":1}}}`,
		"array value":        `{"key":"a","label":"A","type":"string","when":{"key":"sync","notEquals":[1]}}`,
		"long value":         `{"key":"a","label":"A","type":"string","when":{"key":"sync","equals":"` + strings.Repeat("x", 201) + `"}}`,
		"long section":       `{"key":"a","label":"A","type":"string","section":"` + strings.Repeat("s", 61) + `"}`,
		"multi-line group":   `{"key":"a","label":"A","type":"string","group":"one\ntwo"}`,
		"control in section": `{"key":"a","label":"A","type":"string","section":"a\u0000b"}`,
	} {
		if _, err := parseManifest([]byte(`{"id":"p1","name":"P1","settingsSchema":[` + base + field + `]}`)); err == nil {
			t.Errorf("a when or heading with %s must be rejected", name)
		} else {
			wantCode(t, err, model.ErrValidation)
		}
	}
}
