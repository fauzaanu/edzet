package plugins

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"edzet/internal/model"
)

const (
	vaultConfigDir  = ".edzet"
	vaultPluginsDir = "plugins"
	vaultStateFile  = "plugins-state.json"
	ScopeGlobal     = "global"
	ScopeVault      = "vault"
)

// SetActiveVault configures the active vault root for per-vault plugin
// discovery (<vaultRoot>/.edzet/plugins/), per-vault enable overrides, and
// vault-scoped plugin settings (<vaultRoot>/.edzet/plugins-state.json).
// Passing an empty vaultRoot clears the active vault context.
func (m *Manager) SetActiveVault(vaultRoot string) {
	vaultRoot = strings.TrimSpace(vaultRoot)
	var discovered []Plugin
	var state vaultPluginState

	if vaultRoot != "" {
		state = loadVaultState(vaultRoot)
		discovered = scanVaultPlugins(vaultRoot, m.timestamp())
	}

	m.mu.Lock()
	m.sessions.revokeFileSessions()
	for _, plugin := range m.vaultPlugins {
		m.sessions.RevokePlugin(plugin.ID)
	}
	m.db.setVault(vaultRoot)
	m.vaultRoot = vaultRoot
	m.vaultState = state
	// Avoid shadowing global plugin IDs with vault plugins of the same ID.
	_ = m.load()
	for _, item := range m.records {
		if !m.effectivePlugin(item).Enabled {
			m.sessions.RevokePlugin(item.Plugin.ID)
		}
	}
	filtered := make([]Plugin, 0, len(discovered))
	for _, vp := range discovered {
		if m.find(vp.ID) >= 0 {
			continue
		}
		filtered = append(filtered, vp)
	}
	m.vaultPlugins = filtered
	m.mu.Unlock()
	m.notify("vault", "")
}

func loadVaultState(vaultRoot string) vaultPluginState {
	state := vaultPluginState{
		Version:   1,
		Overrides: map[string]bool{},
		Settings:  map[string]json.RawMessage{},
	}
	root, err := os.OpenRoot(vaultRoot)
	if err != nil {
		return state
	}
	defer root.Close()
	f, err := openRegular(root, filepath.ToSlash(filepath.Join(vaultConfigDir, vaultStateFile)))
	if err != nil {
		return state
	}
	defer f.Close()
	var loaded vaultPluginState
	if err := json.NewDecoder(f).Decode(&loaded); err == nil && loaded.Version == 1 {
		if loaded.Overrides != nil {
			state.Overrides = loaded.Overrides
		}
		if loaded.Settings != nil {
			state.Settings = loaded.Settings
		}
	}
	return state
}

// saveVaultStateLocked writes <vaultRoot>/.edzet/plugins-state.json atomically
// through os.Root. Caller must hold m.mu.
func (m *Manager) saveVaultStateLocked() error {
	if m.vaultRoot == "" {
		return invalid("no active vault is open")
	}
	root, err := os.OpenRoot(m.vaultRoot)
	if err != nil {
		return failure(model.ErrUnavailable, "vault folder is unavailable")
	}
	defer root.Close()
	if err := root.MkdirAll(vaultConfigDir, 0700); err != nil {
		return failure(model.ErrUnavailable, "vault plugin state could not be saved")
	}
	state := m.vaultState
	state.Version = 1
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return failure(model.ErrUnavailable, "vault plugin state could not be saved")
	}
	return writeAtomic(root, vaultConfigDir+"/"+vaultStateFile, string(data)+"\n")
}

func scanVaultPlugins(vaultRoot, now string) []Plugin {
	pluginsPath := filepath.Join(vaultRoot, vaultConfigDir, vaultPluginsDir)
	entries, err := os.ReadDir(pluginsPath)
	if err != nil {
		return nil
	}
	var found []Plugin
	for _, entry := range entries {
		if !entry.IsDir() || !ValidID(entry.Name()) {
			continue
		}
		dir := filepath.Join(pluginsPath, entry.Name())
		manifest, err := ReadManifest(dir)
		if err != nil || manifest.ID != entry.Name() {
			continue
		}
		p := Plugin{
			Source:        SourceLocal,
			Path:          dir,
			Enabled:       false,
			PendingReview: true,
			VaultScope:    ScopeVault,
			InstalledAt:   now,
			UpdatedAt:     now,
			Revision:      1,
		}
		p.apply(manifest)
		found = append(found, p)
	}
	slices.SortFunc(found, func(a, b Plugin) int { return strings.Compare(a.ID, b.ID) })
	return found
}

// A vault's own plugins-state.json cannot authorize script execution. Keep
// the reviewed permissions for each package path in the local registry.
func (m *Manager) approveVaultLocked(p Plugin, permissions []string) error {
	if !needsGrantReview(m.vaultGrants[p.Path], permissions) {
		return nil
	}
	if m.vaultGrants == nil {
		m.vaultGrants = map[string][]string{}
	}
	previous := m.vaultGrants[p.Path]
	m.vaultGrants[p.Path] = slices.Clone(permissions)
	if err := m.save(); err != nil {
		m.vaultGrants[p.Path] = previous
		return err
	}
	return nil
}

