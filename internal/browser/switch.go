package browser

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"edzet/internal/browser/adblock"
	"edzet/internal/model"
)

const (
	defaultSwitchApprovalTimeout = 60 * time.Second
	dirtyFormProbeTimeout        = 500 * time.Millisecond
)

type tabRuntime struct {
	switchMu         sync.Mutex
	engine           EngineID
	engineGeneration uint64
	instanceToken    string
	diagnostics      []DiagnosticEvent
	dismissedIssues  map[string]bool              // key: "<host>|<kind>|<suggestedEngine>"
	dismissedTargets map[string]bool              // key: "<host>|<suggestedEngine>"
	agentSwitchCount map[string]int               // key: "<runID>|<host>"
	agentVisitedEng  map[string]map[EngineID]bool // key: "<runID>|<host>"
	navSwitchedHost  string
}

func newTabRuntime(engine EngineID, generation uint64, instanceToken string) *tabRuntime {
	return &tabRuntime{
		engine:           engine,
		engineGeneration: generation,
		instanceToken:    instanceToken,
		dismissedIssues:  make(map[string]bool),
		dismissedTargets: make(map[string]bool),
		agentSwitchCount: make(map[string]int),
		agentVisitedEng:  make(map[string]map[EngineID]bool),
	}
}

func (r *tabRuntime) recordDiagnostic(ev DiagnosticEvent) {
	if len(r.diagnostics) >= maxTabDiagnostics {
		copy(r.diagnostics, r.diagnostics[1:])
		r.diagnostics[len(r.diagnostics)-1] = ev
		return
	}
	r.diagnostics = append(r.diagnostics, ev)
}

func (r *tabRuntime) isDismissed(host string, kind DiagnosticKind, suggested EngineID) bool {
	if r == nil {
		return false
	}
	if r.dismissedIssues[DismissKey(host, kind, suggested)] {
		return true
	}
	return r.isDismissedTarget(host, suggested)
}

func (r *tabRuntime) isDismissedTarget(host string, suggested EngineID) bool {
	if r == nil || host == "" || suggested == "" {
		return false
	}
	return r.dismissedTargets[strings.ToLower(strings.TrimSpace(host))+"|"+string(NormalizeEngineID(string(suggested)))]
}

func (r *tabRuntime) markDismissed(host string, kind DiagnosticKind, suggested EngineID) {
	if r == nil {
		return
	}
	if r.dismissedIssues == nil {
		r.dismissedIssues = make(map[string]bool)
	}
	if r.dismissedTargets == nil {
		r.dismissedTargets = make(map[string]bool)
	}
	if kind != "" {
		r.dismissedIssues[DismissKey(host, kind, suggested)] = true
	}
	if host != "" && suggested != "" {
		r.dismissedTargets[strings.ToLower(strings.TrimSpace(host))+"|"+string(NormalizeEngineID(string(suggested)))] = true
	}
}

func loopKeyFor(runID, host string) string {
	r := strings.TrimSpace(runID)
	if r == "" {
		r = "default"
	}
	return r + "|" + strings.ToLower(strings.TrimSpace(host))
}

type pendingSwitchApproval struct {
	req EngineSwitchApprovalRequest
	ch  chan EngineSwitchApprovalDecision
}

