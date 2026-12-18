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
	filtersDirName        = "browser-filters"
	adBlockEmitDebounceMs = 150
)

// EngineRegistration binds an EngineID to its native Backend and optional
// CDPProvider (nil for non-CDP engines such as macOS WebKit).
type EngineRegistration struct {
	ID      EngineID
	Backend Backend
	CDP     CDPProvider
}

// ManagerOptions configures a browser Manager.
type ManagerOptions struct {
	ResolveFile                func(context.Context, string, string) (string, string, error)
	AppDataDir                 string
	Installer                  *Installer
	InstallerOptions           *InstallerOptions
	Profiles                   *ProfileStore
	URLPolicy                  *URLPolicy
	AdBlock                    *adblock.Engine
	Backend                    Backend
	CDP                        CDPProvider
	Backends                   []EngineRegistration
	ParentWindowHandle         uintptr
	ParentWindowHandleProvider func() uintptr
	OnChanged                  func(ChangedEvent)
	OnEngineProgress           func(EngineProgress)
	OnFindResult               func(tabID string, result FindResult)
	OnAnnotation               func(AnnotationEvent)
	OnDiagnostic               func(tabID string, ev DiagnosticEvent)
	OnSwitchRequest            func(req EngineSwitchApprovalRequest)
	ContentRulesCompiler       func(adblock.ContentBlockerSnapshot) (string, error)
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
	Engine                EngineID
	RunID                 string
	Reason                string
	// PrepareFile runs after access and URL checks, before native dispatch.
	PrepareFile func(context.Context, string) (string, string, error)
}

type tabRoute struct {
	engine        EngineID
	instanceToken string
	backend       Backend
	cdp           CDPProvider
}

// Manager orchestrates Edzet's Browser domain: runtime installation, persistent
// session storage, built-in ad blocking, always-on Shadow DOM annotations, URL
// confinement, ref-epoch tracking, multi-engine tab lifecycle, per-tab engine
// switching, compatibility diagnostics, and plugin enable/disable teardown.
type Manager struct {
	resolveFile                func(context.Context, string, string) (string, string, error)
	installer                  *Installer
	profiles                   *ProfileStore
	policy                     *URLPolicy
	adblock                    *adblock.Engine
	control                    *SessionControl
	goos                       string
	goarch                     string
	supportedEngines           []EngineID
	primaryEngine              EngineID
	parentWindowHandle         uintptr
	parentWindowHandleProvider func() uintptr
	onChanged                  func(ChangedEvent)
	onEngineProgress           func(EngineProgress)
	onFindResult               func(tabID string, result FindResult)
	onAnnotation               func(AnnotationEvent)
	downloadDirProvider        func() string
	onDownloadCompleted        func(vaultPath, filename string, sizeBytes int64)

	agentOpenMu  sync.Mutex
	visibilityMu sync.Mutex

	initMuMapMu   sync.Mutex
	backendInitMu map[EngineID]*sync.Mutex

	downloadMu        sync.Mutex
	reservedDownloads map[string]struct{}

	blockEmitMu     sync.Mutex
	blockEmitTimers map[string]*time.Timer

	approvalMu       sync.Mutex
	pendingApprovals map[string]*pendingSwitchApproval
	approvalTimeout  time.Duration

	mu                   sync.RWMutex
	backends             map[EngineID]Backend
	cdps                 map[EngineID]CDPProvider
	backendReady         map[EngineID]bool
	onDiagnostic         func(tabID string, ev DiagnosticEvent)
	onSwitchRequest      func(req EngineSwitchApprovalRequest)
	contentRulesCompiler func(adblock.ContentBlockerSnapshot) (string, error)
	pluginEnabled        bool
	closed               bool
	tabs                 map[string]*TabState
	tabMeta              map[string]*tabRuntime
	tabOrder             []string
	tabRevision          uint64
	activeTabID          string
	viewportHidden       bool
	lastBounds           *ViewportRect
}

// NewManager creates a Manager and wires its Installer, ProfileStore, URLPolicy,
// multi-engine Backend registry, and SessionControl together.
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

	goos, goarch := runtime.GOOS, runtime.GOARCH
	if opts.Installer != nil {
		if opts.Installer.goos != "" {
			goos = opts.Installer.goos
		}
		if opts.Installer.goarch != "" {
			goarch = opts.Installer.goarch
		}
	} else if opts.InstallerOptions != nil {
		if opts.InstallerOptions.GOOS != "" {
			goos = opts.InstallerOptions.GOOS
		}
		if opts.InstallerOptions.GOARCH != "" {
			goarch = opts.InstallerOptions.GOARCH
		}
	}

	supported := SupportedEnginesForPlatform(goos, goarch)
	primary := DefaultEngineForPlatform(goos, goarch)
	if primary == "" {
		primary = EngineChromium
	}
	if len(supported) > 0 {
		profiles.SetSupportedEngines(supported)
	}

	m := &Manager{
		resolveFile:                opts.ResolveFile,
		profiles:                   profiles,
		policy:                     policy,
		adblock:                    adblockEngine,
		goos:                       goos,
		goarch:                     goarch,
		supportedEngines:           supported,
		primaryEngine:              primary,
		parentWindowHandle:         opts.ParentWindowHandle,
		parentWindowHandleProvider: opts.ParentWindowHandleProvider,
		onChanged:                  opts.OnChanged,
		onEngineProgress:           opts.OnEngineProgress,
		onFindResult:               opts.OnFindResult,
		onAnnotation:               opts.OnAnnotation,
		onDiagnostic:               opts.OnDiagnostic,
		onSwitchRequest:            opts.OnSwitchRequest,
		contentRulesCompiler:       opts.ContentRulesCompiler,
		downloadDirProvider:        opts.DownloadDirProvider,
		onDownloadCompleted:        opts.OnDownloadCompleted,
		backendInitMu:              make(map[EngineID]*sync.Mutex),
		reservedDownloads:          make(map[string]struct{}),
		blockEmitTimers:            make(map[string]*time.Timer),
		pendingApprovals:           make(map[string]*pendingSwitchApproval),
		approvalTimeout:            defaultSwitchApprovalTimeout,
		backends:                   make(map[EngineID]Backend),
		cdps:                       make(map[EngineID]CDPProvider),
		backendReady:               make(map[EngineID]bool),
		pluginEnabled:              true,
		tabs:                       make(map[string]*TabState),
		tabMeta:                    make(map[string]*tabRuntime),
	}

	if len(opts.Backends) > 0 {
		for _, reg := range opts.Backends {
			id := NormalizeEngineID(string(reg.ID))
			if id == "" {
				id = primary
			}
			m.registerEngineLocked(id, reg.Backend, reg.CDP)
		}
	} else {
		if opts.Backend != nil || opts.CDP != nil {
			m.registerEngineLocked(primary, opts.Backend, opts.CDP)
		}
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
			return m.teardownEngine(ctx, m.primaryEngine)
		}
		var err error
		installer, err = NewInstaller(instOpts)
		if err != nil {
			return nil, err
		}
	} else {
		installer.SetBeforeUninstall(func(ctx context.Context) error {
			return m.teardownEngine(ctx, m.primaryEngine)
		})
	}
	m.installer = installer

	return m, nil
}

