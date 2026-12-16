package browser

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"edzet/internal/model"
)

// ManagerOptions configures a browser Manager.
type ManagerOptions struct {
	AppDataDir                 string
	Installer                  *Installer
	InstallerOptions           *InstallerOptions
	Profiles                   *ProfileStore
	URLPolicy                  *URLPolicy
	Backend                    Backend
	CDP                        CDPProvider
	ParentWindowHandle         uintptr
	ParentWindowHandleProvider func() uintptr
	OnChanged                  func(ChangedEvent)
	OnEngineProgress           func(EngineProgress)
	OnFindResult               func(tabID string, result FindResult)
}

// OpenTabOptions configures opening a new tab through Manager.
type OpenTabOptions struct {
	ProfileID  string
	URL        string
	Background bool
	Bounds     *ViewportRect
	AgentID    string
}

// Manager orchestrates Edzet's Browser domain: runtime installation, profile
// persistence, URL confinement, human vs. agent session control, tab lifecycle,
// plugin enable/disable teardown, and optional CDP automation delegation.
type Manager struct {
	installer                  *Installer
	profiles                   *ProfileStore
	policy                     *URLPolicy
	control                    *SessionControl
	backend                    Backend
	parentWindowHandle         uintptr
	parentWindowHandleProvider func() uintptr
	onChanged                  func(ChangedEvent)
	onEngineProgress           func(EngineProgress)
	onFindResult               func(tabID string, result FindResult)

	initMu sync.Mutex

	mu            sync.RWMutex
	cdp           CDPProvider
	pluginEnabled bool
	backendReady  bool
	closed        bool
	tabs          map[string]*TabState
	tabOrder      []string
	activeTabID   string
	lastBounds    *ViewportRect
}

// NewManager creates a Manager and wires its Installer, ProfileStore, URLPolicy,
// and SessionControl together.
func NewManager(opts ManagerOptions) (*Manager, error) {
	if opts.Installer == nil && opts.Profiles == nil && strings.TrimSpace(opts.AppDataDir) == "" {
		return nil, NewError(model.ErrValidation, "AppDataDir is required")
	}

	profiles := opts.Profiles
	if profiles == nil {
		var err error
		profiles, err = NewProfileStore(opts.AppDataDir)
		if err != nil {
			return nil, err
		}
	}

	policy := opts.URLPolicy
	if policy == nil {
		policy = NewURLPolicy()
	}

	m := &Manager{
		profiles:                   profiles,
		policy:                     policy,
		backend:                    opts.Backend,
		cdp:                        opts.CDP,
		parentWindowHandle:         opts.ParentWindowHandle,
		parentWindowHandleProvider: opts.ParentWindowHandleProvider,
		onChanged:                  opts.OnChanged,
		onEngineProgress:           opts.OnEngineProgress,
		onFindResult:               opts.OnFindResult,
		pluginEnabled:              true,
		tabs:                       make(map[string]*TabState),
	}

	m.control = NewSessionControl(
		func() bool {
			return m.profiles.GetSettings().AllowAIAccess
		},
		func(tabID string, epoch uint64, reason string) {
			m.handleRefInvalidation(tabID, epoch, reason)
		},
	)

	installer := opts.Installer
	if installer == nil {
		instOpts := InstallerOptions{
			AppDataDir: opts.AppDataDir,
		}
		if opts.InstallerOptions != nil {
			instOpts = *opts.InstallerOptions
			if instOpts.AppDataDir == "" {
				instOpts.AppDataDir = opts.AppDataDir
			}
		}
		origProgress := instOpts.OnProgress
		instOpts.OnProgress = func(prog EngineProgress) {
			if origProgress != nil {
				origProgress(prog)
			}
			if m.onEngineProgress != nil {
				m.onEngineProgress(prog)
			}
		}
		instOpts.BeforeUninstall = func(ctx context.Context) error {
			return m.teardownRuntime(ctx)
		}
		var err error
		installer, err = NewInstaller(instOpts)
		if err != nil {
			return nil, err
		}
	} else {
		installer.SetBeforeUninstall(func(ctx context.Context) error {
			return m.teardownRuntime(ctx)
		})
	}
	m.installer = installer

	return m, nil
}

// Installer returns the underlying runtime Installer.
func (m *Manager) Installer() *Installer { return m.installer }

// Profiles returns the underlying ProfileStore.
func (m *Manager) Profiles() *ProfileStore { return m.profiles }

// URLPolicy returns the Manager's URLPolicy.
func (m *Manager) URLPolicy() *URLPolicy { return m.policy }

// Control returns the Manager's SessionControl coordinator.
func (m *Manager) Control() *SessionControl { return m.control }

// SetCDPProvider attaches or replaces the optional CDP automation provider.
func (m *Manager) SetCDPProvider(provider CDPProvider) {
	m.mu.Lock()
	m.cdp = provider
	m.mu.Unlock()
}

// BlockLoopbackURL unconditionally blocks Edzet's MCP loopback origin (or any
// given loopback origin) from browser navigation and subresource access.
func (m *Manager) BlockLoopbackURL(rawURL string) error {
	return m.policy.BlockLoopbackURL(rawURL)
}

// PluginEnabled reports whether the built-in Browser plugin is currently enabled.
func (m *Manager) PluginEnabled() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.pluginEnabled
}

// SetPluginEnabled toggles the built-in Browser plugin. Disabling tears down
// all open tabs and shuts down the engine cleanly WITHOUT deleting the
// installed runtime or any user profiles.
func (m *Manager) SetPluginEnabled(ctx context.Context, enabled bool) error {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return NewError(model.ErrUnavailable, "browser manager is closed")
	}
	if m.pluginEnabled == enabled {
		m.mu.Unlock()
		return nil
	}
	m.pluginEnabled = enabled
	m.mu.Unlock()

	if !enabled {
		if err := m.teardownRuntime(ctx); err != nil {
			return err
		}
	}

	val := enabled
	m.emitChanged(ChangedEvent{
		Operation:     "plugin_toggled",
		PluginEnabled: &val,
	})
	return nil
}