// SetVaultEnabled sets or clears a per-vault enabled override for a plugin.
// Passing nil clears the override so the plugin falls back to its global state.
func (m *Manager) SetVaultEnabled(id string, enabled *bool) (Plugin, error) {
	var reviewed []string
	if enabled != nil && *enabled {
		current, err := m.Get(id)
		if err != nil {
			return Plugin{}, err
		}
		if current.Error != "" {
			return Plugin{}, invalid("plugin %s cannot be enabled: %s", id, current.Error)
		}
		if err := m.checkDependencies(current); err != nil {
			return Plugin{}, err
		}
		reviewed = current.Permissions
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.load(); err != nil {
		return Plugin{}, err
	}
	if m.vaultRoot == "" {
		return Plugin{}, invalid("no active vault is open")
	}
	idx := m.find(id)
	vidx := m.findVault(id)
	if idx < 0 && vidx < 0 {
		return Plugin{}, failure(model.ErrNotFound, "plugin is not installed")
	}
	if enabled != nil && *enabled {
		if vidx >= 0 {
			if err := m.approveVaultLocked(m.vaultPlugins[vidx], reviewed); err != nil {
				return Plugin{}, err
			}
		} else if p := m.records[idx].Plugin; (p.PendingReview && needsGrantReview(nil, reviewed)) || needsGrantReview(p.Permissions, reviewed) {
			m.records[idx].Plugin.PendingReview = false
			m.records[idx].Plugin.Permissions = slices.Clone(reviewed)
			if err := m.save(); err != nil {
				m.records[idx].Plugin = p
				return Plugin{}, err
			}
		}
	}
	if m.vaultState.Overrides == nil {
		m.vaultState.Overrides = map[string]bool{}
	}
	prev, hadPrev := m.vaultState.Overrides[id]
	if enabled == nil {
		delete(m.vaultState.Overrides, id)
	} else {
		m.vaultState.Overrides[id] = *enabled
	}
	if err := m.saveVaultStateLocked(); err != nil {
		if hadPrev {
			m.vaultState.Overrides[id] = prev
		} else {
			delete(m.vaultState.Overrides, id)
		}
		return Plugin{}, err
	}
	if (idx >= 0 && !m.effectivePlugin(m.records[idx]).Enabled) || (vidx >= 0 && !m.effectiveVaultPlugin(m.vaultPlugins[vidx]).Enabled) {
		m.sessions.RevokePlugin(id)
	}
	m.notify("vault_override", id)
	if idx >= 0 {
		return m.view(m.effectivePlugin(m.records[idx])), nil
	}
	return m.view(m.effectiveVaultPlugin(m.vaultPlugins[vidx])), nil
}

func normalizeScope(scope string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(scope))
	if s == "" || s == ScopeGlobal {
		return ScopeGlobal, nil
	}
	if s == ScopeVault {
		return ScopeVault, nil
	}
	return "", invalid("settings scope must be \"global\" or \"vault\"")
}

// GetScopedSettings returns a plugin's settings for the given scope ("global" or "vault").
func (m *Manager) GetScopedSettings(id, scope string) (map[string]any, error) {
	sc, err := normalizeScope(scope)
	if err != nil {
		return nil, err
	}
	if sc == ScopeGlobal {
		return m.GetSettings(id)
	}
	// A secret is one per plugin on this computer, whichever scope names it.
	fields := m.secretFields(id)
	m.mu.Lock()
	if err := m.load(); err != nil {
		m.mu.Unlock()
		return nil, err
	}
	if m.vaultRoot == "" {
		m.mu.Unlock()
		return nil, invalid("no active vault is open")
	}
	if m.find(id) < 0 && m.findVault(id) < 0 {
		m.mu.Unlock()
		return nil, failure(model.ErrNotFound, "plugin is not installed")
	}
	raw := slices.Clone(m.vaultState.Settings[id])
	m.mu.Unlock()
	settings := map[string]any{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &settings); err != nil {
			return nil, failure(model.ErrUnavailable, "vault plugin settings are damaged")
		}
	}
	m.markSecrets(id, fields, settings)
	return settings, nil
}