func (m *Manager) registerEngineLocked(id EngineID, be Backend, cdp CDPProvider) {
	if be != nil {
		m.backends[id] = be
		m.wireBackendHandlers(id, be)
	}
	if cdp != nil {
		m.cdps[id] = cdp
		m.wireCDPHandlers(id, cdp)
	}
}

func (m *Manager) wireBackendHandlers(eng EngineID, be Backend) {
	if ob, ok := be.(OverlayBackend); ok {
		ob.SetAnnotationHandler(func(tabID, instanceToken string, ev annotations.OverlayEvent) {
			m.handleAnnotationEvent(eng, tabID, instanceToken, ev)
		})
	}
	if db, ok := be.(DiagnosticsBackend); ok {
		db.SetDiagnosticHandler(func(tabID, instanceToken string, ev DiagnosticEvent) {
			m.handleDiagnosticEvent(eng, tabID, instanceToken, ev)
		})
	}
}

func (m *Manager) wireCDPHandlers(eng EngineID, cdp CDPProvider) {
	cdp.SetAnnotationHandler(func(tabID string, ev annotations.OverlayEvent) {
		m.handleAnnotationEvent(eng, tabID, "", ev)
	})
	if cdpDiag, ok := cdp.(CDPDiagnosticsProvider); ok {
		cdpDiag.SetDiagnosticHandler(func(tabID string, ev DiagnosticEvent) {
			m.handleDiagnosticEvent(eng, tabID, "", ev)
		})
	}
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

// SetCDPProvider attaches or replaces the optional CDP automation provider for
// the platform's primary engine.
func (m *Manager) SetCDPProvider(provider CDPProvider) {
	m.mu.Lock()
	if provider == nil {
		delete(m.cdps, m.primaryEngine)
	} else {
		m.cdps[m.primaryEngine] = provider
	}
	m.mu.Unlock()
	if provider != nil {
		m.wireCDPHandlers(m.primaryEngine, provider)
	}
}

// SetOnDiagnostic registers a callback for sanitized per-tab compatibility diagnostics.
func (m *Manager) SetOnDiagnostic(fn func(tabID string, ev DiagnosticEvent)) {
	m.mu.Lock()
	m.onDiagnostic = fn
	m.mu.Unlock()
}

// SetOnSwitchRequest registers the Ask-first engine switch approval callback.
func (m *Manager) SetOnSwitchRequest(fn func(req EngineSwitchApprovalRequest)) {
	m.mu.Lock()
	m.onSwitchRequest = fn
	m.mu.Unlock()
}

// SetContentRulesCompiler registers the optional compiler that translates
// adblock.ContentBlockerSnapshot into native ContentRulesBackend JSON.
func (m *Manager) SetContentRulesCompiler(fn func(adblock.ContentBlockerSnapshot) (string, error)) {
	m.mu.Lock()
	m.contentRulesCompiler = fn
	m.mu.Unlock()
}

// EnsureEngineReady lazily initializes the specified browser engine backend.
func (m *Manager) EnsureEngineReady(ctx context.Context, engine EngineID) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	norm := NormalizeEngineID(string(engine))
	if norm == "" {
		norm = m.primaryEngine
	}
	if !m.isEngineSupported(norm) {
		return NewError(ErrEngineUnsupported, fmt.Sprintf("browser engine %q is not supported on this platform", engine))
	}
	_, err := m.ensureEngineInitialized(ctx, norm)
	return err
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
// all open tabs and shuts down all active engines cleanly WITHOUT deleting the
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

// EngineStatus returns the combined primary-engine status, disk footprint, and plugin state.
func (m *Manager) EngineStatus() EngineStatus {
	status := m.installer.Status()
	m.mu.RLock()
	ready := m.backendReady[m.primaryEngine]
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
		Engine:      m.primaryEngine,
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

// UninstallEngine gracefully stops all primary-engine tabs and the runtime,
// deletes the engine binaries, and deletes profiles only when deleteProfiles is true.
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
		Engine:      m.primaryEngine,
	})
	return nil
}

// Session data, ad-blocker, & settings operations.

