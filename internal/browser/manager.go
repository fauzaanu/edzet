package browser

import (
	"context"
	"fmt"
	"net/url"
	"path/filepath"
	"runtime"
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
	filtersDirName          = "browser-filters"
	adBlockEmitDebounceMs   = 150
	defaultAICDPIdleTimeout = 6 * time.Second
)

// ManagerOptions configures a browser Manager.
type ManagerOptions struct {
	ResolveFile                func(context.Context, string, string) (string, string, error)
	AppDataDir                 string
	Profiles                   *ProfileStore
	URLPolicy                  *URLPolicy
	AdBlock                    *adblock.Engine
	Backend                    Backend
	CDP                        CDPProvider
	AICDPIdleTimeout           time.Duration
	ParentWindowHandle         uintptr
	ParentWindowHandleProvider func() uintptr
	OnChanged                  func(ChangedEvent)
	OnFindResult               func(tabID string, result FindResult)
	OnAnnotation               func(AnnotationEvent)
	OnDiagnostic               func(tabID string, ev DiagnosticEvent)
	DownloadDirProvider        func() string
	OnDownloadCompleted        func(vaultPath, filename string, sizeBytes int64)
}

// OpenTabOptions configures opening a new tab through Manager.
type OpenTabOptions struct {
	ProjectID, DocumentID string
	URL                   string
	Background            bool
	Bounds                *ViewportRect
	ParentTabID           string
	FromAgent             bool
	allowExtensionURL     bool
	// PrepareFile runs after access and URL checks, before native dispatch.
	PrepareFile func(context.Context, string) (string, string, error)
}

// Manager orchestrates Edzet's Browser domain backed by Electron's embedded
// Chromium engine: persistent session storage, built-in ad blocking, always-on
// Shadow DOM annotations, URL confinement, ref-epoch tracking, page
// diagnostics, and tab lifecycle orchestration.
type Manager struct {
	resolveFile                func(context.Context, string, string) (string, string, error)
	profiles                   *ProfileStore
	policy                     *URLPolicy
	adblock                    *adblock.Engine
	control                    *SessionControl
	parentWindowHandle         uintptr
	parentWindowHandleProvider func() uintptr
	onChanged                  func(ChangedEvent)
	onFindResult               func(tabID string, result FindResult)
	onAnnotation               func(AnnotationEvent)
	downloadDirProvider        func() string
	onDownloadCompleted        func(vaultPath, filename string, sizeBytes int64)
	pdfExtractor               func(context.Context, []byte) ([]string, error)
	aiCDPIdleTimeout           time.Duration

	agentOpenMu  sync.Mutex
	visibilityMu sync.Mutex
	initMu       sync.Mutex

	downloadMu        sync.Mutex
	reservedDownloads map[string]struct{}

	blockEmitMu     sync.Mutex
	blockEmitTimers map[string]*time.Timer

	mu             sync.RWMutex
	backend        Backend
	cdp            CDPProvider
	backendReady   bool
	onDiagnostic   func(tabID string, ev DiagnosticEvent)
	pluginEnabled  bool
	closed         bool
	tabs           map[string]*TabState
	tabMeta        map[string]*tabRuntime
	tabOrder       []string
	tabRevision    uint64
	activeTabID    string
	viewportHidden bool
	lastBounds     *ViewportRect
}

// NewManager creates a single-engine Manager and wires its ProfileStore,
// URLPolicy, AdBlock engine, Backend, optional CDPProvider, and SessionControl.
func NewManager(opts ManagerOptions) (*Manager, error) {
	if opts.Profiles == nil && strings.TrimSpace(opts.AppDataDir) == "" {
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

	aiIdleTimeout := opts.AICDPIdleTimeout
	if aiIdleTimeout <= 0 {
		aiIdleTimeout = defaultAICDPIdleTimeout
	}

	m := &Manager{
		resolveFile:                opts.ResolveFile,
		profiles:                   profiles,
		policy:                     policy,
		adblock:                    adblockEngine,
		parentWindowHandle:         opts.ParentWindowHandle,
		parentWindowHandleProvider: opts.ParentWindowHandleProvider,
		onChanged:                  opts.OnChanged,
		onFindResult:               opts.OnFindResult,
		onAnnotation:               opts.OnAnnotation,
		onDiagnostic:               opts.OnDiagnostic,
		downloadDirProvider:        opts.DownloadDirProvider,
		onDownloadCompleted:        opts.OnDownloadCompleted,
		aiCDPIdleTimeout:           aiIdleTimeout,
		reservedDownloads:          make(map[string]struct{}),
		blockEmitTimers:            make(map[string]*time.Timer),
		backend:                    opts.Backend,
		cdp:                        opts.CDP,
		pluginEnabled:              true,
		tabs:                       make(map[string]*TabState),
		tabMeta:                    make(map[string]*tabRuntime),
	}

	if m.backend != nil {
		m.wireBackendHandlers(m.backend)
	}
	if m.cdp != nil {
		m.wireCDPHandlers(m.cdp)
	}
	if m.adblock != nil {
		m.adblock.SetOnChange(m.syncAdBlockSnapshotAsync)
	}

	m.control = NewSessionControl(
		func() bool {
			return m.profiles.GetSettings().AllowAIAccess
		},
		func(tabID string, epoch uint64, reason string) {
			m.handleRefInvalidation(tabID, epoch, reason)
		},
	)

	return m, nil
}

func (m *Manager) wireBackendHandlers(be Backend) {
	if ob, ok := be.(OverlayBackend); ok {
		ob.SetAnnotationHandler(func(tabID, instanceToken string, ev annotations.OverlayEvent) {
			m.handleAnnotationEvent(tabID, instanceToken, ev)
		})
	}
	if db, ok := be.(DiagnosticsBackend); ok {
		db.SetDiagnosticHandler(func(tabID, instanceToken string, ev DiagnosticEvent) {
			m.handleDiagnosticEvent(tabID, instanceToken, ev)
		})
	}
	if eb, ok := be.(ExtensionBackend); ok {
		eb.SetExtensionTabOpener(func(ctx context.Context, extURL string) (string, error) {
			return m.openExtensionTab(ctx, extURL)
		})
	}
}

func (m *Manager) wireCDPHandlers(cdp CDPProvider) {
	cdp.SetAnnotationHandler(func(tabID string, ev annotations.OverlayEvent) {
		m.handleAnnotationEvent(tabID, "", ev)
	})
	if cdpDiag, ok := cdp.(CDPDiagnosticsProvider); ok {
		cdpDiag.SetDiagnosticHandler(func(tabID string, ev DiagnosticEvent) {
			m.handleDiagnosticEvent(tabID, "", ev)
		})
	}
}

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
		m.wireCDPHandlers(provider)
	}
}