// ListEngines returns platform-supported browser engines, their installation
// and runtime readiness, capabilities, limitations, default engine, switch
// policy, and remembered site preferences.
func (m *Manager) ListEngines(_ context.Context) EnginesStatus {
	settings := m.profiles.GetSettings()
	instStatus := m.installer.Status()

	m.mu.RLock()
	supported := slices.Clone(m.supportedEngines)
	defaultEng := settings.DefaultEngine
	if !slices.Contains(supported, defaultEng) && len(supported) > 0 {
		defaultEng = supported[0]
	}
	if defaultEng != "" && m.backends[defaultEng] == nil {
		for _, cand := range supported {
			if m.backends[cand] != nil {
				defaultEng = cand
				break
			}
		}
	}

	manifestSystemManaged := m.installer.Manifest().SystemManaged
	engines := make([]EngineInfo, 0, len(supported))
	for _, id := range supported {
		be := m.backends[id]
		isReady := m.backendReady[id]
		sysManaged := IsSystemManagedEngine(id)

		var (
			installed bool
			ready     bool
			state     EngineState
			version   string
		)
		if id == EngineWebKit {
			installed = be != nil
			ready = installed
			if isReady {
				state = EngineStateRunning
			} else if installed {
				state = EngineStateReady
			} else {
				state = EngineStateNotInstalled
			}
			version = "macOS WKWebView"
		} else {
			if manifestSystemManaged {
				sysManaged = true
			}
			if be == nil && manifestSystemManaged && m.backends[EngineChromium] != nil && id != EngineChromium {
				installed = false
				ready = false
				state = EngineStateNotInstalled
			} else {
				installed = instStatus.Installed || isReady
				ready = installed && be != nil
				state = instStatus.State
				if isReady && !isBusyEngineState(state) {
					state = EngineStateRunning
				} else if installed && state == EngineStateNotInstalled {
					state = EngineStateReady
				}
				version = instStatus.ChromiumVersion
				if version == "" {
					version = instStatus.Version
				}
			}
		}

		engines = append(engines, EngineInfo{
			ID:                  id,
			DisplayName:         EngineDisplayName(id),
			Installed:           installed,
			Ready:               ready,
			SystemManaged:       sysManaged,
			IsDefault:           id == defaultEng,
			Version:             version,
			State:               state,
			Capabilities:        CapabilitiesForEngine(id),
			Limitations:         LimitationsForEngine(id),
			UnavailableFeatures: UnavailableFeaturesForEngine(id),
		})
	}
	platform := m.goos + "/" + m.goarch
	m.mu.RUnlock()

	return EnginesStatus{
		Platform:          platform,
		DefaultEngine:     defaultEng,
		AgentSwitchPolicy: settings.AgentEngineSwitchPolicy,
		Engines:           engines,
		SitePreferences:   settings.SiteEnginePreferences,
	}
}

// GetTabDiagnostics returns the sanitized compatibility diagnostic history,
// suggestion state, remembered site choice, and dirty-form status for tabID
// (or the active tab when tabID is empty).
func (m *Manager) GetTabDiagnostics(ctx context.Context, tabID string) (TabDiagnostics, error) {
	if err := m.requirePluginEnabled(); err != nil {
		return TabDiagnostics{}, err
	}
	targetID := strings.TrimSpace(tabID)
	if targetID == "" {
		targetID = m.ActiveTabID()
	}
	if targetID == "" {
		return TabDiagnostics{}, NewError(model.ErrNotFound, "no active browser tab")
	}

	settings := m.profiles.GetSettings()

	m.mu.RLock()
	tab, ok := m.tabs[targetID]
	if !ok {
		m.mu.RUnlock()
		return TabDiagnostics{}, NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", targetID))
	}
	meta := m.tabMeta[targetID]
	tabEngine := tab.Engine
	tabURL := tab.URL
	var issues []DiagnosticEvent
	var suggested EngineID
	var dismissed bool
	if tab.CompatibilitySuggestion != nil {
		suggested = tab.CompatibilitySuggestion.SuggestedEngine
	}
	host := adblock.NormalizeHost(tabURL)
	if meta != nil {
		issues = make([]DiagnosticEvent, len(meta.diagnostics))
		copy(issues, meta.diagnostics)
		if suggested == "" {
			for i := len(meta.diagnostics) - 1; i >= 0; i-- {
				if cand := meta.diagnostics[i].SuggestedEngine; cand != "" && cand != tabEngine {
					suggested = cand
					break
				}
			}
		}
		if suggested != "" && host != "" {
			dismissed = meta.isDismissedTarget(host, suggested)
		}
	} else {
		issues = []DiagnosticEvent{}
	}
	m.mu.RUnlock()

	dirty, _ := m.probeDirtyForm(ctx, targetID)
	remembered := settings.SiteEnginePreferences[host]

	return TabDiagnostics{
		TabID:               targetID,
		Engine:              tabEngine,
		URL:                 RedactURL(tabURL),
		Issues:              issues,
		SuggestedEngine:     suggested,
		SuggestionDismissed: dismissed,
		RememberedEngine:    remembered,
		HasDirtyForm:        dirty.Dirty,
	}, nil
}