// ClearBrowsingData wipes cookies, cache, and site data across all active
// engines and the persistent Chromium session while preserving settings.json
// and webkit-store-id.json.
func (m *Manager) ClearBrowsingData(ctx context.Context) error {
	m.mu.RLock()
	primaryActive := m.backendReady[m.primaryEngine] && m.backends[m.primaryEngine] != nil
	readyBackends := make([]Backend, 0, len(m.backends))
	for eng, ready := range m.backendReady {
		if ready && m.backends[eng] != nil {
			readyBackends = append(readyBackends, m.backends[eng])
		}
	}
	m.mu.RUnlock()

	for _, be := range readyBackends {
		if err := be.ClearBrowsingData(ctx); err != nil {
			return err
		}
	}
	// WebView2 already cleared the active profile through its native API.
	// Never remove a directory while the WebView2 browser process owns it.
	if !primaryActive || !m.installer.Manifest().SystemManaged {
		if err := m.profiles.ClearBrowsingData(); err != nil {
			return err
		}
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
		m.syncContentRulesAllEngines(context.Background())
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
// setting, updates the engine, and re-syncs cosmetic CSS and native content rules.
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
	m.syncContentRulesAllEngines(ctx)
	m.emitChanged(ChangedEvent{Operation: "settings_updated"})
	if activeID := m.ActiveTabID(); activeID != "" {
		m.emitChanged(ChangedEvent{Operation: "tab_updated", TabID: activeID})
	}
	return m.GetAdBlockStatus(m.ActiveTabID()), nil
}

// ToggleAdBlockSite pauses or resumes ad blocking for rawURLOrHost, persists
// the updated allowlist, re-syncs cosmetic CSS and native content rules, and
// emits browser:changed.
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
	m.syncContentRulesAllEngines(ctx)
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

func (m *Manager) resolveEngineForOpen(ctx context.Context, targetURL string, opts OpenTabOptions, parentEngine EngineID, settings BrowserSettings) (EngineID, bool, error) {
	host := adblock.NormalizeHost(targetURL)
	remembered := settings.SiteEnginePreferences[host]
	if remembered != "" && !m.isEngineSupported(remembered) {
		remembered = ""
	}
	defaultEng := settings.DefaultEngine
	if !m.isEngineSupported(defaultEng) {
		defaultEng = m.primaryEngine
	}

	if requested := NormalizeEngineID(string(opts.Engine)); requested != "" {
		if !m.isEngineSupported(requested) {
			return "", false, NewError(ErrEngineUnsupported, fmt.Sprintf("browser engine %q is not supported on this platform", opts.Engine))
		}
		if m.backendForEngine(requested) == nil {
			return "", false, NewError(ErrEngineUnavailable, fmt.Sprintf("browser engine %q is not available", EngineDisplayName(requested)))
		}
		var rememberAfter bool
		if opts.FromAgent {
			if remembered != "" && requested != remembered {
				return "", false, NewError(ErrPolicyDenied, fmt.Sprintf("site %q is locked to %s by a remembered user preference", host, EngineDisplayName(remembered)))
			}
			if requested != defaultEng && requested != remembered {
				switch settings.AgentEngineSwitchPolicy {
				case AgentSwitchManual:
					return "", false, NewError(ErrPolicyDenied, "agent engine selection is disabled by settings (manual only)")
				case AgentSwitchAsk:
					decision, appErr := m.requestEngineSwitchApproval(ctx, "", host, defaultEng, requested, opts.Reason, opts.RunID)
					if appErr != nil {
						return "", false, appErr
					}
					if !decision.Approved {
						return "", false, NewError(ErrApprovalDenied, fmt.Sprintf("user declined opening tab in %s", EngineDisplayName(requested)))
					}
					rememberAfter = decision.Remember
				case AgentSwitchAutomatic:
					// Permitted.
				default:
					return "", false, NewError(ErrPolicyDenied, "unsupported agent engine switch policy")
				}
			}
		}
		return requested, rememberAfter, nil
	}

	if remembered != "" && m.backendForEngine(remembered) != nil {
		return remembered, false, nil
	}
	if parentEngine != "" && m.isEngineSupported(parentEngine) && m.backendForEngine(parentEngine) != nil {
		return parentEngine, false, nil
	}
	if m.backendForEngine(defaultEng) != nil {
		return defaultEng, false, nil
	}
	for _, cand := range m.supportedEngines {
		if m.backendForEngine(cand) != nil {
			return cand, false, nil
		}
	}
	return defaultEng, false, nil
}

// OpenTab opens a new browser tab. When opts.FromAgent is true, global AI
// browser access and agent engine selection policy are enforced automatically.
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
	} else {
		targetURL, err = m.policy.ValidateNavigationURL(targetURL)
		if err != nil {
			return TabState{}, err
		}
	}

	var parentEngine EngineID
	if opts.ParentTabID != "" {
		parent, pErr := m.GetTab(opts.ParentTabID)
		if pErr != nil {
			return TabState{}, pErr
		}
		opts.ProjectID, opts.DocumentID = parent.ProjectID, parent.DocumentID
		parentEngine = parent.Engine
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

	resolvedEngine, rememberSite, err := m.resolveEngineForOpen(ctx, targetURL, opts, parentEngine, settings)
	if err != nil {
		return TabState{}, err
	}

	be, err := m.ensureEngineInitialized(ctx, resolvedEngine)
	if err != nil {
		return TabState{}, err
	}

	tabID := "tab-" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	instanceToken := uuid.NewString()

	effectiveBounds := opts.Bounds
	if effectiveBounds == nil {
		effectiveBounds = m.currentLastBounds()
	}

	meta := newTabRuntime(resolvedEngine, 1, instanceToken)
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
		Appearance:    settings.DefaultAppearance,
		Viewport:      settings.DefaultViewport,
		Bounds:        effectiveBounds,
		Visible:       false,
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
		ProjectID:        project,
		DocumentID:       document,
		ID:               tabID,
		URL:              firstNonEmpty(backendState.URL, targetURL),
		Title:            backendState.Title,
		FaviconURL:       backendState.FaviconURL,
		Status:           firstNavStatus(backendState.Status, NavStatusIdle),
		CanGoBack:        backendState.CanGoBack,
		CanGoForward:     backendState.CanGoForward,
		Zoom:             settings.DefaultZoom,
		Muted:            backendState.Muted,
		Appearance:       settings.DefaultAppearance,
		Viewport:         settings.DefaultViewport,
		Active:           false,
		Visible:          false,
		ParentTabID:      parentTabID,
		Epoch:            epoch,
		Engine:           resolvedEngine,
		EngineGeneration: 1,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	if effectiveBounds != nil {
		b := *effectiveBounds
		tab.Bounds = &b
	}

	var prevActiveID string
	m.mu.Lock()
	if m.closed || !m.pluginEnabled || !m.backendReady[resolvedEngine] {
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

	if rememberSite {
		if host := adblock.NormalizeHost(targetURL); host != "" {
			_ = m.SetSiteEnginePreference(ctx, host, resolvedEngine)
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
		Engine:          resolvedEngine,
	})
	return result, nil
}

// CloseTab closes a tab and promotes another tab to active if necessary.
func (m *Manager) CloseTab(ctx context.Context, tabID string) error {
	m.mu.Lock()
	closingTab, ok := m.tabs[tabID]
	if !ok {
		m.mu.Unlock()
		return NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}
	closingEngine := closingTab.Engine
	closingBackend := m.backends[closingEngine]
	closingCDP := m.cdps[closingEngine]
	closingReady := m.backendReady[closingEngine]

	m.tabRevision++
	delete(m.tabs, tabID)
	delete(m.tabMeta, tabID)
	m.tabOrder = slices.DeleteFunc(m.tabOrder, func(id string) bool { return id == tabID })

	var (
		nextActiveID string
		nextBounds   *ViewportRect
		nextBackend  Backend
		nextReady    bool
	)
	if m.activeTabID == tabID {
		m.activeTabID = ""
		if len(m.tabOrder) > 0 {
			nextActiveID = m.tabOrder[len(m.tabOrder)-1]
			m.activeTabID = nextActiveID
			if next, exists := m.tabs[nextActiveID]; exists {
				next.Active = true
				next.Visible = !m.viewportHidden
				nextBackend = m.backends[next.Engine]
				nextReady = m.backendReady[next.Engine]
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
	if closingCDP != nil {
		_ = closingCDP.CloseTab(tabID)
	}
	if closingReady && closingBackend != nil {
		if err := closingBackend.CloseTab(ctx, tabID); err != nil {
			return err
		}
	}
	if nextActiveID != "" && nextReady && nextBackend != nil {
		if nextBounds != nil {
			_ = nextBackend.SetBounds(ctx, nextActiveID, *nextBounds)
		}
		_ = m.syncTabVisibility(ctx, nextActiveID)
	}

	m.emitChanged(ChangedEvent{
		Operation: "tab_closed",
		TabID:     tabID,
		Engine:    closingEngine,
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
	tabBackend := m.backends[tab.Engine]
	tabReady := m.backendReady[tab.Engine]
	m.mu.Unlock()

	if prevID != "" && prevID != tabID {
		_ = m.syncTabVisibility(ctx, prevID)
	}
	if tabReady && tabBackend != nil {
		if boundsToApply != nil {
			if err := tabBackend.SetBounds(ctx, tabID, *boundsToApply); err != nil {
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
		Engine:         result.Engine,
	})
	return result, nil
}

// Navigate navigates tabID to a validated URL. When a user navigates a clean
// tab to a host with a remembered engine preference differing from the tab's
// current engine, Manager switches cleanly at most once per host transition.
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

	route, err := m.resolveTabRoute(tabID)
	if err != nil {
		return TabState{}, err
	}

	// Apply remembered per-site engine preference on clean user navigations
	// without ever looping or losing dirty form input.
	host := adblock.NormalizeHost(validated)
	if !AgentBinding(ctx) && host != "" {
		settings := m.profiles.GetSettings()
		pref := settings.SiteEnginePreferences[host]
		if pref != "" && pref != route.engine && m.isEngineSupported(pref) && m.backendForEngine(pref) != nil {
			if meta, mErr := m.getTabRuntime(tabID); mErr == nil {
				m.mu.RLock()
				alreadySwitched := meta.navSwitchedHost == host
				m.mu.RUnlock()
				if !alreadySwitched {
					res, swErr := m.switchTabEngineWithURL(ctx, tabID, pref, validated, SwitchOptions{
						FromAgent: false,
						Force:     false,
					})
					if swErr == nil && res.Switched {
						m.mu.Lock()
						meta.navSwitchedHost = host
						m.mu.Unlock()
						return res.Tab, nil
					}
				}
			}
		} else if meta, mErr := m.getTabRuntime(tabID); mErr == nil {
			m.mu.Lock()
			if meta.navSwitchedHost != "" && meta.navSwitchedHost != host {
				meta.navSwitchedHost = ""
			}
			m.mu.Unlock()
		}
	}

	be, err := m.ensureEngineInitialized(ctx, route.engine)
	if err != nil {
		return TabState{}, err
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
			tab.CompatibilitySuggestion = nil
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

	m.emitChanged(ChangedEvent{Operation: "tab_updated", TabID: tabID, Epoch: epoch, Engine: route.engine})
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
	route, err := m.resolveTabRoute(tabID)
	if err != nil {
		return err
	}
	be, err := m.ensureEngineInitialized(ctx, route.engine)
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
	m.emitChanged(ChangedEvent{Operation: "tab_updated", TabID: tabID, Epoch: epoch, Engine: route.engine})
	return nil
}

func (m *Manager) Stop(ctx context.Context, tabID string) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	route, err := m.resolveTabRoute(tabID)
	if err != nil {
		return err
	}
	be, err := m.ensureEngineInitialized(ctx, route.engine)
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
	route, err := m.resolveTabRoute(tabID)
	if err != nil {
		return err
	}
	be, err := m.ensureEngineInitialized(ctx, route.engine)
	if err != nil {
		return err
	}
	if err := be.GoBack(ctx, tabID); err != nil {
		return err
	}
	epoch := m.control.BumpEpoch(tabID, "go_back")
	m.mutateTab(tabID, func(t *TabState) { t.Epoch = epoch })
	m.emitChanged(ChangedEvent{Operation: "tab_updated", TabID: tabID, Epoch: epoch, Engine: route.engine})
	return nil
}

func (m *Manager) GoForward(ctx context.Context, tabID string) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	if err := m.checkTabFile(ctx, tabID); err != nil {
		return err
	}
	route, err := m.resolveTabRoute(tabID)
	if err != nil {
		return err
	}
	be, err := m.ensureEngineInitialized(ctx, route.engine)
	if err != nil {
		return err
	}
	if err := be.GoForward(ctx, tabID); err != nil {
		return err
	}
	epoch := m.control.BumpEpoch(tabID, "go_forward")
	m.mutateTab(tabID, func(t *TabState) { t.Epoch = epoch })
	m.emitChanged(ChangedEvent{Operation: "tab_updated", TabID: tabID, Epoch: epoch, Engine: route.engine})
	return nil
}

func (m *Manager) SetZoom(ctx context.Context, tabID string, zoom float64) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	if zoom < minZoomLevel || zoom > maxZoomLevel {
		return NewError(model.ErrValidation, fmt.Sprintf("zoom must be between %.2f and %.2f", minZoomLevel, maxZoomLevel))
	}
	route, err := m.resolveTabRoute(tabID)
	if err != nil {
		return err
	}
	be, err := m.ensureEngineInitialized(ctx, route.engine)
	if err != nil {
		return err
	}
	if err := be.SetZoom(ctx, tabID, zoom); err != nil {
		return err
	}
	m.mutateTab(tabID, func(t *TabState) { t.Zoom = zoom })
	m.emitChanged(ChangedEvent{Operation: "tab_updated", TabID: tabID, Engine: route.engine})
	return nil
}

func (m *Manager) SetMuted(ctx context.Context, tabID string, muted bool) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	route, err := m.resolveTabRoute(tabID)
	if err != nil {
		return err
	}
	be, err := m.ensureEngineInitialized(ctx, route.engine)
	if err != nil {
		return err
	}
	if err := be.SetMuted(ctx, tabID, muted); err != nil {
		return err
	}
	m.mutateTab(tabID, func(t *TabState) { t.Muted = muted })
	m.emitChanged(ChangedEvent{Operation: "tab_updated", TabID: tabID, Engine: route.engine})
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
	route, err := m.resolveTabRoute(tabID)
	if err != nil {
		return err
	}
	be, err := m.ensureEngineInitialized(ctx, route.engine)
	if err != nil {
		return err
	}
	if err := be.SetAppearance(ctx, tabID, appearance); err != nil {
		return err
	}
	if cdp, endpoint, _ := m.resolveTabCDP(ctx, tabID); cdp != nil && endpoint != "" {
		if err := cdp.SetAppearance(ctx, endpoint, tabID, appearance); err != nil {
			return err
		}
	}
	m.mutateTab(tabID, func(t *TabState) { t.Appearance = appearance })
	m.emitChanged(ChangedEvent{Operation: "tab_updated", TabID: tabID, Engine: route.engine})
	return nil
}

func (m *Manager) SetViewport(ctx context.Context, tabID string, viewport ViewportSetting) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	if viewport.Width < 0 || viewport.Height < 0 {
		return NewError(model.ErrValidation, "viewport dimensions cannot be negative")
	}
	route, err := m.resolveTabRoute(tabID)
	if err != nil {
		return err
	}
	be, err := m.ensureEngineInitialized(ctx, route.engine)
	if err != nil {
		return err
	}
	if err := be.SetViewport(ctx, tabID, viewport); err != nil {
		return err
	}
	if cdp, endpoint, _ := m.resolveTabCDP(ctx, tabID); cdp != nil && endpoint != "" {
		if err := cdp.Resize(ctx, endpoint, tabID, viewport); err != nil {
			return err
		}
	}
	epoch := m.control.BumpEpoch(tabID, "viewport")
	m.mutateTab(tabID, func(t *TabState) {
		t.Viewport = viewport
		t.Epoch = epoch
	})
	m.emitChanged(ChangedEvent{Operation: "tab_updated", TabID: tabID, Epoch: epoch, Engine: route.engine})
	return nil
}

func (m *Manager) SetBounds(ctx context.Context, tabID string, bounds ViewportRect) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	route, err := m.resolveTabRoute(tabID)
	if err != nil {
		return err
	}
	be, err := m.ensureEngineInitialized(ctx, route.engine)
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
	var be Backend
	var ready bool
	if tab != nil {
		be = m.backends[tab.Engine]
		ready = m.backendReady[tab.Engine]
	}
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
	route, err := m.resolveTabRoute(tabID)
	if err != nil {
		return FindResult{}, err
	}
	be, err := m.ensureEngineInitialized(ctx, route.engine)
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
	route, err := m.resolveTabRoute(tabID)
	if err != nil {
		return SnapshotResult{}, err
	}
	be, err := m.ensureEngineInitialized(ctx, route.engine)
	if err != nil {
		return SnapshotResult{}, err
	}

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
	route, err := m.resolveTabRoute(tabID)
	if err != nil {
		return ActionResult{}, err
	}
	be, err := m.ensureEngineInitialized(ctx, route.engine)
	if err != nil {
		return ActionResult{}, err
	}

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
	route, err := m.resolveTabRoute(tabID)
	if err != nil {
		return err
	}
	be, err := m.ensureEngineInitialized(ctx, route.engine)
	if err != nil {
		return err
	}
	if cdp, endpoint, _ := m.resolveTabCDP(ctx, tabID); cdp != nil && endpoint != "" {
		return cdp.WaitFor(ctx, endpoint, tabID, req)
	}
	return be.WaitFor(ctx, tabID, req)
}

func (m *Manager) AgentEvaluate(ctx context.Context, tabID string, req EvalRequest) (EvalResult, error) {
	if err := m.SelectAgentTab(ctx, tabID); err != nil {
		return EvalResult{}, err
	}
	route, err := m.resolveTabRoute(tabID)
	if err != nil {
		return EvalResult{}, err
	}
	be, err := m.ensureEngineInitialized(ctx, route.engine)
	if err != nil {
		return EvalResult{}, err
	}
	if cdp, endpoint, _ := m.resolveTabCDP(ctx, tabID); cdp != nil && endpoint != "" {
		return cdp.Evaluate(ctx, endpoint, tabID, req)
	}
	return be.Evaluate(ctx, tabID, req)
}

func (m *Manager) HandleDialog(ctx context.Context, tabID string, accept bool, promptText string) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	route, err := m.resolveTabRoute(tabID)
	if err != nil {
		return err
	}
	be, err := m.ensureEngineInitialized(ctx, route.engine)
	if err != nil {
		return err
	}
	if cdp, endpoint, _ := m.resolveTabCDP(ctx, tabID); cdp != nil && endpoint != "" {
		err = cdp.HandleDialog(ctx, endpoint, tabID, accept, promptText)
	} else {
		err = be.HandleDialog(ctx, tabID, accept, promptText)
	}
	if err != nil {
		return err
	}
	m.mutateTab(tabID, func(t *TabState) { t.Dialog = nil })
	m.emitChanged(ChangedEvent{Operation: "tab_updated", TabID: tabID, Engine: route.engine})
	return nil
}