// EngineStatus returns the combined engine status, disk footprint, and plugin state.
func (m *Manager) EngineStatus() EngineStatus {
	status := m.installer.Status()
	m.mu.RLock()
	ready := m.backendReady
	enabled := m.pluginEnabled
	m.mu.RUnlock()

	status.PluginEnabled = enabled
	if ready && status.Installed && !isBusyEngineState(status.State) {
		status.State = EngineStateRunning
		status.Progress.Stage = EngineStateRunning
	}
	return status
}

// InstallEngine downloads, verifies, and installs the pinned CEF runtime.
func (m *Manager) InstallEngine(ctx context.Context) (EngineStatus, error) {
	status, err := m.installer.Install(ctx)
	m.mu.RLock()
	status.PluginEnabled = m.pluginEnabled
	m.mu.RUnlock()
	m.emitChanged(ChangedEvent{
		Operation:   "engine_changed",
		EngineState: status.State,
	})
	return status, err
}

// CancelEngineInstall aborts an in-progress engine download.
func (m *Manager) CancelEngineInstall() {
	m.installer.Cancel()
}

// DiskUsage returns separate byte totals for engine binaries and profiles.
func (m *Manager) DiskUsage() (DiskUsage, error) {
	return m.installer.DiskUsage()
}

// UninstallEngine gracefully stops all tabs and the runtime, deletes the engine
// binaries, and deletes profiles only when deleteProfiles is true.
func (m *Manager) UninstallEngine(ctx context.Context, deleteProfiles bool) error {
	if err := m.installer.Uninstall(ctx, deleteProfiles); err != nil {
		return err
	}
	if deleteProfiles {
		_ = m.profiles.Reload()
	}
	m.emitChanged(ChangedEvent{
		Operation:   "engine_changed",
		EngineState: EngineStateNotInstalled,
	})
	return nil
}

// Profile & settings operations.

func (m *Manager) ListProfiles() []BrowserProfile {
	return m.profiles.ListProfiles()
}

func (m *Manager) CreateProfile(name string) (BrowserProfile, error) {
	prof, err := m.profiles.CreateProfile(name)
	if err != nil {
		return BrowserProfile{}, err
	}
	m.installer.InvalidateDiskUsageCache()
	m.emitChanged(ChangedEvent{Operation: "profile_created", ProfileID: prof.ID})
	return prof, nil
}

func (m *Manager) DeleteProfile(ctx context.Context, profileID string) error {
	// Refuse deleting built-ins before closing tabs.
	if profileID == DefaultProfileID || profileID == IncognitoProfileID {
		return NewError(model.ErrValidation, fmt.Sprintf("built-in profile %q cannot be deleted", profileID))
	}
	if _, err := m.profiles.GetProfile(profileID); err != nil {
		return err
	}

	// Close any tabs currently using this profile before deleting its directory.
	for _, tab := range m.ListTabs() {
		if tab.ProfileID == profileID {
			_ = m.CloseTab(ctx, tab.ID)
		}
	}

	if err := m.profiles.DeleteProfile(profileID); err != nil {
		return err
	}
	m.installer.InvalidateDiskUsageCache()
	m.emitChanged(ChangedEvent{Operation: "profile_deleted", ProfileID: profileID})
	return nil
}

func (m *Manager) ClearProfileData(ctx context.Context, profileID string) error {
	if _, err := m.profiles.GetProfile(profileID); err != nil {
		return err
	}
	if m.backend != nil && m.isBackendReady() {
		if err := m.backend.ClearProfileData(ctx, profileID); err != nil {
			return err
		}
	}
	if err := m.profiles.ClearProfileData(profileID); err != nil {
		return err
	}
	m.installer.InvalidateDiskUsageCache()
	m.emitChanged(ChangedEvent{Operation: "profile_cleared", ProfileID: profileID})
	return nil
}

func (m *Manager) GetSettings() BrowserSettings {
	return m.profiles.GetSettings()
}

func (m *Manager) UpdateSettings(next BrowserSettings) (BrowserSettings, error) {
	if strings.TrimSpace(next.CustomSearchURL) != "" {
		validatedCustom, err := m.policy.ValidateCustomSearchURL(next.CustomSearchURL)
		if err != nil {
			return BrowserSettings{}, err
		}
		next.CustomSearchURL = validatedCustom
	}
	updated, err := m.profiles.UpdateSettings(next)
	if err != nil {
		return BrowserSettings{}, err
	}
	m.emitChanged(ChangedEvent{Operation: "settings_updated"})
	return updated, nil
}

// Tab lifecycle & navigation.

func (m *Manager) ListTabs() []TabState {
	m.mu.RLock()
	defer m.mu.RUnlock()

	out := make([]TabState, 0, len(m.tabOrder))
	for _, id := range m.tabOrder {
		if tab, ok := m.tabs[id]; ok {
			out = append(out, m.copyTabLocked(tab))
		}
	}
	return out
}

func (m *Manager) GetTab(tabID string) (TabState, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	tab, ok := m.tabs[tabID]
	if !ok {
		return TabState{}, NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}
	return m.copyTabLocked(tab), nil
}

func (m *Manager) ActiveTabID() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.activeTabID
}