// SetOnDiagnostic registers a callback for sanitized per-tab page diagnostics.
func (m *Manager) SetOnDiagnostic(fn func(tabID string, ev DiagnosticEvent)) {
	m.mu.Lock()
	m.onDiagnostic = fn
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
// all open tabs and shuts down the active backend cleanly without deleting
// user profiles.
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

// Status returns the current embedded browser engine status and profile usage.
func (m *Manager) Status() EngineStatus {
	return m.EngineStatus()
}

// EngineStatus returns the embedded Electron Chromium status, profile disk
// footprint, and plugin state. When a backend is configured, the engine is
// always installed and immediately ready.
func (m *Manager) EngineStatus() EngineStatus {
	m.mu.RLock()
	hasBackend := m.backend != nil
	ready := m.backendReady
	enabled := m.pluginEnabled
	m.mu.RUnlock()

	profilesBytes, _ := dirSizeBytes(m.profiles.RootDir())
	platform := runtime.GOOS + "/" + runtime.GOARCH

	if !hasBackend {
		return EngineStatus{
			State:         EngineStateNotInstalled,
			Installed:     false,
			Ready:         false,
			SystemManaged: true,
			Platform:      platform,
			ProfilesBytes: profilesBytes,
			PluginEnabled: enabled,
		}
	}

	state := EngineStateReady
	if ready {
		state = EngineStateRunning
	}
	return EngineStatus{
		State:           state,
		Installed:       true,
		Ready:           true,
		SystemManaged:   true,
		Version:         "electron",
		ChromiumVersion: DefaultChromiumVersion,
		Platform:        platform,
		ProfilesBytes:   profilesBytes,
		PluginEnabled:   enabled,
	}
}

// DiskUsage returns disk consumption for browser user profiles.
func (m *Manager) DiskUsage() (DiskUsage, error) {
	profilesBytes, err := dirSizeBytes(m.profiles.RootDir())
	if err != nil {
		return DiskUsage{}, err
	}
	return DiskUsage{
		EngineBytes:   0,
		ProfilesBytes: profilesBytes,
		TotalBytes:    profilesBytes,
	}, nil
}

// Session data, ad-blocker, & settings operations.

// ClearBrowsingData wipes cookies, cache, and site data for the persistent
// Chromium session while preserving settings.json.
func (m *Manager) ClearBrowsingData(ctx context.Context) error {
	m.mu.RLock()
	be := m.backend
	ready := m.backendReady
	m.mu.RUnlock()

	if ready && be != nil {
		if err := be.ClearBrowsingData(ctx); err != nil {
			return err
		}
	} else {
		if err := m.profiles.ClearBrowsingData(); err != nil {
			return err
		}
	}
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
		m.syncAdBlockSnapshot(context.Background())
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
// setting, updates the engine, and re-syncs cosmetic CSS.
func (m *Manager) SetAdBlockEnabled(ctx context.Context, enabled bool) (AdBlockStatus, error) {
	next := m.profiles.GetSettings()
	next.AdBlockEnabled = enabled
	if _, err := m.profiles.UpdateSettings(next); err != nil {
		return AdBlockStatus{}, err
	}
	if m.adblock != nil {
		m.adblock.SetEnabled(enabled)
	}
	m.syncAdBlockSnapshot(ctx)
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

	m.syncAdBlockSnapshot(ctx)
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
	tabs, _, _ := m.TabSnapshot()
	return tabs
}

// TabSnapshot reads the list and selection at the same revision. Desktop
// events and async ListTabs replies can reach the workspace out of order.
func (m *Manager) TabSnapshot() ([]TabState, string, uint64) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	out := make([]TabState, 0, len(m.tabOrder))
	for _, id := range m.tabOrder {
		if tab, ok := m.tabs[id]; ok {
			out = append(out, m.copyTabLocked(tab))
		}
	}
	return out, m.activeTabID, m.tabRevision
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

// A reused tab must still belong to the caller's open project and its
// original file. Never repair stale bindings by creating another document.
func (m *Manager) resolveBinding(ctx context.Context, project, document string) (string, string, error) {
	if m.resolveFile == nil {
		return "", "", NewError(model.ErrUnavailable, "browser workspace is unavailable")
	}
	if caller := agentProjectID(ctx); caller != "" {
		if project != "" && project != caller {
			return "", "", NewError(model.ErrValidation, "browser tab belongs to another project")
		}
		project = caller
	}
	pid, id, err := m.resolveFile(ctx, project, document)
	if err != nil {
		return "", "", err
	}
	if pid == "" || id == "" || (project != "" && pid != project) || (document != "" && id != document) {
		return "", "", NewError(model.ErrValidation, "invalid browser file binding")
	}
	return pid, id, nil
}

func (m *Manager) checkTabFile(ctx context.Context, tabID string) error {
	tab, err := m.GetTab(tabID)
	if err != nil {
		return err
	}
	if tab.DocumentID == "" || tab.ProjectID == "" {
		return NewError(model.ErrValidation, "browser tab has no file")
	}
	_, _, err = m.resolveBinding(ctx, tab.ProjectID, tab.DocumentID)
	return err
}

// OpenTab opens a new browser tab. When opts.FromAgent is true, global AI
// browser access is enforced automatically.
func (m *Manager) OpenTab(ctx context.Context, opts OpenTabOptions) (TabState, error) {
	// Keep concurrent research opens in order through native creation,
	// visibility and delivery of each selection. Page loading remains async.
	if opts.FromAgent {
		ctx = WithAgentProject(ctx, agentProjectID(ctx))
		m.agentOpenMu.Lock()
		defer m.agentOpenMu.Unlock()
		if err := ctx.Err(); err != nil {
			return TabState{}, err
		}
	}
	if err := m.requirePluginEnabled(); err != nil {
		return TabState{}, err
	}
	if opts.FromAgent {
		if err := m.control.EnsureAIAccess(); err != nil {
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
	} else if opts.allowExtensionURL {
		targetURL, err = ValidateExtensionPageURL(targetURL)
		if err != nil {
			return TabState{}, err
		}
	} else {
		targetURL, err = m.policy.ValidateNavigationURL(targetURL)
		if err != nil {
			return TabState{}, err
		}
	}

	if opts.ParentTabID != "" {
		parent, pErr := m.GetTab(opts.ParentTabID)
		if pErr != nil {
			return TabState{}, pErr
		}
		opts.ProjectID, opts.DocumentID = parent.ProjectID, parent.DocumentID
	}
	if opts.PrepareFile != nil {
		opts.ProjectID, opts.DocumentID, err = opts.PrepareFile(ctx, agentProjectID(ctx))
		if err != nil {
			return TabState{}, err
		}
	}
	project, document, err := m.resolveBinding(ctx, opts.ProjectID, opts.DocumentID)
	if err != nil {
		return TabState{}, err
	}

	be, err := m.ensureBackendInitialized(ctx)
	if err != nil {
		return TabState{}, err
	}

	tabID := "tab-" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	instanceToken := uuid.NewString()

	effectiveBounds := opts.Bounds
	if effectiveBounds == nil {
		effectiveBounds = m.currentLastBounds()
	}

	meta := newTabRuntime(instanceToken)
	m.mu.Lock()
	m.tabMeta[tabID] = meta
	m.mu.Unlock()

	// Register the tab before showing it so a dialog opening during native
	// creation can suppress it even before the backend returns.
	req := OpenTabRequest{
		CheckFile: func() error {
			_, _, bindErr := m.resolveBinding(context.Background(), project, document)
			return bindErr
		},
		TabID:         tabID,
		InstanceToken: instanceToken,
		ProfileDir:    sessionDir,
		URL:           targetURL,
		Zoom:          settings.DefaultZoom,
		Appearance:        settings.DefaultAppearance,
		Viewport:          settings.DefaultViewport,
		Bounds:            effectiveBounds,
		Visible:           false,
		AllowExtensionURL: opts.allowExtensionURL,
	}

	backendState, err := be.OpenTab(ctx, req)
	if err != nil {
		m.mu.Lock()
		delete(m.tabMeta, tabID)
		m.mu.Unlock()
		return TabState{}, err
	}

	now := time.Now().UTC().Format(time.RFC3339)
	epoch := m.control.RegisterTab(tabID)

	parentTabID := strings.TrimSpace(opts.ParentTabID)
	if parentTabID == "" {
		if active, err := m.GetTab(m.ActiveTabID()); err == nil && active.DocumentID == document && active.ProjectID == project {
			parentTabID = active.ID
		}
	}

	tab := &TabState{
		ProjectID:    project,
		DocumentID:   document,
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
		Visible:      false,
		ParentTabID:  parentTabID,
		Epoch:        epoch,
		Engine:       EngineChromium,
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
		delete(m.tabMeta, tabID)
		m.mu.Unlock()
		m.control.RemoveTab(tabID)
		_ = be.CloseTab(ctx, tabID)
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
		tab.Visible = !m.viewportHidden
	}
	if opts.Bounds != nil {
		b := *opts.Bounds
		m.lastBounds = &b
	}
	m.tabRevision++
	m.tabs[tabID] = tab
	m.tabOrder = append(m.tabOrder, tabID)
	result := m.copyTabLocked(tab)
	m.mu.Unlock()

	if prevActiveID != "" {
		_ = m.syncTabVisibility(ctx, prevActiveID)
	}
	if result.Visible {
		if err := m.syncTabVisibility(ctx, tabID); err != nil {
			_ = m.CloseTab(ctx, tabID)
			return TabState{}, err
		}
	}

	var projectID string
	if opts.FromAgent && !opts.Background {
		projectID = project
	}
	m.emitChanged(ChangedEvent{
		AgentProjectID:  projectID,
		AgentBackground: opts.FromAgent && opts.Background,
		Operation:       "tab_opened",
		TabID:           tabID,
		Epoch:           result.Epoch,
		Engine:          EngineChromium,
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
	be := m.backend
	cdp := m.cdp
	ready := m.backendReady

	m.tabRevision++
	delete(m.tabs, tabID)
	if meta := m.tabMeta[tabID]; meta != nil {
		meta.stopAIIdleTimer()
	}
	delete(m.tabMeta, tabID)
	m.tabOrder = slices.DeleteFunc(m.tabOrder, func(id string) bool { return id == tabID })

	var (
		nextActiveID string
		nextBounds   *ViewportRect
	)
	if m.activeTabID == tabID {
		m.activeTabID = ""
		if len(m.tabOrder) > 0 {
			nextActiveID = m.tabOrder[len(m.tabOrder)-1]
			m.activeTabID = nextActiveID
			if next, exists := m.tabs[nextActiveID]; exists {
				next.Active = true
				next.Visible = !m.viewportHidden
				if m.lastBounds != nil {
					b := *m.lastBounds
					next.Bounds = &b
					nb := b
					nextBounds = &nb
				}
			}
		}
	}
	m.mu.Unlock()

	m.cancelBlockedCountTimer(tabID)
	m.adblock.RemoveTab(tabID)
	m.control.RemoveTab(tabID)
	if cdp != nil {
		_ = cdp.CloseTab(tabID)
	}
	if ready && be != nil {
		if err := be.CloseTab(ctx, tabID); err != nil {
			return err
		}
	}
	if nextActiveID != "" && ready && be != nil {
		if nextBounds != nil {
			_ = be.SetBounds(ctx, nextActiveID, *nextBounds)
		}
		_ = m.syncTabVisibility(ctx, nextActiveID)
	}

	m.emitChanged(ChangedEvent{
		Operation: "tab_closed",
		TabID:     tabID,
		Engine:    EngineChromium,
	})
	return nil
}

// SetActiveTab selects tabID while respecting the workspace viewport visibility.
func (m *Manager) SetActiveTab(ctx context.Context, tabID string) (TabState, error) {
	if err := m.requirePluginEnabled(); err != nil {
		return TabState{}, err
	}
	if err := m.checkTabFile(ctx, tabID); err != nil {
		return TabState{}, err
	}

	m.mu.Lock()
	tab, ok := m.tabs[tabID]
	if !ok {
		m.mu.Unlock()
		return TabState{}, NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}
	m.tabRevision++
	prevID := m.activeTabID
	if prevID != "" && prevID != tabID {
		if prev, exists := m.tabs[prevID]; exists {
			prev.Active = false
			prev.Visible = false
		}
	}
	m.activeTabID = tabID
	tab.Active = true
	tab.Visible = !m.viewportHidden
	var boundsToApply *ViewportRect
	if m.lastBounds != nil {
		b := *m.lastBounds
		tab.Bounds = &b
		bc := b
		boundsToApply = &bc
	}
	tab.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	result := m.copyTabLocked(tab)
	be := m.backend
	ready := m.backendReady
	m.mu.Unlock()

	if prevID != "" && prevID != tabID {
		_ = m.syncTabVisibility(ctx, prevID)
	}
	if ready && be != nil {
		if boundsToApply != nil {
			if err := be.SetBounds(ctx, tabID, *boundsToApply); err != nil {
				return TabState{}, err
			}
		}
		if err := m.syncTabVisibility(ctx, tabID); err != nil {
			return TabState{}, err
		}
	}

	m.emitChanged(ChangedEvent{
		AgentProjectID: agentProjectID(ctx),
		Operation:      "tab_activated",
		TabID:          tabID,
		Epoch:          result.Epoch,
		Engine:         EngineChromium,
	})
	return result, nil
}

// Navigate navigates tabID to a validated URL.
func (m *Manager) Navigate(ctx context.Context, tabID, rawURL string) (TabState, error) {
	if err := m.requirePluginEnabled(); err != nil {
		return TabState{}, err
	}
	if err := m.checkTabFile(ctx, tabID); err != nil {
		return TabState{}, err
	}
	validated, err := m.policy.ValidateNavigationURL(rawURL)
	if err != nil {
		return TabState{}, err
	}
	if err := m.requireTabExists(tabID); err != nil {
		return TabState{}, err
	}

	be, err := m.ensureBackendInitialized(ctx)
	if err != nil {
		return TabState{}, err
	}
	if IsSensitiveAuthURL(validated) {
		m.forceDetachTabForAuth(tabID)
	}
	if err := be.Navigate(ctx, tabID, validated); err != nil {
		return TabState{}, err
	}

	epoch := m.control.BumpEpoch(tabID, "navigate")
	m.mu.Lock()
	var updated TabState
	if tab, ok := m.tabs[tabID]; ok {
		prevURL := tab.URL
		tab.URL = validated
		if !sameURLOrigin(prevURL, validated) {
			tab.FaviconURL = ""
			if meta := m.tabMeta[tabID]; meta != nil {
				meta.diagnostics = nil
			}
		}
		tab.Status = NavStatusLoading
		tab.LastError = ""
		tab.Epoch = epoch
		tab.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
		updated = m.copyTabLocked(tab)
	}
	m.mu.Unlock()

	m.emitChanged(ChangedEvent{Operation: "tab_updated", TabID: tabID, Epoch: epoch, Engine: EngineChromium})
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
	if err := m.checkTabFile(ctx, tabID); err != nil {
		return err
	}
	if err := m.requireTabExists(tabID); err != nil {
		return err
	}
	be, err := m.ensureBackendInitialized(ctx)
	if err != nil {
		return err
	}
	if err := be.Reload(ctx, tabID, ignoreCache); err != nil {
		return err
	}
	epoch := m.control.BumpEpoch(tabID, "reload")
	m.mutateTab(tabID, func(t *TabState) {
		t.Status = NavStatusLoading
		t.Epoch = epoch
	})
	m.emitChanged(ChangedEvent{Operation: "tab_updated", TabID: tabID, Epoch: epoch, Engine: EngineChromium})
	return nil
}

func (m *Manager) Stop(ctx context.Context, tabID string) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	if err := m.requireTabExists(tabID); err != nil {
		return err
	}
	be, err := m.ensureBackendInitialized(ctx)
	if err != nil {
		return err
	}
	if err := be.Stop(ctx, tabID); err != nil {
		return err
	}
	m.mutateTab(tabID, func(t *TabState) { t.Status = NavStatusIdle })
	return nil
}

func (m *Manager) GoBack(ctx context.Context, tabID string) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	if err := m.checkTabFile(ctx, tabID); err != nil {
		return err
	}
	if err := m.requireTabExists(tabID); err != nil {
		return err
	}
	be, err := m.ensureBackendInitialized(ctx)
	if err != nil {
		return err
	}
	if err := be.GoBack(ctx, tabID); err != nil {
		return err
	}
	epoch := m.control.BumpEpoch(tabID, "go_back")
	m.mutateTab(tabID, func(t *TabState) { t.Epoch = epoch })
	m.emitChanged(ChangedEvent{Operation: "tab_updated", TabID: tabID, Epoch: epoch, Engine: EngineChromium})
	return nil
}

func (m *Manager) GoForward(ctx context.Context, tabID string) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	if err := m.checkTabFile(ctx, tabID); err != nil {
		return err
	}
	if err := m.requireTabExists(tabID); err != nil {
		return err
	}
	be, err := m.ensureBackendInitialized(ctx)
	if err != nil {
		return err
	}
	if err := be.GoForward(ctx, tabID); err != nil {
		return err
	}
	epoch := m.control.BumpEpoch(tabID, "go_forward")
	m.mutateTab(tabID, func(t *TabState) { t.Epoch = epoch })
	m.emitChanged(ChangedEvent{Operation: "tab_updated", TabID: tabID, Epoch: epoch, Engine: EngineChromium})
	return nil
}

func (m *Manager) SetZoom(ctx context.Context, tabID string, zoom float64) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	if zoom < minZoomLevel || zoom > maxZoomLevel {
		return NewError(model.ErrValidation, fmt.Sprintf("zoom must be between %.2f and %.2f", minZoomLevel, maxZoomLevel))
	}
	if err := m.requireTabExists(tabID); err != nil {
		return err
	}
	be, err := m.ensureBackendInitialized(ctx)
	if err != nil {
		return err
	}
	if err := be.SetZoom(ctx, tabID, zoom); err != nil {
		return err
	}
	m.mutateTab(tabID, func(t *TabState) { t.Zoom = zoom })
	m.emitChanged(ChangedEvent{Operation: "tab_updated", TabID: tabID, Engine: EngineChromium})
	return nil
}

func (m *Manager) SetMuted(ctx context.Context, tabID string, muted bool) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	if err := m.requireTabExists(tabID); err != nil {
		return err
	}
	be, err := m.ensureBackendInitialized(ctx)
	if err != nil {
		return err
	}
	if err := be.SetMuted(ctx, tabID, muted); err != nil {
		return err
	}
	m.mutateTab(tabID, func(t *TabState) { t.Muted = muted })
	m.emitChanged(ChangedEvent{Operation: "tab_updated", TabID: tabID, Engine: EngineChromium})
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
	if err := m.requireTabExists(tabID); err != nil {
		return err
	}
	be, err := m.ensureBackendInitialized(ctx)
	if err != nil {
		return err
	}
	if err := be.SetAppearance(ctx, tabID, appearance); err != nil {
		return err
	}
	if (AgentBinding(ctx) || m.isTabCDPAttached(tabID)) && !m.isTabOnSensitiveAuth(tabID) {
		if AgentBinding(ctx) {
			release := m.beginAICDP(tabID)
			defer release()
		}
		if cdp, endpoint, _ := m.resolveTabCDP(ctx, tabID); cdp != nil && endpoint != "" {
			if err := cdp.SetAppearance(ctx, endpoint, tabID, appearance); err != nil {
				return err
			}
		}
	}
	m.mutateTab(tabID, func(t *TabState) { t.Appearance = appearance })
	m.emitChanged(ChangedEvent{Operation: "tab_updated", TabID: tabID, Engine: EngineChromium})
	return nil
}

