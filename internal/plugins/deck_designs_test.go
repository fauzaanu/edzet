package plugins

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSlideDesignBundledPluginAndDisableFallback(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	mgr := NewManager(dir, nil)

	// New registry: slide-design is enabled by default.
	p, err := mgr.Get(SlideDesign)
	if err != nil {
		t.Fatalf("Get(%s): %v", SlideDesign, err)
	}
	if !p.Enabled {
		t.Fatalf("expected %s to be enabled by default", SlideDesign)
	}
	if p.Error != "" {
		t.Fatalf("unexpected plugin error: %s", p.Error)
	}
	if len(p.Permissions) != 0 {
		t.Fatalf("expected zero permissions, got %v", p.Permissions)
	}
	if len(p.Skills) != 1 || p.Skills[0] != "presentation-designer" {
		t.Fatalf("expected presentation-designer skill, got %v", p.Skills)
	}

	catalog := mgr.DeckDesigns("")
	if len(catalog.Warnings) > 0 {
		t.Fatalf("unexpected deck design warnings: %v", catalog.Warnings)
	}
	// 1 core theme + 7 bundled themes = 8
	if len(catalog.Themes) != 8 {
		t.Fatalf("expected 8 themes (1 core + 7 bundled), got %d", len(catalog.Themes))
	}
	if len(catalog.Layouts) != 3 {
		t.Fatalf("expected 3 bundled layouts, got %d", len(catalog.Layouts))
	}
	if len(catalog.Starters) != 5 {
		t.Fatalf("expected 5 bundled starters, got %d", len(catalog.Starters))
	}

	// Disabling slide-design removes its packs and skill while core:edzet remains.
	if _, err := mgr.SetEnabled(SlideDesign, false); err != nil {
		t.Fatalf("SetEnabled(false): %v", err)
	}
	after := mgr.DeckDesigns("")
	if len(after.Themes) != 1 || after.Themes[0].ID != "core:edzet" {
		t.Fatalf("expected only core:edzet theme when disabled, got %+v", after.Themes)
	}
	if len(after.Layouts) != 0 || len(after.Starters) != 0 {
		t.Fatalf("expected 0 layouts/starters when disabled, got %d/%d", len(after.Layouts), len(after.Starters))
	}
	if SkillOwner("presentation-designer") != SlideDesign {
		t.Fatalf("expected SkillOwner(presentation-designer) == %q, got %q", SlideDesign, SkillOwner("presentation-designer"))
	}
	if disabledPlugin, err := mgr.Get(SlideDesign); err != nil || disabledPlugin.Enabled {
		t.Fatalf("expected slide-design to be disabled, err=%v enabled=%v", err, disabledPlugin.Enabled)
	}
}

func TestSlideDesignEnabledForExistingRegistry(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	// Simulate an existing registry that has never seen slide-design.
	existing := `{"version":1,"plugins":[{"plugin":{"id":"html-design","source":"bundled","enabled":true,"installedAt":"2026-01-01T00:00:00.000Z","updatedAt":"2026-01-01T00:00:00.000Z","revision":1}}]}`
	if err := os.WriteFile(filepath.Join(dir, registryName), []byte(existing), 0600); err != nil {
		t.Fatal(err)
	}
	mgr := NewManager(dir, nil)
	p, err := mgr.Get(SlideDesign)
	if err != nil {
		t.Fatalf("Get(%s): %v", SlideDesign, err)
	}
	if !p.Enabled {
		t.Fatalf("expected %s to be enabled by default for existing registries", SlideDesign)
	}
}

func TestPresentationDesignerSkillFrontmatterAndSize(t *testing.T) {
	t.Parallel()
	data, err := builtins().read(SlideDesign, "skills/presentation-designer/SKILL.md")
	if err != nil {
		t.Fatalf("read SKILL.md: %v", err)
	}
	if len(data) >= 6*1024 {
		t.Fatalf("SKILL.md must be strictly under 6 KB, got %d bytes", len(data))
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	if !strings.HasPrefix(text, "---\n") {
		t.Fatalf("SKILL.md missing YAML frontmatter")
	}
	for _, want := range []string{
		"name: presentation-designer",
		"edzet-default-for: presentation",
		"edzet_list_deck_designs",
		"edzet_orchestrator_capabilities",
		"edzet_delegate_task",
		"edzet_check_presentation",
		"edzet_browser_download", "edzet_render_slide", "word_split", "text_overflow", "edzet_set_slide",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("SKILL.md missing expected content %q", want)
		}
	}
}

