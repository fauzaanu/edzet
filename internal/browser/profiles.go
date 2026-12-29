package browser

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"edzet/internal/browser/adblock"
	"edzet/internal/model"
)

const (
	profilesDirName  = "browser-profiles"
	settingsFileName = "settings.json"
	minZoomLevel     = 0.25
	maxZoomLevel     = 5.0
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
		AdBlockEnabled:     true,
		AdBlockAllowlist:   []string{},
		HideAnnotationPins: false,
	}
}

// ProfileStore manages Edzet Browser's single persistent default session
// directory (<appData>/browser-profiles/default/) and atomic settings.json.
type ProfileStore struct {
	rootDir      string
	settingsPath string

	mu       sync.RWMutex
	settings BrowserSettings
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
		rootDir:      root,
		settingsPath: filepath.Join(root, settingsFileName),
		settings:     DefaultSettings(),
	}
	if err := store.Reload(); err != nil {
		return nil, err
	}
	return store, nil
}

// RootDir returns <appData>/browser-profiles.
func (s *ProfileStore) RootDir() string { return s.rootDir }

// Reload reads settings.json from disk, falling back to defaults when the
// directory or file does not exist yet. Legacy keys such as defaultProfileId,
// defaultEngine, agentEngineSwitchPolicy, or siteEnginePreferences are ignored.
func (s *ProfileStore) Reload() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.settings = DefaultSettings()

	if data, err := os.ReadFile(s.settingsPath); err == nil {
		loaded := DefaultSettings()
		if err := json.Unmarshal(data, &loaded); err != nil {
			return fmt.Errorf("parse %s: %w", settingsFileName, err)
		}
		if normalized, err := normalizeSettings(loaded); err == nil {
			s.settings = normalized
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	return nil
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

	normalized, err := normalizeSettings(next)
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
	return out
}

func normalizeSettings(in BrowserSettings) (BrowserSettings, error) {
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

func isWithinDir(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func dirSizeBytes(root string) (int64, error) {
	info, err := os.Stat(root)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return 0, nil
		}
		return 0, err
	}
	if !info.IsDir() {
		return info.Size(), nil
	}
	var total int64
	err = filepath.WalkDir(root, func(_ string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if errors.Is(walkErr, fs.ErrNotExist) {
				return nil
			}
			return nil
		}
		if d.IsDir() || d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return nil
		}
		total += fi.Size()
		return nil
	})
	return total, err
}