func (m *Manager) AgentHandleDialog(ctx context.Context, tabID string, accept bool, promptText string) error {
	if err := m.SelectAgentTab(ctx, tabID); err != nil {
		return err
	}
	return m.HandleDialog(ctx, tabID, accept, promptText)
}

// Always-on Shadow DOM annotation overlay & cosmetic CSS methods.

// EnsureOverlay installs the persistent annotation binding and Shadow DOM
// overlay script on tabID (idempotent) via CDP or native OverlayBackend.
func (m *Manager) EnsureOverlay(ctx context.Context, tabID string) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	route, err := m.resolveTabRoute(tabID)
	if err != nil {
		return err
	}
	be, err := m.ensureEngineInitialized(ctx, route.engine)
	if err != nil {
		return err
	}
	if cdp, endpoint, _ := m.resolveTabCDP(ctx, tabID); cdp != nil && endpoint != "" {
		return cdp.EnsureOverlay(ctx, endpoint, tabID)
	}
	if ob, ok := be.(OverlayBackend); ok {
		return ob.EnsureOverlay(ctx, tabID)
	}
	return nil
}

// SyncAnnotations reconciles annotations, pin visibility, and active node ID
// inside tabID's Shadow DOM overlay.
func (m *Manager) SyncAnnotations(ctx context.Context, tabID string, anns []annotations.OverlayAnnotation, visible bool, activeNodeID string) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	route, err := m.resolveTabRoute(tabID)
	if err != nil {
		return err
	}
	be, err := m.ensureEngineInitialized(ctx, route.engine)
	if err != nil {
		return err
	}
	if cdp, endpoint, _ := m.resolveTabCDP(ctx, tabID); cdp != nil && endpoint != "" {
		return cdp.SyncAnnotations(ctx, endpoint, tabID, anns, visible, activeNodeID)
	}
	if ob, ok := be.(OverlayBackend); ok {
		return ob.SyncAnnotations(ctx, tabID, anns, visible, activeNodeID)
	}
	return nil
}

