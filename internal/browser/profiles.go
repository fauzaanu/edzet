package browser

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/google/uuid"

	"edzet/internal/browser/adblock"
	"edzet/internal/model"
)

const (
	settingsFileName         = "settings.json"
	webkitStoreIDFileName    = "webkit-store-id.json"
	minZoomLevel             = 0.25
	maxZoomLevel             = 5.0
	maxSiteEnginePreferences = 500
)

// DefaultSettings returns the default Browser plugin settings.
func DefaultSettings() BrowserSettings {
	return BrowserSettings{
		AllowAIAccess:     true,
		SearchEngine:      SearchEngineGoogle,
		DefaultZoom:       1.0,
		DefaultAppearance: AppearanceSystem,
		DefaultViewport: ViewportSetting{
			Preset: "responsive",
		},
		AdBlockEnabled:          true,
		AdBlockAllowlist:        []string{},
		HideAnnotationPins:      false,
		DefaultEngine:           CurrentDefaultEngine(),
		AgentEngineSwitchPolicy: AgentSwitchAutomatic,
		SiteEnginePreferences:   map[string]EngineID{},
	}
}

// ProfileStore manages Edzet Browser's single persistent default session
// directory (<appData>/browser-profiles/default/) and atomic settings.json.
type ProfileStore struct {
	rootDir           string
	settingsPath      string
	webkitStoreIDPath string

	mu               sync.RWMutex
	supportedEngines []EngineID
	settings         BrowserSettings
}

// NewProfileStore opens or initializes the browser session and settings store
// under <appData>/browser-profiles/.
func NewProfileStore(appDataDir string) (*ProfileStore, error) {
	if strings.TrimSpace(appDataDir) == "" {
		return nil, NewError(model.ErrValidation, "app data directory is required")
	}
	absAppData, err := filepath.Abs(appDataDir)
	if err != nil {
		return nil, err
	}
	root := filepath.Join(absAppData, profilesDirName)
	store := &ProfileStore{
		rootDir:           root,
		settingsPath:      filepath.Join(root, settingsFileName),
		webkitStoreIDPath: filepath.Join(root, webkitStoreIDFileName),
		supportedEngines:  CurrentSupportedEngines(),
		settings:          DefaultSettings(),
	}
	if err := store.Reload(); err != nil {
		return nil, err
	}
	return store, nil
}

// SetSupportedEngines overrides the platform-supported engines validated by
// this ProfileStore (used by Manager when InstallerOptions specifies an
// explicit target platform in tests).
func (s *ProfileStore) SetSupportedEngines(engines []EngineID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.supportedEngines = slices.Clone(engines)
	if len(s.supportedEngines) > 0 && !slices.Contains(s.supportedEngines, s.settings.DefaultEngine) {
		s.settings.DefaultEngine = s.supportedEngines[0]
	}
}

// RootDir returns <appData>/browser-profiles.
func (s *ProfileStore) RootDir() string { return s.rootDir }

