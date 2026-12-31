package browser

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"edzet/internal/model"
)

func TestProfileStoreSingleSessionSettingsAndLegacyMigration(t *testing.T) {
	t.Parallel()
	appData := t.TempDir()
	store, err := NewProfileStore(appData)
	if err != nil {
		t.Fatalf("NewProfileStore: %v", err)
	}

	// Single persistent default session directory is created on demand.
	sessionDir, err := store.SessionDir()
	if err != nil || !strings.HasSuffix(sessionDir, filepath.Join("browser-profiles", "default")) {
		t.Fatalf("SessionDir() = (%q, %v)", sessionDir, err)
	}

	// Seed session data and wipe it via ClearBrowsingData while preserving settings.json.
	cookieFile := filepath.Join(sessionDir, "Cookies")
	if err := os.WriteFile(cookieFile, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}

	defaults := store.GetSettings()
	if !defaults.AllowAIAccess || defaults.SearchEngine != SearchEngineGoogle ||
		defaults.DefaultZoom != 1.0 || defaults.HideAnnotationPins {
		t.Fatalf("unexpected default settings: %+v", defaults)
	}

	settings := defaults
	settings.AllowAIAccess = false
	settings.SearchEngine = SearchEngineKagi
	settings.DefaultZoom = 1.25
	settings.DefaultAppearance = AppearanceDark
	settings.DefaultViewport = ViewportSetting{Preset: "mobile", Width: 390, Height: 844, DeviceScaleFactor: 2, Mobile: true}
	settings.HideAnnotationPins = true

	updated, err := store.UpdateSettings(settings)
	if err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}
	if updated.SearchEngine != SearchEngineKagi || updated.AllowAIAccess || !updated.HideAnnotationPins {
		t.Fatalf("unexpected updated settings: %+v", updated)
	}

	if err := store.ClearBrowsingData(); err != nil {
		t.Fatalf("ClearBrowsingData: %v", err)
	}
	if _, err := os.Stat(cookieFile); !os.IsNotExist(err) {
		t.Fatalf("expected ClearBrowsingData to remove Cookies file")
	}

	// Reload from disk in a fresh ProfileStore; settings survive ClearBrowsingData.
	reloaded, err := NewProfileStore(appData)
	if err != nil {
		t.Fatalf("reload NewProfileStore: %v", err)
	}
	if got := reloaded.GetSettings(); got.SearchEngine != SearchEngineKagi ||
		got.AllowAIAccess || !got.HideAnnotationPins {
		t.Fatalf("reloaded settings mismatch: %+v", got)
	}

	// Custom search URL persistence + validation.
	customSettings := DefaultSettings()
	customSettings.SearchEngine = SearchEngineCustom
	customSettings.CustomSearchURL = "https://search.example.org/?q={query}"
	if _, err := reloaded.UpdateSettings(customSettings); err != nil {
		t.Fatalf("UpdateSettings custom search: %v", err)
	}
	reloaded2, err := NewProfileStore(appData)
	if err != nil {
		t.Fatalf("reload NewProfileStore 2: %v", err)
	}
	if got := reloaded2.GetSettings(); got.SearchEngine != SearchEngineCustom || got.CustomSearchURL != "https://search.example.org/?q={query}" {
		t.Fatalf("custom search settings did not persist: %+v", got)
	}

	// Reject custom engine without URL and blocked custom URL schemes.
	badEmpty := DefaultSettings()
	badEmpty.SearchEngine = SearchEngineCustom
	badEmpty.CustomSearchURL = ""
	if _, err := reloaded2.UpdateSettings(badEmpty); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("expected ErrValidation for empty customSearchUrl, got %v", err)
	}
	badScheme := DefaultSettings()
	badScheme.SearchEngine = SearchEngineCustom
	badScheme.CustomSearchURL = "javascript:alert({query})"
	if _, err := reloaded2.UpdateSettings(badScheme); !errors.Is(err, ErrURLBlocked) {
		t.Fatalf("expected ErrURLBlocked for javascript: customSearchUrl, got %v", err)
	}

	// Legacy settings.json containing defaultProfileId and legacy adBlock* keys
	// loads cleanly without error.
	legacyDir := t.TempDir()
	legacyRoot := filepath.Join(legacyDir, profilesDirName)
	if err := os.MkdirAll(legacyRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	legacyJSON := `{
  "allowAIAccess": true,
  "defaultProfileId": "work-legacy",
  "defaultEngine": "webkit",
  "agentEngineSwitchPolicy": "ask",
  "siteEnginePreferences": {"example.com": "webkit"},
  "adBlockEnabled": false,
  "adBlockAllowlist": ["example.com"],
  "searchEngine": "duckduckgo",
  "defaultZoom": 1.1,
  "defaultAppearance": "dark",
  "defaultViewport": {"preset": "desktop"}
}`
	if err := os.WriteFile(filepath.Join(legacyRoot, settingsFileName), []byte(legacyJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	legacyStore, err := NewProfileStore(legacyDir)
	if err != nil {
		t.Fatalf("NewProfileStore on legacy settings.json: %v", err)
	}
	legacyGot := legacyStore.GetSettings()
	if legacyGot.SearchEngine != SearchEngineDuckDuckGo || legacyGot.HideAnnotationPins {
		t.Fatalf("legacy settings load mismatch: %+v", legacyGot)
	}
	if legacyGot.DefaultAgentViewport != AgentViewportDesktop {
		t.Fatalf("legacy DefaultAgentViewport = %q, want %q", legacyGot.DefaultAgentViewport, AgentViewportDesktop)
	}
}

func TestProfileStoreDefaultAgentViewportPersistenceAndValidation(t *testing.T) {
	t.Parallel()
	appData := t.TempDir()
	store, err := NewProfileStore(appData)
	if err != nil {
		t.Fatalf("NewProfileStore: %v", err)
	}

	if got := store.GetDefaultAgentViewport(); got != AgentViewportDesktop {
		t.Fatalf("initial GetDefaultAgentViewport() = %q, want %q", got, AgentViewportDesktop)
	}

	// Set to mobile via setter, verify normalized persistence across reload.
	if err := store.SetDefaultAgentViewport(" MOBILE "); err != nil {
		t.Fatalf("SetDefaultAgentViewport(mobile): %v", err)
	}
	if got := store.GetDefaultAgentViewport(); got != AgentViewportMobile {
		t.Fatalf("GetDefaultAgentViewport() = %q, want %q", got, AgentViewportMobile)
	}
	reloaded, err := NewProfileStore(appData)
	if err != nil {
		t.Fatalf("reload NewProfileStore: %v", err)
	}
	if got := reloaded.GetDefaultAgentViewport(); got != AgentViewportMobile {
		t.Fatalf("reloaded GetDefaultAgentViewport() = %q, want %q", got, AgentViewportMobile)
	}
	if got := reloaded.GetSettings().DefaultAgentViewport; got != AgentViewportMobile {
		t.Fatalf("reloaded GetSettings().DefaultAgentViewport = %q, want %q", got, AgentViewportMobile)
	}

	// Set to tablet via UpdateSettings and reload.
	next := reloaded.GetSettings()
	next.DefaultAgentViewport = "Tablet"
	updated, err := reloaded.UpdateSettings(next)
	if err != nil {
		t.Fatalf("UpdateSettings(tablet): %v", err)
	}
	if updated.DefaultAgentViewport != AgentViewportTablet {
		t.Fatalf("updated DefaultAgentViewport = %q, want %q", updated.DefaultAgentViewport, AgentViewportTablet)
	}
	reloaded2, err := NewProfileStore(appData)
	if err != nil {
		t.Fatalf("reload2 NewProfileStore: %v", err)
	}
	if got := reloaded2.GetDefaultAgentViewport(); got != AgentViewportTablet {
		t.Fatalf("reloaded2 GetDefaultAgentViewport() = %q, want %q", got, AgentViewportTablet)
	}

	// Reject invalid presets via both setter and UpdateSettings.
	if err := reloaded2.SetDefaultAgentViewport("ultrawide"); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("expected ErrValidation for invalid SetDefaultAgentViewport, got %v", err)
	}
	bad := reloaded2.GetSettings()
	bad.DefaultAgentViewport = "tv"
	if _, err := reloaded2.UpdateSettings(bad); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("expected ErrValidation for invalid UpdateSettings DefaultAgentViewport, got %v", err)
	}
	// Previous persisted value remains intact after failed writes.
	if got := reloaded2.GetDefaultAgentViewport(); got != AgentViewportTablet {
		t.Fatalf("expected preserved %q after invalid write, got %q", AgentViewportTablet, got)
	}

	// Reset back to desktop.
	if err := reloaded2.SetDefaultAgentViewport(AgentViewportDesktop); err != nil {
		t.Fatalf("SetDefaultAgentViewport(desktop): %v", err)
	}
	if got := reloaded2.GetDefaultAgentViewport(); got != AgentViewportDesktop {
		t.Fatalf("GetDefaultAgentViewport() = %q, want %q", got, AgentViewportDesktop)
	}
}