// StartPinMode activates one-shot crosshair pin mode in tabID's page overlay.
func (m *Manager) StartPinMode(ctx context.Context, tabID, repinAnnotationID string) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	route, err := m.resolveTabRoute(tabID)
	if err != nil {
		return err
	}
	be, err := m.ensureEngineInitialized(ctx, route.engine)
	if err != nil {
		return err
	}
	if cdp, endpoint, _ := m.resolveTabCDP(ctx, tabID); cdp != nil && endpoint != "" {
		return cdp.StartPinMode(ctx, endpoint, tabID, repinAnnotationID)
	}
	if ob, ok := be.(OverlayBackend); ok {
		return ob.StartPinMode(ctx, tabID, repinAnnotationID)
	}
	return nil
}

// CancelPinMode exits crosshair pin mode in tabID's page overlay.
func (m *Manager) CancelPinMode(ctx context.Context, tabID string) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	route, err := m.resolveTabRoute(tabID)
	if err != nil {
		return err
	}
	be, err := m.ensureEngineInitialized(ctx, route.engine)
	if err != nil {
		return err
	}
	if cdp, endpoint, _ := m.resolveTabCDP(ctx, tabID); cdp != nil && endpoint != "" {
		return cdp.CancelPinMode(ctx, endpoint, tabID)
	}
	if ob, ok := be.(OverlayBackend); ok {
		return ob.CancelPinMode(ctx, tabID)
	}
	return nil
}

// AddNoteAtPoint opens the inline note composer anchored to the deepest DOM
// element at viewport DIP coordinates (x, y) in tabID.
func (m *Manager) AddNoteAtPoint(ctx context.Context, tabID string, x, y float64) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	route, err := m.resolveTabRoute(tabID)
	if err != nil {
		return err
	}
	be, err := m.ensureEngineInitialized(ctx, route.engine)
	if err != nil {
		return err
	}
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
	route, err := m.resolveTabRoute(tabID)
	if err != nil {
		return err
	}
	be, err := m.ensureEngineInitialized(ctx, route.engine)
	if err != nil {
		return err
	}
	if cdp, endpoint, _ := m.resolveTabCDP(ctx, tabID); cdp != nil && endpoint != "" {
		return cdp.FocusAnnotation(ctx, endpoint, tabID, annotationID)
	}
	if ob, ok := be.(OverlayBackend); ok {
		return ob.FocusAnnotation(ctx, tabID, annotationID)
	}
	return nil
}

