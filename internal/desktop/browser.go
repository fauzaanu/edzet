package desktop

import (
	"context"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"edzet/internal/browser"
	"edzet/internal/model"
)

// Fine-grained Wails event names consumed by frontend/src/lib/api/browser.ts.
const (
	BrowserStatusEvent     = "browser:status"
	BrowserProgressEvent   = "browser:progress"
	BrowserTabsEvent       = "browser:tabs"
	BrowserTabUpdatedEvent = "browser:tab_updated"
	BrowserFindResultEvent = "browser:find_result"
	BrowserProfilesEvent   = "browser:profiles"
	BrowserSettingsEvent   = "browser:settings"
)

// BrowserEngineProgress matches BrowserEngineProgress in frontend/src/lib/api/browser.ts.
type BrowserEngineProgress struct {
	Stage           string `json:"stage"`
	DownloadedBytes int64  `json:"downloadedBytes"`
	TotalBytes      int64  `json:"totalBytes"`
	Percent         int    `json:"percent"`
	Message         string `json:"message,omitempty"`
}

// BrowserDiskUsage matches BrowserDiskUsage in frontend/src/lib/api/browser.ts.
type BrowserDiskUsage struct {
	EngineBytes   int64 `json:"engineBytes"`
	ProfilesBytes int64 `json:"profilesBytes"`
	TotalBytes    int64 `json:"totalBytes"`
	ProfileCount  int   `json:"profileCount,omitempty"`
}

// BrowserEngineStatus matches BrowserEngineStatus in frontend/src/lib/api/browser.ts.
type BrowserEngineStatus struct {
	State             string                 `json:"state"`
	Installed         bool                   `json:"installed"`
	Version           string                 `json:"version"`
	LatestVersion     string                 `json:"latestVersion,omitempty"`
	UpdateAvailable   bool                   `json:"updateAvailable,omitempty"`
	DownloadSizeBytes int64                  `json:"downloadSizeBytes"`
	SHA256            string                 `json:"sha256,omitempty"`
	InstallPath       string                 `json:"installPath,omitempty"`
	DiskUsage         BrowserDiskUsage       `json:"diskUsage"`
	Progress          *BrowserEngineProgress `json:"progress"`
	Error             string                 `json:"error,omitempty"`
	VerifiedAt        string                 `json:"verifiedAt,omitempty"`
}

// BrowserVerifyResult matches BrowserVerifyResult in frontend/src/lib/api/browser.ts.
type BrowserVerifyResult struct {
	OK           bool   `json:"ok"`
	CheckedFiles int    `json:"checkedFiles"`
	Message      string `json:"message"`
	Error        string `json:"error,omitempty"`
}

// BrowserProfile matches BrowserProfile in frontend/src/lib/api/browser.ts.
type BrowserProfile struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	SizeBytes int64  `json:"sizeBytes,omitempty"`
	CreatedAt string `json:"createdAt,omitempty"`
}

// BrowserTab matches BrowserTab in frontend/src/lib/api/browser.ts.
type BrowserTab struct {
	ID             string  `json:"id"`
	ProfileID      string  `json:"profileId"`
	Title          string  `json:"title"`
	URL            string  `json:"url"`
	FaviconURL     string  `json:"faviconUrl,omitempty"`
	Loading        bool    `json:"loading"`
	CanGoBack      bool    `json:"canGoBack"`
	CanGoForward   bool    `json:"canGoForward"`
	ZoomFactor     float64 `json:"zoomFactor"`
	Muted          bool    `json:"muted"`
	Audible        bool    `json:"audible"`
	Appearance     string  `json:"appearance"`
	ViewportPreset string  `json:"viewportPreset"`
	Controller     string  `json:"controller"`
	AgentOwned     bool    `json:"agentOwned,omitempty"`
	AgentLabel     string  `json:"agentLabel,omitempty"`
	Crashed        bool    `json:"crashed"`
	CrashReason    string  `json:"crashReason,omitempty"`
}

// BrowserTabList matches BrowserTabList in frontend/src/lib/api/browser.ts.
type BrowserTabList struct {
	Tabs        []BrowserTab `json:"tabs"`
	ActiveTabID *string      `json:"activeTabId"`
}