// OpenTab opens a new browser tab. When opts.AgentID is set, AI access and
// agent session control are enforced automatically.
func (m *Manager) OpenTab(ctx context.Context, opts OpenTabOptions) (TabState, error) {
	if err := m.requirePluginEnabled(); err != nil {
		return TabState{}, err
	}
	if opts.AgentID != "" {
		if err := m.control.EnsureAgentRead(); err != nil {
			return TabState{}, err
		}
	}

	settings := m.profiles.GetSettings()
	profileID := strings.TrimSpace(opts.ProfileID)
	if profileID == "" {
		profileID = settings.DefaultProfileID
	}
	prof, err := m.profiles.GetProfile(profileID)
	if err != nil {
		return TabState{}, err
	}
	profileDir, err := m.profiles.ProfileDir(prof.ID)
	if err != nil {
		return TabState{}, err
	}

	targetURL := strings.TrimSpace(opts.URL)
	if targetURL == "" {
		targetURL = "about:blank"
	} else {
		targetURL, err = m.policy.ValidateNavigationURL(targetURL)
		if err != nil {
			return TabState{}, err
		}
	}

	if err := m.ensureBackendInitialized(ctx); err != nil {
		return TabState{}, err
	}

	tabID := "tab-" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	visible := !opts.Background

	effectiveBounds := opts.Bounds
	if effectiveBounds == nil {
		effectiveBounds = m.currentLastBounds()
	}

	req := OpenTabRequest{
		TabID:      tabID,
		ProfileID:  prof.ID,
		ProfileDir: profileDir,
		Ephemeral:  prof.Ephemeral,
		URL:        targetURL,
		Zoom:       settings.DefaultZoom,
		Appearance: settings.DefaultAppearance,
		Viewport:   settings.DefaultViewport,
		Bounds:     effectiveBounds,
		Visible:    visible,
	}

	backendState, err := m.backend.OpenTab(ctx, req)
	if err != nil {
		return TabState{}, err
	}

	now := time.Now().UTC().Format(time.RFC3339)
	ctrl := m.control.RegisterTab(tabID)
	if opts.AgentID != "" {
		if claimed, err := m.control.ClaimAgent(tabID, opts.AgentID); err == nil {
			ctrl = claimed
		}
	}

	tab := &TabState{
		ID:           tabID,
		ProfileID:    prof.ID,
		URL:          firstNonEmpty(backendState.URL, targetURL),
		Title:        backendState.Title,
		FaviconURL:   backendState.FaviconURL,
		Status:       firstNavStatus(backendState.Status, NavStatusIdle),
		CanGoBack:    backendState.CanGoBack,
		CanGoForward: backendState.CanGoForward,
		Zoom:         settings.DefaultZoom,
		Muted:        backendState.Muted,
		Appearance:   settings.DefaultAppearance,
		Viewport:     settings.DefaultViewport,
		Active:       false,
		Visible:      visible,
		Controller:   ctrl.Controller,
		AgentID:      ctrl.AgentID,
		Epoch:        ctrl.Epoch,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if effectiveBounds != nil {
		b := *effectiveBounds
		tab.Bounds = &b
	}

	var prevActiveID string
	m.mu.Lock()
	if m.closed || !m.pluginEnabled || !m.backendReady {
		closed := m.closed
		m.mu.Unlock()
		m.control.RemoveTab(tabID)
		if m.backend != nil {
			_ = m.backend.CloseTab(ctx, tabID)
		}
		if closed {
			return TabState{}, NewError(model.ErrUnavailable, "browser manager is closed")
		}
		return TabState{}, NewError(ErrPluginDisabled, "the Browser plugin is disabled")
	}
	if !opts.Background || m.activeTabID == "" {
		if m.activeTabID != "" && m.activeTabID != tabID {
			prevActiveID = m.activeTabID
			if prev, ok := m.tabs[prevActiveID]; ok {
				prev.Active = false
				prev.Visible = false
			}
		}
		m.activeTabID = tabID
		tab.Active = true
		tab.Visible = true
	}
	if opts.Bounds != nil {
		b := *opts.Bounds
		m.lastBounds = &b
	}
	m.tabs[tabID] = tab
	m.tabOrder = append(m.tabOrder, tabID)
	result := m.copyTabLocked(tab)
	m.mu.Unlock()

	if prevActiveID != "" {
		_ = m.backend.SetVisible(ctx, prevActiveID, false)
	}

	m.emitChanged(ChangedEvent{
		Operation:  "tab_opened",
		TabID:      tabID,
		ProfileID:  prof.ID,
		Epoch:      result.Epoch,
		Controller: result.Controller,
	})
	return result, nil
}

// CloseTab closes a tab and promotes another tab to active if necessary.
func (m *Manager) CloseTab(ctx context.Context, tabID string) error {
	m.mu.Lock()
	tab, ok := m.tabs[tabID]
	if !ok {
		m.mu.Unlock()
		return NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}
	profileID := tab.ProfileID
	delete(m.tabs, tabID)
	m.tabOrder = slices.DeleteFunc(m.tabOrder, func(id string) bool { return id == tabID })

	var nextActiveID string
	var nextBounds *ViewportRect
	if m.activeTabID == tabID {
		m.activeTabID = ""
		if len(m.tabOrder) > 0 {
			nextActiveID = m.tabOrder[len(m.tabOrder)-1]
			m.activeTabID = nextActiveID
			if next, ok := m.tabs[nextActiveID]; ok {
				next.Active = true
				next.Visible = true
				if m.lastBounds != nil {
					b := *m.lastBounds
					next.Bounds = &b
					nb := b
					nextBounds = &nb
				}
			}
		}
	}
	backendReady := m.backendReady
	cdp := m.cdp
	m.mu.Unlock()

	m.control.RemoveTab(tabID)
	if cdp != nil {
		_ = cdp.CloseTab(tabID)
	}
	if backendReady && m.backend != nil {
		if err := m.backend.CloseTab(ctx, tabID); err != nil {
			return err
		}
		if nextActiveID != "" {
			if nextBounds != nil {
				_ = m.backend.SetBounds(ctx, nextActiveID, *nextBounds)
			}
			_ = m.backend.SetVisible(ctx, nextActiveID, true)
		}
	}

	m.emitChanged(ChangedEvent{
		Operation: "tab_closed",
		TabID:     tabID,
		ProfileID: profileID,
	})
	return nil
}

// SetActiveTab makes tabID the active visible tab and hides the previous active tab.
func (m *Manager) SetActiveTab(ctx context.Context, tabID string) (TabState, error) {
	if err := m.requirePluginEnabled(); err != nil {
		return TabState{}, err
	}

	m.mu.Lock()
	tab, ok := m.tabs[tabID]
	if !ok {
		m.mu.Unlock()
		return TabState{}, NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}
	prevID := m.activeTabID
	if prevID != "" && prevID != tabID {
		if prev, exists := m.tabs[prevID]; exists {
			prev.Active = false
			prev.Visible = false
		}
	}
	m.activeTabID = tabID
	tab.Active = true
	tab.Visible = true
	var boundsToApply *ViewportRect
	if m.lastBounds != nil {
		b := *m.lastBounds
		tab.Bounds = &b
		bc := b
		boundsToApply = &bc
	}
	tab.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	result := m.copyTabLocked(tab)
	backendReady := m.backendReady
	m.mu.Unlock()

	if backendReady && m.backend != nil {
		if prevID != "" && prevID != tabID {
			_ = m.backend.SetVisible(ctx, prevID, false)
		}
		if boundsToApply != nil {
			if err := m.backend.SetBounds(ctx, tabID, *boundsToApply); err != nil {
				return TabState{}, err
			}
		}
		if err := m.backend.SetVisible(ctx, tabID, true); err != nil {
			return TabState{}, err
		}
	}

	m.emitChanged(ChangedEvent{
		Operation: "tab_activated",
		TabID:     tabID,
		ProfileID: result.ProfileID,
		Epoch:     result.Epoch,
	})
	return result, nil
}

// Navigate navigates tabID to a validated URL.
func (m *Manager) Navigate(ctx context.Context, tabID, rawURL string) (TabState, error) {
	if err := m.requirePluginEnabled(); err != nil {
		return TabState{}, err
	}
	if _, err := m.GetTab(tabID); err != nil {
		return TabState{}, err
	}
	validated, err := m.policy.ValidateNavigationURL(rawURL)
	if err != nil {
		return TabState{}, err
	}
	if err := m.ensureBackendInitialized(ctx); err != nil {
		return TabState{}, err
	}
	if err := m.backend.Navigate(ctx, tabID, validated); err != nil {
		return TabState{}, err
	}

	epoch := m.control.BumpEpoch(tabID, "navigate")
	updated := m.mutateTab(tabID, func(t *TabState) {
		t.URL = validated
		t.Status = NavStatusLoading
		t.LastError = ""
		t.Epoch = epoch
	})
	m.emitChanged(ChangedEvent{Operation: "tab_updated", TabID: tabID, Epoch: epoch})
	return updated, nil
}

// NavigateAddress normalizes address-bar input using the configured search
// engine and navigates tabID.
func (m *Manager) NavigateAddress(ctx context.Context, tabID, input string) (TabState, error) {
	settings := m.profiles.GetSettings()
	normalized, err := m.policy.NormalizeAddressInputWithCustom(input, settings.SearchEngine, settings.CustomSearchURL)
	if err != nil {
		return TabState{}, err
	}
	return m.Navigate(ctx, tabID, normalized)
}

func (m *Manager) Reload(ctx context.Context, tabID string, ignoreCache bool) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	if _, err := m.GetTab(tabID); err != nil {
		return err
	}
	if err := m.ensureBackendInitialized(ctx); err != nil {
		return err
	}
	if err := m.backend.Reload(ctx, tabID, ignoreCache); err != nil {
		return err
	}
	epoch := m.control.BumpEpoch(tabID, "reload")
	m.mutateTab(tabID, func(t *TabState) {
		t.Status = NavStatusLoading
		t.Epoch = epoch
	})
	m.emitChanged(ChangedEvent{Operation: "tab_updated", TabID: tabID, Epoch: epoch})
	return nil
}