// Reload reads settings.json from disk, falling back to defaults when the
// directory or file does not exist yet. Legacy keys such as defaultProfileId
// are ignored cleanly.
func (s *ProfileStore) Reload() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.settings = DefaultSettings()

	if data, err := os.ReadFile(s.settingsPath); err == nil {
		loaded := DefaultSettings()
		if len(s.supportedEngines) > 0 {
			loaded.DefaultEngine = s.supportedEngines[0]
		}
		if err := json.Unmarshal(data, &loaded); err != nil {
			return fmt.Errorf("parse %s: %w", settingsFileName, err)
		}
		if normalized, err := normalizeSettingsForEngines(loaded, s.supportedEngines, false); err == nil {
			s.settings = normalized
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	return nil
}

type webkitStoreIDFile struct {
	StoreID string `json:"storeId"`
}

// WebKitStoreID loads or generates a persistent random UUID v4 identifier
// stored at <appData>/browser-profiles/webkit-store-id.json (0600 permissions)
// so macOS WKWebView tabs use an isolated WKWebsiteDataStore that never
// collides with Wails's defaultDataStore or Chromium's profile directory.
func (s *ProfileStore) WebKitStoreID() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !isWithinDir(s.rootDir, s.webkitStoreIDPath) {
		return "", NewError(model.ErrValidation, "webkit store id path escapes browser data root")
	}

	if data, err := os.ReadFile(s.webkitStoreIDPath); err == nil {
		var rec webkitStoreIDFile
		if uErr := json.Unmarshal(data, &rec); uErr == nil {
			trimmed := strings.TrimSpace(rec.StoreID)
			if parsed, pErr := uuid.Parse(trimmed); pErr == nil && parsed.Version() == 4 {
				return parsed.String(), nil
			}
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("read %s: %w", webkitStoreIDFileName, err)
	}

	id := uuid.NewString()
	if err := writeJSONAtomic(s.webkitStoreIDPath, webkitStoreIDFile{StoreID: id}); err != nil {
		return "", fmt.Errorf("persist %s: %w", webkitStoreIDFileName, err)
	}
	return id, nil
}

// SessionDir returns the persistent default browser session directory
// (<appData>/browser-profiles/default/), creating it if needed.
func (s *ProfileStore) SessionDir() (string, error) {
	dir := filepath.Join(s.rootDir, DefaultProfileID)
	if !isWithinDir(s.rootDir, dir) {
		return "", NewError(model.ErrValidation, "session path escapes browser data root")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("prepare browser session directory: %w", err)
	}
	return dir, nil
}

// ClearBrowsingData wipes stored cookies, cache, and site storage for the
// default browser session while preserving settings.json.
func (s *ProfileStore) ClearBrowsingData() error {
	dir := filepath.Join(s.rootDir, DefaultProfileID)
	if !isWithinDir(s.rootDir, dir) {
		return NewError(model.ErrValidation, "invalid browser session path")
	}
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("clear browsing data: %w", err)
	}
	return os.MkdirAll(dir, 0o700)
}

// GetSettings returns a copy of the current BrowserSettings.
func (s *ProfileStore) GetSettings() BrowserSettings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneSettings(s.settings)
}

// UpdateSettings validates and atomically persists BrowserSettings.
func (s *ProfileStore) UpdateSettings(next BrowserSettings) (BrowserSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	normalized, err := normalizeSettingsForEngines(next, s.supportedEngines, true)
	if err != nil {
		return BrowserSettings{}, err
	}
	prev := s.settings
	s.settings = normalized
	if err := s.saveSettingsLocked(); err != nil {
		s.settings = prev
		return BrowserSettings{}, err
	}
	return cloneSettings(normalized), nil
}

func cloneSettings(in BrowserSettings) BrowserSettings {
	out := in
	if len(in.AdBlockAllowlist) == 0 {
		out.AdBlockAllowlist = []string{}
	} else {
		out.AdBlockAllowlist = append([]string(nil), in.AdBlockAllowlist...)
	}
	if len(in.SiteEnginePreferences) == 0 {
		out.SiteEnginePreferences = map[string]EngineID{}
	} else {
		prefs := make(map[string]EngineID, len(in.SiteEnginePreferences))
		for host, eng := range in.SiteEnginePreferences {
			prefs[host] = eng
		}
		out.SiteEnginePreferences = prefs
	}
	return out
}

func normalizeSettings(in BrowserSettings) (BrowserSettings, error) {
	return normalizeSettingsForEngines(in, CurrentSupportedEngines(), true)
}