func (m *Manager) SetViewport(ctx context.Context, tabID string, viewport ViewportSetting) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	if viewport.Width < 0 || viewport.Height < 0 {
		return NewError(model.ErrValidation, "viewport dimensions cannot be negative")
	}
	if err := m.requireTabExists(tabID); err != nil {
		return err
	}
	be, err := m.ensureBackendInitialized(ctx)
	if err != nil {
		return err
	}
	if err := be.SetViewport(ctx, tabID, viewport); err != nil {
		return err
	}
	if (AgentBinding(ctx) || m.isTabCDPAttached(tabID)) && !m.isTabOnSensitiveAuth(tabID) {
		if AgentBinding(ctx) {
			release := m.beginAICDP(tabID)
			defer release()
		}
		if cdp, endpoint, _ := m.resolveTabCDP(ctx, tabID); cdp != nil && endpoint != "" {
			if err := cdp.Resize(ctx, endpoint, tabID, viewport); err != nil {
				return err
			}
		}
	}
	epoch := m.control.BumpEpoch(tabID, "viewport")
	m.mutateTab(tabID, func(t *TabState) {
		t.Viewport = viewport
		t.Epoch = epoch
	})
	m.emitChanged(ChangedEvent{Operation: "tab_updated", TabID: tabID, Epoch: epoch, Engine: EngineChromium})
	return nil
}