func (m *Manager) Stop(ctx context.Context, tabID string) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	if _, err := m.GetTab(tabID); err != nil {
		return err
	}
	if err := m.ensureBackendInitialized(ctx); err != nil {
		return err
	}
	if err := m.backend.Stop(ctx, tabID); err != nil {
		return err
	}
	m.mutateTab(tabID, func(t *TabState) { t.Status = NavStatusIdle })
	return nil
}

func (m *Manager) GoBack(ctx context.Context, tabID string) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	if _, err := m.GetTab(tabID); err != nil {
		return err
	}
	if err := m.ensureBackendInitialized(ctx); err != nil {
		return err
	}
	if err := m.backend.GoBack(ctx, tabID); err != nil {
		return err
	}
	epoch := m.control.BumpEpoch(tabID, "go_back")
	m.mutateTab(tabID, func(t *TabState) { t.Epoch = epoch })
	m.emitChanged(ChangedEvent{Operation: "tab_updated", TabID: tabID, Epoch: epoch})
	return nil
}

func (m *Manager) GoForward(ctx context.Context, tabID string) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	if _, err := m.GetTab(tabID); err != nil {
		return err
	}
	if err := m.ensureBackendInitialized(ctx); err != nil {
		return err
	}
	if err := m.backend.GoForward(ctx, tabID); err != nil {
		return err
	}
	epoch := m.control.BumpEpoch(tabID, "go_forward")
	m.mutateTab(tabID, func(t *TabState) { t.Epoch = epoch })
	m.emitChanged(ChangedEvent{Operation: "tab_updated", TabID: tabID, Epoch: epoch})
	return nil
}

