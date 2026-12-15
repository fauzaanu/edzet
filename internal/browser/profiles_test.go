package browser

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"edzet/internal/model"
)

func TestProfileStoreLifecycleAndIncognitoNeverTouchesDisk(t *testing.T) {
	appData := t.TempDir()
	store, err := NewProfileStore(appData)
	if err != nil {
		t.Fatalf("NewProfileStore: %v", err)
	}

	profiles := store.ListProfiles()
	if len(profiles) != 2 || profiles[0].ID != DefaultProfileID || profiles[1].ID != IncognitoProfileID {
		t.Fatalf("expected default + incognito built-ins, got %+v", profiles)
	}
	if !profiles[1].Ephemeral {
		t.Fatalf("incognito profile must be ephemeral")
	}

	// Incognito must never create a directory on disk.
	incDir, err := store.ProfileDir(IncognitoProfileID)
	if err != nil || incDir != "" {
		t.Fatalf("ProfileDir(incognito) = (%q, %v), want (\"\", nil)", incDir, err)
	}
	if _, err := os.Stat(filepath.Join(store.RootDir(), IncognitoProfileID)); !os.IsNotExist(err) {
		t.Fatalf("incognito directory must never exist on disk")
	}

	// Default profile creates its directory on demand.
	defDir, err := store.ProfileDir(DefaultProfileID)
	if err != nil || !strings.HasSuffix(defDir, filepath.Join("browser-profiles", "default")) {
		t.Fatalf("ProfileDir(default) = (%q, %v)", defDir, err)
	}

	// Create custom profile and verify atomic persistence across reload.
	work, err := store.CreateProfile("Work Research")
	if err != nil {
		t.Fatalf("CreateProfile: %v", err)
	}
	if work.ID == "" || work.BuiltIn || work.Ephemeral {
		t.Fatalf("unexpected created profile: %+v", work)
	}

	// Ensure profiles.json never contains incognito.
	rawProfiles, err := os.ReadFile(filepath.Join(store.RootDir(), profilesFileName))
	if err != nil {
		t.Fatalf("read profiles.json: %v", err)
	}
	if strings.Contains(string(rawProfiles), IncognitoProfileID) {
		t.Fatalf("profiles.json must never contain incognito: %s", string(rawProfiles))
	}

	// Seed data inside work profile and clear it.
	workDir, err := store.ProfileDir(work.ID)
	if err != nil {
		t.Fatalf("ProfileDir(work): %v", err)
	}
	cookieFile := filepath.Join(workDir, "Cookies")
	if err := os.WriteFile(cookieFile, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.ClearProfileData(work.ID); err != nil {
		t.Fatalf("ClearProfileData: %v", err)
	}
	if _, err := os.Stat(cookieFile); !os.IsNotExist(err) {
		t.Fatalf("expected ClearProfileData to remove Cookies file")
	}

	// Built-in profiles cannot be deleted.
	if err := store.DeleteProfile(DefaultProfileID); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("expected ErrValidation deleting default, got %v", err)
	}
	if err := store.DeleteProfile(IncognitoProfileID); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("expected ErrValidation deleting incognito, got %v", err)
	}

	// Settings default + update + persistence + fallback when default profile is deleted.
	settings := store.GetSettings()
	if !settings.AllowAIAccess || settings.DefaultProfileID != DefaultProfileID || settings.SearchEngine != SearchEngineGoogle || settings.DefaultZoom != 1.0 {
		t.Fatalf("unexpected default settings: %+v", settings)
	}

	settings.AllowAIAccess = false
	settings.DefaultProfileID = work.ID
	settings.SearchEngine = SearchEngineKagi
	settings.DefaultZoom = 1.25
	settings.DefaultAppearance = AppearanceDark
	settings.DefaultViewport = ViewportSetting{Preset: "mobile", Width: 390, Height: 844, DeviceScaleFactor: 2, Mobile: true}

	updated, err := store.UpdateSettings(settings)
	if err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}
	if updated.SearchEngine != SearchEngineKagi || updated.AllowAIAccess {
		t.Fatalf("unexpected updated settings: %+v", updated)
	}

	// Reload from disk in a fresh ProfileStore.
	reloaded, err := NewProfileStore(appData)
	if err != nil {
		t.Fatalf("reload NewProfileStore: %v", err)
	}
	if got := reloaded.GetSettings(); got.SearchEngine != SearchEngineKagi || got.DefaultProfileID != work.ID || got.AllowAIAccess {
		t.Fatalf("reloaded settings mismatch: %+v", got)
	}

	// Deleting work profile resets DefaultProfileID back to default.
	if err := reloaded.DeleteProfile(work.ID); err != nil {
		t.Fatalf("DeleteProfile(work): %v", err)
	}
	if got := reloaded.GetSettings(); got.DefaultProfileID != DefaultProfileID {
		t.Fatalf("expected DefaultProfileID reset to default after delete, got %q", got.DefaultProfileID)
	}
	if _, err := os.Stat(workDir); !os.IsNotExist(err) {
		t.Fatalf("expected deleted profile dir to be removed")
	}

	// Default settings alignment and custom search URL persistence + validation.
	defaults := DefaultSettings()
	if !defaults.AllowAIAccess || defaults.SearchEngine != SearchEngineGoogle || defaults.DefaultViewport.Preset != "responsive" {
		t.Fatalf("DefaultSettings misaligned: %+v", defaults)
	}
	customSettings := defaults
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
	badEmpty := defaults
	badEmpty.SearchEngine = SearchEngineCustom
	badEmpty.CustomSearchURL = ""
	if _, err := reloaded2.UpdateSettings(badEmpty); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("expected ErrValidation for empty customSearchUrl, got %v", err)
	}
	badScheme := defaults
	badScheme.SearchEngine = SearchEngineCustom
	badScheme.CustomSearchURL = "javascript:alert({query})"
	if _, err := reloaded2.UpdateSettings(badScheme); !errors.Is(err, ErrURLBlocked) {
		t.Fatalf("expected ErrURLBlocked for javascript: customSearchUrl, got %v", err)
	}
}