func TestDeckDesignsMergeNamespacesAndNoShadowing(t *testing.T) {
	t.Parallel()
	appDir := t.TempDir()
	vaultDir := t.TempDir()
	mgr := NewManager(appDir, nil)

	themeJSON := []byte(`{
		"name": "Custom Lagoon",
		"description": "Same stem as bundled theme to prove namespace isolation.",
		"background": "#FFFFFF",
		"text": "#111111",
		"accent": "#0066CC"
	}`)

	// Save under user:lagoon-dusk (same stem as plugin:slide-design:lagoon-dusk).
	userID, err := mgr.SaveUserDeckDesign("themes", "lagoon-dusk", themeJSON)
	if err != nil {
		t.Fatalf("SaveUserDeckDesign: %v", err)
	}
	if userID != "user:lagoon-dusk" {
		t.Fatalf("expected user:lagoon-dusk, got %q", userID)
	}

	// Write same stem into vault/.edzet/deck-designs/themes/lagoon-dusk.json.
	vaultThemes := filepath.Join(vaultDir, ".edzet", "deck-designs", "themes")
	if err := os.MkdirAll(vaultThemes, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(vaultThemes, "lagoon-dusk.json"), themeJSON, 0600); err != nil {
		t.Fatal(err)
	}

	catalog := mgr.DeckDesigns(vaultDir)
	ids := map[string]string{}
	for _, th := range catalog.Themes {
		ids[th.ID] = th.Source
	}
	for id, wantSource := range map[string]string{
		"core:edzet":                      "core",
		"plugin:slide-design:lagoon-dusk": "plugin",
		"user:lagoon-dusk":                "user",
		"vault:lagoon-dusk":               "vault",
	} {
		if got, ok := ids[id]; !ok || got != wantSource {
			t.Fatalf("expected %s with source %q, got ok=%v source=%q", id, wantSource, ok, got)
		}
	}

	// Delete user pack and confirm it is gone while plugin and vault remain.
	if err := mgr.DeleteUserDeckDesign("themes", "lagoon-dusk"); err != nil {
		t.Fatalf("DeleteUserDeckDesign: %v", err)
	}
	after := mgr.DeckDesigns(vaultDir)
	for _, th := range after.Themes {
		if th.ID == "user:lagoon-dusk" {
			t.Fatalf("expected user:lagoon-dusk to be deleted")
		}
	}
}

func TestDeckDesignSecurityValidation(t *testing.T) {
	t.Parallel()
	mgr := NewManager(t.TempDir(), nil)

	cases := []struct {
		name string
		kind string
		stem string
		data []byte
	}{
		{
			name: "path traversal stem",
			kind: "themes",
			stem: "../evil",
			data: []byte(`{"name":"X","background":"#fff","text":"#000","accent":"#123"}`),
		},
		{
			name: "remote https url",
			kind: "themes",
			stem: "remote",
			data: []byte(`{"name":"X","description":"https://evil.example/a.png","background":"#fff","text":"#000","accent":"#123"}`),
		},
		{
			name: "css url injection in motif",
			kind: "themes",
			stem: "css-url",
			data: []byte(`{"name":"X","background":"#fff","text":"#000","accent":"#123","motif":{"background":"url(foo.png)"}}`),
		},
		{
			name: "css import injection",
			kind: "themes",
			stem: "css-import",
			data: []byte(`{"name":"X","description":"@import foo","background":"#fff","text":"#000","accent":"#123"}`),
		},
		{
			name: "script tag",
			kind: "themes",
			stem: "xss",
			data: []byte(`{"name":"<script>alert(1)</script>","background":"#fff","text":"#000","accent":"#123"}`),
		},
		{
			name: "invalid font with semicolon",
			kind: "themes",
			stem: "bad-font",
			data: []byte(`{"name":"X","background":"#fff","text":"#000","accent":"#123","type":{"heading":{"latin":"Inter; color:red"}}}`),
		},
		{
			name: "invalid hex color",
			kind: "themes",
			stem: "bad-color",
			data: []byte(`{"name":"X","background":"#12345","text":"#000","accent":"#123"}`),
		},
		{
			name: "invalid icon in layout",
			kind: "layouts",
			stem: "bad-icon",
			data: []byte(`{"name":"L","slots":[{"name":"a","kind":"card","icon":"Bad_Icon!"}],"regions":[{"slot":"a","start":0,"top":0,"width":100,"height":100}]}`),
		},
		{
			name: "oversize pack",
			kind: "themes",
			stem: "huge",
			data: []byte(`{"name":"Huge","description":"` + strings.Repeat("a", maxDeckPackBytes+100) + `","background":"#fff","text":"#000","accent":"#123"}`),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := mgr.SaveUserDeckDesign(tc.kind, tc.stem, tc.data); err == nil {
				t.Fatalf("expected validation error for %s, got nil", tc.name)
			}
		})
	}
}