func (m *Manager) SetZoom(ctx context.Context, tabID string, zoom float64) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	if zoom < minZoomLevel || zoom > maxZoomLevel {
		return NewError(model.ErrValidation, fmt.Sprintf("zoom must be between %.2f and %.2f", minZoomLevel, maxZoomLevel))
	}
	if _, err := m.GetTab(tabID); err != nil {
		return err
	}
	if err := m.ensureBackendInitialized(ctx); err != nil {
		return err
	}
	if err := m.backend.SetZoom(ctx, tabID, zoom); err != nil {
		return err
	}
	m.mutateTab(tabID, func(t *TabState) { t.Zoom = zoom })
	m.emitChanged(ChangedEvent{Operation: "tab_updated", TabID: tabID})
	return nil
}

func (m *Manager) SetMuted(ctx context.Context, tabID string, muted bool) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	if _, err := m.GetTab(tabID); err != nil {
		return err
	}
	if err := m.ensureBackendInitialized(ctx); err != nil {
		return err
	}
	if err := m.backend.SetMuted(ctx, tabID, muted); err != nil {
		return err
	}
	m.mutateTab(tabID, func(t *TabState) { t.Muted = muted })
	m.emitChanged(ChangedEvent{Operation: "tab_updated", TabID: tabID})
	return nil
}

func (m *Manager) SetAppearance(ctx context.Context, tabID string, appearance Appearance) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	switch appearance {
	case AppearanceSystem, AppearanceLight, AppearanceDark:
	default:
		return NewError(model.ErrValidation, fmt.Sprintf("unsupported appearance %q", appearance))
	}
	if _, err := m.GetTab(tabID); err != nil {
		return err
	}
	if err := m.ensureBackendInitialized(ctx); err != nil {
		return err
	}
	if err := m.backend.SetAppearance(ctx, tabID, appearance); err != nil {
		return err
	}
	if cdp, endpoint := m.resolveCDP(ctx, tabID); cdp != nil && endpoint != "" {
		if err := cdp.SetAppearance(ctx, endpoint, tabID, appearance); err != nil {
			return err
		}
	}
	m.mutateTab(tabID, func(t *TabState) { t.Appearance = appearance })
	m.emitChanged(ChangedEvent{Operation: "tab_updated", TabID: tabID})
	return nil
}

func (m *Manager) SetViewport(ctx context.Context, tabID string, viewport ViewportSetting) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	if viewport.Width < 0 || viewport.Height < 0 {
		return NewError(model.ErrValidation, "viewport dimensions cannot be negative")
	}
	if _, err := m.GetTab(tabID); err != nil {
		return err
	}
	if err := m.ensureBackendInitialized(ctx); err != nil {
		return err
	}
	if err := m.backend.SetViewport(ctx, tabID, viewport); err != nil {
		return err
	}
	if cdp, endpoint := m.resolveCDP(ctx, tabID); cdp != nil && endpoint != "" {
		if err := cdp.Resize(ctx, endpoint, tabID, viewport); err != nil {
			return err
		}
	}
	epoch := m.control.BumpEpoch(tabID, "viewport")
	m.mutateTab(tabID, func(t *TabState) {
		t.Viewport = viewport
		t.Epoch = epoch
	})
	m.emitChanged(ChangedEvent{Operation: "tab_updated", TabID: tabID, Epoch: epoch})
	return nil
}

func (m *Manager) SetBounds(ctx context.Context, tabID string, bounds ViewportRect) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	if _, err := m.GetTab(tabID); err != nil {
		return err
	}
	if err := m.ensureBackendInitialized(ctx); err != nil {
		return err
	}
	if err := m.backend.SetBounds(ctx, tabID, bounds); err != nil {
		return err
	}
	m.mu.Lock()
	b := bounds
	m.lastBounds = &b
	if tab, ok := m.tabs[tabID]; ok {
		tb := bounds
		tab.Bounds = &tb
		tab.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	}
	m.mu.Unlock()
	return nil
}

func (m *Manager) SetVisible(ctx context.Context, tabID string, visible bool) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	if _, err := m.GetTab(tabID); err != nil {
		return err
	}
	if err := m.ensureBackendInitialized(ctx); err != nil {
		return err
	}
	if err := m.backend.SetVisible(ctx, tabID, visible); err != nil {
		return err
	}
	m.mutateTab(tabID, func(t *TabState) { t.Visible = visible })
	return nil
}

func (m *Manager) FindInPage(ctx context.Context, tabID, query string, forward, matchCase bool) (FindResult, error) {
	if err := m.requirePluginEnabled(); err != nil {
		return FindResult{}, err
	}
	if _, err := m.GetTab(tabID); err != nil {
		return FindResult{}, err
	}
	if err := m.ensureBackendInitialized(ctx); err != nil {
		return FindResult{}, err
	}
	return m.backend.FindInPage(ctx, tabID, query, forward, matchCase)
}

// Human vs. agent session control methods.

func (m *Manager) TakeControl(tabID string) (TabState, error) {
	if _, err := m.GetTab(tabID); err != nil {
		return TabState{}, err
	}
	ctrl, err := m.control.TakeControl(tabID)
	if err != nil {
		return TabState{}, err
	}
	updated := m.mutateTab(tabID, func(t *TabState) {
		t.Controller = ctrl.Controller
		t.AgentID = ctrl.AgentID
		t.Epoch = ctrl.Epoch
	})
	m.emitChanged(ChangedEvent{
		Operation:  "control_changed",
		TabID:      tabID,
		Epoch:      ctrl.Epoch,
		Controller: ctrl.Controller,
	})
	return updated, nil
}

