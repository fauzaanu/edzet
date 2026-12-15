package browser

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"edzet/internal/model"
)

const (
	profilesFileName = "profiles.json"
	settingsFileName = "settings.json"
	minZoomLevel     = 0.25
	maxZoomLevel     = 5.0
)

var validProfileIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// DefaultSettings returns the default Browser plugin settings.
func DefaultSettings() BrowserSettings {
	return BrowserSettings{
		AllowAIAccess:     true,
		DefaultProfileID:  DefaultProfileID,
		SearchEngine:      SearchEngineGoogle,
		DefaultZoom:       1.0,
		DefaultAppearance: AppearanceSystem,
		DefaultViewport: ViewportSetting{
			Preset: "responsive",
		},
	}
}

type persistedProfilesFile struct {
	Version  int              `json:"version"`
	Profiles []BrowserProfile `json:"profiles"`
}

// ProfileStore manages persistent browser profiles under
// <appData>/browser-profiles/<profileId>/, plus atomic profiles.json and
// settings.json. The built-in "default" profile is always available, and the
// ephemeral "incognito" profile is never written to disk.
type ProfileStore struct {
	rootDir      string
	profilesPath string
	settingsPath string

	mu       sync.RWMutex
	custom   map[string]BrowserProfile
	settings BrowserSettings
}

// NewProfileStore opens or initializes the browser profile store under
// <appData>/browser-profiles/.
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
		profilesPath: filepath.Join(root, profilesFileName),
		settingsPath: filepath.Join(root, settingsFileName),
		custom:       make(map[string]BrowserProfile),
		settings:     DefaultSettings(),
	}
	if err := store.Reload(); err != nil {
		return nil, err
	}
	return store, nil
}

// RootDir returns <appData>/browser-profiles.
func (s *ProfileStore) RootDir() string { return s.rootDir }

// Reload reads profiles.json and settings.json from disk, falling back to
// defaults when the directory or files do not exist yet.
func (s *ProfileStore) Reload() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.custom = make(map[string]BrowserProfile)
	s.settings = DefaultSettings()

	if data, err := os.ReadFile(s.profilesPath); err == nil {
		var file persistedProfilesFile
		if err := json.Unmarshal(data, &file); err != nil {
			return fmt.Errorf("parse %s: %w", profilesFileName, err)
		}
		for _, prof := range file.Profiles {
			if prof.ID == DefaultProfileID || prof.ID == IncognitoProfileID || !validProfileIDRe.MatchString(prof.ID) {
				continue
			}
			prof.BuiltIn = false
			prof.Ephemeral = false
			s.custom[prof.ID] = prof
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	if data, err := os.ReadFile(s.settingsPath); err == nil {
		loaded := DefaultSettings()
		if err := json.Unmarshal(data, &loaded); err != nil {
			return fmt.Errorf("parse %s: %w", settingsFileName, err)
		}
		if normalized, err := s.normalizeSettingsLocked(loaded); err == nil {
			s.settings = normalized
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	return nil
}

// ListProfiles returns the built-in "default" profile, all persistent custom
// profiles sorted by name/ID, and the ephemeral "incognito" profile.
func (s *ProfileStore) ListProfiles() []BrowserProfile {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]BrowserProfile, 0, len(s.custom)+2)
	out = append(out, builtInDefaultProfile())

	custom := make([]BrowserProfile, 0, len(s.custom))
	for _, p := range s.custom {
		custom = append(custom, p)
	}
	sort.Slice(custom, func(i, j int) bool {
		if custom[i].Name != custom[j].Name {
			return strings.ToLower(custom[i].Name) < strings.ToLower(custom[j].Name)
		}
		return custom[i].ID < custom[j].ID
	})
	out = append(out, custom...)
	out = append(out, builtInIncognitoProfile())
	return out
}

// GetProfile returns the profile metadata for id.
func (s *ProfileStore) GetProfile(id string) (BrowserProfile, error) {
	switch id {
	case DefaultProfileID:
		return builtInDefaultProfile(), nil
	case IncognitoProfileID:
		return builtInIncognitoProfile(), nil
	}
	s.mu.RLock()
	prof, ok := s.custom[id]
	s.mu.RUnlock()
	if !ok {
		return BrowserProfile{}, NewError(model.ErrNotFound, fmt.Sprintf("browser profile %q not found", id))
	}
	return prof, nil
}

// CreateProfile creates a new persistent profile with its own isolated data
// directory and persists profiles.json atomically.
func (s *ProfileStore) CreateProfile(name string) (BrowserProfile, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return BrowserProfile{}, NewError(model.ErrValidation, "profile name is required")
	}
	if len(trimmed) > 80 {
		return BrowserProfile{}, NewError(model.ErrValidation, "profile name is too long")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for _, existing := range s.custom {
		if strings.EqualFold(existing.Name, trimmed) {
			return BrowserProfile{}, NewError(model.ErrConflict, fmt.Sprintf("profile %q already exists", trimmed))
		}
	}
	if strings.EqualFold(trimmed, "default") || strings.EqualFold(trimmed, "incognito") {
		return BrowserProfile{}, NewError(model.ErrConflict, fmt.Sprintf("profile name %q is reserved", trimmed))
	}

	id := makeProfileID(trimmed)
	for {
		if _, exists := s.custom[id]; !exists && id != DefaultProfileID && id != IncognitoProfileID {
			break
		}
		id = "p-" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	}

	now := time.Now().UTC().Format(time.RFC3339)
	prof := BrowserProfile{
		ID:        id,
		Name:      trimmed,
		BuiltIn:   false,
		Ephemeral: false,
		CreatedAt: now,
		UpdatedAt: now,
	}

	dir := filepath.Join(s.rootDir, id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return BrowserProfile{}, fmt.Errorf("create profile directory: %w", err)
	}

	s.custom[id] = prof
	if err := s.saveProfilesLocked(); err != nil {
		delete(s.custom, id)
		_ = os.RemoveAll(dir)
		return BrowserProfile{}, err
	}
	return prof, nil
}

// DeleteProfile deletes a custom profile and its on-disk data directory. It
// refuses to delete built-in "default" or "incognito" profiles.
func (s *ProfileStore) DeleteProfile(id string) error {
	if id == DefaultProfileID || id == IncognitoProfileID {
		return NewError(model.ErrValidation, fmt.Sprintf("built-in profile %q cannot be deleted", id))
	}
	if !validProfileIDRe.MatchString(id) {
		return NewError(model.ErrValidation, "invalid profile id")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.custom[id]; !ok {
		return NewError(model.ErrNotFound, fmt.Sprintf("browser profile %q not found", id))
	}

	prev := s.custom[id]
	delete(s.custom, id)
	if err := s.saveProfilesLocked(); err != nil {
		s.custom[id] = prev
		return err
	}

	// Reset default profile setting if it pointed to the deleted profile.
	if s.settings.DefaultProfileID == id {
		s.settings.DefaultProfileID = DefaultProfileID
		_ = s.saveSettingsLocked()
	}

	dir := filepath.Join(s.rootDir, id)
	if isWithinDir(s.rootDir, dir) {
		if err := os.RemoveAll(dir); err != nil {
			return fmt.Errorf("delete profile directory: %w", err)
		}
	}
	return nil
}

// ClearProfileData wipes stored cookies, cache, and site storage for a
// persistent profile while keeping the profile registered. For "incognito",
// this is a no-op on disk because incognito never persists data.
func (s *ProfileStore) ClearProfileData(id string) error {
	if id == IncognitoProfileID {
		return nil
	}
	if _, err := s.GetProfile(id); err != nil {
		return err
	}
	dir := filepath.Join(s.rootDir, id)
	if !isWithinDir(s.rootDir, dir) {
		return NewError(model.ErrValidation, "invalid profile path")
	}
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("clear profile data: %w", err)
	}
	return os.MkdirAll(dir, 0o700)
}

// ProfileDir returns the on-disk directory for a persistent profile, creating
// it if needed. For the ephemeral "incognito" profile, it returns "" and never
// creates a directory on disk.
func (s *ProfileStore) ProfileDir(id string) (string, error) {
	if id == IncognitoProfileID {
		return "", nil
	}
	if _, err := s.GetProfile(id); err != nil {
		return "", err
	}
	if !validProfileIDRe.MatchString(id) {
		return "", NewError(model.ErrValidation, "invalid profile id")
	}
	dir := filepath.Join(s.rootDir, id)
	if !isWithinDir(s.rootDir, dir) {
		return "", NewError(model.ErrValidation, "profile path escapes profile root")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("prepare profile directory: %w", err)
	}
	return dir, nil
}

// GetSettings returns the current BrowserSettings.
func (s *ProfileStore) GetSettings() BrowserSettings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.settings
}