func (m *Manager) SetBounds(ctx context.Context, tabID string, bounds ViewportRect) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	if err := m.requireTabExists(tabID); err != nil {
		return err
	}
	be, err := m.ensureBackendInitialized(ctx)
	if err != nil {
		return err
	}
	if err := be.SetBounds(ctx, tabID, bounds); err != nil {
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

// SetViewportVisible applies to the whole workspace, even before the first
// tab opens. Changing the active tab must never dismiss a native-view hide.
func (m *Manager) SetViewportVisible(ctx context.Context, visible bool) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	m.mu.Lock()
	m.viewportHidden = !visible
	id := m.activeTabID
	if tab := m.tabs[id]; tab != nil {
		tab.Visible = visible
	}
	m.mu.Unlock()
	if id == "" {
		return nil
	}
	return m.syncTabVisibility(ctx, id)
}

// Serialize native writes and re-read the latest intent after taking the lock.
// Opening, activating and closing tabs can race a dialog on the UI thread.
func (m *Manager) syncTabVisibility(ctx context.Context, id string) error {
	m.visibilityMu.Lock()
	defer m.visibilityMu.Unlock()
	m.mu.RLock()
	tab := m.tabs[id]
	visible := tab != nil && tab.Visible
	be := m.backend
	ready := m.backendReady
	m.mu.RUnlock()
	if tab == nil || be == nil || !ready {
		return nil
	}
	if visible {
		if err := m.checkTabFile(ctx, id); err != nil {
			_ = be.SetVisible(ctx, id, false)
			return err
		}
	}
	return be.SetVisible(ctx, id, visible)
}

func (m *Manager) FindInPage(ctx context.Context, tabID, query string, forward, matchCase bool) (FindResult, error) {
	if err := m.requirePluginEnabled(); err != nil {
		return FindResult{}, err
	}
	if err := m.requireTabExists(tabID); err != nil {
		return FindResult{}, err
	}
	be, err := m.ensureBackendInitialized(ctx)
	if err != nil {
		return FindResult{}, err
	}
	return be.FindInPage(ctx, tabID, query, forward, matchCase)
}

// Agent automation operations (enforce plugin enabled, global AI access,
// URL policy, ref-epoch checks, and optional CDPProvider delegation).

// EnsureAIAccess verifies that the Browser plugin is enabled and global AI
// browser access is allowed in settings.
func (m *Manager) EnsureAIAccess() error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	return m.control.EnsureAIAccess()
}

type agentProjectKey struct{}

// WithAgentProject scopes foreground page requests to the originating chat's project.
func WithAgentProject(ctx context.Context, projectID string) context.Context {
	return context.WithValue(ctx, agentProjectKey{}, projectID)
}

// AgentBinding also covers external MCP clients with no project grant.
func AgentBinding(ctx context.Context) bool {
	_, ok := ctx.Value(agentProjectKey{}).(string)
	return ok
}

func agentProjectID(ctx context.Context) string {
	id, _ := ctx.Value(agentProjectKey{}).(string)
	return id
}

// SelectAgentTab follows a page operation when it starts. Reuse normal tab
// activation so a hidden viewport stays hidden and an operation completing
// later cannot take the view back from the user or another tool.
func (m *Manager) SelectAgentTab(ctx context.Context, tabID string) error {
	if err := m.EnsureAIAccess(); err != nil {
		return err
	}
	if agentProjectID(ctx) == "" {
		tab, err := m.GetTab(tabID)
		if err != nil {
			return err
		}
		ctx = WithAgentProject(ctx, tab.ProjectID)
	}
	if tabID != "" && m.ActiveTabID() == tabID {
		if err := m.checkTabFile(ctx, tabID); err != nil {
			return err
		}
		// The native tab can still be selected while the user is editing a document.
		if id := agentProjectID(ctx); id != "" {
			m.emitChanged(ChangedEvent{Operation: "agent_page", TabID: tabID, AgentProjectID: id})
		}
		return nil
	}
	_, err := m.SetActiveTab(ctx, tabID)
	return err
}

func (m *Manager) AgentNavigate(ctx context.Context, tabID, rawURL string) (TabState, error) {
	if err := m.SelectAgentTab(ctx, tabID); err != nil {
		return TabState{}, err
	}
	return m.Navigate(ctx, tabID, rawURL)
}

func (m *Manager) AgentSnapshot(ctx context.Context, tabID string, opts SnapshotOptions) (SnapshotResult, error) {
	if err := m.SelectAgentTab(ctx, tabID); err != nil {
		return SnapshotResult{}, err
	}
	if err := m.requireTabExists(tabID); err != nil {
		return SnapshotResult{}, err
	}
	be, err := m.ensureBackendInitialized(ctx)
	if err != nil {
		return SnapshotResult{}, err
	}

	release := m.beginAICDP(tabID)
	defer release()

	var res SnapshotResult
	if cdp, endpoint, _ := m.resolveTabCDP(ctx, tabID); cdp != nil && endpoint != "" {
		res, err = cdp.Snapshot(ctx, endpoint, tabID, opts)
	} else {
		res, err = be.Snapshot(ctx, tabID, opts)
	}
	if err != nil {
		return SnapshotResult{}, err
	}
	res.TabID = tabID
	res.Epoch = m.control.CurrentEpoch(tabID)
	if res.CapturedAt == "" {
		res.CapturedAt = time.Now().UTC().Format(time.RFC3339)
	}
	res = m.enrichPDFSnapshot(ctx, tabID, res, opts)
	return res, nil
}

func (m *Manager) AgentAct(ctx context.Context, tabID string, req ActionRequest) (ActionResult, error) {
	if err := m.EnsureAIAccess(); err != nil {
		return ActionResult{}, err
	}
	if strings.EqualFold(strings.TrimSpace(req.Action), "upload") {
		return ActionResult{}, NewError(model.ErrUnauthorized, "file uploads must be performed directly by the user in the browser")
	}
	if req.Epoch != 0 && req.Epoch != m.control.CurrentEpoch(tabID) {
		return ActionResult{}, NewError(model.ErrConflict, "snapshot ref epoch is stale; capture a new snapshot")
	}
	if err := m.SelectAgentTab(ctx, tabID); err != nil {
		return ActionResult{}, err
	}
	if err := m.requireTabExists(tabID); err != nil {
		return ActionResult{}, err
	}
	be, err := m.ensureBackendInitialized(ctx)
	if err != nil {
		return ActionResult{}, err
	}

	release := m.beginAICDP(tabID)
	defer release()

	var res ActionResult
	if cdp, endpoint, _ := m.resolveTabCDP(ctx, tabID); cdp != nil && endpoint != "" {
		res, err = cdp.Act(ctx, endpoint, tabID, req)
	} else {
		res, err = be.Act(ctx, tabID, req)
	}
	if err != nil {
		return ActionResult{}, err
	}
	res.Epoch = m.control.CurrentEpoch(tabID)
	return res, nil
}

func (m *Manager) AgentWaitFor(ctx context.Context, tabID string, req WaitRequest) error {
	if err := m.SelectAgentTab(ctx, tabID); err != nil {
		return err
	}
	if err := m.requireTabExists(tabID); err != nil {
		return err
	}
	be, err := m.ensureBackendInitialized(ctx)
	if err != nil {
		return err
	}
	release := m.beginAICDP(tabID)
	defer release()
	if cdp, endpoint, _ := m.resolveTabCDP(ctx, tabID); cdp != nil && endpoint != "" {
		return cdp.WaitFor(ctx, endpoint, tabID, req)
	}
	return be.WaitFor(ctx, tabID, req)
}

func (m *Manager) AgentEvaluate(ctx context.Context, tabID string, req EvalRequest) (EvalResult, error) {
	if err := m.SelectAgentTab(ctx, tabID); err != nil {
		return EvalResult{}, err
	}
	if err := m.requireTabExists(tabID); err != nil {
		return EvalResult{}, err
	}
	be, err := m.ensureBackendInitialized(ctx)
	if err != nil {
		return EvalResult{}, err
	}
	release := m.beginAICDP(tabID)
	defer release()
	if cdp, endpoint, _ := m.resolveTabCDP(ctx, tabID); cdp != nil && endpoint != "" {
		return cdp.Evaluate(ctx, endpoint, tabID, req)
	}
	return be.Evaluate(ctx, tabID, req)
}

func (m *Manager) HandleDialog(ctx context.Context, tabID string, accept bool, promptText string) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	if err := m.requireTabExists(tabID); err != nil {
		return err
	}
	be, err := m.ensureBackendInitialized(ctx)
	if err != nil {
		return err
	}
	usedCDP := false
	if AgentBinding(ctx) || m.isTabCDPAttached(tabID) {
		if AgentBinding(ctx) {
			release := m.beginAICDP(tabID)
			defer release()
		}
		if cdp, endpoint, _ := m.resolveTabCDP(ctx, tabID); cdp != nil && endpoint != "" {
			usedCDP = true
			err = cdp.HandleDialog(ctx, endpoint, tabID, accept, promptText)
		}
	}
	if !usedCDP {
		err = be.HandleDialog(ctx, tabID, accept, promptText)
	}
	if err != nil {
		return err
	}
	m.mutateTab(tabID, func(t *TabState) { t.Dialog = nil })
	m.emitChanged(ChangedEvent{Operation: "tab_updated", TabID: tabID, Engine: EngineChromium})
	return nil
}