// PatchSettings atomically merges patch into the plugin's settings for scope
// ("global" or "vault"). A nil value in patch deletes that key.
func (m *Manager) PatchSettings(id string, patch map[string]any, scope string) (map[string]any, error) {
	sc, err := normalizeScope(scope)
	if err != nil {
		return nil, err
	}
	// Secret fields go to secure storage and never into either settings file.
	fields := m.secretFields(id)
	if len(fields) > 0 {
		patch = maps.Clone(patch)
		if err := m.stowSecrets(id, fields, patch); err != nil {
			return nil, err
		}
	}
	m.mu.Lock()
	if err := m.load(); err != nil {
		m.mu.Unlock()
		return nil, err
	}
	if sc == ScopeGlobal {
		index, err := m.lookup(id)
		if err != nil {
			m.mu.Unlock()
			return nil, err
		}
		current := map[string]any{}
		if raw := m.records[index].Settings; len(raw) > 0 {
			if err := json.Unmarshal(raw, &current); err != nil {
				m.mu.Unlock()
				return nil, failure(model.ErrUnavailable, "plugin settings are damaged")
			}
		}
		for k, v := range patch {
			if v == nil {
				delete(current, k)
			} else {
				current[k] = v
			}
		}
		for key := range fields {
			delete(current, key)
		}
		raw, err := json.Marshal(current)
		if err != nil {
			m.mu.Unlock()
			return nil, invalid("plugin settings must be JSON values")
		}
		if len(raw) > maxSettingsBytes {
			m.mu.Unlock()
			return nil, invalid("plugin settings exceed 256 KiB")
		}
		previous := m.records[index].Settings
		m.records[index].Settings = raw
		if err := m.save(); err != nil {
			m.records[index].Settings = previous
			m.mu.Unlock()
			return nil, err
		}
		m.mu.Unlock()
		m.markSecrets(id, fields, current)
		return current, nil
	}

	// Vault scope
	if m.vaultRoot == "" {
		m.mu.Unlock()
		return nil, invalid("no active vault is open")
	}
	if m.find(id) < 0 && m.findVault(id) < 0 {
		m.mu.Unlock()
		return nil, failure(model.ErrNotFound, "plugin is not installed")
	}
	if m.vaultState.Settings == nil {
		m.vaultState.Settings = map[string]json.RawMessage{}
	}
	current := map[string]any{}
	if raw := m.vaultState.Settings[id]; len(raw) > 0 {
		if err := json.Unmarshal(raw, &current); err != nil {
			m.mu.Unlock()
			return nil, failure(model.ErrUnavailable, "vault plugin settings are damaged")
		}
	}
	for k, v := range patch {
		if v == nil {
			delete(current, k)
		} else {
			current[k] = v
		}
	}
	for key := range fields {
		delete(current, key)
	}
	raw, err := json.Marshal(current)
	if err != nil {
		m.mu.Unlock()
		return nil, invalid("plugin settings must be JSON values")
	}
	if len(raw) > maxSettingsBytes {
		m.mu.Unlock()
		return nil, invalid("plugin settings exceed 256 KiB")
	}
	prev, hadPrev := m.vaultState.Settings[id]
	m.vaultState.Settings[id] = raw
	if err := m.saveVaultStateLocked(); err != nil {
		if hadPrev {
			m.vaultState.Settings[id] = prev
		} else {
			delete(m.vaultState.Settings, id)
		}
		m.mu.Unlock()
		return nil, err
	}
	m.mu.Unlock()
	m.markSecrets(id, fields, current)
	return current, nil
}

// ResetSettings clears a plugin's settings for the given scope ("global" or "vault").
func (m *Manager) ResetSettings(id, scope string) error {
	sc, err := normalizeScope(scope)
	if err != nil {
		return err
	}
	if sc == ScopeGlobal {
		if _, err := m.SetSettings(id, map[string]any{}); err != nil {
			return err
		}
		// A reset clears every secret of the plugin as well.
		return m.Secrets().DeleteAll(id)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.load(); err != nil {
		return err
	}
	if m.vaultRoot == "" {
		return invalid("no active vault is open")
	}
	if m.find(id) < 0 && m.findVault(id) < 0 {
		return failure(model.ErrNotFound, "plugin is not installed")
	}
	if m.vaultState.Settings == nil {
		return nil
	}
	prev, hadPrev := m.vaultState.Settings[id]
	delete(m.vaultState.Settings, id)
	if err := m.saveVaultStateLocked(); err != nil {
		if hadPrev {
			m.vaultState.Settings[id] = prev
		}
		return err
	}
	return nil
}

// promoteManagedDir atomically moves stagedRel (relative to pluginsDir) to id
// inside the managed plugins folder. If an untracked leftover folder named id
// already exists on disk (not in the active registry), it is parked inside
// stagingDir and restored if the move fails.
func (m *Manager) promoteManagedDir(id, stagingDir, stagedRel string) error {
	unavailable := failure(model.ErrUnavailable, "plugin could not be installed into the Edzet plugins folder")
	root, err := m.openManaged()
	if err != nil {
		return unavailable
	}
	defer root.Close()
	previous := filepath.Join(stagingDir, "previous")
	parked := false
	if _, err := root.Lstat(id); err == nil {
		if err := root.Rename(id, previous); err != nil {
			return unavailable
		}
		parked = true
	} else if !errors.Is(err, os.ErrNotExist) {
		return unavailable
	}
	if err := root.Rename(stagedRel, id); err != nil {
		if parked {
			_ = root.Rename(previous, id)
		}
		return unavailable
	}
	return nil
}