// SetPinsVisible toggles annotation pin visibility (quiet view) on tabID.
func (m *Manager) SetPinsVisible(ctx context.Context, tabID string, visible bool) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	route, err := m.resolveTabRoute(tabID)
	if err != nil {
		return err
	}
	be, err := m.ensureEngineInitialized(ctx, route.engine)
	if err != nil {
		return err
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
func (m *Manager) SyncCosmeticCSS(ctx context.Context, tabID, css string) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	route, err := m.resolveTabRoute(tabID)
	if err != nil {
		return err
	}
	be, err := m.ensureEngineInitialized(ctx, route.engine)
	if err != nil {
		return err
	}
	if cdp, endpoint, _ := m.resolveTabCDP(ctx, tabID); cdp != nil && endpoint != "" {
		return cdp.SyncCosmeticCSS(ctx, endpoint, tabID, css)
	}
	if ob, ok := be.(OverlayBackend); ok {
		return ob.SyncCosmeticCSS(ctx, tabID, css)
	}
	return nil
}

// CaptureViewportPreview returns a best-effort JPEG data URL snapshot of
// tabID's live viewport (or the active tab when tabID is empty). Returns ""
// without error when CDP/OverlayBackend is unavailable or the tab has no endpoint yet.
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
	route, err := m.resolveTabRoute(targetID)
	if err != nil {
		return "", nil
	}
	be, err := m.ensureEngineInitialized(ctx, route.engine)
	if err != nil {
		return "", nil
	}
	if cdp, endpoint, _ := m.resolveTabCDP(ctx, targetID); cdp != nil && endpoint != "" {
		return cdp.CaptureViewportPreview(ctx, endpoint, targetID)
	}
	if ob, ok := be.(OverlayBackend); ok {
		return ob.CaptureViewportPreview(ctx, targetID)
	}
	return "", nil
}