// BrowserSettings matches BrowserSettings in frontend/src/lib/api/browser.ts.
type BrowserSettings struct {
	SearchEngine          string  `json:"searchEngine"`
	CustomSearchURL       string  `json:"customSearchUrl,omitempty"`
	DefaultZoom           float64 `json:"defaultZoom"`
	DefaultAppearance     string  `json:"defaultAppearance"`
	DefaultViewportPreset string  `json:"defaultViewportPreset"`
	AIAccessEnabled       bool    `json:"aiAccessEnabled"`
	DefaultProfileID      string  `json:"defaultProfileId"`
}

// BrowserSettingsPatch matches Partial<BrowserSettings> in frontend/src/lib/api/browser.ts.
type BrowserSettingsPatch struct {
	SearchEngine          *string  `json:"searchEngine,omitempty"`
	CustomSearchURL       *string  `json:"customSearchUrl,omitempty"`
	DefaultZoom           *float64 `json:"defaultZoom,omitempty"`
	DefaultAppearance     *string  `json:"defaultAppearance,omitempty"`
	DefaultViewportPreset *string  `json:"defaultViewportPreset,omitempty"`
	AIAccessEnabled       *bool    `json:"aiAccessEnabled,omitempty"`
	DefaultProfileID      *string  `json:"defaultProfileId,omitempty"`
}

// BrowserViewportRect matches BrowserViewportRect in frontend/src/lib/api/browser.ts.
type BrowserViewportRect struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
	DPR    float64 `json:"dpr"`
}

// BrowserFindOptions matches BrowserFindOptions in frontend/src/lib/api/browser.ts.
type BrowserFindOptions struct {
	Forward   *bool `json:"forward,omitempty"`
	FindNext  bool  `json:"findNext,omitempty"`
	MatchCase bool  `json:"matchCase,omitempty"`
}

// BrowserFindResult matches BrowserFindResult in frontend/src/lib/api/browser.ts.
type BrowserFindResult struct {
	TabID              string `json:"tabId,omitempty"`
	Query              string `json:"query"`
	ActiveMatchOrdinal int    `json:"activeMatchOrdinal"`
	Matches            int    `json:"matches"`
	FinalUpdate        bool   `json:"finalUpdate"`
}

// BrowserOpenTabOptions matches OpenTabOptions in frontend/src/lib/api/browser.ts.
type BrowserOpenTabOptions struct {
	URL       string `json:"url,omitempty"`
	ProfileID string `json:"profileId,omitempty"`
	Activate  *bool  `json:"activate,omitempty"`
}

// BrowserService exposes Edzet's built-in Chromium browser to the desktop
// webview, strictly behind CoreGate.
type BrowserService struct {
	core
	manager *browser.Manager

	mu              sync.RWMutex
	lastBounds      *browser.ViewportRect
	verifiedAt      string
	useCustomSearch bool
	customSearchURL string
	agentOwned      map[string]string
}

// NewBrowserService constructs a BrowserService bound behind gate.
func NewBrowserService(gate *CoreGate, manager *browser.Manager) *BrowserService {
	return &BrowserService{
		core:       core{gate},
		manager:    manager,
		agentOwned: make(map[string]string),
	}
}

func (s *BrowserService) requireManager() (*browser.Manager, error) {
	if s.manager == nil {
		return nil, &model.Error{Code: model.ErrUnavailable, Message: "Edzet Browser is not available on this platform"}
	}
	return s.manager, nil
}

// GetStatus returns the current on-demand browser engine status and disk usage.
func (s *BrowserService) GetStatus(ctx context.Context) (BrowserEngineStatus, error) {
	if err := s.check(ctx); err != nil {
		return BrowserEngineStatus{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return BrowserEngineStatus{}, err
	}
	return s.buildStatus(mgr), nil
}

// InstallEngine downloads, SHA-256 verifies, and installs the pinned Chromium
// runtime on demand.
func (s *BrowserService) InstallEngine(ctx context.Context) (BrowserEngineStatus, error) {
	if err := s.check(ctx); err != nil {
		return BrowserEngineStatus{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return BrowserEngineStatus{}, err
	}
	_, err = mgr.InstallEngine(ctx)
	status := s.buildStatus(mgr)
	if err != nil {
		return status, err
	}
	return status, nil
}

// CancelInstall cancels an active browser runtime download.
func (s *BrowserService) CancelInstall(ctx context.Context) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return err
	}
	mgr.CancelEngineInstall()
	return nil
}