func (m *Manager) AgentHandleDialog(ctx context.Context, tabID string, accept bool, promptText string) error {
	if err := m.SelectAgentTab(ctx, tabID); err != nil {
		return err
	}
	release := m.beginAICDP(tabID)
	defer release()
	return m.HandleDialog(WithAgentProject(ctx, agentProjectID(ctx)), tabID, accept, promptText)
}

// On-demand Shadow DOM annotation overlay & cosmetic CSS methods.
// Human tabs stay completely debugger-free unless Pin/Clip mode is active or
// the current page actually has saved annotations.

// EnsureOverlay installs the persistent annotation binding and Shadow DOM
// overlay script on tabID (idempotent) via CDP or native OverlayBackend.
// Skipped on sensitive authentication origins.
func (m *Manager) EnsureOverlay(ctx context.Context, tabID string) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	if err := m.requireTabExists(tabID); err != nil {
		return err
	}
	if m.isTabOnSensitiveAuth(tabID) {
		m.forceDetachTabForAuth(tabID)
		return nil
	}
	be, err := m.ensureBackendInitialized(ctx)
	if err != nil {
		return err
	}
	m.setTabOverlayState(tabID, func(meta *tabRuntime) {
		meta.overlayAttached = true
	})
	if cdp, endpoint, _ := m.resolveTabCDP(ctx, tabID); cdp != nil && endpoint != "" {
		return cdp.EnsureOverlay(ctx, endpoint, tabID)
	}
	if ob, ok := be.(OverlayBackend); ok {
		return ob.EnsureOverlay(ctx, tabID)
	}
	return nil
}

// SyncAnnotations reconciles annotations, pin visibility, and active node ID
// inside tabID's Shadow DOM overlay. When anns is empty and neither pin mode
// nor an overlay session is active, this returns immediately without attaching
// CDP; if an overlay was previously attached and is no longer needed, CDP is
// cleanly detached.
func (m *Manager) SyncAnnotations(ctx context.Context, tabID string, anns []annotations.OverlayAnnotation, visible bool, activeNodeID string) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	if err := m.requireTabExists(tabID); err != nil {
		return err
	}
	if m.isTabOnSensitiveAuth(tabID) {
		m.forceDetachTabForAuth(tabID)
		return nil
	}
	be, err := m.ensureBackendInitialized(ctx)
	if err != nil {
		return err
	}

	if len(anns) == 0 {
		var wasAttached, pinActive bool
		m.setTabOverlayState(tabID, func(meta *tabRuntime) {
			wasAttached = meta.overlayAttached
			pinActive = meta.pinModeActive
			meta.hasAnnotations = false
		})
		if !wasAttached && !pinActive && !m.isTabCDPAttached(tabID) {
			if ob, ok := be.(OverlayBackend); ok {
				return ob.SyncAnnotations(ctx, tabID, anns, visible, activeNodeID)
			}
			return nil
		}
		var syncErr error
		if cdp, endpoint, _ := m.resolveTabCDP(ctx, tabID); cdp != nil && endpoint != "" {
			syncErr = cdp.SyncAnnotations(ctx, endpoint, tabID, anns, visible, activeNodeID)
		} else if ob, ok := be.(OverlayBackend); ok {
			syncErr = ob.SyncAnnotations(ctx, tabID, anns, visible, activeNodeID)
		}
		m.maybeDetachTabIfIdle(tabID)
		return syncErr
	}

	m.setTabOverlayState(tabID, func(meta *tabRuntime) {
		meta.hasAnnotations = true
		meta.overlayAttached = true
	})
	if cdp, endpoint, _ := m.resolveTabCDP(ctx, tabID); cdp != nil && endpoint != "" {
		return cdp.SyncAnnotations(ctx, endpoint, tabID, anns, visible, activeNodeID)
	}
	if ob, ok := be.(OverlayBackend); ok {
		return ob.SyncAnnotations(ctx, tabID, anns, visible, activeNodeID)
	}
	return nil
}

// StartPinMode activates one-shot crosshair pin (or clip-element) mode in
// tabID's page overlay, attaching CDP on demand. Refused on sensitive auth origins.
func (m *Manager) StartPinMode(ctx context.Context, tabID, repinAnnotationID string) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	if err := m.requireTabExists(tabID); err != nil {
		return err
	}
	if m.isTabOnSensitiveAuth(tabID) {
		m.forceDetachTabForAuth(tabID)
		return nil
	}
	be, err := m.ensureBackendInitialized(ctx)
	if err != nil {
		return err
	}
	m.setTabOverlayState(tabID, func(meta *tabRuntime) {
		meta.pinModeActive = true
		meta.clipModeActive = repinAnnotationID == annotations.ClipModeToken
		meta.overlayAttached = true
	})
	if cdp, endpoint, _ := m.resolveTabCDP(ctx, tabID); cdp != nil && endpoint != "" {
		return cdp.StartPinMode(ctx, endpoint, tabID, repinAnnotationID)
	}
	if ob, ok := be.(OverlayBackend); ok {
		return ob.StartPinMode(ctx, tabID, repinAnnotationID)
	}
	return nil
}

// CancelPinMode exits crosshair pin mode in tabID's page overlay and cleanly
// detaches CDP when the tab has no saved annotations and no active AI session.
func (m *Manager) CancelPinMode(ctx context.Context, tabID string) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	if err := m.requireTabExists(tabID); err != nil {
		return err
	}
	be, err := m.ensureBackendInitialized(ctx)
	if err != nil {
		return err
	}
	var wasAttached, wasPinMode bool
	m.setTabOverlayState(tabID, func(meta *tabRuntime) {
		wasAttached = meta.overlayAttached
		wasPinMode = meta.pinModeActive
		meta.pinModeActive = false
		meta.clipModeActive = false
	})
	if !wasAttached && !wasPinMode && !m.isTabCDPAttached(tabID) {
		if ob, ok := be.(OverlayBackend); ok {
			return ob.CancelPinMode(ctx, tabID)
		}
		return nil
	}
	var cancelErr error
	if cdp, endpoint, _ := m.resolveTabCDP(ctx, tabID); cdp != nil && endpoint != "" {
		cancelErr = cdp.CancelPinMode(ctx, endpoint, tabID)
	} else if ob, ok := be.(OverlayBackend); ok {
		cancelErr = ob.CancelPinMode(ctx, tabID)
	}
	m.maybeDetachTabIfIdle(tabID)
	return cancelErr
}

// AddNoteAtPoint opens the inline note composer anchored to the deepest DOM
// element at viewport DIP coordinates (x, y) in tabID.
func (m *Manager) AddNoteAtPoint(ctx context.Context, tabID string, x, y float64) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	if err := m.requireTabExists(tabID); err != nil {
		return err
	}
	if m.isTabOnSensitiveAuth(tabID) {
		m.forceDetachTabForAuth(tabID)
		return nil
	}
	be, err := m.ensureBackendInitialized(ctx)
	if err != nil {
		return err
	}
	m.setTabOverlayState(tabID, func(meta *tabRuntime) {
		meta.pinModeActive = true
		meta.clipModeActive = false
		meta.overlayAttached = true
	})
	if cdp, endpoint, _ := m.resolveTabCDP(ctx, tabID); cdp != nil && endpoint != "" {
		return cdp.AddNoteAtPoint(ctx, endpoint, tabID, x, y)
	}
	if ob, ok := be.(OverlayBackend); ok {
		return ob.AddNoteAtPoint(ctx, tabID, x, y)
	}
	return nil
}

// FocusAnnotation scrolls to, pulses, and opens the popover for annotationID on tabID.
func (m *Manager) FocusAnnotation(ctx context.Context, tabID, annotationID string) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	if err := m.requireTabExists(tabID); err != nil {
		return err
	}
	if m.isTabOnSensitiveAuth(tabID) {
		m.forceDetachTabForAuth(tabID)
		return nil
	}
	be, err := m.ensureBackendInitialized(ctx)
	if err != nil {
		return err
	}
	m.setTabOverlayState(tabID, func(meta *tabRuntime) {
		meta.hasAnnotations = true
		meta.overlayAttached = true
	})
	if cdp, endpoint, _ := m.resolveTabCDP(ctx, tabID); cdp != nil && endpoint != "" {
		return cdp.FocusAnnotation(ctx, endpoint, tabID, annotationID)
	}
	if ob, ok := be.(OverlayBackend); ok {
		return ob.FocusAnnotation(ctx, tabID, annotationID)
	}
	return nil
}