func (m *Manager) HandBack(tabID string) (TabState, error) {
	if _, err := m.GetTab(tabID); err != nil {
		return TabState{}, err
	}
	ctrl, err := m.control.HandBack(tabID)
	if err != nil {
		return TabState{}, err
	}
	updated := m.mutateTab(tabID, func(t *TabState) {
		t.Controller = ctrl.Controller
		t.AgentID = ctrl.AgentID
		t.Epoch = ctrl.Epoch
	})
	m.emitChanged(ChangedEvent{
		Operation:  "control_changed",
		TabID:      tabID,
		Epoch:      ctrl.Epoch,
		Controller: ctrl.Controller,
	})
	return updated, nil
}

func (m *Manager) ClaimAgent(tabID, agentID string) (TabState, error) {
	if err := m.requirePluginEnabled(); err != nil {
		return TabState{}, err
	}
	if _, err := m.GetTab(tabID); err != nil {
		return TabState{}, err
	}
	ctrl, err := m.control.ClaimAgent(tabID, agentID)
	if err != nil {
		return TabState{}, err
	}
	updated := m.mutateTab(tabID, func(t *TabState) {
		t.Controller = ctrl.Controller
		t.AgentID = ctrl.AgentID
		t.Epoch = ctrl.Epoch
	})
	m.emitChanged(ChangedEvent{
		Operation:  "control_changed",
		TabID:      tabID,
		Epoch:      ctrl.Epoch,
		Controller: ctrl.Controller,
	})
	return updated, nil
}

// EnsureAgentWrite enforces turn-taking for tabID and emits control_changed
// whenever an unclaimed tab transitions to ControllerAgent.
func (m *Manager) EnsureAgentWrite(tabID, agentID string) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	if _, err := m.GetTab(tabID); err != nil {
		return err
	}
	return m.ensureAgentWrite(tabID, agentID)
}

func (m *Manager) ensureAgentWrite(tabID, agentID string) error {
	ctrl, newlyClaimed, err := m.control.EnsureAgentWriteClaim(tabID, agentID)
	if err != nil {
		return err
	}
	if newlyClaimed {
		m.mutateTab(tabID, func(t *TabState) {
			t.Controller = ctrl.Controller
			t.AgentID = ctrl.AgentID
			t.Epoch = ctrl.Epoch
		})
		m.emitChanged(ChangedEvent{
			Operation:  "control_changed",
			TabID:      tabID,
			Epoch:      ctrl.Epoch,
			Controller: ctrl.Controller,
		})
	}
	return nil
}

// Agent automation operations (enforce plugin enabled, AI access, session
// control, URL policy, and optional CDPProvider delegation).

func (m *Manager) AgentNavigate(ctx context.Context, tabID, agentID, rawURL string) (TabState, error) {
	if err := m.requirePluginEnabled(); err != nil {
		return TabState{}, err
	}
	if _, err := m.GetTab(tabID); err != nil {
		return TabState{}, err
	}
	if err := m.ensureAgentWrite(tabID, agentID); err != nil {
		return TabState{}, err
	}
	return m.Navigate(ctx, tabID, rawURL)
}

func (m *Manager) AgentSnapshot(ctx context.Context, tabID string, opts SnapshotOptions) (SnapshotResult, error) {
	if err := m.requirePluginEnabled(); err != nil {
		return SnapshotResult{}, err
	}
	if err := m.control.EnsureAgentRead(); err != nil {
		return SnapshotResult{}, err
	}
	if _, err := m.GetTab(tabID); err != nil {
		return SnapshotResult{}, err
	}
	if err := m.ensureBackendInitialized(ctx); err != nil {
		return SnapshotResult{}, err
	}

	var (
		res SnapshotResult
		err error
	)
	if cdp, endpoint := m.resolveCDP(ctx, tabID); cdp != nil && endpoint != "" {
		res, err = cdp.Snapshot(ctx, endpoint, tabID, opts)
	} else {
		res, err = m.backend.Snapshot(ctx, tabID, opts)
	}
	if err != nil {
		return SnapshotResult{}, err
	}
	res.TabID = tabID
	res.Epoch = m.control.Epoch(tabID)
	if res.CapturedAt == "" {
		res.CapturedAt = time.Now().UTC().Format(time.RFC3339)
	}
	return res, nil
}

func (m *Manager) AgentAct(ctx context.Context, tabID, agentID string, req ActionRequest) (ActionResult, error) {
	if err := m.requirePluginEnabled(); err != nil {
		return ActionResult{}, err
	}
	if strings.EqualFold(strings.TrimSpace(req.Action), "upload") {
		return ActionResult{}, NewError(model.ErrUnauthorized, "file uploads must be performed directly by the user in the browser")
	}
	if _, err := m.GetTab(tabID); err != nil {
		return ActionResult{}, err
	}
	if err := m.ensureAgentWrite(tabID, agentID); err != nil {
		return ActionResult{}, err
	}
	if req.Epoch != 0 && req.Epoch != m.control.Epoch(tabID) {
		return ActionResult{}, NewError(model.ErrConflict, "snapshot ref epoch is stale; capture a new snapshot")
	}
	if err := m.ensureBackendInitialized(ctx); err != nil {
		return ActionResult{}, err
	}

	var (
		res ActionResult
		err error
	)
	if cdp, endpoint := m.resolveCDP(ctx, tabID); cdp != nil && endpoint != "" {
		res, err = cdp.Act(ctx, endpoint, tabID, req)
	} else {
		res, err = m.backend.Act(ctx, tabID, req)
	}
	if err != nil {
		return ActionResult{}, err
	}
	res.Epoch = m.control.Epoch(tabID)
	return res, nil
}