func normalizeSettingsForEngines(in BrowserSettings, supported []EngineID, strictEngines bool) (BrowserSettings, error) {
	out := in

	engine, err := ValidateSearchEngine(out.SearchEngine)
	if err != nil {
		return BrowserSettings{}, err
	}
	out.SearchEngine = engine
	out.CustomSearchURL = strings.TrimSpace(out.CustomSearchURL)
	if out.CustomSearchURL != "" {
		validatedCustom, err := ValidateCustomSearchURL(out.CustomSearchURL)
		if err != nil {
			return BrowserSettings{}, err
		}
		out.CustomSearchURL = validatedCustom
	} else if out.SearchEngine == SearchEngineCustom {
		return BrowserSettings{}, NewError(model.ErrValidation, "customSearchUrl is required when searchEngine is custom")
	}

	if out.DefaultZoom == 0 {
		out.DefaultZoom = 1.0
	}
	if out.DefaultZoom < minZoomLevel || out.DefaultZoom > maxZoomLevel {
		return BrowserSettings{}, NewError(model.ErrValidation, fmt.Sprintf("default zoom must be between %.2f and %.2f", minZoomLevel, maxZoomLevel))
	}

	if out.DefaultAppearance == "" {
		out.DefaultAppearance = AppearanceSystem
	}
	switch out.DefaultAppearance {
	case AppearanceSystem, AppearanceLight, AppearanceDark:
	default:
		return BrowserSettings{}, NewError(model.ErrValidation, fmt.Sprintf("unsupported appearance %q", out.DefaultAppearance))
	}

	if out.DefaultViewport.Preset == "" && out.DefaultViewport.Width == 0 && out.DefaultViewport.Height == 0 {
		out.DefaultViewport.Preset = "responsive"
	}
	if out.DefaultViewport.Width < 0 || out.DefaultViewport.Height < 0 {
		return BrowserSettings{}, NewError(model.ErrValidation, "viewport dimensions cannot be negative")
	}
	if out.DefaultViewport.DeviceScaleFactor < 0 || out.DefaultViewport.DeviceScaleFactor > 4 {
		return BrowserSettings{}, NewError(model.ErrValidation, "viewport deviceScaleFactor must be between 0 and 4")
	}

	out.AdBlockAllowlist = normalizeAllowlist(out.AdBlockAllowlist)

	defaultEng := NormalizeEngineID(string(out.DefaultEngine))
	fallbackDefault := CurrentDefaultEngine()
	if len(supported) > 0 {
		fallbackDefault = supported[0]
	}
	if defaultEng == "" {
		defaultEng = fallbackDefault
	} else if len(supported) > 0 && !slices.Contains(supported, defaultEng) {
		if strictEngines {
			return BrowserSettings{}, NewError(ErrEngineUnsupported, fmt.Sprintf("browser engine %q is not supported on this platform", out.DefaultEngine))
		}
		defaultEng = fallbackDefault
	}
	out.DefaultEngine = defaultEng

	policy, err := ValidateAgentSwitchPolicy(out.AgentEngineSwitchPolicy)
	if err != nil {
		return BrowserSettings{}, err
	}
	out.AgentEngineSwitchPolicy = policy

	prefs, err := normalizeSiteEnginePreferences(out.SiteEnginePreferences, supported, strictEngines)
	if err != nil {
		return BrowserSettings{}, err
	}
	out.SiteEnginePreferences = prefs
	return out, nil
}

func normalizeSiteEnginePreferences(raw map[string]EngineID, supported []EngineID, strictEngines bool) (map[string]EngineID, error) {
	out := make(map[string]EngineID, len(raw))
	if len(raw) == 0 {
		return out, nil
	}
	keys := make([]string, 0, len(raw))
	for k := range raw {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, rawHost := range keys {
		host := adblock.NormalizeHost(rawHost)
		if host == "" {
			continue
		}
		eng := NormalizeEngineID(string(raw[rawHost]))
		if eng == "" {
			continue
		}
		if len(supported) > 0 && !slices.Contains(supported, eng) {
			if strictEngines {
				return nil, NewError(ErrEngineUnsupported, fmt.Sprintf("site preference engine %q is not supported on this platform", raw[rawHost]))
			}
			continue
		}
		out[host] = eng
		if len(out) > maxSiteEnginePreferences {
			if strictEngines {
				return nil, NewError(model.ErrValidation, fmt.Sprintf("site engine preferences cannot exceed %d entries", maxSiteEnginePreferences))
			}
			delete(out, host)
			break
		}
	}
	return out, nil
}

func normalizeAllowlist(raw []string) []string {
	if len(raw) == 0 {
		return []string{}
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, entry := range raw {
		host := adblock.NormalizeHost(entry)
		if host == "" {
			continue
		}
		if _, exists := seen[host]; exists {
			continue
		}
		seen[host] = struct{}{}
		out = append(out, host)
	}
	sort.Strings(out)
	return out
}

func (s *ProfileStore) saveSettingsLocked() error {
	return writeJSONAtomic(s.settingsPath, s.settings)
}

func writeJSONAtomic(targetPath string, v any) error {
	dir := filepath.Dir(targetPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(dir, ".tmp-*.json")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		return err
	}
	cleanup = false
	return nil
}