// SetPinsVisible toggles annotation pin visibility (quiet view) on tabID.
// When the overlay is not attached on a debugger-free human tab, this is a no-op.
func (m *Manager) SetPinsVisible(ctx context.Context, tabID string, visible bool) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	if err := m.requireTabExists(tabID); err != nil {
		return err
	}
	be, err := m.ensureBackendInitialized(ctx)
	if err != nil {
		return err
	}
	if !m.isTabOverlayAttached(tabID) && !m.isTabCDPAttached(tabID) {
		if ob, ok := be.(OverlayBackend); ok {
			return ob.SetPinsVisible(ctx, tabID, visible)
		}
		return nil
	}
	if cdp, endpoint, _ := m.resolveTabCDP(ctx, tabID); cdp != nil && endpoint != "" {
		return cdp.SetPinsVisible(ctx, endpoint, tabID, visible)
	}
	if ob, ok := be.(OverlayBackend); ok {
		return ob.SetPinsVisible(ctx, tabID, visible)
	}
	return nil
}

// SyncCosmeticCSS injects or clears the domain-scoped ad-blocker cosmetic CSS on tabID.
// Never attaches a CDP debugger on debugger-free human tabs.
func (m *Manager) SyncCosmeticCSS(ctx context.Context, tabID, css string) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	if err := m.requireTabExists(tabID); err != nil {
		return err
	}
	be, err := m.ensureBackendInitialized(ctx)
	if err != nil {
		return err
	}
	if m.isTabOverlayAttached(tabID) || m.isTabCDPAttached(tabID) {
		if cdp, endpoint, _ := m.resolveTabCDP(ctx, tabID); cdp != nil && endpoint != "" {
			return cdp.SyncCosmeticCSS(ctx, endpoint, tabID, css)
		}
	}
	if ob, ok := be.(OverlayBackend); ok {
		return ob.SyncCosmeticCSS(ctx, tabID, css)
	}
	return nil
}

// CaptureViewportPreview returns a best-effort JPEG data URL snapshot of
// tabID's live viewport (or the active tab when tabID is empty). Prefers native
// debugger-free ViewportPreviewBackend (e.g. Electron webContents.capturePage)
// so opening modals during human browsing never attaches wc.debugger.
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
	if err := m.requireTabExists(targetID); err != nil {
		return "", nil
	}
	be, err := m.ensureBackendInitialized(ctx)
	if err != nil {
		return "", nil
	}
	if vpb, ok := be.(ViewportPreviewBackend); ok {
		return vpb.CaptureViewportPreview(ctx, targetID)
	}
	if ob, ok := be.(OverlayBackend); ok {
		return ob.CaptureViewportPreview(ctx, targetID)
	}
	if m.isTabCDPAttached(targetID) && !m.isTabOnSensitiveAuth(targetID) {
		if cdp, endpoint, _ := m.resolveTabCDP(ctx, targetID); cdp != nil && endpoint != "" {
			return cdp.CaptureViewportPreview(ctx, endpoint, targetID)
		}
	}
	return "", nil
}