func (m *Manager) AgentWaitFor(ctx context.Context, tabID string, req WaitRequest) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	if err := m.control.EnsureAgentRead(); err != nil {
		return err
	}
	if _, err := m.GetTab(tabID); err != nil {
		return err
	}
	if err := m.ensureBackendInitialized(ctx); err != nil {
		return err
	}
	if cdp, endpoint := m.resolveCDP(ctx, tabID); cdp != nil && endpoint != "" {
		return cdp.WaitFor(ctx, endpoint, tabID, req)
	}
	return m.backend.WaitFor(ctx, tabID, req)
}

func (m *Manager) AgentEvaluate(ctx context.Context, tabID, agentID string, req EvalRequest) (EvalResult, error) {
	if err := m.requirePluginEnabled(); err != nil {
		return EvalResult{}, err
	}
	if _, err := m.GetTab(tabID); err != nil {
		return EvalResult{}, err
	}
	if err := m.ensureAgentWrite(tabID, agentID); err != nil {
		return EvalResult{}, err
	}
	if err := m.ensureBackendInitialized(ctx); err != nil {
		return EvalResult{}, err
	}
	if cdp, endpoint := m.resolveCDP(ctx, tabID); cdp != nil && endpoint != "" {
		return cdp.Evaluate(ctx, endpoint, tabID, req)
	}
	return m.backend.Evaluate(ctx, tabID, req)
}

func (m *Manager) HandleDialog(ctx context.Context, tabID string, accept bool, promptText string) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	if _, err := m.GetTab(tabID); err != nil {
		return err
	}
	if err := m.ensureBackendInitialized(ctx); err != nil {
		return err
	}
	var err error
	if cdp, endpoint := m.resolveCDP(ctx, tabID); cdp != nil && endpoint != "" {
		err = cdp.HandleDialog(ctx, endpoint, tabID, accept, promptText)
	} else {
		err = m.backend.HandleDialog(ctx, tabID, accept, promptText)
	}
	if err != nil {
		return err
	}
	m.mutateTab(tabID, func(t *TabState) { t.Dialog = nil })
	m.emitChanged(ChangedEvent{Operation: "tab_updated", TabID: tabID})
	return nil
}

func (m *Manager) AgentHandleDialog(ctx context.Context, tabID, agentID string, accept bool, promptText string) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	if _, err := m.GetTab(tabID); err != nil {
		return err
	}
	if err := m.ensureAgentWrite(tabID, agentID); err != nil {
		return err
	}
	return m.HandleDialog(ctx, tabID, accept, promptText)
}