// DismissCompatibilitySuggestion dismisses the active compatibility banner on
// tabID for the current session. When remember is true, it also persists the
// tab's current engine as the remembered site preference for the tab's host.
func (m *Manager) DismissCompatibilitySuggestion(ctx context.Context, tabID string, remember bool) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	m.mu.Lock()
	tab, ok := m.tabs[tabID]
	if !ok {
		m.mu.Unlock()
		return NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}
	meta := m.tabMeta[tabID]
	curEngine := tab.Engine
	host := adblock.NormalizeHost(tab.URL)
	hadSuggestion := false
	if tab.CompatibilitySuggestion != nil {
		hadSuggestion = true
		s := tab.CompatibilitySuggestion
		if s.Host != "" {
			host = s.Host
		}
		if meta != nil {
			meta.markDismissed(host, s.IssueKind, s.SuggestedEngine)
		}
		tab.CompatibilitySuggestion = nil
		tab.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
		m.tabRevision++
	}
	m.mu.Unlock()

	if remember && host != "" {
		if err := m.SetSiteEnginePreference(ctx, host, curEngine); err != nil {
			return err
		}
	}
	if hadSuggestion {
		m.emitChanged(ChangedEvent{
			Operation: "tab_updated",
			TabID:     tabID,
			Engine:    curEngine,
		})
	}
	return nil
}

// SetSiteEnginePreference saves or removes (when engine is empty) a remembered
// per-host browser engine preference in BrowserSettings.
func (m *Manager) SetSiteEnginePreference(_ context.Context, host string, engine EngineID) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	normHost := adblock.NormalizeHost(host)
	if normHost == "" {
		return NewError(model.ErrValidation, "a valid host or http(s) URL is required")
	}

	next := m.profiles.GetSettings()
	if next.SiteEnginePreferences == nil {
		next.SiteEnginePreferences = map[string]EngineID{}
	}
	normEng := NormalizeEngineID(string(engine))
	if normEng == "" {
		delete(next.SiteEnginePreferences, normHost)
	} else {
		if !m.isEngineSupported(normEng) {
			return NewError(ErrEngineUnsupported, fmt.Sprintf("browser engine %q is not supported on this platform", engine))
		}
		next.SiteEnginePreferences[normHost] = normEng
	}
	if _, err := m.profiles.UpdateSettings(next); err != nil {
		return err
	}

	// Clear compatibility banners on open tabs whose host is now remembered for their active engine.
	if normEng != "" {
		var updatedTabs []string
		m.mu.Lock()
		for id, tab := range m.tabs {
			if tab.CompatibilitySuggestion != nil && adblock.NormalizeHost(tab.URL) == normHost && tab.Engine == normEng {
				tab.CompatibilitySuggestion = nil
				tab.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
				m.tabRevision++
				updatedTabs = append(updatedTabs, id)
			}
		}
		m.mu.Unlock()
		for _, id := range updatedTabs {
			m.emitChanged(ChangedEvent{Operation: "tab_updated", TabID: id, Engine: normEng})
		}
	}

	m.emitChanged(ChangedEvent{Operation: "settings_updated"})
	return nil
}

// ClearSiteEnginePreferences removes all remembered per-site engine choices.
func (m *Manager) ClearSiteEnginePreferences(_ context.Context) error {
	if err := m.requirePluginEnabled(); err != nil {
		return err
	}
	next := m.profiles.GetSettings()
	next.SiteEnginePreferences = map[string]EngineID{}
	if _, err := m.profiles.UpdateSettings(next); err != nil {
		return err
	}
	m.emitChanged(ChangedEvent{Operation: "settings_updated"})
	return nil
}

