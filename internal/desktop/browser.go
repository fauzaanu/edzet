package desktop

import (
	"context"
	"strings"
	"sync"
	"time"

	"edzet/internal/app"
	"edzet/internal/browser"
	"edzet/internal/browser/annotations"
	"edzet/internal/browser/trail"
	"edzet/internal/model"
)

// Fine-grained Wails event names consumed by frontend/src/lib/api/browser.ts.
const (
	BrowserStatusEvent     = "browser:status"
	BrowserProgressEvent   = "browser:progress"
	BrowserTabsEvent       = "browser:tabs"
	BrowserTabUpdatedEvent = "browser:tab_updated"
	BrowserFindResultEvent = "browser:find_result"
	BrowserSettingsEvent   = "browser:settings"
	BrowserAnnotationEvent = browser.AnnotationEventName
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

// BrowserAdBlockStatus reports the built-in ad blocker status and counters for
// the frontend toolbar and settings.
type BrowserAdBlockStatus struct {
	Enabled      bool     `json:"enabled"`
	Paused       bool     `json:"paused"`
	Host         string   `json:"host,omitempty"`
	BlockedCount int      `json:"blockedCount"`
	Allowlist    []string `json:"allowlist"`
	RuleCount    int      `json:"ruleCount"`
}

// BrowserTab matches BrowserTab in frontend/src/lib/api/browser.ts.
type BrowserTab struct {
	ID             string  `json:"id"`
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
	BlockedCount   int     `json:"blockedCount"`
	AdBlockPaused  bool    `json:"adBlockPaused"`
	AdBlockHost    string  `json:"adBlockHost,omitempty"`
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
	SearchEngine          string   `json:"searchEngine"`
	CustomSearchURL       string   `json:"customSearchUrl,omitempty"`
	DefaultZoom           float64  `json:"defaultZoom"`
	DefaultAppearance     string   `json:"defaultAppearance"`
	DefaultViewportPreset string   `json:"defaultViewportPreset"`
	AIAccessEnabled       bool     `json:"aiAccessEnabled"`
	AdBlockEnabled        bool     `json:"adBlockEnabled"`
	AdBlockAllowlist      []string `json:"adBlockAllowlist"`
	HideAnnotationPins    bool     `json:"hideAnnotationPins"`
}

// BrowserSettingsPatch matches Partial<BrowserSettings> in frontend/src/lib/api/browser.ts.
type BrowserSettingsPatch struct {
	SearchEngine          *string   `json:"searchEngine,omitempty"`
	CustomSearchURL       *string   `json:"customSearchUrl,omitempty"`
	DefaultZoom           *float64  `json:"defaultZoom,omitempty"`
	DefaultAppearance     *string   `json:"defaultAppearance,omitempty"`
	DefaultViewportPreset *string   `json:"defaultViewportPreset,omitempty"`
	AIAccessEnabled       *bool     `json:"aiAccessEnabled,omitempty"`
	AdBlockEnabled        *bool     `json:"adBlockEnabled,omitempty"`
	AdBlockAllowlist      *[]string `json:"adBlockAllowlist,omitempty"`
	HideAnnotationPins    *bool     `json:"hideAnnotationPins,omitempty"`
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
	URL      string `json:"url,omitempty"`
	Activate *bool  `json:"activate,omitempty"`
}

// BrowserCreateFileRequest creates a new kind: browser .edzet workspace file.
type BrowserCreateFileRequest struct {
	ProjectID  string                     `json:"projectId,omitempty"`
	FolderID   *string                    `json:"folderId,omitempty"`
	Title      string                     `json:"title,omitempty"`
	InitialURL string                     `json:"initialUrl,omitempty"`
	PageTitle  string                     `json:"pageTitle,omitempty"`
	Meta       *trail.BrowserSettingsMeta `json:"meta,omitempty"`
}

// BrowserFileDTO returns a parsed kind: browser .edzet file for the desktop UI.
type BrowserFileDTO struct {
	ID          string                    `json:"id"`
	ProjectID   string                    `json:"projectId"`
	FolderID    *string                   `json:"folderId"`
	Title       string                    `json:"title"`
	Version     int                       `json:"version"`
	UpdatedAt   string                    `json:"updatedAt"`
	Meta        trail.BrowserSettingsMeta `json:"meta"`
	Nodes       []trail.TrailNode         `json:"nodes"`
	Annotations []trail.Annotation        `json:"annotations"`
}

// BrowserFileSavePayload carries the updated Trail, Annotations, and settings
// metadata for SaveBrowserFile.
type BrowserFileSavePayload struct {
	Version     int                       `json:"version"`
	Meta        trail.BrowserSettingsMeta `json:"meta"`
	Nodes       []trail.TrailNode         `json:"nodes"`
	Annotations []trail.Annotation        `json:"annotations"`
}

// BrowserService exposes Edzet's built-in Chromium browser to the desktop
// webview, strictly behind CoreGate.
type BrowserService struct {
	core
	manager   *browser.Manager
	workspace *app.Workspace

	mu         sync.RWMutex
	lastBounds *browser.ViewportRect
	verifiedAt string
	agentOwned map[string]string
}

// NewBrowserService constructs a BrowserService bound behind gate.
func NewBrowserService(gate *CoreGate, manager *browser.Manager) *BrowserService {
	return &BrowserService{
		core:       core{gate},
		manager:    manager,
		agentOwned: make(map[string]string),
	}
}

// AttachBrowserWorkspace wires *app.Workspace into BrowserService for
// File-over-App kind: browser document CRUD operations.
func AttachBrowserWorkspace(s *BrowserService, workspace *app.Workspace) {
	if s == nil {
		return
	}
	s.workspace = workspace
}

func (s *BrowserService) requireManager() (*browser.Manager, error) {
	if s.manager == nil {
		return nil, &model.Error{Code: model.ErrUnavailable, Message: "Edzet Browser is not available on this platform"}
	}
	return s.manager, nil
}

func (s *BrowserService) requireWorkspace() (*app.Workspace, error) {
	if s.workspace == nil {
		return nil, &model.Error{Code: model.ErrUnavailable, Message: "workspace is unavailable"}
	}
	return s.workspace, nil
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
	checked, verifyErr := mgr.Installer().VerifyIntegrityCount()
	if verifyErr != nil {
		return BrowserVerifyResult{
			OK:           false,
			CheckedFiles: checked,
			Message:      "Browser engine verification failed.",
			Error:        browser.RedactError(verifyErr),
		}, nil
	}
	s.mu.Lock()
	s.verifiedAt = time.Now().UTC().Format(time.RFC3339)
	s.mu.Unlock()
	return BrowserVerifyResult{
		OK:           true,
		CheckedFiles: checked,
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
// deletes stored session data only when deleteSessionData is true.
func (s *BrowserService) UninstallEngine(ctx context.Context, deleteSessionData bool) (BrowserEngineStatus, error) {
	if err := s.check(ctx); err != nil {
		return BrowserEngineStatus{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return BrowserEngineStatus{}, err
	}
	if err := mgr.UninstallEngine(ctx, deleteSessionData); err != nil {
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

	bounds := s.currentBounds()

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
	if nextActive := mgr.ActiveTabID(); nextActive != "" {
		if bounds := s.currentBounds(); bounds != nil {
			_ = mgr.SetBounds(ctx, nextActive, *bounds)
		}
	}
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
	if _, err := mgr.SetActiveTab(ctx, tabID); err != nil {
		return err
	}
	if bounds := s.currentBounds(); bounds != nil {
		if err := mgr.SetBounds(ctx, tabID, *bounds); err != nil {
			return err
		}
	}
	return nil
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
	if visible {
		if bounds := s.currentBounds(); bounds != nil {
			if err := mgr.SetBounds(ctx, activeID, *bounds); err != nil {
				return err
			}
		}
	}
	return mgr.SetVisible(ctx, activeID, visible)
}

// CaptureViewportPreview captures a fast best-effort JPEG preview data URL of
// tabID (or the active tab when tabID is empty) for rendering behind global
// Edzet modals while the native Chromium child view is temporarily hidden.
// Never returns an error to the UI on timeout or unavailable CDP.
func (s *BrowserService) CaptureViewportPreview(ctx context.Context, tabID string) (string, error) {
	if err := s.check(ctx); err != nil {
		return "", err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return "", nil
	}
	captureCtx, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
	defer cancel()
	dataURL, capErr := mgr.CaptureViewportPreview(captureCtx, tabID)
	if capErr != nil {
		return "", nil
	}
	return dataURL, nil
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

// ClearBrowsingData wipes cookies, cache, and site storage for the default
// persistent browser session.
func (s *BrowserService) ClearBrowsingData(ctx context.Context) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return err
	}
	return mgr.ClearBrowsingData(ctx)
}

// GetAdBlockStatus returns the current ad-blocker status, pause state, allowlist,
// and blocked request count for tabID (or the active tab when tabID is empty).
func (s *BrowserService) GetAdBlockStatus(ctx context.Context, tabID string) (BrowserAdBlockStatus, error) {
	if err := s.check(ctx); err != nil {
		return BrowserAdBlockStatus{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return BrowserAdBlockStatus{}, err
	}
	return mapAdBlockStatus(mgr.GetAdBlockStatus(tabID)), nil
}

// SetAdBlockEnabled toggles the built-in ad blocker globally and persists the setting.
func (s *BrowserService) SetAdBlockEnabled(ctx context.Context, enabled bool) (BrowserAdBlockStatus, error) {
	if err := s.check(ctx); err != nil {
		return BrowserAdBlockStatus{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return BrowserAdBlockStatus{}, err
	}
	st, err := mgr.SetAdBlockEnabled(ctx, enabled)
	if err != nil {
		return BrowserAdBlockStatus{}, err
	}
	return mapAdBlockStatus(st), nil
}

// ToggleAdBlockSite pauses or resumes ad blocking for hostOrURL, persists the
// updated allowlist, and returns the updated ad-blocker status.
func (s *BrowserService) ToggleAdBlockSite(ctx context.Context, hostOrURL string) (BrowserAdBlockStatus, error) {
	if err := s.check(ctx); err != nil {
		return BrowserAdBlockStatus{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return BrowserAdBlockStatus{}, err
	}
	st, err := mgr.ToggleAdBlockSite(ctx, hostOrURL)
	if err != nil {
		return BrowserAdBlockStatus{}, err
	}
	return mapAdBlockStatus(st), nil
}

// SyncAnnotations reconciles the Shadow DOM annotation overlay for tabID.
func (s *BrowserService) SyncAnnotations(ctx context.Context, tabID string, anns []annotations.OverlayAnnotation, visible bool, activeNodeID string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return err
	}
	return mgr.SyncAnnotations(ctx, tabID, anns, visible, activeNodeID)
}

// StartPinMode activates one-shot crosshair pin mode in tabID's page overlay.
func (s *BrowserService) StartPinMode(ctx context.Context, tabID, repinAnnotationID string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return err
	}
	return mgr.StartPinMode(ctx, tabID, repinAnnotationID)
}

// CancelPinMode exits crosshair pin mode in tabID's page overlay.
func (s *BrowserService) CancelPinMode(ctx context.Context, tabID string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return err
	}
	return mgr.CancelPinMode(ctx, tabID)
}

// FocusAnnotation scrolls to, pulses, and opens the popover for annotationID on tabID.
func (s *BrowserService) FocusAnnotation(ctx context.Context, tabID, annotationID string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return err
	}
	return mgr.FocusAnnotation(ctx, tabID, annotationID)
}

// SetPinsVisible toggles annotation pin visibility (quiet view) on tabID.
func (s *BrowserService) SetPinsVisible(ctx context.Context, tabID string, visible bool) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return err
	}
	return mgr.SetPinsVisible(ctx, tabID, visible)
}

// CreateBrowserFile creates a new kind: browser .edzet workspace file in the vault.
func (s *BrowserService) CreateBrowserFile(ctx context.Context, req BrowserCreateFileRequest) (BrowserFileDTO, error) {
	if err := s.check(ctx); err != nil {
		return BrowserFileDTO{}, err
	}
	w, err := s.requireWorkspace()
	if err != nil {
		return BrowserFileDTO{}, err
	}
	doc, err := w.CreateBrowserFile(ctx, app.CreateBrowserFileRequest{
		ProjectID:  req.ProjectID,
		FolderID:   req.FolderID,
		Title:      req.Title,
		InitialURL: req.InitialURL,
		PageTitle:  req.PageTitle,
		Meta:       req.Meta,
	})
	if err != nil {
		return BrowserFileDTO{}, err
	}
	return mapBrowserFileDTO(doc), nil
}

// GetBrowserFile loads a kind: browser .edzet workspace file with its parsed
// settings metadata, Trail tree nodes, and Annotations.
func (s *BrowserService) GetBrowserFile(ctx context.Context, docID string) (BrowserFileDTO, error) {
	if err := s.check(ctx); err != nil {
		return BrowserFileDTO{}, err
	}
	w, err := s.requireWorkspace()
	if err != nil {
		return BrowserFileDTO{}, err
	}
	doc, err := w.GetBrowserFile(ctx, docID)
	if err != nil {
		return BrowserFileDTO{}, err
	}
	return mapBrowserFileDTO(doc), nil
}

// SaveBrowserFile persists updated settings metadata, Trail nodes, and
// Annotations for a kind: browser .edzet file at the expected version.
func (s *BrowserService) SaveBrowserFile(ctx context.Context, docID string, payload BrowserFileSavePayload) (BrowserFileDTO, error) {
	if err := s.check(ctx); err != nil {
		return BrowserFileDTO{}, err
	}
	w, err := s.requireWorkspace()
	if err != nil {
		return BrowserFileDTO{}, err
	}
	tdoc := trail.Document{
		Meta:        payload.Meta,
		Nodes:       payload.Nodes,
		Annotations: payload.Annotations,
	}
	saved, err := w.SaveBrowserFile(ctx, docID, payload.Version, tdoc)
	if err != nil {
		return BrowserFileDTO{}, err
	}
	return mapBrowserFileDTO(saved), nil
}

// ExtractBrowserNode extracts a single Trail node and its annotations into a
// standalone kind: browser .edzet file in the same folder.
func (s *BrowserService) ExtractBrowserNode(ctx context.Context, docID, nodeID, title string) (BrowserFileDTO, error) {
	if err := s.check(ctx); err != nil {
		return BrowserFileDTO{}, err
	}
	w, err := s.requireWorkspace()
	if err != nil {
		return BrowserFileDTO{}, err
	}
	extracted, err := w.ExtractBrowserNode(ctx, app.ExtractBrowserNodeRequest{
		DocumentID: docID,
		NodeID:     nodeID,
		Title:      title,
	})
	if err != nil {
		return BrowserFileDTO{}, err
	}
	return mapBrowserFileDTO(extracted), nil
}

// GetSettings returns the current browser defaults, ad-blocker, annotation, and
// AI access preferences.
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

	if patch.SearchEngine != nil {
		next.SearchEngine = browser.SearchEngine(strings.ToLower(strings.TrimSpace(*patch.SearchEngine)))
	}
	if patch.CustomSearchURL != nil {
		next.CustomSearchURL = strings.TrimSpace(*patch.CustomSearchURL)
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
	if patch.AdBlockEnabled != nil {
		next.AdBlockEnabled = *patch.AdBlockEnabled
	}
	if patch.AdBlockAllowlist != nil {
		next.AdBlockAllowlist = append([]string(nil), (*patch.AdBlockAllowlist)...)
	}
	if patch.HideAnnotationPins != nil {
		next.HideAnnotationPins = *patch.HideAnnotationPins
	}

	if _, err := mgr.UpdateSettings(next); err != nil {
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
	case "browsing_data_cleared":
		emit(BrowserStatusEvent, s.buildStatus(s.manager))
	case "settings_updated":
		emit(BrowserSettingsEvent, s.buildSettings(s.manager))
	}
}

func (s *BrowserService) buildStatus(mgr *browser.Manager) BrowserEngineStatus {
	st := mgr.EngineStatus()
	manifest := mgr.Installer().Manifest()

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
		UpdateAvailable:   mgr.Installer().UpdateAvailable(),
		DownloadSizeBytes: manifest.Size,
		SHA256:            manifest.SHA256,
		InstallPath:       st.InstallDir,
		DiskUsage: BrowserDiskUsage{
			EngineBytes:   st.EngineBytes,
			ProfilesBytes: st.ProfilesBytes,
			TotalBytes:    st.EngineBytes + st.ProfilesBytes,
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
		preset = "responsive"
	}
	return BrowserTab{
		ID:             t.ID,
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
		BlockedCount:   t.BlockedCount,
		AdBlockPaused:  t.AdBlockPaused,
		AdBlockHost:    t.AdBlockHost,
		Crashed:        t.Status == browser.NavStatusError,
		CrashReason:    t.LastError,
	}
}

func (s *BrowserService) buildSettings(mgr *browser.Manager) BrowserSettings {
	st := mgr.GetSettings()
	preset := st.DefaultViewport.Preset
	if preset == "" {
		preset = "responsive"
	}
	allowlist := st.AdBlockAllowlist
	if allowlist == nil {
		allowlist = []string{}
	}
	return BrowserSettings{
		SearchEngine:          string(st.SearchEngine),
		CustomSearchURL:       st.CustomSearchURL,
		DefaultZoom:           st.DefaultZoom,
		DefaultAppearance:     string(st.DefaultAppearance),
		DefaultViewportPreset: preset,
		AIAccessEnabled:       st.AllowAIAccess,
		AdBlockEnabled:        st.AdBlockEnabled,
		AdBlockAllowlist:      allowlist,
		HideAnnotationPins:    st.HideAnnotationPins,
	}
}

func mapAdBlockStatus(st browser.AdBlockStatus) BrowserAdBlockStatus {
	al := st.Allowlist
	if al == nil {
		al = []string{}
	}
	return BrowserAdBlockStatus{
		Enabled:      st.Enabled,
		Paused:       st.Paused,
		Host:         st.Host,
		BlockedCount: st.BlockedCount,
		Allowlist:    al,
		RuleCount:    st.RuleCount,
	}
}

func mapBrowserFileDTO(doc app.BrowserFileDocument) BrowserFileDTO {
	nodes := doc.Document.Nodes
	if nodes == nil {
		nodes = []trail.TrailNode{}
	}
	anns := doc.Document.Annotations
	if anns == nil {
		anns = []trail.Annotation{}
	}
	return BrowserFileDTO{
		ID:          doc.ID,
		ProjectID:   doc.ProjectID,
		FolderID:    doc.FolderID,
		Title:       doc.Title,
		Version:     doc.Version,
		UpdatedAt:   doc.UpdatedAt,
		Meta:        doc.Document.Meta,
		Nodes:       nodes,
		Annotations: anns,
	}
}

func (s *BrowserService) currentBounds() *browser.ViewportRect {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.lastBounds == nil {
		return nil
	}
	b := *s.lastBounds
	return &b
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
	settings := mgr.GetSettings()
	return mgr.URLPolicy().NormalizeAddressInputWithCustom(input, settings.SearchEngine, settings.CustomSearchURL)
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
