package browser

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"edzet/internal/browser/adblock"
	"edzet/internal/browser/annotations"
	"edzet/internal/model"
)

const (
	filtersDirName        = "browser-filters"
	adBlockEmitDebounceMs = 150
)

// ManagerOptions configures a browser Manager.
type ManagerOptions struct {
	AppDataDir                 string
	Installer                  *Installer
	InstallerOptions           *InstallerOptions
	Profiles                   *ProfileStore
	URLPolicy                  *URLPolicy
	AdBlock                    *adblock.Engine
	Backend                    Backend
	CDP                        CDPProvider
	ParentWindowHandle         uintptr
	ParentWindowHandleProvider func() uintptr
	OnChanged                  func(ChangedEvent)
	OnEngineProgress           func(EngineProgress)
	OnFindResult               func(tabID string, result FindResult)
	OnAnnotation               func(AnnotationEvent)
}

// OpenTabOptions configures opening a new tab through Manager.
type OpenTabOptions struct {
	URL        string
	Background bool
	Bounds     *ViewportRect
	AgentID    string
}

// Manager orchestrates Edzet's Browser domain: runtime installation, persistent
// session storage, built-in ad blocking, always-on Shadow DOM annotations, URL
// confinement, human vs. agent session control, tab lifecycle, plugin
// enable/disable teardown, and optional CDP automation delegation.
type Manager struct {
	installer                  *Installer
	profiles                   *ProfileStore
	policy                     *URLPolicy
	adblock                    *adblock.Engine
	control                    *SessionControl
	backend                    Backend
	parentWindowHandle         uintptr
	parentWindowHandleProvider func() uintptr
	onChanged                  func(ChangedEvent)
	onEngineProgress           func(EngineProgress)
	onFindResult               func(tabID string, result FindResult)
	onAnnotation               func(AnnotationEvent)

	initMu sync.Mutex

	blockEmitMu     sync.Mutex
	blockEmitTimers map[string]*time.Timer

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

	adblockEngine := opts.AdBlock
	if adblockEngine == nil {
		settings := profiles.GetSettings()
		filtersBase := strings.TrimSpace(opts.AppDataDir)
		if filtersBase == "" {
			filtersBase = filepath.Dir(profiles.RootDir())
		}
		adblockEngine = adblock.NewEngine(adblock.Options{
			Enabled:    adblock.Bool(settings.AdBlockEnabled),
			FiltersDir: filepath.Join(filtersBase, filtersDirName),
			Allowlist:  settings.AdBlockAllowlist,
		})
	}

	m := &Manager{
		profiles:                   profiles,
		policy:                     policy,
		adblock:                    adblockEngine,
		backend:                    opts.Backend,
		cdp:                        opts.CDP,
		parentWindowHandle:         opts.ParentWindowHandle,
		parentWindowHandleProvider: opts.ParentWindowHandleProvider,
		onChanged:                  opts.OnChanged,
		onEngineProgress:           opts.OnEngineProgress,
		onFindResult:               opts.OnFindResult,
		onAnnotation:               opts.OnAnnotation,
		blockEmitTimers:            make(map[string]*time.Timer),
		pluginEnabled:              true,
		tabs:                       make(map[string]*TabState),
	}
	if m.cdp != nil {
		m.cdp.SetAnnotationHandler(m.handleAnnotationEvent)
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

// AdBlock returns the Manager's built-in ad-blocker engine.
func (m *Manager) AdBlock() *adblock.Engine { return m.adblock }

// Control returns the Manager's SessionControl coordinator.
func (m *Manager) Control() *SessionControl { return m.control }

// SetCDPProvider attaches or replaces the optional CDP automation provider.
func (m *Manager) SetCDPProvider(provider CDPProvider) {
	m.mu.Lock()
	m.cdp = provider
	m.mu.Unlock()
	if provider != nil {
		provider.SetAnnotationHandler(m.handleAnnotationEvent)
	}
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

// Session data, ad-blocker, & settings operations.

// ClearBrowsingData wipes cookies, cache, and site data for the single
// persistent browser session while preserving settings.json.
func (m *Manager) ClearBrowsingData(ctx context.Context) error {
	if m.backend != nil && m.isBackendReady() {
		if err := m.backend.ClearBrowsingData(ctx); err != nil {
			return err
		}
	}
	if err := m.profiles.ClearBrowsingData(); err != nil {
		return err
	}
	m.installer.InvalidateDiskUsageCache()
	m.emitChanged(ChangedEvent{Operation: "browsing_data_cleared"})
	return nil
}

func (m *Manager) GetSettings() BrowserSettings {
	return m.profiles.GetSettings()
}

func (m *Manager) UpdateSettings(next BrowserSettings) (BrowserSettings, error) {
	prev := m.profiles.GetSettings()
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
	if m.adblock != nil {
		m.adblock.SetEnabled(updated.AdBlockEnabled)
		m.adblock.SetAllowlist(updated.AdBlockAllowlist)
	}
	if prev.AdBlockEnabled != updated.AdBlockEnabled || !slices.Equal(prev.AdBlockAllowlist, updated.AdBlockAllowlist) {
		m.resyncCosmeticCSSAllTabs(context.Background())
	}
	if prev.HideAnnotationPins != updated.HideAnnotationPins {
		m.resyncPinsVisibleAllTabs(context.Background(), !updated.HideAnnotationPins)
	}
	m.emitChanged(ChangedEvent{Operation: "settings_updated"})
	return updated, nil
}

// GetAdBlockStatus returns the current built-in ad blocker state for tabID
// (or the active tab when tabID is empty).
func (m *Manager) GetAdBlockStatus(tabID string) AdBlockStatus {
	resolvedTabID := strings.TrimSpace(tabID)
	if resolvedTabID == "" {
		resolvedTabID = m.ActiveTabID()
	}
	var tabURL string
	if resolvedTabID != "" {
		if tab, err := m.GetTab(resolvedTabID); err == nil {
			tabURL = tab.URL
		}
	}
	host := adblock.NormalizeHost(tabURL)
	stats := m.adblock.Stats()
	paused := host != "" && m.adblock.IsSitePaused(host)
	return AdBlockStatus{
		Enabled:      stats.Enabled,
		Paused:       paused,
		Host:         host,
		BlockedCount: m.adblock.BlockedCount(resolvedTabID),
		Allowlist:    stats.Allowlist,
		RuleCount:    stats.RuleCount,
	}
}

// SetAdBlockEnabled toggles the built-in ad blocker globally, persists the
// setting, updates the engine, and re-syncs cosmetic CSS on open tabs.
func (m *Manager) SetAdBlockEnabled(ctx context.Context, enabled bool) (AdBlockStatus, error) {
	next := m.profiles.GetSettings()
	next.AdBlockEnabled = enabled
	if _, err := m.profiles.UpdateSettings(next); err != nil {
		return AdBlockStatus{}, err
	}
	if m.adblock != nil {
		m.adblock.SetEnabled(enabled)
	}
	m.resyncCosmeticCSSAllTabs(ctx)
	m.emitChanged(ChangedEvent{Operation: "settings_updated"})
	if activeID := m.ActiveTabID(); activeID != "" {
		m.emitChanged(ChangedEvent{Operation: "tab_updated", TabID: activeID})
	}
	return m.GetAdBlockStatus(m.ActiveTabID()), nil
}

// ToggleAdBlockSite pauses or resumes ad blocking for rawURLOrHost, persists
// the updated allowlist, re-syncs cosmetic CSS, and emits browser:changed.
func (m *Manager) ToggleAdBlockSite(ctx context.Context, rawURLOrHost string) (AdBlockStatus, error) {
	host := adblock.NormalizeHost(rawURLOrHost)
	if host == "" {
		return AdBlockStatus{}, NewError(model.ErrValidation, "a valid host or http(s) URL is required")
	}
	if m.adblock.IsSitePaused(host) {
		m.adblock.ResumeSite(host)
	} else {
		m.adblock.PauseSite(host)
	}

	next := m.profiles.GetSettings()
	next.AdBlockAllowlist = m.adblock.Allowlist()
	if _, err := m.profiles.UpdateSettings(next); err != nil {
		return AdBlockStatus{}, err
	}

	m.resyncCosmeticCSSAllTabs(ctx)
	m.emitChanged(ChangedEvent{Operation: "settings_updated"})
	activeID := m.ActiveTabID()
	for _, tab := range m.ListTabs() {
		if adblock.NormalizeHost(tab.URL) == host {
			m.emitChanged(ChangedEvent{Operation: "tab_updated", TabID: tab.ID})
		}
	}

	stats := m.adblock.Stats()
	blockedCount := 0
	if activeID != "" {
		if activeTab, err := m.GetTab(activeID); err == nil && adblock.NormalizeHost(activeTab.URL) == host {
			blockedCount = m.adblock.BlockedCount(activeID)
		}
	}
	return AdBlockStatus{
		Enabled:      stats.Enabled,
		Paused:       m.adblock.IsSitePaused(host),
		Host:         host,
		BlockedCount: blockedCount,
		Allowlist:    stats.Allowlist,
		RuleCount:    stats.RuleCount,
	}, nil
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
	sessionDir, err := m.profiles.SessionDir()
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
		ProfileDir: sessionDir,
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
		Epoch:      result.Epoch,
		Controller: result.Controller,
	})
	return result, nil
}

// CloseTab closes a tab and promotes another tab to active if necessary.
func (m *Manager) CloseTab(ctx context.Context, tabID string) error {
	m.mu.Lock()
	if _, ok := m.tabs[tabID]; !ok {
		m.mu.Unlock()
		return NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}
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

	m.cancelBlockedCountTimer(tabID)
	m.adblock.RemoveTab(tabID)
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

// Always-on Shadow DOM annotation overlay & cosmetic CSS methods.

// EnsureOverlay installs the persistent CDP annotation binding and Shadow DOM
// overlay script on tabID (idempotent).
func (m *Manager) EnsureOverlay(ctx context.Context, tabID string) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	if _, err := m.GetTab(tabID); err != nil {
		return err
	}
	if err := m.ensureBackendInitialized(ctx); err != nil {
		return err
	}
	if cdp, endpoint := m.resolveCDP(ctx, tabID); cdp != nil && endpoint != "" {
		return cdp.EnsureOverlay(ctx, endpoint, tabID)
	}
	return nil
}

// SyncAnnotations reconciles annotations, pin visibility, and active node ID
// inside tabID's Shadow DOM overlay.
func (m *Manager) SyncAnnotations(ctx context.Context, tabID string, anns []annotations.OverlayAnnotation, visible bool, activeNodeID string) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	if _, err := m.GetTab(tabID); err != nil {
		return err
	}
	if err := m.ensureBackendInitialized(ctx); err != nil {
		return err
	}
	if cdp, endpoint := m.resolveCDP(ctx, tabID); cdp != nil && endpoint != "" {
		return cdp.SyncAnnotations(ctx, endpoint, tabID, anns, visible, activeNodeID)
	}
	return nil
}