// VerifyEngine validates the installed browser runtime manifest and binaries.
func (s *BrowserService) VerifyEngine(ctx context.Context) (BrowserVerifyResult, error) {
	if err := s.check(ctx); err != nil {
		return BrowserVerifyResult{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return BrowserVerifyResult{}, err
	}
	if verifyErr := mgr.Installer().VerifyIntegrity(); verifyErr != nil {
		return BrowserVerifyResult{
			OK:           false,
			CheckedFiles: 0,
			Message:      "Browser engine verification failed.",
			Error:        browser.RedactError(verifyErr),
		}, nil
	}
	s.mu.Lock()
	s.verifiedAt = time.Now().UTC().Format(time.RFC3339)
	s.mu.Unlock()
	return BrowserVerifyResult{
		OK:           true,
		CheckedFiles: 3,
		Message:      "Browser engine integrity verified.",
	}, nil
}

// UpdateEngine installs or updates the pinned browser runtime.
func (s *BrowserService) UpdateEngine(ctx context.Context) (BrowserEngineStatus, error) {
	if err := s.check(ctx); err != nil {
		return BrowserEngineStatus{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return BrowserEngineStatus{}, err
	}
	_, err = mgr.InstallEngine(ctx)
	status := s.buildStatus(mgr)
	if err != nil {
		return status, err
	}
	return status, nil
}

// UninstallEngine stops active browser tabs, removes the runtime binaries, and
// deletes user profiles only when deleteProfiles is true.
func (s *BrowserService) UninstallEngine(ctx context.Context, deleteProfiles bool) (BrowserEngineStatus, error) {
	if err := s.check(ctx); err != nil {
		return BrowserEngineStatus{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return BrowserEngineStatus{}, err
	}
	if err := mgr.UninstallEngine(ctx, deleteProfiles); err != nil {
		return s.buildStatus(mgr), err
	}
	s.mu.Lock()
	s.verifiedAt = ""
	s.agentOwned = make(map[string]string)
	s.mu.Unlock()
	return s.buildStatus(mgr), nil
}

// ListTabs returns all open tabs and the active tab ID.
func (s *BrowserService) ListTabs(ctx context.Context) (BrowserTabList, error) {
	if err := s.check(ctx); err != nil {
		return BrowserTabList{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return BrowserTabList{}, err
	}
	return s.buildTabList(mgr), nil
}

// OpenTab opens a new browser tab.
func (s *BrowserService) OpenTab(ctx context.Context, options BrowserOpenTabOptions) (BrowserTab, error) {
	if err := s.check(ctx); err != nil {
		return BrowserTab{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return BrowserTab{}, err
	}

	s.mu.RLock()
	var bounds *browser.ViewportRect
	if s.lastBounds != nil {
		b := *s.lastBounds
		bounds = &b
	}
	s.mu.RUnlock()

	targetURL := strings.TrimSpace(options.URL)
	if targetURL != "" {
		normalized, normErr := s.normalizeAddressInput(mgr, targetURL)
		if normErr != nil {
			return BrowserTab{}, normErr
		}
		targetURL = normalized
	}

	background := options.Activate != nil && !*options.Activate
	tab, err := mgr.OpenTab(ctx, browser.OpenTabOptions{
		ProfileID:  options.ProfileID,
		URL:        targetURL,
		Background: background,
		Bounds:     bounds,
	})
	if err != nil {
		return BrowserTab{}, err
	}
	return s.mapTab(tab), nil
}

// CloseTab closes tabID.
func (s *BrowserService) CloseTab(ctx context.Context, tabID string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return err
	}
	if err := mgr.CloseTab(ctx, tabID); err != nil {
		return err
	}
	s.mu.Lock()
	delete(s.agentOwned, tabID)
	s.mu.Unlock()
	return nil
}

// ActivateTab switches the active visible browser tab to tabID.
func (s *BrowserService) ActivateTab(ctx context.Context, tabID string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return err
	}
	_, err = mgr.SetActiveTab(ctx, tabID)
	return err
}

// Navigate resolves address-bar input (URL or search query) and navigates tabID.
func (s *BrowserService) Navigate(ctx context.Context, tabID, input string) (BrowserTab, error) {
	if err := s.check(ctx); err != nil {
		return BrowserTab{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return BrowserTab{}, err
	}
	normalized, err := s.normalizeAddressInput(mgr, input)
	if err != nil {
		return BrowserTab{}, err
	}
	tab, err := mgr.Navigate(ctx, tabID, normalized)
	if err != nil {
		return BrowserTab{}, err
	}
	return s.mapTab(tab), nil
}

// GoBack navigates tabID backward in history.
func (s *BrowserService) GoBack(ctx context.Context, tabID string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return err
	}
	return mgr.GoBack(ctx, tabID)
}

// GoForward navigates tabID forward in history.
func (s *BrowserService) GoForward(ctx context.Context, tabID string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return err
	}
	return mgr.GoForward(ctx, tabID)
}

// Reload reloads tabID, bypassing cache when ignoreCache is true.
func (s *BrowserService) Reload(ctx context.Context, tabID string, ignoreCache bool) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return err
	}
	return mgr.Reload(ctx, tabID, ignoreCache)
}