// SwitchTabEngine switches tabID to target engine using a prepare-before-swap
// state machine that preserves tab identity/URL/settings, enforces policy and
// dirty-form protection, invalidates stale refs, drops late callbacks from the
// outgoing instance, and rolls back cleanly on any target failure.
func (m *Manager) SwitchTabEngine(ctx context.Context, tabID string, target EngineID, opts SwitchOptions) (SwitchResult, error) {
	return m.switchTabEngineWithURL(ctx, tabID, target, "", opts)
}

func (m *Manager) switchTabEngineWithURL(ctx context.Context, tabID string, target EngineID, overrideURL string, opts SwitchOptions) (SwitchResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := m.requirePluginEnabled(); err != nil {
		return SwitchResult{}, err
	}
	if opts.FromAgent {
		if err := m.EnsureAIAccess(); err != nil {
			return SwitchResult{}, err
		}
		if err := m.SelectAgentTab(ctx, tabID); err != nil {
			return SwitchResult{}, err
		}
	} else if err := m.checkTabFile(ctx, tabID); err != nil {
		return SwitchResult{}, err
	}

	normTarget := NormalizeEngineID(string(target))
	if !m.isEngineSupported(normTarget) {
		return SwitchResult{}, NewError(ErrEngineUnsupported, fmt.Sprintf("browser engine %q is not supported on this platform", target))
	}
	if m.backendForEngine(normTarget) == nil {
		return SwitchResult{}, NewError(ErrEngineUnavailable, fmt.Sprintf("browser engine %q is not available", EngineDisplayName(normTarget)))
	}

	meta, err := m.getTabRuntime(tabID)
	if err != nil {
		return SwitchResult{}, err
	}

	// Serialize concurrent switches targeting the same tab while allowing
	// independent tabs to switch concurrently.
	meta.switchMu.Lock()
	defer meta.switchMu.Unlock()

	m.mu.RLock()
	tab, ok := m.tabs[tabID]
	if !ok {
		m.mu.RUnlock()
		return SwitchResult{}, NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}
	tabCopy := m.copyTabLocked(tab)
	m.mu.RUnlock()

	prevEngine := tabCopy.Engine
	rawURL := strings.TrimSpace(overrideURL)
	if rawURL == "" {
		rawURL = strings.TrimSpace(tabCopy.URL)
	}
	if rawURL == "" {
		rawURL = "about:blank"
	}
	targetURL, err := m.policy.ValidateNavigationURL(rawURL)
	if err != nil {
		return SwitchResult{}, err
	}
	host := adblock.NormalizeHost(targetURL)

	if prevEngine == normTarget {
		if opts.Remember && host != "" {
			if prefErr := m.SetSiteEnginePreference(ctx, host, normTarget); prefErr != nil {
				return SwitchResult{}, prefErr
			}
		}
		return SwitchResult{
			Tab:                 tabCopy,
			PreviousEngine:      prevEngine,
			Engine:              normTarget,
			Switched:            false,
			Capabilities:        CapabilitiesForEngine(normTarget),
			UnavailableFeatures: UnavailableFeaturesForEngine(normTarget),
			Limitations:         LimitationsForEngine(normTarget),
			Note:                "Tab is already using " + EngineDisplayName(normTarget),
		}, nil
	}

	settings := m.profiles.GetSettings()

	// Policy, site-preference, dismissal, and anti-loop checks for agent switches.
	if opts.FromAgent {
		if host != "" {
			if pref := settings.SiteEnginePreferences[host]; pref != "" && pref != normTarget {
				return SwitchResult{}, NewError(ErrPolicyDenied, fmt.Sprintf("site %q is locked to %s by a remembered user preference", host, EngineDisplayName(pref)))
			}
		}
		switch settings.AgentEngineSwitchPolicy {
		case AgentSwitchManual:
			return SwitchResult{}, NewError(ErrPolicyDenied, "agent engine switching is disabled by settings (manual only)")
		case AgentSwitchAsk:
			decision, appErr := m.requestEngineSwitchApproval(ctx, tabID, host, prevEngine, normTarget, opts.Reason, opts.RunID)
			if appErr != nil {
				return SwitchResult{}, appErr
			}
			if !decision.Approved {
				m.mu.Lock()
				if curMeta := m.tabMeta[tabID]; curMeta != nil {
					curMeta.markDismissed(host, "", normTarget)
				}
				if curTab := m.tabs[tabID]; curTab != nil && curTab.CompatibilitySuggestion != nil && curTab.CompatibilitySuggestion.SuggestedEngine == normTarget {
					curTab.CompatibilitySuggestion = nil
					m.tabRevision++
				}
				m.mu.Unlock()
				return SwitchResult{}, NewError(ErrApprovalDenied, fmt.Sprintf("user declined switching tab to %s", EngineDisplayName(normTarget)))
			}
			if decision.Remember {
				opts.Remember = true
			}
		case AgentSwitchAutomatic:
			m.mu.RLock()
			dismissed := meta.isDismissedTarget(host, normTarget)
			lKey := loopKeyFor(opts.RunID, host)
			switchCount := meta.agentSwitchCount[lKey]
			alreadyVisited := meta.agentVisitedEng[lKey][normTarget]
			m.mu.RUnlock()

			if dismissed {
				return SwitchResult{}, NewError(ErrPolicyDenied, fmt.Sprintf("user dismissed switching %q to %s for this session", host, EngineDisplayName(normTarget)))
			}
			if switchCount >= 1 {
				return SwitchResult{}, NewError(ErrSwitchLoop, "agent already switched browser engine once for this tab and host")
			}
			if alreadyVisited {
				return SwitchResult{}, NewError(ErrSwitchLoop, fmt.Sprintf("agent cannot switch back to previously visited engine %s on this host", EngineDisplayName(normTarget)))
			}
		default:
			return SwitchResult{}, NewError(ErrPolicyDenied, "unsupported agent engine switch policy")
		}
	}

	// Dirty form protection: never bypass for agents; users may pass Force: true.
	if opts.FromAgent || !opts.Force {
		dirty, _ := m.probeDirtyForm(ctx, tabID)
		if dirty.Dirty {
			dCopy := dirty
			return SwitchResult{
				Tab:                 tabCopy,
				PreviousEngine:      prevEngine,
				Engine:              prevEngine,
				Switched:            false,
				NeedsConfirmation:   true,
				DirtyForm:           &dCopy,
				Capabilities:        CapabilitiesForEngine(prevEngine),
				UnavailableFeatures: UnavailableFeaturesForEngine(prevEngine),
				Limitations:         LimitationsForEngine(prevEngine),
				Note:                "Unsaved form input on this page will be lost on reload.",
			}, NewError(ErrDirtyForm, "page has unsaved form input; switch requires confirmation")
		}
	}

	// Prepare-before-swap phase 1: lazily initialize target backend.
	newBackend, err := m.ensureEngineInitialized(ctx, normTarget)
	if err != nil {
		return SwitchResult{}, err
	}

	sessionDir, err := m.profiles.SessionDir()
	if err != nil {
		return SwitchResult{}, err
	}

	effectiveBounds := tabCopy.Bounds
	if effectiveBounds == nil {
		effectiveBounds = m.currentLastBounds()
	}
	newToken := uuid.NewString()

	// Prepare-before-swap phase 2: open target view HIDDEN using a fresh GET URL
	// (never replaying POST submissions).
	req := OpenTabRequest{
		CheckFile: func() error {
			_, _, bindErr := m.resolveBinding(context.Background(), tabCopy.ProjectID, tabCopy.DocumentID)
			return bindErr
		},
		TabID:         tabID,
		InstanceToken: newToken,
		ProfileDir:    sessionDir,
		URL:           targetURL,
		Zoom:          tabCopy.Zoom,
		Appearance:    tabCopy.Appearance,
		Viewport:      tabCopy.Viewport,
		Bounds:        effectiveBounds,
		Visible:       false,
	}
	backendState, err := newBackend.OpenTab(ctx, req)
	if err != nil {
		// Rollback: original tab on prevEngine remains completely intact and active.
		return SwitchResult{}, err
	}

	// Atomic commit under Manager.mu.
	var (
		oldBackend    Backend
		oldCDP        CDPProvider
		wasVisible    bool
		boundsToApply *ViewportRect
	)
	m.mu.Lock()
	if m.closed || !m.pluginEnabled {
		closed := m.closed
		m.mu.Unlock()
		_ = newBackend.CloseTab(ctx, tabID)
		if closed {
			return SwitchResult{}, NewError(model.ErrUnavailable, "browser manager is closed")
		}
		return SwitchResult{}, NewError(ErrPluginDisabled, "the Browser plugin is disabled")
	}
	liveTab, exists := m.tabs[tabID]
	if !exists {
		m.mu.Unlock()
		_ = newBackend.CloseTab(ctx, tabID)
		return SwitchResult{}, NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}

	oldBackend = m.backends[prevEngine]
	oldCDP = m.cdps[prevEngine]
	wasActive := m.activeTabID == tabID
	wasVisible = wasActive && !m.viewportHidden
	if m.lastBounds != nil {
		b := *m.lastBounds
		boundsToApply = &b
		liveTab.Bounds = &b
	} else if liveTab.Bounds != nil {
		b := *liveTab.Bounds
		boundsToApply = &b
	}

	liveTab.Engine = normTarget
	liveTab.EngineGeneration++
	liveTab.URL = firstNonEmpty(backendState.URL, targetURL)
	if backendState.Title != "" {
		liveTab.Title = backendState.Title
	}
	if !sameURLOrigin(tabCopy.URL, liveTab.URL) {
		liveTab.FaviconURL = backendState.FaviconURL
	}
	liveTab.Status = firstNavStatus(backendState.Status, NavStatusLoading)
	liveTab.CanGoBack = backendState.CanGoBack
	liveTab.CanGoForward = backendState.CanGoForward
	liveTab.Dialog = nil
	liveTab.LastError = ""
	liveTab.CompatibilitySuggestion = nil
	liveTab.Visible = wasVisible
	liveTab.UpdatedAt = time.Now().UTC().Format(time.RFC3339)

	meta.engine = normTarget
	meta.engineGeneration = liveTab.EngineGeneration
	meta.instanceToken = newToken
	meta.diagnostics = nil
	if opts.FromAgent {
		lKey := loopKeyFor(opts.RunID, host)
		meta.agentSwitchCount[lKey]++
		if meta.agentVisitedEng[lKey] == nil {
			meta.agentVisitedEng[lKey] = make(map[EngineID]bool)
		}
		meta.agentVisitedEng[lKey][prevEngine] = true
		meta.agentVisitedEng[lKey][normTarget] = true
	}
	m.tabRevision++
	m.mu.Unlock()

	// Unconditionally invalidate stale refs & bump epoch across engines.
	epoch := m.control.NextEpoch(tabID, "engine_switch")
	finalTab := m.mutateTab(tabID, func(t *TabState) {
		t.Epoch = epoch
	})

	// Handoff: hide outgoing view, resize/show incoming view, tear down old CDP & view.
	if oldBackend != nil {
		_ = oldBackend.SetVisible(ctx, tabID, false)
	}
	if tabCopy.Zoom != 0 && tabCopy.Zoom != 1.0 {
		_ = newBackend.SetZoom(ctx, tabID, tabCopy.Zoom)
	}
	if tabCopy.Muted {
		_ = newBackend.SetMuted(ctx, tabID, true)
	}
	if tabCopy.Appearance != "" && tabCopy.Appearance != AppearanceSystem {
		_ = newBackend.SetAppearance(ctx, tabID, tabCopy.Appearance)
	}
	if boundsToApply != nil {
		_ = newBackend.SetBounds(ctx, tabID, *boundsToApply)
	}
	if wasVisible {
		_ = m.syncTabVisibility(ctx, tabID)
	}

	if oldCDP != nil {
		_ = oldCDP.CloseTab(tabID)
	}
	if oldBackend != nil {
		_ = oldBackend.CloseTab(ctx, tabID)
	}
	m.cancelBlockedCountTimer(tabID)
	m.adblock.ResetTab(tabID)

	if opts.Remember && host != "" {
		_ = m.SetSiteEnginePreference(ctx, host, normTarget)
	}

	m.syncTabOverlayAndCosmeticAsync(tabID, finalTab.URL)

	var agentProject string
	if opts.FromAgent {
		agentProject = finalTab.ProjectID
	}
	m.emitChanged(ChangedEvent{
		AgentProjectID: agentProject,
		Operation:      "tab_engine_switched",
		TabID:          tabID,
		Epoch:          epoch,
		Engine:         normTarget,
	})

	return SwitchResult{
		Tab:                 finalTab,
		PreviousEngine:      prevEngine,
		Engine:              normTarget,
		Switched:            true,
		Capabilities:        CapabilitiesForEngine(normTarget),
		UnavailableFeatures: UnavailableFeaturesForEngine(normTarget),
		Limitations:         LimitationsForEngine(normTarget),
	}, nil
}

