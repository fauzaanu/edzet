package browser

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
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
		defaults.DefaultZoom != 1.0 || !defaults.AdBlockEnabled ||
		len(defaults.AdBlockAllowlist) != 0 || defaults.HideAnnotationPins {
		t.Fatalf("unexpected default settings: %+v", defaults)
	}

	settings := defaults
	settings.AllowAIAccess = false
	settings.SearchEngine = SearchEngineKagi
	settings.DefaultZoom = 1.25
	settings.DefaultAppearance = AppearanceDark
	settings.DefaultViewport = ViewportSetting{Preset: "mobile", Width: 390, Height: 844, DeviceScaleFactor: 2, Mobile: true}
	settings.AdBlockEnabled = false
	settings.AdBlockAllowlist = []string{"https://Example.COM/page", "news.ycombinator.com", "example.com"}
	settings.HideAnnotationPins = true

	updated, err := store.UpdateSettings(settings)
	if err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}
	if updated.SearchEngine != SearchEngineKagi || updated.AllowAIAccess ||
		updated.AdBlockEnabled || !updated.HideAnnotationPins ||
		!slices.Equal(updated.AdBlockAllowlist, []string{"example.com", "news.ycombinator.com"}) {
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
		got.AllowAIAccess || got.AdBlockEnabled || !got.HideAnnotationPins ||
		!slices.Equal(got.AdBlockAllowlist, []string{"example.com", "news.ycombinator.com"}) {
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

	// Legacy settings.json containing defaultProfileId and omitting adBlockEnabled
	// loads cleanly with AdBlockEnabled defaulting to true.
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
	if legacyGot.SearchEngine != SearchEngineDuckDuckGo || !legacyGot.AdBlockEnabled || legacyGot.HideAnnotationPins {
		t.Fatalf("legacy settings load mismatch: %+v", legacyGot)
	}
}