// StartPinMode activates one-shot crosshair pin mode in tabID's page overlay.
func (m *Manager) StartPinMode(ctx context.Context, tabID, repinAnnotationID string) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	if _, err := m.GetTab(tabID); err != nil {
		return err
	}
	if err := m.ensureBackendInitialized(ctx); err != nil {
		return err
	}
	if cdp, endpoint := m.resolveCDP(ctx, tabID); cdp != nil && endpoint != "" {
		return cdp.StartPinMode(ctx, endpoint, tabID, repinAnnotationID)
	}
	return nil
}

// CancelPinMode exits crosshair pin mode in tabID's page overlay.
func (m *Manager) CancelPinMode(ctx context.Context, tabID string) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	if _, err := m.GetTab(tabID); err != nil {
		return err
	}
	if err := m.ensureBackendInitialized(ctx); err != nil {
		return err
	}
	if cdp, endpoint := m.resolveCDP(ctx, tabID); cdp != nil && endpoint != "" {
		return cdp.CancelPinMode(ctx, endpoint, tabID)
	}
	return nil
}

// AddNoteAtPoint opens the inline note composer anchored to the deepest DOM
// element at viewport DIP coordinates (x, y) in tabID.
func (m *Manager) AddNoteAtPoint(ctx context.Context, tabID string, x, y float64) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	if _, err := m.GetTab(tabID); err != nil {
		return err
	}
	if err := m.ensureBackendInitialized(ctx); err != nil {
		return err
	}
	if cdp, endpoint := m.resolveCDP(ctx, tabID); cdp != nil && endpoint != "" {
		return cdp.AddNoteAtPoint(ctx, endpoint, tabID, x, y)
	}
	return nil
}