// RespondEngineSwitchRequest delivers the user's decision for a pending
// Ask-first agent engine switch request.
func (m *Manager) RespondEngineSwitchRequest(requestID string, decision EngineSwitchApprovalDecision) error {
	id := strings.TrimSpace(requestID)
	if id == "" {
		return NewError(model.ErrValidation, "requestId is required")
	}
	m.approvalMu.Lock()
	pending, ok := m.pendingApprovals[id]
	if ok {
		delete(m.pendingApprovals, id)
	}
	m.approvalMu.Unlock()
	if !ok || pending == nil {
		return NewError(model.ErrNotFound, fmt.Sprintf("engine switch approval request %q not found", id))
	}
	select {
	case pending.ch <- decision:
	default:
	}
	return nil
}

func (m *Manager) requestEngineSwitchApproval(ctx context.Context, tabID, host string, currentEngine, targetEngine EngineID, reason, runID string) (EngineSwitchApprovalDecision, error) {
	m.mu.RLock()
	listener := m.onSwitchRequest
	timeout := m.approvalTimeout
	m.mu.RUnlock()

	if listener == nil {
		return EngineSwitchApprovalDecision{}, NewError(ErrApprovalRequired, "engine switch requires user confirmation, but no approval handler is attached")
	}
	if timeout <= 0 {
		timeout = defaultSwitchApprovalTimeout
	}

	req := EngineSwitchApprovalRequest{
		RequestID:     "sw-" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12],
		TabID:         tabID,
		Host:          host,
		CurrentEngine: currentEngine,
		TargetEngine:  targetEngine,
		Reason:        SanitizeDiagnosticSummary(reason),
		RunID:         strings.TrimSpace(runID),
		CreatedAt:     time.Now().UTC().Format(time.RFC3339),
	}
	ch := make(chan EngineSwitchApprovalDecision, 1)

	m.approvalMu.Lock()
	if m.pendingApprovals == nil {
		m.pendingApprovals = make(map[string]*pendingSwitchApproval)
	}
	m.pendingApprovals[req.RequestID] = &pendingSwitchApproval{req: req, ch: ch}
	m.approvalMu.Unlock()

	defer func() {
		m.approvalMu.Lock()
		delete(m.pendingApprovals, req.RequestID)
		m.approvalMu.Unlock()
	}()

	listener(req)
	m.emitChanged(ChangedEvent{
		Operation: "switch_request",
		TabID:     tabID,
		Engine:    targetEngine,
		RequestID: req.RequestID,
	})

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case decision := <-ch:
		return decision, nil
	case <-timer.C:
		return EngineSwitchApprovalDecision{}, NewError(ErrApprovalDenied, "engine switch approval timed out")
	case <-ctx.Done():
		return EngineSwitchApprovalDecision{}, NewError(ErrApprovalDenied, "engine switch approval canceled")
	}
}