// UpdateSettings validates and atomically persists BrowserSettings.
func (s *ProfileStore) UpdateSettings(next BrowserSettings) (BrowserSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	normalized, err := s.normalizeSettingsLocked(next)
	if err != nil {
		return BrowserSettings{}, err
	}
	prev := s.settings
	s.settings = normalized
	if err := s.saveSettingsLocked(); err != nil {
		s.settings = prev
		return BrowserSettings{}, err
	}
	return normalized, nil
}

func (s *ProfileStore) normalizeSettingsLocked(in BrowserSettings) (BrowserSettings, error) {
	out := in
	if out.DefaultProfileID == "" {
		out.DefaultProfileID = DefaultProfileID
	}
	if out.DefaultProfileID != DefaultProfileID && out.DefaultProfileID != IncognitoProfileID {
		if _, ok := s.custom[out.DefaultProfileID]; !ok {
			return BrowserSettings{}, NewError(model.ErrValidation, fmt.Sprintf("default profile %q does not exist", out.DefaultProfileID))
		}
	}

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
	return out, nil
}

func (s *ProfileStore) saveProfilesLocked() error {
	list := make([]BrowserProfile, 0, len(s.custom))
	for _, p := range s.custom {
		if p.Ephemeral || p.ID == IncognitoProfileID || p.ID == DefaultProfileID {
			continue
		}
		list = append(list, p)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	payload := persistedProfilesFile{
		Version:  1,
		Profiles: list,
	}
	return writeJSONAtomic(s.profilesPath, payload)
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

func builtInDefaultProfile() BrowserProfile {
	return BrowserProfile{
		ID:        DefaultProfileID,
		Name:      "Default",
		BuiltIn:   true,
		Ephemeral: false,
	}
}

func builtInIncognitoProfile() BrowserProfile {
	return BrowserProfile{
		ID:        IncognitoProfileID,
		Name:      "Incognito",
		BuiltIn:   true,
		Ephemeral: true,
	}
}

func makeProfileID(name string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(name) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			lastDash = false
		case !lastDash && b.Len() > 0:
			b.WriteByte('-')
			lastDash = true
		}
		if b.Len() >= 32 {
			break
		}
	}
	slug := strings.Trim(b.String(), "-")
	if slug == "" || slug == DefaultProfileID || slug == IncognitoProfileID || !validProfileIDRe.MatchString(slug) {
		return "p-" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	}
	return slug
}