// FocusAnnotation scrolls to, pulses, and opens the popover for annotationID on tabID.
func (m *Manager) FocusAnnotation(ctx context.Context, tabID, annotationID string) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	if _, err := m.GetTab(tabID); err != nil {
		return err
	}
	if err := m.ensureBackendInitialized(ctx); err != nil {
		return err
	}
	if cdp, endpoint := m.resolveCDP(ctx, tabID); cdp != nil && endpoint != "" {
		return cdp.FocusAnnotation(ctx, endpoint, tabID, annotationID)
	}
	return nil
}

// SetPinsVisible toggles annotation pin visibility (quiet view) on tabID.
func (m *Manager) SetPinsVisible(ctx context.Context, tabID string, visible bool) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	if _, err := m.GetTab(tabID); err != nil {
		return err
	}
	if err := m.ensureBackendInitialized(ctx); err != nil {
		return err
	}
	if cdp, endpoint := m.resolveCDP(ctx, tabID); cdp != nil && endpoint != "" {
		return cdp.SetPinsVisible(ctx, endpoint, tabID, visible)
	}
	return nil
}

// SyncCosmeticCSS injects or clears the domain-scoped ad-blocker cosmetic CSS on tabID.
func (m *Manager) SyncCosmeticCSS(ctx context.Context, tabID, css string) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	if _, err := m.GetTab(tabID); err != nil {
		return err
	}
	if err := m.ensureBackendInitialized(ctx); err != nil {
		return err
	}
	if cdp, endpoint := m.resolveCDP(ctx, tabID); cdp != nil && endpoint != "" {
		return cdp.SyncCosmeticCSS(ctx, endpoint, tabID, css)
	}
	return nil
}