func (m *Manager) cancelAllPendingApprovals() {
	m.approvalMu.Lock()
	pending := m.pendingApprovals
	m.pendingApprovals = make(map[string]*pendingSwitchApproval)
	m.approvalMu.Unlock()

	for _, item := range pending {
		if item != nil {
			select {
			case item.ch <- EngineSwitchApprovalDecision{Approved: false}:
			default:
			}
		}
	}
}

func (m *Manager) probeDirtyForm(ctx context.Context, tabID string) (DirtyFormState, error) {
	route, err := m.resolveTabRoute(tabID)
	if err != nil || route.backend == nil || !m.isEngineReady(route.engine) {
		return DirtyFormState{}, nil
	}
	probeCtx, cancel := context.WithTimeout(ctx, dirtyFormProbeTimeout)
	defer cancel()

	if dfp, ok := route.backend.(DirtyFormProbeBackend); ok {
		st, pErr := dfp.CheckDirtyForm(probeCtx, tabID)
		if pErr == nil {
			return st, nil
		}
	}
	if cdp, endpoint, _ := m.resolveTabCDP(probeCtx, tabID); cdp != nil && endpoint != "" {
		if cdpDirty, ok := cdp.(CDPDirtyFormProvider); ok {
			st, pErr := cdpDirty.CheckDirtyForm(probeCtx, endpoint, tabID)
			if pErr == nil {
				return st, nil
			}
		}
	}
	return DirtyFormState{}, nil
}