// Close closes all open tabs, shuts down the backend and CDP provider, and
// marks the Manager closed.
func (m *Manager) Close() error {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil
	}
	m.closed = true
	cdp := m.cdp
	m.mu.Unlock()

	if m.adblock != nil {
		m.adblock.SetOnChange(nil)
	}
	m.cancelAllBlockedCountTimers()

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
	m.cancelAllBlockedCountTimers()

	m.mu.Lock()
	tabIDs := slices.Clone(m.tabOrder)
	be := m.backend
	cdp := m.cdp
	wasReady := m.backendReady
	m.backendReady = false
	m.tabRevision++
	for _, meta := range m.tabMeta {
		meta.stopAIIdleTimer()
	}
	m.tabs = make(map[string]*TabState)
	m.tabMeta = make(map[string]*tabRuntime)
	m.tabOrder = nil
	m.activeTabID = ""
	m.mu.Unlock()

	var firstErr error
	for _, id := range tabIDs {
		m.adblock.RemoveTab(id)
		m.control.RemoveTab(id)
		if cdp != nil {
			_ = cdp.CloseTab(id)
		}
		if wasReady && be != nil {
			if err := be.CloseTab(ctx, id); err != nil && firstErr == nil {
				firstErr = err
			}
		}
	}
	if wasReady && be != nil {
		m.initMu.Lock()
		err := be.Shutdown(ctx)
		m.initMu.Unlock()
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (m *Manager) ensureBackendInitialized(ctx context.Context) (Backend, error) {
	m.mu.RLock()
	be := m.backend
	ready := m.backendReady
	m.mu.RUnlock()
	if be == nil {
		return nil, NewError(ErrEngineNotInstalled, "no browser engine backend is configured")
	}
	if ready {
		return be, nil
	}

	m.initMu.Lock()
	defer m.initMu.Unlock()

	m.mu.RLock()
	if m.backendReady {
		be = m.backend
		m.mu.RUnlock()
		return be, nil
	}
	be = m.backend
	m.mu.RUnlock()
	if be == nil {
		return nil, NewError(ErrEngineNotInstalled, "no browser engine backend is configured")
	}

	parentHandle := m.parentWindowHandle
	if parentHandle == 0 && m.parentWindowHandleProvider != nil {
		parentHandle = m.parentWindowHandleProvider()
	}

	cfg := BackendConfig{
		EngineID:                   EngineChromium,
		ChromiumVersion:            DefaultChromiumVersion,
		ProfilesRoot:               m.profiles.RootDir(),
		URLPolicy:                  m.policy,
		ParentWindowHandle:         parentHandle,
		ParentWindowHandleProvider: m.parentWindowHandleProvider,
		OnTabEvent: func(ev TabEvent) {
			if ev.Engine == "" {
				ev.Engine = EngineChromium
			}
			m.handleTabEvent(ev)
		},
		OnPopupRequested: func(req PopupRequest) {
			if req.Engine == "" {
				req.Engine = EngineChromium
			}
			m.handlePopupRequested(req)
		},
		OnAdBlockCheck:        m.handleAdBlockCheck,
		OnAdBlockBlockedBatch: m.handleAdBlockBlockedBatch,
		GetAdBlockSnapshot: func() adblock.CompiledSnapshot {
			if m.adblock == nil {
				return adblock.CompiledSnapshot{
					Allowlist:         []string{},
					PlainBlockDomains: []string{},
					PlainAllowDomains: []string{},
				}
			}
			return m.adblock.Snapshot()
		},
		OnContextMenuAddNote: func(tabID string, x, y int) {
			m.handleContextMenuAddNote(tabID, x, y)
		},
		OnBeforeDownload:  m.handleBeforeDownload,
		OnDownloadUpdated: m.handleDownloadUpdated,
		OnDiagnostic: func(tabID, instanceToken string, ev DiagnosticEvent) {
			m.handleDiagnosticEvent(tabID, instanceToken, ev)
		},
	}

	if err := be.Init(ctx, cfg); err != nil {
		return nil, err
	}
	m.wireBackendHandlers(be)

	m.mu.Lock()
	m.backendReady = true
	m.mu.Unlock()
	return be, nil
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

func (m *Manager) handleAdBlockBlockedBatch(counts map[string]int) {
	if m.adblock == nil || len(counts) == 0 {
		return
	}
	for tabID, count := range counts {
		if tabID == "" || count <= 0 {
			continue
		}
		m.mu.RLock()
		closed := m.closed
		_, exists := m.tabs[tabID]
		m.mu.RUnlock()
		if closed || !exists {
			continue
		}
		m.adblock.RecordBlocked(tabID, count)
		m.scheduleBlockedCountEmit(tabID)
	}
}

func (m *Manager) syncAdBlockSnapshot(ctx context.Context) {
	if m.adblock == nil {
		return
	}
	m.mu.RLock()
	be := m.backend
	ready := m.backendReady
	closed := m.closed
	m.mu.RUnlock()
	if closed || !ready || be == nil {
		return
	}
	ab, ok := be.(AdBlockSnapshotBackend)
	if !ok {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	_ = ab.SyncAdBlockSnapshot(ctx, m.adblock.Snapshot())
}

func (m *Manager) syncAdBlockSnapshotAsync() {
	m.mu.RLock()
	closed := m.closed || !m.backendReady
	be := m.backend
	m.mu.RUnlock()
	if closed || be == nil {
		return
	}
	if _, ok := be.(AdBlockSnapshotBackend); !ok {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		m.syncAdBlockSnapshot(ctx)
	}()
}

func (m *Manager) handleContextMenuAddNote(tabID string, x, y int) {
	if strings.TrimSpace(tabID) == "" {
		return
	}
	if !m.matchesActiveTabInstance(tabID, "") {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = m.AddNoteAtPoint(ctx, tabID, float64(x), float64(y))
	}()
}

func (m *Manager) handleAnnotationEvent(tabID, instanceToken string, ev annotations.OverlayEvent) {
	if !m.matchesActiveTabInstance(tabID, instanceToken) {
		return
	}
	switch ev.Type {
	case annotations.EventCreate:
		m.setTabOverlayState(tabID, func(meta *tabRuntime) {
			meta.hasAnnotations = true
			meta.pinModeActive = false
			meta.clipModeActive = false
			meta.overlayAttached = true
		})
	case annotations.EventPinModeChanged:
		m.setTabOverlayState(tabID, func(meta *tabRuntime) {
			meta.pinModeActive = ev.Active
			if ev.Active {
				meta.clipModeActive = ev.RepinID == annotations.ClipModeToken
				meta.overlayAttached = true
			} else {
				meta.clipModeActive = false
			}
		})
	case annotations.EventClipElement:
		m.setTabOverlayState(tabID, func(meta *tabRuntime) {
			meta.pinModeActive = false
			meta.clipModeActive = false
		})
	}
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

func (m *Manager) resyncCosmeticCSSAllTabs(ctx context.Context) {
	m.mu.RLock()
	ready := m.backendReady
	m.mu.RUnlock()
	if m.adblock == nil || !ready {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	for _, tab := range m.ListTabs() {
		if IsSensitiveAuthURL(tab.URL) {
			continue
		}
		css := m.adblock.CosmeticCSS(tab.URL)
		if m.isTabOverlayAttached(tab.ID) {
			if cdp, endpoint, _ := m.resolveTabCDP(ctx, tab.ID); cdp != nil && endpoint != "" {
				_ = cdp.SyncCosmeticCSS(ctx, endpoint, tab.ID, css)
				continue
			}
		}
		m.mu.RLock()
		be := m.backend
		m.mu.RUnlock()
		if ob, ok := be.(OverlayBackend); ok {
			_ = ob.SyncCosmeticCSS(ctx, tab.ID, css)
		}
	}
}

func (m *Manager) resyncPinsVisibleAllTabs(ctx context.Context, visible bool) {
	m.mu.RLock()
	ready := m.backendReady
	m.mu.RUnlock()
	if !ready {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	for _, tab := range m.ListTabs() {
		if m.isTabOverlayAttached(tab.ID) {
			if cdp, endpoint, _ := m.resolveTabCDP(ctx, tab.ID); cdp != nil && endpoint != "" {
				_ = cdp.SetPinsVisible(ctx, endpoint, tab.ID, visible)
				continue
			}
		}
		m.mu.RLock()
		be := m.backend
		m.mu.RUnlock()
		if ob, ok := be.(OverlayBackend); ok {
			_ = ob.SetPinsVisible(ctx, tab.ID, visible)
		}
	}
}

// ReleaseAICDP releases the ephemeral AI CDP lease for tabID and immediately
// detaches wc.debugger when no AI CDP call is in flight and neither Pin/Clip
// mode nor saved page annotations require the overlay.
func (m *Manager) ReleaseAICDP(tabID string) {
	if strings.TrimSpace(tabID) == "" {
		return
	}
	m.mu.Lock()
	meta := m.tabMeta[tabID]
	if meta == nil || meta.aiCDPInFlight > 0 {
		m.mu.Unlock()
		return
	}
	meta.stopAIIdleTimer()
	meta.aiCDPActive = false
	shouldDetach := !meta.pinModeActive && !meta.hasAnnotations
	if shouldDetach {
		meta.overlayAttached = false
	}
	m.mu.Unlock()

	if shouldDetach {
		m.detachTabCDPOnly(tabID)
	}
}

// ReleaseAllAICDP releases ephemeral AI CDP leases across all open tabs
// (for example, immediately when an AI chat turn finishes) while keeping any
// tab with active Pin/Clip mode or saved annotations attached.
func (m *Manager) ReleaseAllAICDP() {
	m.mu.Lock()
	var toDetach []string
	for tabID, meta := range m.tabMeta {
		if meta == nil || (!meta.aiCDPActive && meta.aiIdleTimer == nil) || meta.aiCDPInFlight > 0 {
			continue
		}
		meta.stopAIIdleTimer()
		meta.aiCDPActive = false
		if !meta.pinModeActive && !meta.hasAnnotations {
			meta.overlayAttached = false
			toDetach = append(toDetach, tabID)
		}
	}
	m.mu.Unlock()

	for _, tabID := range toDetach {
		m.detachTabCDPOnly(tabID)
	}
}

func (m *Manager) aiIdleTimeout() time.Duration {
	if m.aiCDPIdleTimeout > 0 {
		return m.aiCDPIdleTimeout
	}
	return defaultAICDPIdleTimeout
}

func (m *Manager) beginAICDP(tabID string) func() {
	m.mu.Lock()
	if meta := m.tabMeta[tabID]; meta != nil {
		meta.stopAIIdleTimer()
		meta.aiCDPActive = true
		meta.aiCDPInFlight++
	}
	m.mu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			m.mu.Lock()
			meta := m.tabMeta[tabID]
			if meta == nil || m.closed {
				m.mu.Unlock()
				return
			}
			if meta.aiCDPInFlight > 0 {
				meta.aiCDPInFlight--
			}
			if meta.aiCDPInFlight == 0 && meta.aiCDPActive {
				meta.stopAIIdleTimer()
				gen := meta.aiIdleGen
				delay := m.aiIdleTimeout()
				meta.aiIdleTimer = time.AfterFunc(delay, func() {
					m.handleAICDPIdleTimeout(tabID, gen)
				})
			}
			m.mu.Unlock()
		})
	}
}

func (m *Manager) handleAICDPIdleTimeout(tabID string, gen uint64) {
	m.mu.Lock()
	meta := m.tabMeta[tabID]
	if m.closed || meta == nil || meta.aiIdleGen != gen || meta.aiCDPInFlight > 0 {
		m.mu.Unlock()
		return
	}
	meta.aiIdleTimer = nil
	meta.aiCDPActive = false
	shouldDetach := !meta.pinModeActive && !meta.hasAnnotations
	if shouldDetach {
		meta.overlayAttached = false
	}
	m.mu.Unlock()

	if shouldDetach {
		m.detachTabCDPOnly(tabID)
	}
}

func (m *Manager) maybeDetachTabIfIdle(tabID string) {
	m.mu.Lock()
	meta := m.tabMeta[tabID]
	if m.closed || meta == nil || meta.pinModeActive || meta.hasAnnotations || meta.aiCDPActive || meta.aiCDPInFlight > 0 {
		m.mu.Unlock()
		return
	}
	meta.overlayAttached = false
	m.mu.Unlock()

	m.detachTabCDPOnly(tabID)
}

func (m *Manager) forceDetachTabForAuth(tabID string) {
	m.mu.Lock()
	if meta := m.tabMeta[tabID]; meta != nil {
		meta.stopAIIdleTimer()
		meta.pinModeActive = false
		meta.clipModeActive = false
		meta.hasAnnotations = false
		meta.overlayAttached = false
		meta.aiCDPActive = false
	}
	m.mu.Unlock()

	m.detachTabCDPOnly(tabID)
}

func (m *Manager) detachTabCDPOnly(tabID string) {
	m.mu.RLock()
	cdp := m.cdp
	m.mu.RUnlock()
	if cdp == nil {
		return
	}
	if d, ok := cdp.(CDPDetachableProvider); ok {
		if d.IsTabAttached(tabID) {
			_ = d.DetachTab(tabID)
		}
		return
	}
	_ = cdp.CloseTab(tabID)
}

func (m *Manager) isTabCDPAttached(tabID string) bool {
	m.mu.RLock()
	cdp := m.cdp
	meta := m.tabMeta[tabID]
	localActive := meta != nil && (meta.overlayAttached || meta.aiCDPActive || meta.aiCDPInFlight > 0 || meta.pinModeActive)
	m.mu.RUnlock()
	if cdp != nil {
		if d, ok := cdp.(CDPDetachableProvider); ok {
			return d.IsTabAttached(tabID)
		}
	}
	return localActive
}

func (m *Manager) isTabOverlayAttached(tabID string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	meta := m.tabMeta[tabID]
	return meta != nil && (meta.overlayAttached || meta.pinModeActive || meta.hasAnnotations)
}

func (m *Manager) isTabOnSensitiveAuth(tabID string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	tab := m.tabs[tabID]
	return tab != nil && IsSensitiveAuthURL(tab.URL)
}

func (m *Manager) setTabOverlayState(tabID string, fn func(*tabRuntime)) {
	m.mu.Lock()
	if meta := m.tabMeta[tabID]; meta != nil {
		fn(meta)
	}
	m.mu.Unlock()
}

func (m *Manager) handlePopupRequested(req PopupRequest) {
	if strings.TrimSpace(req.URL) == "" {
		return
	}
	if req.ParentTabID != "" && req.InstanceToken != "" {
		if !m.matchesActiveTabInstance(req.ParentTabID, req.InstanceToken) {
			return
		}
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
		URL:         req.URL,
		Background:  req.Background,
		Bounds:      bounds,
		ParentTabID: req.ParentTabID,
	})
}

func (m *Manager) handleTabEvent(ev TabEvent) {
	if ev.TabID == "" {
		return
	}
	if ev.Kind == TabEventDiagnostic {
		if ev.Diagnostic != nil {
			m.handleDiagnosticEvent(ev.TabID, ev.InstanceToken, *ev.Diagnostic)
		}
		return
	}
	if ev.Kind == TabEventFind {
		if !m.matchesActiveTabInstance(ev.TabID, ev.InstanceToken) {
			return
		}
		if ev.Find != nil && m.onFindResult != nil {
			m.onFindResult(ev.TabID, *ev.Find)
		}
		return
	}
	if ev.Kind == TabEventClosed {
		m.mu.Lock()
		_, ok := m.tabs[ev.TabID]
		meta := m.tabMeta[ev.TabID]
		if !ok || !metaMatches(meta, ev.InstanceToken) {
			m.mu.Unlock()
			return
		}
		cdp := m.cdp
		be := m.backend
		ready := m.backendReady
		m.tabRevision++
		delete(m.tabs, ev.TabID)
		if meta != nil {
			meta.stopAIIdleTimer()
		}
		delete(m.tabMeta, ev.TabID)
		m.tabOrder = slices.DeleteFunc(m.tabOrder, func(id string) bool { return id == ev.TabID })
		var (
			nextActiveID string
			nextBounds   *ViewportRect
		)
		if m.activeTabID == ev.TabID {
			m.activeTabID = ""
			if len(m.tabOrder) > 0 {
				nextActiveID = m.tabOrder[len(m.tabOrder)-1]
				m.activeTabID = nextActiveID
				if next, exists := m.tabs[nextActiveID]; exists {
					next.Active = true
					next.Visible = !m.viewportHidden
					if m.lastBounds != nil {
						b := *m.lastBounds
						next.Bounds = &b
						nb := b
						nextBounds = &nb
					}
				}
			}
		}
		m.mu.Unlock()

		m.cancelBlockedCountTimer(ev.TabID)
		m.adblock.RemoveTab(ev.TabID)
		m.control.RemoveTab(ev.TabID)
		if cdp != nil {
			_ = cdp.CloseTab(ev.TabID)
		}
		if nextActiveID != "" && ready && be != nil {
			if nextBounds != nil {
				_ = be.SetBounds(context.Background(), nextActiveID, *nextBounds)
			}
			_ = m.syncTabVisibility(context.Background(), nextActiveID)
		}
		m.emitChanged(ChangedEvent{
			Operation: "tab_closed",
			TabID:     ev.TabID,
			Engine:    EngineChromium,
		})
		return
	}

	if !m.matchesActiveTabInstance(ev.TabID, ev.InstanceToken) {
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
	meta := m.tabMeta[ev.TabID]
	if !ok || !metaMatches(meta, ev.InstanceToken) {
		m.mu.Unlock()
		return
	}
	if ev.URL != "" {
		prevURL := tab.URL
		tab.URL = ev.URL
		if !sameURLOrigin(prevURL, ev.URL) {
			if ev.FaviconURL == "" {
				tab.FaviconURL = ""
			}
			if meta != nil {
				meta.diagnostics = nil
			}
		}
	}
	if ev.Title != "" {
		tab.Title = ev.Title
	}
	if ev.Kind == TabEventFavicon {
		if validated, err := m.policy.ValidateFaviconURL(ev.FaviconURL); err == nil {
			tab.FaviconURL = validated
		} else {
			tab.FaviconURL = ""
		}
	} else if ev.FaviconURL != "" {
		if validated, err := m.policy.ValidateFaviconURL(ev.FaviconURL); err == nil {
			tab.FaviconURL = validated
		}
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
	var detachOnNav bool
	if ev.Kind == TabEventNavigated && meta != nil {
		meta.pinModeActive = false
		meta.clipModeActive = false
		meta.hasAnnotations = false
		if !meta.aiCDPActive && meta.aiCDPInFlight == 0 && meta.overlayAttached {
			meta.overlayAttached = false
			detachOnNav = true
		}
	}
	m.mu.Unlock()

	if ev.Diagnostic != nil {
		m.handleDiagnosticEvent(ev.TabID, ev.InstanceToken, *ev.Diagnostic)
	}

	if IsSensitiveAuthURL(curURL) && (ev.Kind == TabEventNavigated || (ev.Kind == TabEventStatus && ev.Status == NavStatusLoaded)) {
		m.forceDetachTabForAuth(ev.TabID)
	} else if detachOnNav {
		m.detachTabCDPOnly(ev.TabID)
	}

	m.emitChanged(ChangedEvent{
		Operation: "tab_updated",
		TabID:     ev.TabID,
		Epoch:     curEpoch,
		Engine:    EngineChromium,
	})
}

func (m *Manager) handleRefInvalidation(tabID string, epoch uint64, _ string) {
	m.mu.RLock()
	cdp := m.cdp
	be := m.backend
	m.mu.RUnlock()

	if cdp != nil {
		cdp.InvalidateRefs(tabID, epoch)
	}
	if ob, ok := be.(OverlayBackend); ok {
		ob.InvalidateRefs(tabID, epoch)
	}
}

func (m *Manager) requireTabExists(tabID string) error {
	m.mu.RLock()
	_, ok := m.tabs[tabID]
	m.mu.RUnlock()
	if !ok {
		return NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}
	return nil
}

func (m *Manager) resolveTabCDP(ctx context.Context, tabID string) (CDPProvider, string, Backend) {
	m.mu.RLock()
	_, exists := m.tabs[tabID]
	be := m.backend
	cdp := m.cdp
	m.mu.RUnlock()
	if !exists || be == nil {
		return nil, "", nil
	}
	if cdp == nil {
		return nil, "", be
	}
	endpoint, err := be.DevToolsEndpoint(ctx, tabID)
	if err != nil || strings.TrimSpace(endpoint) == "" {
		return nil, "", be
	}
	return cdp, endpoint, be
}

func (m *Manager) matchesActiveTabInstance(tabID, instanceToken string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if _, ok := m.tabs[tabID]; !ok {
		return false
	}
	return metaMatches(m.tabMeta[tabID], instanceToken)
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
	if epoch := m.control.CurrentEpoch(tab.ID); epoch > 0 {
		cp.Epoch = epoch
	}
	host := adblock.NormalizeHost(cp.URL)
	cp.AdBlockHost = host
	if m.adblock != nil {
		cp.BlockedCount = m.adblock.BlockedCount(tab.ID)
		cp.AdBlockPaused = host != "" && m.adblock.IsSitePaused(host)
	}
	return cp
}

// ListExtensions returns installed Chrome extensions with enabled and
// allowAiChat status for read-only inspection by Edzet Chat tools.
func (m *Manager) ListExtensions(ctx context.Context) ([]ExtensionSummary, error) {
	if err := m.requirePluginEnabled(); err != nil {
		return nil, err
	}
	if err := m.control.EnsureAIAccess(); err != nil {
		return nil, err
	}
	be, err := m.ensureBackendInitialized(ctx)
	if err != nil {
		return nil, err
	}
	eb, ok := be.(ExtensionBackend)
	if !ok {
		return []ExtensionSummary{}, nil
	}
	items, err := eb.ListExtensions(ctx)
	if err != nil {
		return nil, err
	}
	if items == nil {
		return []ExtensionSummary{}, nil
	}
	return items, nil
}

// TriggerExtension triggers an installed Chrome extension (opening its popup or
// options page in a managed browser tab when defined). Electron strictly
// enforces that the user has opted this extension in via allowAiChat.
func (m *Manager) TriggerExtension(ctx context.Context, extensionID string) (ExtensionTriggerResult, error) {
	if err := m.requirePluginEnabled(); err != nil {
		return ExtensionTriggerResult{}, err
	}
	if err := m.control.EnsureAIAccess(); err != nil {
		return ExtensionTriggerResult{}, err
	}
	trimmed := strings.TrimSpace(extensionID)
	if trimmed == "" {
		return ExtensionTriggerResult{}, NewError(model.ErrValidation, "extension_id is required")
	}
	be, err := m.ensureBackendInitialized(ctx)
	if err != nil {
		return ExtensionTriggerResult{}, err
	}
	eb, ok := be.(ExtensionBackend)
	if !ok {
		return ExtensionTriggerResult{}, NewError(model.ErrUnavailable, "browser extensions are not supported by this backend")
	}
	return eb.TriggerExtension(ctx, trimmed)
}

func (m *Manager) openExtensionTab(ctx context.Context, extURL string) (string, error) {
	if err := m.requirePluginEnabled(); err != nil {
		return "", err
	}
	validated, err := ValidateExtensionPageURL(extURL)
	if err != nil {
		return "", err
	}
	tab, err := m.OpenTab(ctx, OpenTabOptions{
		URL:               validated,
		allowExtensionURL: true,
	})
	if err != nil {
		return "", err
	}
	return tab.ID, nil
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

// sameURLOrigin reports whether two HTTP(S) URLs share the same scheme,
// lowercase hostname, and effective port. Blank or non-HTTP(S) URLs never match
// so cross-origin and about:blank navigations always clear stale favicons.
func sameURLOrigin(a, b string) bool {
	ua, errA := url.Parse(strings.TrimSpace(a))
	ub, errB := url.Parse(strings.TrimSpace(b))
	if errA != nil || errB != nil || ua.Scheme == "" || ub.Scheme == "" {
		return false
	}
	schemeA := strings.ToLower(ua.Scheme)
	schemeB := strings.ToLower(ub.Scheme)
	if schemeA != schemeB || (schemeA != "http" && schemeA != "https") {
		return false
	}
	hostA := strings.ToLower(ua.Hostname())
	hostB := strings.ToLower(ub.Hostname())
	if hostA == "" || hostA != hostB {
		return false
	}
	return effectiveOriginPort(schemeA, ua.Port()) == effectiveOriginPort(schemeB, ub.Port())
}

func effectiveOriginPort(scheme, port string) string {
	if port != "" {
		return port
	}
	if scheme == "http" {
		return "80"
	}
	if scheme == "https" {
		return "443"
	}
	return ""
}