// Stop halts an active page load in tabID.
func (s *BrowserService) Stop(ctx context.Context, tabID string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return err
	}
	return mgr.Stop(ctx, tabID)
}

// SetZoom updates the zoom factor of tabID.
func (s *BrowserService) SetZoom(ctx context.Context, tabID string, zoomFactor float64) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return err
	}
	return mgr.SetZoom(ctx, tabID, zoomFactor)
}

// SetMuted mutes or unmutes tabID.
func (s *BrowserService) SetMuted(ctx context.Context, tabID string, muted bool) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return err
	}
	return mgr.SetMuted(ctx, tabID, muted)
}

// SetAppearance updates preferred color-scheme emulation for tabID.
func (s *BrowserService) SetAppearance(ctx context.Context, tabID, appearance string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return err
	}
	return mgr.SetAppearance(ctx, tabID, browser.Appearance(strings.ToLower(strings.TrimSpace(appearance))))
}

// SetViewport applies a named viewport preset to tabID.
func (s *BrowserService) SetViewport(ctx context.Context, tabID, preset string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return err
	}
	return mgr.SetViewport(ctx, tabID, viewportSettingFromPreset(preset))
}

// FindInPage searches for query within tabID.
func (s *BrowserService) FindInPage(ctx context.Context, tabID, query string, options BrowserFindOptions) (BrowserFindResult, error) {
	if err := s.check(ctx); err != nil {
		return BrowserFindResult{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return BrowserFindResult{}, err
	}
	forward := true
	if options.Forward != nil {
		forward = *options.Forward
	}
	res, err := mgr.FindInPage(ctx, tabID, query, forward, options.MatchCase)
	if err != nil {
		return BrowserFindResult{}, err
	}
	return BrowserFindResult{
		TabID:              tabID,
		Query:              query,
		ActiveMatchOrdinal: res.ActiveMatch,
		Matches:            res.Count,
		FinalUpdate:        res.Final,
	}, nil
}

// StopFindInPage clears an active in-page search on tabID.
func (s *BrowserService) StopFindInPage(ctx context.Context, tabID string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return err
	}
	if _, err := mgr.GetTab(tabID); err != nil {
		return nil
	}
	_, _ = mgr.FindInPage(ctx, tabID, "", true, false)
	return nil
}

// SyncBounds updates the native browser child-view bounds for the active tab.
func (s *BrowserService) SyncBounds(ctx context.Context, rect BrowserViewportRect) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return err
	}
	bounds := browser.ViewportRect{
		X:                 rect.X,
		Y:                 rect.Y,
		Width:             rect.Width,
		Height:            rect.Height,
		DeviceScaleFactor: rect.DPR,
	}
	s.mu.Lock()
	b := bounds
	s.lastBounds = &b
	s.mu.Unlock()

	activeID := mgr.ActiveTabID()
	if activeID == "" {
		return nil
	}
	return mgr.SetBounds(ctx, activeID, bounds)
}