func (m *Manager) handleDiagnosticEvent(engine EngineID, tabID, instanceToken string, ev DiagnosticEvent) {
	if strings.TrimSpace(tabID) == "" {
		return
	}
	sanitized := SanitizeDiagnosticEvent(ev)
	if !IsKnownDiagnosticKind(sanitized.Kind) {
		return
	}

	settings := m.profiles.GetSettings()

	var (
		onDiag            func(string, DiagnosticEvent)
		suggestionUpdated bool
		activeEngine      EngineID
	)

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	tab, ok := m.tabs[tabID]
	meta := m.tabMeta[tabID]
	if !ok || meta == nil || !metaMatches(meta, engine, instanceToken) {
		m.mu.Unlock()
		return
	}
	activeEngine = tab.Engine
	alternates := m.availableAlternateEnginesLocked(activeEngine)
	if sanitized.SuggestedEngine == "" || sanitized.SuggestedEngine == activeEngine || !slices.Contains(alternates, sanitized.SuggestedEngine) {
		sanitized.SuggestedEngine = SuggestedEngineForDiagnostic(activeEngine, sanitized, alternates)
	}
	meta.recordDiagnostic(sanitized)

	if settings.AgentEngineSwitchPolicy == AgentSwitchAutomatic &&
		sanitized.SuggestedEngine != "" &&
		sanitized.SuggestedEngine != activeEngine {
		host := adblock.NormalizeHost(tab.URL)
		if host == "" {
			host = adblock.NormalizeHost(sanitized.MediaOrigin)
		}
		remembered := settings.SiteEnginePreferences[host]
		if remembered != activeEngine && !meta.isDismissed(host, sanitized.Kind, sanitized.SuggestedEngine) {
			if suggestion := BuildCompatibilitySuggestion(host, activeEngine, sanitized, alternates); suggestion != nil {
				tab.CompatibilitySuggestion = suggestion
				tab.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
				m.tabRevision++
				suggestionUpdated = true
			}
		}
	}
	onDiag = m.onDiagnostic
	m.mu.Unlock()

	if onDiag != nil {
		onDiag(tabID, sanitized)
	}
	if suggestionUpdated {
		m.emitChanged(ChangedEvent{
			Operation: "tab_updated",
			TabID:     tabID,
			Engine:    activeEngine,
		})
	}
}

func (m *Manager) availableAlternateEnginesLocked(current EngineID) []EngineID {
	var out []EngineID
	for _, id := range m.supportedEngines {
		if id == current {
			continue
		}
		if m.backends[id] != nil {
			out = append(out, id)
		}
	}
	return out
}

func metaMatches(meta *tabRuntime, engine EngineID, instanceToken string) bool {
	if meta == nil {
		return false
	}
	if engine != "" && meta.engine != "" && engine != meta.engine {
		return false
	}
	if instanceToken != "" && meta.instanceToken != "" && instanceToken != meta.instanceToken {
		return false
	}
	return true
}
