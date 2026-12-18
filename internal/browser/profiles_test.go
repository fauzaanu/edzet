package browser

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"edzet/internal/model"
)

func TestProfileStoreSingleSessionSettingsAndLegacyMigration(t *testing.T) {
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
	if legacyGot.DefaultEngine != CurrentDefaultEngine() || legacyGot.AgentEngineSwitchPolicy != AgentSwitchAutomatic {
		t.Fatalf("legacy engine settings defaults mismatch: %+v", legacyGot)
	}
}

func TestProfileStoreEngineSettingsAndWebKitStoreID(t *testing.T) {
	appData := t.TempDir()
	store, err := NewProfileStore(appData)
	if err != nil {
		t.Fatalf("NewProfileStore: %v", err)
	}
	store.SetSupportedEngines([]EngineID{EngineChromium, EngineWebKit})

	settings := store.GetSettings()
	settings.DefaultEngine = EngineWebKit
	settings.AgentEngineSwitchPolicy = AgentSwitchAsk
	settings.SiteEnginePreferences = map[string]EngineID{
		"https://Vimeo.COM/watch/123": EngineWebKit,
		"Example.ORG:8443":            EngineChromium,
		"about:blank":                 EngineWebKit, // invalid host, dropped
	}
	updated, err := store.UpdateSettings(settings)
	if err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}
	if updated.DefaultEngine != EngineWebKit || updated.AgentEngineSwitchPolicy != AgentSwitchAsk {
		t.Fatalf("unexpected updated engine settings: %+v", updated)
	}
	if len(updated.SiteEnginePreferences) != 2 ||
		updated.SiteEnginePreferences["vimeo.com"] != EngineWebKit ||
		updated.SiteEnginePreferences["example.org"] != EngineChromium {
		t.Fatalf("unexpected site preferences: %+v", updated.SiteEnginePreferences)
	}

	// Mutating returned map must not affect stored state.
	updated.SiteEnginePreferences["mutated.com"] = EngineWebKit
	if _, exists := store.GetSettings().SiteEnginePreferences["mutated.com"]; exists {
		t.Fatalf("expected cloneSettings to deep-copy SiteEnginePreferences")
	}

	// Reject unsupported engine and invalid policy.
	badEng := store.GetSettings()
	badEng.DefaultEngine = EngineWebView2
	if _, err := store.UpdateSettings(badEng); !errors.Is(err, ErrEngineUnsupported) {
		t.Fatalf("expected ErrEngineUnsupported, got %v", err)
	}
	badPol := store.GetSettings()
	badPol.AgentEngineSwitchPolicy = "invalid"
	if _, err := store.UpdateSettings(badPol); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("expected ErrValidation for invalid policy, got %v", err)
	}

	// Enforce 500-entry site preference limit.
	tooMany := store.GetSettings()
	tooMany.SiteEnginePreferences = make(map[string]EngineID, maxSiteEnginePreferences+1)
	for i := 0; i <= maxSiteEnginePreferences; i++ {
		tooMany.SiteEnginePreferences["site-"+string(rune('a'+i%26))+string(rune('a'+(i/26)%26))+string(rune('a'+(i/676)%26))+".example.com"] = EngineWebKit
	}
	if _, err := store.UpdateSettings(tooMany); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("expected ErrValidation when exceeding %d site preferences, got %v", maxSiteEnginePreferences, err)
	}

	// WebKitStoreID generates a persistent UUID v4 with 0600 permissions.
	id1, err := store.WebKitStoreID()
	if err != nil || len(id1) != 36 {
		t.Fatalf("WebKitStoreID() = (%q, %v)", id1, err)
	}
	id2, err := store.WebKitStoreID()
	if err != nil || id2 != id1 {
		t.Fatalf("expected stable WebKitStoreID, got %q vs %q (err=%v)", id2, id1, err)
	}
	info, err := os.Stat(filepath.Join(store.RootDir(), webkitStoreIDFileName))
	if err != nil {
		t.Fatalf("stat webkit-store-id.json: %v", err)
	}
	if runtime.GOOS != "windows" {
		if perm := info.Mode().Perm(); perm&0o077 != 0 {
			t.Fatalf("expected 0600 permissions on webkit-store-id.json, got %o", perm)
		}
	}
	// Reloading store preserves WebKitStoreID even after ClearBrowsingData.
	if err := store.ClearBrowsingData(); err != nil {
		t.Fatalf("ClearBrowsingData: %v", err)
	}
	reloaded, err := NewProfileStore(appData)
	if err != nil {
		t.Fatalf("reload NewProfileStore: %v", err)
	}
	id3, err := reloaded.WebKitStoreID()
	if err != nil || id3 != id1 {
		t.Fatalf("WebKitStoreID did not persist across reload/clear: got %q, want %q (err=%v)", id3, id1, err)
	}
}