// SetViewportVisible shows or hides the native browser child view for the active tab.
func (s *BrowserService) SetViewportVisible(ctx context.Context, visible bool) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return err
	}
	activeID := mgr.ActiveTabID()
	if activeID == "" {
		return nil
	}
	return mgr.SetVisible(ctx, activeID, visible)
}

// TakeControl transfers tab ownership to the human user and invalidates AI refs.
func (s *BrowserService) TakeControl(ctx context.Context, tabID string) (BrowserTab, error) {
	if err := s.check(ctx); err != nil {
		return BrowserTab{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return BrowserTab{}, err
	}
	if before, err := mgr.GetTab(tabID); err == nil {
		if before.Controller == browser.ControllerAgent || before.AgentID != "" {
			s.recordAgentOwner(tabID, before.AgentID)
		}
	}
	tab, err := mgr.TakeControl(tabID)
	if err != nil {
		return BrowserTab{}, err
	}
	return s.mapTab(tab), nil
}

// HandBack releases human control on tabID so an AI agent may resume driving it.
func (s *BrowserService) HandBack(ctx context.Context, tabID string) (BrowserTab, error) {
	if err := s.check(ctx); err != nil {
		return BrowserTab{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return BrowserTab{}, err
	}
	tab, err := mgr.HandBack(tabID)
	if err != nil {
		return BrowserTab{}, err
	}
	return s.mapTab(tab), nil
}

// ListProfiles lists the built-in and custom browser profiles.
func (s *BrowserService) ListProfiles(ctx context.Context) ([]BrowserProfile, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return nil, err
	}
	return s.buildProfiles(mgr), nil
}

// CreateProfile creates a new persistent named browser profile.
func (s *BrowserService) CreateProfile(ctx context.Context, name string) (BrowserProfile, error) {
	if err := s.check(ctx); err != nil {
		return BrowserProfile{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return BrowserProfile{}, err
	}
	prof, err := mgr.CreateProfile(name)
	if err != nil {
		return BrowserProfile{}, err
	}
	return s.mapProfile(mgr, prof), nil
}

// DeleteProfile deletes a custom browser profile and closes its open tabs.
func (s *BrowserService) DeleteProfile(ctx context.Context, profileID string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return err
	}
	return mgr.DeleteProfile(ctx, profileID)
}

// ClearProfileData wipes stored cookies, cache, and site data for profileID.
func (s *BrowserService) ClearProfileData(ctx context.Context, profileID string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return err
	}
	return mgr.ClearProfileData(ctx, profileID)
}