// CaptureViewportPreview returns a best-effort JPEG data URL snapshot of
// tabID's live viewport (or the active tab when tabID is empty). Returns ""
// without error when CDP is unavailable or the tab has no endpoint yet.
func (m *Manager) CaptureViewportPreview(ctx context.Context, tabID string) (string, error) {
	if err := m.requirePluginEnabled(); err != nil {
		return "", err
	}
	targetID := strings.TrimSpace(tabID)
	if targetID == "" {
		targetID = m.ActiveTabID()
	}
	if targetID == "" {
		return "", nil
	}
	if _, err := m.GetTab(targetID); err != nil {
		return "", nil
	}
	if err := m.ensureBackendInitialized(ctx); err != nil {
		return "", nil
	}
	cdp, endpoint := m.resolveCDP(ctx, targetID)
	if cdp == nil || endpoint == "" {
		return "", nil
	}
	return cdp.CaptureViewportPreview(ctx, endpoint, targetID)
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

	m.cancelAllBlockedCountTimers()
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

	m.cancelAllBlockedCountTimers()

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
		m.adblock.RemoveTab(id)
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
		OnAdBlockCheck:             m.handleAdBlockCheck,
		OnContextMenuAddNote:       m.handleContextMenuAddNote,
	}
	if err := m.backend.Init(ctx, cfg); err != nil {
		return err
	}

	m.mu.Lock()
	m.backendReady = true
	m.mu.Unlock()
	return nil
}

func (m *Manager) handleAdBlockCheck(tabID, reqURL, pageURL, resourceType string) bool {
	if m.adblock == nil {
		return false
	}
	if pageURL == "" && tabID != "" {
		m.mu.RLock()
		if tab, ok := m.tabs[tabID]; ok {
			pageURL = tab.URL
		}
		m.mu.RUnlock()
	}
	blocked := m.adblock.ShouldBlock(tabID, reqURL, pageURL, resourceType)
	if blocked && tabID != "" {
		m.scheduleBlockedCountEmit(tabID)
	}
	return blocked
}

func (m *Manager) handleContextMenuAddNote(tabID string, x, y int) {
	if strings.TrimSpace(tabID) == "" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = m.AddNoteAtPoint(ctx, tabID, float64(x), float64(y))
	}()
}

func (m *Manager) handleAnnotationEvent(tabID string, ev annotations.OverlayEvent) {
	if m.onAnnotation != nil {
		m.onAnnotation(AnnotationEvent{
			TabID: tabID,
			Event: ev,
		})
	}
}