// Close cancels any active download and pending switch approvals, closes all
// open tabs, shuts down all initialized backends and CDP providers, and marks
// the Manager closed.
func (m *Manager) Close() error {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil
	}
	m.closed = true
	cdps := make([]CDPProvider, 0, len(m.cdps))
	for _, c := range m.cdps {
		if c != nil {
			cdps = append(cdps, c)
		}
	}
	m.mu.Unlock()

	m.cancelAllPendingApprovals()
	m.cancelAllBlockedCountTimers()
	m.installer.Cancel()
	m.installer.Wait()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var firstErr error
	if err := m.teardownRuntime(ctx); err != nil {
		firstErr = err
	}
	for _, cdp := range cdps {
		if err := cdp.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (m *Manager) teardownRuntime(ctx context.Context) error {
	m.cancelAllPendingApprovals()
	m.cancelAllBlockedCountTimers()

	type tabCloseItem struct {
		id      string
		backend Backend
		cdp     CDPProvider
		ready   bool
	}

	m.mu.Lock()
	tabItems := make([]tabCloseItem, 0, len(m.tabOrder))
	for _, id := range m.tabOrder {
		if tab, ok := m.tabs[id]; ok {
			tabItems = append(tabItems, tabCloseItem{
				id:      id,
				backend: m.backends[tab.Engine],
				cdp:     m.cdps[tab.Engine],
				ready:   m.backendReady[tab.Engine],
			})
		}
	}
	m.tabRevision++
	m.tabs = make(map[string]*TabState)
	m.tabMeta = make(map[string]*tabRuntime)
	m.tabOrder = nil
	m.activeTabID = ""

	readyEngines := make([]struct {
		id      EngineID
		backend Backend
	}, 0, len(m.backendReady))
	for eng, ready := range m.backendReady {
		if ready {
			m.backendReady[eng] = false
			if be := m.backends[eng]; be != nil {
				readyEngines = append(readyEngines, struct {
					id      EngineID
					backend Backend
				}{id: eng, backend: be})
			}
		}
	}
	m.mu.Unlock()

	var firstErr error
	for _, item := range tabItems {
		m.adblock.RemoveTab(item.id)
		m.control.RemoveTab(item.id)
		if item.cdp != nil {
			_ = item.cdp.CloseTab(item.id)
		}
		if item.ready && item.backend != nil {
			if err := item.backend.CloseTab(ctx, item.id); err != nil && firstErr == nil {
				firstErr = err
			}
		}
	}
	for _, eng := range readyEngines {
		initMu := m.engineInitMutex(eng.id)
		initMu.Lock()
		err := eng.backend.Shutdown(ctx)
		initMu.Unlock()
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (m *Manager) teardownEngine(ctx context.Context, engine EngineID) error {
	initMu := m.engineInitMutex(engine)
	initMu.Lock()
	defer initMu.Unlock()

	m.mu.Lock()
	be := m.backends[engine]
	cdp := m.cdps[engine]
	wasReady := m.backendReady[engine]
	m.backendReady[engine] = false

	var closedIDs []string
	var keptOrder []string
	for _, id := range m.tabOrder {
		tab := m.tabs[id]
		if tab != nil && tab.Engine == engine {
			closedIDs = append(closedIDs, id)
			delete(m.tabs, id)
			delete(m.tabMeta, id)
		} else {
			keptOrder = append(keptOrder, id)
		}
	}
	m.tabOrder = keptOrder
	var nextActiveID string
	var nextBounds *ViewportRect
	var nextBackend Backend
	var nextReady bool
	if len(closedIDs) > 0 {
		m.tabRevision++
		if slices.Contains(closedIDs, m.activeTabID) {
			m.activeTabID = ""
			if len(m.tabOrder) > 0 {
				nextActiveID = m.tabOrder[len(m.tabOrder)-1]
				m.activeTabID = nextActiveID
				if next := m.tabs[nextActiveID]; next != nil {
					next.Active = true
					next.Visible = !m.viewportHidden
					nextBackend = m.backends[next.Engine]
					nextReady = m.backendReady[next.Engine]
					if m.lastBounds != nil {
						b := *m.lastBounds
						next.Bounds = &b
						nb := b
						nextBounds = &nb
					}
				}
			}
		}
	}
	m.mu.Unlock()

	var firstErr error
	for _, id := range closedIDs {
		m.cancelBlockedCountTimer(id)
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
		if err := be.Shutdown(ctx); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if nextActiveID != "" && nextReady && nextBackend != nil {
		if nextBounds != nil {
			_ = nextBackend.SetBounds(ctx, nextActiveID, *nextBounds)
		}
		_ = m.syncTabVisibility(ctx, nextActiveID)
	}
	return firstErr
}

func (m *Manager) ensureEngineInitialized(ctx context.Context, eng EngineID) (Backend, error) {
	be := m.backendForEngine(eng)
	if be == nil {
		return nil, NewError(ErrEngineNotInstalled, fmt.Sprintf("no browser engine backend is configured for %s", EngineDisplayName(eng)))
	}
	if m.isEngineReady(eng) {
		return be, nil
	}

	initMu := m.engineInitMutex(eng)
	initMu.Lock()
	defer initMu.Unlock()

	if m.isEngineReady(eng) {
		return be, nil
	}

	parentHandle := m.parentWindowHandle
	if parentHandle == 0 && m.parentWindowHandleProvider != nil {
		parentHandle = m.parentWindowHandleProvider()
	}

	var (
		runtimeDir      string
		frameworkPath   string
		helperPath      string
		chromiumVersion string
		webkitStoreID   string
	)
	if eng == EngineWebKit {
		id, err := m.profiles.WebKitStoreID()
		if err != nil {
			return nil, err
		}
		webkitStoreID = id
	} else {
		manifest := m.installer.Manifest()
		installDir := m.installer.InstallDir()
		runtimeDir = installDir
		frameworkPath = manifest.ExpectedBinaryPath(installDir)
		helperPath = manifest.ExpectedHelperPath(installDir)
		chromiumVersion = manifest.ChromiumVersion
	}

	engineTag := eng
	cfg := BackendConfig{
		EngineID:                   engineTag,
		WebKitStoreID:              webkitStoreID,
		RuntimeDir:                 runtimeDir,
		FrameworkPath:              frameworkPath,
		HelperPath:                 helperPath,
		ChromiumVersion:            chromiumVersion,
		ProfilesRoot:               m.profiles.RootDir(),
		URLPolicy:                  m.policy,
		ParentWindowHandle:         parentHandle,
		ParentWindowHandleProvider: m.parentWindowHandleProvider,
		OnTabEvent: func(ev TabEvent) {
			if ev.Engine == "" {
				ev.Engine = engineTag
			}
			m.handleTabEvent(ev)
		},
		OnPopupRequested: func(req PopupRequest) {
			if req.Engine == "" {
				req.Engine = engineTag
			}
			m.handlePopupRequested(req)
		},
		OnAdBlockCheck: m.handleAdBlockCheck,
		OnContextMenuAddNote: func(tabID string, x, y int) {
			m.handleContextMenuAddNote(engineTag, tabID, x, y)
		},
		OnBeforeDownload:  m.handleBeforeDownload,
		OnDownloadUpdated: m.handleDownloadUpdated,
		OnDiagnostic: func(tabID, instanceToken string, ev DiagnosticEvent) {
			m.handleDiagnosticEvent(engineTag, tabID, instanceToken, ev)
		},
	}

	if err := be.Init(ctx, cfg); err != nil {
		return nil, err
	}
	m.wireBackendHandlers(engineTag, be)

	m.mu.Lock()
	m.backendReady[engineTag] = true
	m.mu.Unlock()

	m.syncContentRulesForEngine(ctx, engineTag)
	return be, nil
}

func (m *Manager) syncContentRulesAllEngines(ctx context.Context) {
	m.mu.RLock()
	engines := make([]EngineID, 0, len(m.backendReady))
	for eng, ready := range m.backendReady {
		if ready {
			engines = append(engines, eng)
		}
	}
	m.mu.RUnlock()
	for _, eng := range engines {
		m.syncContentRulesForEngine(ctx, eng)
	}
}

func (m *Manager) syncContentRulesForEngine(ctx context.Context, eng EngineID) {
	if m.adblock == nil {
		return
	}
	m.mu.RLock()
	be := m.backends[eng]
	ready := m.backendReady[eng]
	compiler := m.contentRulesCompiler
	m.mu.RUnlock()
	if !ready || be == nil || compiler == nil {
		return
	}
	crb, ok := be.(ContentRulesBackend)
	if !ok {
		return
	}
	snap := m.adblock.SnapshotForContentBlocker()
	rulesJSON, err := compiler(snap)
	if err != nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	_ = crb.SyncAdBlockRules(ctx, snap.Enabled, rulesJSON)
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

func (m *Manager) handleContextMenuAddNote(engine EngineID, tabID string, x, y int) {
	if strings.TrimSpace(tabID) == "" {
		return
	}
	if !m.matchesActiveTabInstance(tabID, engine, "") {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = m.AddNoteAtPoint(ctx, tabID, float64(x), float64(y))
	}()
}

func (m *Manager) handleAnnotationEvent(engine EngineID, tabID, instanceToken string, ev annotations.OverlayEvent) {
	if !m.matchesActiveTabInstance(tabID, engine, instanceToken) {
		return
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

func (m *Manager) syncTabOverlayAndCosmeticAsync(tabID, pageURL string) {
	if strings.TrimSpace(tabID) == "" {
		return
	}
	go func() {
		route, err := m.resolveTabRoute(tabID)
		if err != nil {
			return
		}
		m.mu.RLock()
		closed := m.closed || !m.pluginEnabled || !m.backendReady[route.engine]
		m.mu.RUnlock()
		if closed {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()

		settings := m.profiles.GetSettings()
		if cdp, endpoint, _ := m.resolveTabCDP(ctx, tabID); cdp != nil && endpoint != "" {
			_ = cdp.EnsureOverlay(ctx, endpoint, tabID)
			if cdpDiag, ok := cdp.(CDPDiagnosticsProvider); ok {
				_ = cdpDiag.EnsureDiagnostics(ctx, endpoint, tabID)
			}
			if m.adblock != nil {
				_ = cdp.SyncCosmeticCSS(ctx, endpoint, tabID, m.adblock.CosmeticCSS(pageURL))
			}
			if settings.HideAnnotationPins {
				_ = cdp.SetPinsVisible(ctx, endpoint, tabID, false)
			}
			return
		}
		if ob, ok := route.backend.(OverlayBackend); ok {
			_ = ob.EnsureOverlay(ctx, tabID)
			if m.adblock != nil {
				_ = ob.SyncCosmeticCSS(ctx, tabID, m.adblock.CosmeticCSS(pageURL))
			}
			if settings.HideAnnotationPins {
				_ = ob.SetPinsVisible(ctx, tabID, false)
			}
		}
	}()
}

func (m *Manager) resyncCosmeticCSSAllTabs(ctx context.Context) {
	if m.adblock == nil || !m.anyEngineReady() {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	for _, tab := range m.ListTabs() {
		if !m.isEngineReady(tab.Engine) {
			continue
		}
		css := m.adblock.CosmeticCSS(tab.URL)
		if cdp, endpoint, be := m.resolveTabCDP(ctx, tab.ID); cdp != nil && endpoint != "" {
			_ = cdp.SyncCosmeticCSS(ctx, endpoint, tab.ID, css)
		} else if ob, ok := be.(OverlayBackend); ok {
			_ = ob.SyncCosmeticCSS(ctx, tab.ID, css)
		}
	}
}

func (m *Manager) resyncPinsVisibleAllTabs(ctx context.Context, visible bool) {
	if !m.anyEngineReady() {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	for _, tab := range m.ListTabs() {
		if !m.isEngineReady(tab.Engine) {
			continue
		}
		if cdp, endpoint, be := m.resolveTabCDP(ctx, tab.ID); cdp != nil && endpoint != "" {
			_ = cdp.SetPinsVisible(ctx, endpoint, tab.ID, visible)
		} else if ob, ok := be.(OverlayBackend); ok {
			_ = ob.SetPinsVisible(ctx, tab.ID, visible)
		}
	}
}

func (m *Manager) handlePopupRequested(req PopupRequest) {
	if strings.TrimSpace(req.URL) == "" {
		return
	}
	if req.ParentTabID != "" && (req.Engine != "" || req.InstanceToken != "") {
		if !m.matchesActiveTabInstance(req.ParentTabID, req.Engine, req.InstanceToken) {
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
			m.handleDiagnosticEvent(ev.Engine, ev.TabID, ev.InstanceToken, *ev.Diagnostic)
		}
		return
	}
	if ev.Kind == TabEventFind {
		if !m.matchesActiveTabInstance(ev.TabID, ev.Engine, ev.InstanceToken) {
			return
		}
		if ev.Find != nil && m.onFindResult != nil {
			m.onFindResult(ev.TabID, *ev.Find)
		}
		return
	}
	if ev.Kind == TabEventClosed {
		m.mu.Lock()
		closingTab, ok := m.tabs[ev.TabID]
		meta := m.tabMeta[ev.TabID]
		if !ok || !metaMatches(meta, ev.Engine, ev.InstanceToken) {
			m.mu.Unlock()
			return
		}
		closingEngine := closingTab.Engine
		closingCDP := m.cdps[closingEngine]
		m.tabRevision++
		delete(m.tabs, ev.TabID)
		delete(m.tabMeta, ev.TabID)
		m.tabOrder = slices.DeleteFunc(m.tabOrder, func(id string) bool { return id == ev.TabID })
		var (
			nextActiveID string
			nextBounds   *ViewportRect
			nextBackend  Backend
			nextReady    bool
		)
		if m.activeTabID == ev.TabID {
			m.activeTabID = ""
			if len(m.tabOrder) > 0 {
				nextActiveID = m.tabOrder[len(m.tabOrder)-1]
				m.activeTabID = nextActiveID
				if next, exists := m.tabs[nextActiveID]; exists {
					next.Active = true
					next.Visible = !m.viewportHidden
					nextBackend = m.backends[next.Engine]
					nextReady = m.backendReady[next.Engine]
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
		if closingCDP != nil {
			_ = closingCDP.CloseTab(ev.TabID)
		}
		if nextActiveID != "" && nextReady && nextBackend != nil {
			if nextBounds != nil {
				_ = nextBackend.SetBounds(context.Background(), nextActiveID, *nextBounds)
			}
			_ = m.syncTabVisibility(context.Background(), nextActiveID)
		}
		m.emitChanged(ChangedEvent{
			Operation: "tab_closed",
			TabID:     ev.TabID,
			Engine:    closingEngine,
		})
		return
	}

	if !m.matchesActiveTabInstance(ev.TabID, ev.Engine, ev.InstanceToken) {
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
	if !ok || !metaMatches(meta, ev.Engine, ev.InstanceToken) {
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
			tab.CompatibilitySuggestion = nil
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
	curEngine := tab.Engine
	m.mu.Unlock()

	if ev.Diagnostic != nil {
		m.handleDiagnosticEvent(ev.Engine, ev.TabID, ev.InstanceToken, *ev.Diagnostic)
	}

	if ev.Kind == TabEventNavigated || (ev.Kind == TabEventStatus && ev.Status == NavStatusLoaded) {
		m.syncTabOverlayAndCosmeticAsync(ev.TabID, curURL)
	}

	m.emitChanged(ChangedEvent{
		Operation: "tab_updated",
		TabID:     ev.TabID,
		Epoch:     curEpoch,
		Engine:    curEngine,
	})
}

func (m *Manager) handleRefInvalidation(tabID string, epoch uint64, _ string) {
	m.mu.RLock()
	cdps := make([]CDPProvider, 0, len(m.cdps))
	for _, c := range m.cdps {
		if c != nil {
			cdps = append(cdps, c)
		}
	}
	overlays := make([]OverlayBackend, 0, len(m.backends))
	for _, be := range m.backends {
		if ob, ok := be.(OverlayBackend); ok {
			overlays = append(overlays, ob)
		}
	}
	m.mu.RUnlock()

	for _, cdp := range cdps {
		cdp.InvalidateRefs(tabID, epoch)
	}
	for _, ob := range overlays {
		ob.InvalidateRefs(tabID, epoch)
	}
}

func (m *Manager) resolveTabRoute(tabID string) (tabRoute, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	tab, ok := m.tabs[tabID]
	if !ok {
		return tabRoute{}, NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}
	eng := tab.Engine
	if eng == "" {
		eng = m.primaryEngine
	}
	var tok string
	if meta := m.tabMeta[tabID]; meta != nil {
		tok = meta.instanceToken
	}
	return tabRoute{
		engine:        eng,
		instanceToken: tok,
		backend:       m.backends[eng],
		cdp:           m.cdps[eng],
	}, nil
}

func (m *Manager) getTabRuntime(tabID string) (*tabRuntime, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	meta, ok := m.tabMeta[tabID]
	if !ok || meta == nil {
		return nil, NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}
	return meta, nil
}

func (m *Manager) resolveTabCDP(ctx context.Context, tabID string) (CDPProvider, string, Backend) {
	route, err := m.resolveTabRoute(tabID)
	if err != nil || route.backend == nil {
		return nil, "", nil
	}
	if route.cdp == nil {
		return nil, "", route.backend
	}
	endpoint, err := route.backend.DevToolsEndpoint(ctx, tabID)
	if err != nil || strings.TrimSpace(endpoint) == "" {
		return nil, "", route.backend
	}
	return route.cdp, endpoint, route.backend
}

func (m *Manager) matchesActiveTabInstance(tabID string, engine EngineID, instanceToken string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if _, ok := m.tabs[tabID]; !ok {
		return false
	}
	meta := m.tabMeta[tabID]
	return metaMatches(meta, engine, instanceToken)
}

func (m *Manager) isEngineSupported(id EngineID) bool {
	norm := NormalizeEngineID(string(id))
	if norm == "" {
		return false
	}
	return slices.Contains(m.supportedEngines, norm)
}

func (m *Manager) backendForEngine(id EngineID) Backend {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.backends[id]
}

func (m *Manager) engineInitMutex(id EngineID) *sync.Mutex {
	m.initMuMapMu.Lock()
	defer m.initMuMapMu.Unlock()
	mu, ok := m.backendInitMu[id]
	if !ok {
		mu = &sync.Mutex{}
		m.backendInitMu[id] = mu
	}
	return mu
}

func (m *Manager) isEngineReady(id EngineID) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.backendReady[id]
}

func (m *Manager) anyEngineReady() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, ready := range m.backendReady {
		if ready {
			return true
		}
	}
	return false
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
	if tab.CompatibilitySuggestion != nil {
		s := *tab.CompatibilitySuggestion
		cp.CompatibilitySuggestion = &s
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