// GetSettings returns the current browser defaults and AI access preference.
func (s *BrowserService) GetSettings(ctx context.Context) (BrowserSettings, error) {
	if err := s.check(ctx); err != nil {
		return BrowserSettings{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return BrowserSettings{}, err
	}
	return s.buildSettings(mgr), nil
}

// UpdateSettings applies a partial update to browser defaults and persists it.
func (s *BrowserService) UpdateSettings(ctx context.Context, patch BrowserSettingsPatch) (BrowserSettings, error) {
	if err := s.check(ctx); err != nil {
		return BrowserSettings{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return BrowserSettings{}, err
	}

	next := mgr.GetSettings()
	s.mu.RLock()
	useCustom := s.useCustomSearch
	customURL := s.customSearchURL
	s.mu.RUnlock()

	if patch.SearchEngine != nil {
		se := strings.ToLower(strings.TrimSpace(*patch.SearchEngine))
		if se == "custom" {
			useCustom = true
		} else {
			useCustom = false
			next.SearchEngine = browser.SearchEngine(se)
		}
	}
	if patch.CustomSearchURL != nil {
		customURL = strings.TrimSpace(*patch.CustomSearchURL)
	}
	if patch.DefaultZoom != nil {
		next.DefaultZoom = *patch.DefaultZoom
	}
	if patch.DefaultAppearance != nil {
		next.DefaultAppearance = browser.Appearance(strings.ToLower(strings.TrimSpace(*patch.DefaultAppearance)))
	}
	if patch.DefaultViewportPreset != nil {
		next.DefaultViewport = viewportSettingFromPreset(*patch.DefaultViewportPreset)
	}
	if patch.AIAccessEnabled != nil {
		next.AllowAIAccess = *patch.AIAccessEnabled
	}
	if patch.DefaultProfileID != nil {
		next.DefaultProfileID = strings.TrimSpace(*patch.DefaultProfileID)
	}

	s.mu.Lock()
	prevUseCustom := s.useCustomSearch
	prevCustomURL := s.customSearchURL
	s.useCustomSearch = useCustom
	s.customSearchURL = customURL
	s.mu.Unlock()

	if _, err := mgr.UpdateSettings(next); err != nil {
		s.mu.Lock()
		s.useCustomSearch = prevUseCustom
		s.customSearchURL = prevCustomURL
		s.mu.Unlock()
		return BrowserSettings{}, err
	}

	return s.buildSettings(mgr), nil
}

// MapBrowserEngineProgress converts a domain EngineProgress to the frontend's
// BrowserEngineProgress event shape.
func MapBrowserEngineProgress(p browser.EngineProgress) BrowserEngineProgress {
	msg := p.Message
	if msg == "" && p.Error != "" {
		msg = p.Error
	}
	return BrowserEngineProgress{
		Stage:           mapEngineState(p.Stage),
		DownloadedBytes: p.DownloadedBytes,
		TotalBytes:      p.TotalBytes,
		Percent:         p.Percent,
		Message:         msg,
	}
}

// EmitBrowserChangedEvents translates a domain browser:changed event into the
// fine-grained Wails events listened to by frontend/src/lib/api/browser.ts.
func EmitBrowserChangedEvents(s *BrowserService, ev browser.ChangedEvent, emit func(name string, payload any)) {
	if s == nil || s.manager == nil || emit == nil {
		return
	}
	switch ev.Operation {
	case "engine_changed", "plugin_toggled":
		if ev.Operation == "engine_changed" && ev.EngineState == browser.EngineStateNotInstalled {
			s.mu.Lock()
			s.verifiedAt = ""
			s.agentOwned = make(map[string]string)
			s.mu.Unlock()
		}
		emit(BrowserStatusEvent, s.buildStatus(s.manager))
		emit(BrowserTabsEvent, s.buildTabList(s.manager))
		if ev.Operation == "engine_changed" {
			emit(BrowserProfilesEvent, s.buildProfiles(s.manager))
		}
	case "tab_opened", "tab_closed", "tab_activated":
		if ev.Operation == "tab_closed" && ev.TabID != "" {
			s.mu.Lock()
			delete(s.agentOwned, ev.TabID)
			s.mu.Unlock()
		}
		emit(BrowserTabsEvent, s.buildTabList(s.manager))
	case "tab_updated", "control_changed":
		if ev.TabID != "" {
			if tab, err := s.manager.GetTab(ev.TabID); err == nil {
				emit(BrowserTabUpdatedEvent, s.mapTab(tab))
				return
			}
		}
		emit(BrowserTabsEvent, s.buildTabList(s.manager))
	case "profile_created", "profile_deleted", "profile_cleared":
		emit(BrowserProfilesEvent, s.buildProfiles(s.manager))
		emit(BrowserStatusEvent, s.buildStatus(s.manager))
	case "settings_updated":
		emit(BrowserSettingsEvent, s.buildSettings(s.manager))
	}
}

func (s *BrowserService) buildStatus(mgr *browser.Manager) BrowserEngineStatus {
	st := mgr.EngineStatus()
	manifest := mgr.Installer().Manifest()
	profiles := mgr.ListProfiles()

	s.mu.RLock()
	verifiedAt := s.verifiedAt
	s.mu.RUnlock()

	state := mapEngineState(st.State)
	var progress *BrowserEngineProgress
	if st.State == browser.EngineStateDownloading ||
		st.State == browser.EngineStateVerifying ||
		st.State == browser.EngineStateExtracting {
		mapped := MapBrowserEngineProgress(st.Progress)
		progress = &mapped
	}

	return BrowserEngineStatus{
		State:             state,
		Installed:         st.Installed,
		Version:           st.Version,
		LatestVersion:     manifest.CEFVersion,
		UpdateAvailable:   false,
		DownloadSizeBytes: manifest.Size,
		SHA256:            manifest.SHA256,
		InstallPath:       st.InstallDir,
		DiskUsage: BrowserDiskUsage{
			EngineBytes:   st.EngineBytes,
			ProfilesBytes: st.ProfilesBytes,
			TotalBytes:    st.EngineBytes + st.ProfilesBytes,
			ProfileCount:  len(profiles),
		},
		Progress:   progress,
		Error:      st.Error,
		VerifiedAt: verifiedAt,
	}
}

func (s *BrowserService) buildTabList(mgr *browser.Manager) BrowserTabList {
	rawTabs := mgr.ListTabs()
	tabs := make([]BrowserTab, 0, len(rawTabs))
	for _, t := range rawTabs {
		tabs = append(tabs, s.mapTab(t))
	}
	var active *string
	if id := mgr.ActiveTabID(); id != "" {
		active = &id
	}
	return BrowserTabList{
		Tabs:        tabs,
		ActiveTabID: active,
	}
}

func (s *BrowserService) mapTab(t browser.TabState) BrowserTab {
	if t.Controller == browser.ControllerAgent || t.AgentID != "" {
		s.recordAgentOwner(t.ID, t.AgentID)
	}
	s.mu.RLock()
	rememberedAgent, wasAgentOwned := s.agentOwned[t.ID]
	s.mu.RUnlock()

	controller := "human"
	if t.Controller == browser.ControllerAgent || (t.Controller == browser.ControllerNone && wasAgentOwned) {
		controller = "ai"
	}
	agentLabel := t.AgentID
	if agentLabel == "" {
		agentLabel = rememberedAgent
	}
	agentOwned := t.Controller == browser.ControllerAgent || t.AgentID != "" || wasAgentOwned

	zoom := t.Zoom
	if zoom <= 0 {
		zoom = 1.0
	}
	appearance := string(t.Appearance)
	if appearance == "" {
		appearance = string(browser.AppearanceSystem)
	}
	preset := t.Viewport.Preset
	if preset == "" {
		preset = "desktop"
	}
	return BrowserTab{
		ID:             t.ID,
		ProfileID:      t.ProfileID,
		Title:          t.Title,
		URL:            t.URL,
		FaviconURL:     t.FaviconURL,
		Loading:        t.Status == browser.NavStatusLoading,
		CanGoBack:      t.CanGoBack,
		CanGoForward:   t.CanGoForward,
		ZoomFactor:     zoom,
		Muted:          t.Muted,
		Audible:        false,
		Appearance:     appearance,
		ViewportPreset: preset,
		Controller:     controller,
		AgentOwned:     agentOwned,
		AgentLabel:     agentLabel,
		Crashed:        t.Status == browser.NavStatusError,
		CrashReason:    t.LastError,
	}
}

func (s *BrowserService) buildProfiles(mgr *browser.Manager) []BrowserProfile {
	raw := mgr.ListProfiles()
	out := make([]BrowserProfile, 0, len(raw))
	for _, p := range raw {
		out = append(out, s.mapProfile(mgr, p))
	}
	return out
}

func (s *BrowserService) mapProfile(mgr *browser.Manager, p browser.BrowserProfile) BrowserProfile {
	kind := "named"
	switch {
	case p.ID == browser.DefaultProfileID:
		kind = "default"
	case p.Ephemeral || p.ID == browser.IncognitoProfileID:
		kind = "incognito"
	}
	var sizeBytes int64
	if !p.Ephemeral && mgr != nil {
		dir := filepath.Join(mgr.Profiles().RootDir(), p.ID)
		sizeBytes = profileDirSizeBytes(dir)
	}
	return BrowserProfile{
		ID:        p.ID,
		Name:      p.Name,
		Kind:      kind,
		SizeBytes: sizeBytes,
		CreatedAt: p.CreatedAt,
	}
}

func (s *BrowserService) buildSettings(mgr *browser.Manager) BrowserSettings {
	st := mgr.GetSettings()
	s.mu.RLock()
	useCustom := s.useCustomSearch
	customURL := s.customSearchURL
	s.mu.RUnlock()

	searchEngine := string(st.SearchEngine)
	if useCustom {
		searchEngine = "custom"
	}
	preset := st.DefaultViewport.Preset
	if preset == "" {
		preset = "desktop"
	}
	return BrowserSettings{
		SearchEngine:          searchEngine,
		CustomSearchURL:       customURL,
		DefaultZoom:           st.DefaultZoom,
		DefaultAppearance:     string(st.DefaultAppearance),
		DefaultViewportPreset: preset,
		AIAccessEnabled:       st.AllowAIAccess,
		DefaultProfileID:      st.DefaultProfileID,
	}
}

func (s *BrowserService) recordAgentOwner(tabID, agentID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.agentOwned == nil {
		s.agentOwned = make(map[string]string)
	}
	if agentID != "" {
		s.agentOwned[tabID] = agentID
	} else if _, exists := s.agentOwned[tabID]; !exists {
		s.agentOwned[tabID] = ""
	}
}

func (s *BrowserService) normalizeAddressInput(mgr *browser.Manager, input string) (string, error) {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return "", browser.NewError(model.ErrValidation, "address input cannot be empty")
	}
	s.mu.RLock()
	useCustom := s.useCustomSearch
	customURL := s.customSearchURL
	s.mu.RUnlock()

	if useCustom && customURL != "" {
		// Explicit URLs/schemes still go straight through URLPolicy validation.
		if validated, err := mgr.URLPolicy().ValidateNavigationURL(trimmed); err == nil {
			return validated, nil
		}
		if strings.Contains(trimmed, "://") || strings.HasPrefix(strings.ToLower(trimmed), "file:") ||
			strings.HasPrefix(strings.ToLower(trimmed), "javascript:") || strings.HasPrefix(strings.ToLower(trimmed), "about:") {
			return mgr.URLPolicy().ValidateNavigationURL(trimmed)
		}
		if !strings.ContainsAny(trimmed, " \t\n\r") && strings.Contains(trimmed, ".") {
			return mgr.URLPolicy().NormalizeAddressInput(trimmed, mgr.GetSettings().SearchEngine)
		}
		query := url.QueryEscape(trimmed)
		var target string
		if strings.Contains(customURL, "%s") {
			target = strings.ReplaceAll(customURL, "%s", query)
		} else {
			target = customURL + query
		}
		return mgr.URLPolicy().ValidateNavigationURL(target)
	}
	return mgr.URLPolicy().NormalizeAddressInput(trimmed, mgr.GetSettings().SearchEngine)
}

func mapEngineState(state browser.EngineState) string {
	switch state {
	case browser.EngineStateReady, browser.EngineStateRunning:
		return "installed"
	case browser.EngineStateNotInstalled,
		browser.EngineStateDownloading,
		browser.EngineStateVerifying,
		browser.EngineStateExtracting,
		browser.EngineStateError:
		return string(state)
	default:
		return "not_installed"
	}
}

func viewportSettingFromPreset(preset string) browser.ViewportSetting {
	switch strings.ToLower(strings.TrimSpace(preset)) {
	case "mobile":
		return browser.ViewportSetting{Preset: "mobile", Width: 390, Height: 844, DeviceScaleFactor: 3, Mobile: true}
	case "tablet":
		return browser.ViewportSetting{Preset: "tablet", Width: 768, Height: 1024, DeviceScaleFactor: 2, Mobile: true}
	case "desktop":
		return browser.ViewportSetting{Preset: "desktop", Width: 1280, Height: 800, DeviceScaleFactor: 1, Mobile: false}
	case "responsive", "":
		return browser.ViewportSetting{Preset: "responsive"}
	default:
		return browser.ViewportSetting{Preset: strings.TrimSpace(preset)}
	}
}

func profileDirSizeBytes(root string) int64 {
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() {
		return 0
	}
	var total int64
	_ = filepath.WalkDir(root, func(_ string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if errors.Is(walkErr, fs.ErrNotExist) {
				return nil
			}
			return nil
		}
		if d.IsDir() || d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if fi, err := d.Info(); err == nil {
			total += fi.Size()
		}
		return nil
	})
	return total
}