func (m *Manager) scheduleBlockedCountEmit(tabID string) {
	m.mu.RLock()
	closed := m.closed
	m.mu.RUnlock()
	if closed {
		return
	}

	m.blockEmitMu.Lock()
	defer m.blockEmitMu.Unlock()
	if _, pending := m.blockEmitTimers[tabID]; pending {
		return
	}
	m.blockEmitTimers[tabID] = time.AfterFunc(adBlockEmitDebounceMs*time.Millisecond, func() {
		m.blockEmitMu.Lock()
		delete(m.blockEmitTimers, tabID)
		m.blockEmitMu.Unlock()

		m.mu.RLock()
		isClosed := m.closed
		_, exists := m.tabs[tabID]
		m.mu.RUnlock()
		if isClosed || !exists {
			return
		}
		m.emitChanged(ChangedEvent{
			Operation: "tab_updated",
			TabID:     tabID,
		})
	})
}

func (m *Manager) cancelBlockedCountTimer(tabID string) {
	m.blockEmitMu.Lock()
	if t, ok := m.blockEmitTimers[tabID]; ok {
		t.Stop()
		delete(m.blockEmitTimers, tabID)
	}
	m.blockEmitMu.Unlock()
}

func (m *Manager) cancelAllBlockedCountTimers() {
	m.blockEmitMu.Lock()
	for id, t := range m.blockEmitTimers {
		t.Stop()
		delete(m.blockEmitTimers, id)
	}
	m.blockEmitMu.Unlock()
}

func (m *Manager) syncTabOverlayAndCosmeticAsync(tabID, pageURL string) {
	if strings.TrimSpace(tabID) == "" {
		return
	}
	go func() {
		m.mu.RLock()
		closed := m.closed || !m.pluginEnabled || !m.backendReady
		m.mu.RUnlock()
		if closed {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		cdp, endpoint := m.resolveCDP(ctx, tabID)
		if cdp == nil || endpoint == "" {
			return
		}
		_ = cdp.EnsureOverlay(ctx, endpoint, tabID)
		if m.adblock != nil {
			_ = cdp.SyncCosmeticCSS(ctx, endpoint, tabID, m.adblock.CosmeticCSS(pageURL))
		}
		settings := m.profiles.GetSettings()
		if settings.HideAnnotationPins {
			_ = cdp.SetPinsVisible(ctx, endpoint, tabID, false)
		}
	}()
}

func (m *Manager) resyncCosmeticCSSAllTabs(ctx context.Context) {
	if m.adblock == nil || !m.isBackendReady() {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	for _, tab := range m.ListTabs() {
		if cdp, endpoint := m.resolveCDP(ctx, tab.ID); cdp != nil && endpoint != "" {
			_ = cdp.SyncCosmeticCSS(ctx, endpoint, tab.ID, m.adblock.CosmeticCSS(tab.URL))
		}
	}
}

func (m *Manager) resyncPinsVisibleAllTabs(ctx context.Context, visible bool) {
	if !m.isBackendReady() {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	for _, tab := range m.ListTabs() {
		if cdp, endpoint := m.resolveCDP(ctx, tab.ID); cdp != nil && endpoint != "" {
			_ = cdp.SetPinsVisible(ctx, endpoint, tab.ID, visible)
		}
	}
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
		if _, ok := m.tabs[ev.TabID]; !ok {
			m.mu.Unlock()
			return
		}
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

		m.cancelBlockedCountTimer(ev.TabID)
		m.adblock.RemoveTab(ev.TabID)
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
		})
		return
	}
	var epoch uint64
	if ev.Kind == TabEventNavigated {
		epoch = m.control.BumpEpoch(ev.TabID, "navigated")
		m.cancelBlockedCountTimer(ev.TabID)
		m.adblock.ResetTab(ev.TabID)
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
	curURL := tab.URL
	m.mu.Unlock()

	if ev.Kind == TabEventNavigated || (ev.Kind == TabEventStatus && ev.Status == NavStatusLoaded) {
		m.syncTabOverlayAndCosmeticAsync(ev.TabID, curURL)
	}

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
	host := adblock.NormalizeHost(cp.URL)
	cp.AdBlockHost = host
	if m.adblock != nil {
		cp.BlockedCount = m.adblock.BlockedCount(tab.ID)
		cp.AdBlockPaused = host != "" && m.adblock.IsSitePaused(host)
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