// Close cancels any active download, closes all open tabs, shuts down the
// backend and CDP provider, and marks the Manager closed.
func (m *Manager) Close() error {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil
	}
	m.closed = true
	cdp := m.cdp
	m.mu.Unlock()

	m.installer.Cancel()
	m.installer.Wait()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var firstErr error
	if err := m.teardownRuntime(ctx); err != nil {
		firstErr = err
	}
	if cdp != nil {
		if err := cdp.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (m *Manager) teardownRuntime(ctx context.Context) error {
	m.initMu.Lock()
	defer m.initMu.Unlock()

	m.mu.Lock()
	tabIDs := slices.Clone(m.tabOrder)
	m.tabs = make(map[string]*TabState)
	m.tabOrder = nil
	m.activeTabID = ""
	wasReady := m.backendReady
	m.backendReady = false
	cdp := m.cdp
	m.mu.Unlock()

	var firstErr error
	for _, id := range tabIDs {
		m.control.RemoveTab(id)
		if cdp != nil {
			_ = cdp.CloseTab(id)
		}
		if wasReady && m.backend != nil {
			if err := m.backend.CloseTab(ctx, id); err != nil && firstErr == nil {
				firstErr = err
			}
		}
	}
	if wasReady && m.backend != nil {
		if err := m.backend.Shutdown(ctx); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (m *Manager) ensureBackendInitialized(ctx context.Context) error {
	if m.isBackendReady() {
		return nil
	}

	m.initMu.Lock()
	defer m.initMu.Unlock()

	if m.isBackendReady() {
		return nil
	}
	if m.backend == nil {
		return NewError(ErrEngineNotInstalled, "no browser engine backend is configured")
	}

	parentHandle := m.parentWindowHandle
	if parentHandle == 0 && m.parentWindowHandleProvider != nil {
		parentHandle = m.parentWindowHandleProvider()
	}
	manifest := m.installer.Manifest()
	installDir := m.installer.InstallDir()
	cfg := BackendConfig{
		RuntimeDir:                 installDir,
		FrameworkPath:              manifest.ExpectedBinaryPath(installDir),
		HelperPath:                 manifest.ExpectedHelperPath(installDir),
		ChromiumVersion:            manifest.ChromiumVersion,
		ProfilesRoot:               m.profiles.RootDir(),
		URLPolicy:                  m.policy,
		ParentWindowHandle:         parentHandle,
		ParentWindowHandleProvider: m.parentWindowHandleProvider,
		OnTabEvent:                 m.handleTabEvent,
		OnPopupRequested:           m.handlePopupRequested,
	}
	if err := m.backend.Init(ctx, cfg); err != nil {
		return err
	}

	m.mu.Lock()
	m.backendReady = true
	m.mu.Unlock()
	return nil
}

func (m *Manager) handlePopupRequested(req PopupRequest) {
	if strings.TrimSpace(req.URL) == "" {
		return
	}
	var bounds *ViewportRect
	if req.ParentTabID != "" {
		if parent, err := m.GetTab(req.ParentTabID); err == nil && parent.Bounds != nil {
			b := *parent.Bounds
			bounds = &b
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, _ = m.OpenTab(ctx, OpenTabOptions{
		ProfileID:  req.ProfileID,
		URL:        req.URL,
		Background: req.Background,
		Bounds:     bounds,
	})
}

func (m *Manager) handleTabEvent(ev TabEvent) {
	if ev.TabID == "" {
		return
	}
	if ev.Kind == TabEventFind {
		if ev.Find != nil && m.onFindResult != nil {
			m.onFindResult(ev.TabID, *ev.Find)
		}
		return
	}
	if ev.Kind == TabEventClosed {
		m.mu.Lock()
		tab, ok := m.tabs[ev.TabID]
		if !ok {
			m.mu.Unlock()
			return
		}
		profileID := tab.ProfileID
		delete(m.tabs, ev.TabID)
		m.tabOrder = slices.DeleteFunc(m.tabOrder, func(id string) bool { return id == ev.TabID })
		var nextActiveID string
		var nextBounds *ViewportRect
		if m.activeTabID == ev.TabID {
			m.activeTabID = ""
			if len(m.tabOrder) > 0 {
				nextActiveID = m.tabOrder[len(m.tabOrder)-1]
				m.activeTabID = nextActiveID
				if next, exists := m.tabs[nextActiveID]; exists {
					next.Active = true
					next.Visible = true
					if m.lastBounds != nil {
						b := *m.lastBounds
						next.Bounds = &b
						nb := b
						nextBounds = &nb
					}
				}
			}
		}
		cdp := m.cdp
		backendReady := m.backendReady
		m.mu.Unlock()

		m.control.RemoveTab(ev.TabID)
		if cdp != nil {
			_ = cdp.CloseTab(ev.TabID)
		}
		if nextActiveID != "" && backendReady && m.backend != nil {
			if nextBounds != nil {
				_ = m.backend.SetBounds(context.Background(), nextActiveID, *nextBounds)
			}
			_ = m.backend.SetVisible(context.Background(), nextActiveID, true)
		}
		m.emitChanged(ChangedEvent{
			Operation: "tab_closed",
			TabID:     ev.TabID,
			ProfileID: profileID,
		})
		return
	}
	var epoch uint64
	if ev.Kind == TabEventNavigated {
		epoch = m.control.BumpEpoch(ev.TabID, "navigated")
	}

	m.mu.Lock()
	tab, ok := m.tabs[ev.TabID]
	if !ok {
		m.mu.Unlock()
		return
	}
	if ev.URL != "" {
		tab.URL = ev.URL
	}
	if ev.Title != "" {
		tab.Title = ev.Title
	}
	if ev.FaviconURL != "" {
		tab.FaviconURL = ev.FaviconURL
	}
	if ev.Status != "" {
		tab.Status = ev.Status
		if ev.Status == NavStatusLoading {
			tab.LastError = ""
		}
	}
	if ev.CanGoBack != nil {
		tab.CanGoBack = *ev.CanGoBack
	}
	if ev.CanGoForward != nil {
		tab.CanGoForward = *ev.CanGoForward
	}
	if ev.Kind == TabEventDialog {
		if ev.Dialog != nil {
			d := *ev.Dialog
			tab.Dialog = &d
		} else {
			tab.Dialog = nil
		}
	}
	if ev.Error != "" {
		tab.LastError = RedactSecrets(ev.Error)
	}
	if epoch > 0 {
		tab.Epoch = epoch
	}
	tab.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	curEpoch := tab.Epoch
	m.mu.Unlock()

	m.emitChanged(ChangedEvent{
		Operation: "tab_updated",
		TabID:     ev.TabID,
		Epoch:     curEpoch,
	})
}

func (m *Manager) handleRefInvalidation(tabID string, epoch uint64, _ string) {
	m.mu.RLock()
	cdp := m.cdp
	m.mu.RUnlock()
	if cdp != nil {
		cdp.InvalidateRefs(tabID, epoch)
	}
}

func (m *Manager) resolveCDP(ctx context.Context, tabID string) (CDPProvider, string) {
	m.mu.RLock()
	cdp := m.cdp
	m.mu.RUnlock()
	if cdp == nil || m.backend == nil {
		return nil, ""
	}
	endpoint, err := m.backend.DevToolsEndpoint(ctx, tabID)
	if err != nil || strings.TrimSpace(endpoint) == "" {
		return nil, ""
	}
	return cdp, endpoint
}

func (m *Manager) requirePluginEnabled() error {
	m.mu.RLock()
	enabled := m.pluginEnabled
	closed := m.closed
	m.mu.RUnlock()
	if closed {
		return NewError(model.ErrUnavailable, "browser manager is closed")
	}
	if !enabled {
		return NewError(ErrPluginDisabled, "the Browser plugin is disabled")
	}
	return nil
}

func (m *Manager) isBackendReady() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.backendReady
}

func (m *Manager) currentLastBounds() *ViewportRect {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.lastBounds == nil {
		return nil
	}
	b := *m.lastBounds
	return &b
}

func (m *Manager) mutateTab(tabID string, fn func(*TabState)) TabState {
	m.mu.Lock()
	defer m.mu.Unlock()
	tab, ok := m.tabs[tabID]
	if !ok {
		return TabState{}
	}
	fn(tab)
	tab.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	return m.copyTabLocked(tab)
}

func (m *Manager) copyTabLocked(tab *TabState) TabState {
	cp := *tab
	if tab.Bounds != nil {
		b := *tab.Bounds
		cp.Bounds = &b
	}
	if tab.Dialog != nil {
		d := *tab.Dialog
		cp.Dialog = &d
	}
	ctrl := m.control.State(tab.ID)
	if ctrl.Epoch > 0 {
		cp.Controller = ctrl.Controller
		cp.AgentID = ctrl.AgentID
		cp.Epoch = ctrl.Epoch
	}
	return cp
}

func (m *Manager) emitChanged(ev ChangedEvent) {
	if m.onChanged != nil {
		m.onChanged(ev)
	}
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

func firstNavStatus(a, b NavStatus) NavStatus {
	if a != "" {
		return a
	}
	return b
}
