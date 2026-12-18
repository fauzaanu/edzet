package desktop

import (
	"context"
	"errors"
	"fmt"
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
	BrowserStatusEvent        = "browser:status"
	BrowserProgressEvent      = "browser:progress"
	BrowserTabsEvent          = "browser:tabs"
	BrowserTabUpdatedEvent    = "browser:tab_updated"
	BrowserFindResultEvent    = "browser:find_result"
	BrowserSettingsEvent      = "browser:settings"
	BrowserAnnotationEvent    = browser.AnnotationEventName
	BrowserEnginesEvent       = browser.EnginesEventName
	BrowserDiagnosticsEvent   = browser.DiagnosticEventName
	BrowserSwitchRequestEvent = browser.SwitchRequestEventName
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
	SystemManaged     bool                   `json:"systemManaged,omitempty"`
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

// BrowserEngineCapabilities reports structured feature support for a browser engine.
type BrowserEngineCapabilities struct {
	Snapshots         string `json:"snapshots"`
	Actions           string `json:"actions"`
	FrameAccess       string `json:"frameAccess"`
	Annotations       string `json:"annotations"`
	Filtering         string `json:"filtering"`
	BlockedCount      bool   `json:"blockedCount"`
	Downloads         string `json:"downloads"`
	Screenshots       string `json:"screenshots"`
	FindInPage        string `json:"findInPage"`
	DevTools          string `json:"devtools"`
	MediaCodecs       string `json:"mediaCodecs"`
	ViewportEmulation string `json:"viewportEmulation"`
}

// BrowserEngineInfo describes a platform-supported browser engine, its readiness,
// capabilities, and limitations.
type BrowserEngineInfo struct {
	ID                  string                    `json:"id"`
	DisplayName         string                    `json:"displayName"`
	Installed           bool                      `json:"installed"`
	Ready               bool                      `json:"ready"`
	SystemManaged       bool                      `json:"systemManaged"`
	IsDefault           bool                      `json:"isDefault"`
	Version             string                    `json:"version,omitempty"`
	State               string                    `json:"state"`
	Capabilities        BrowserEngineCapabilities `json:"capabilities"`
	Limitations         []string                  `json:"limitations,omitempty"`
	UnavailableFeatures []string                  `json:"unavailableFeatures,omitempty"`
}

// BrowserEnginesStatus is the aggregate engine registry and policy snapshot.
type BrowserEnginesStatus struct {
	Platform          string              `json:"platform"`
	DefaultEngine     string              `json:"defaultEngine"`
	AgentSwitchPolicy string              `json:"agentSwitchPolicy"`
	Engines           []BrowserEngineInfo `json:"engines"`
	SitePreferences   map[string]string   `json:"sitePreferences"`
}

// BrowserCompatSuggestion describes an actionable inline banner suggestion to
// switch a tab to a more compatible browser engine.
type BrowserCompatSuggestion struct {
	Host            string `json:"host"`
	IssueKind       string `json:"issueKind"`
	Reason          string `json:"reason"`
	CurrentEngine   string `json:"currentEngine"`
	SuggestedEngine string `json:"suggestedEngine"`
	OccurredAt      string `json:"occurredAt"`
}

// BrowserDiagnosticEvent records a single sanitized compatibility diagnostic.
type BrowserDiagnosticEvent struct {
	TabID             string   `json:"tabId,omitempty"`
	ID                string   `json:"id"`
	Kind              string   `json:"kind"`
	Severity          string   `json:"severity"`
	Summary           string   `json:"summary"`
	Codec             string   `json:"codec,omitempty"`
	MimeType          string   `json:"mimeType,omitempty"`
	MediaOrigin       string   `json:"mediaOrigin,omitempty"`
	MediaErrorCode    int      `json:"mediaErrorCode,omitempty"`
	PipelineErrorType string   `json:"pipelineErrorType,omitempty"`
	UnsupportedCodecs []string `json:"unsupportedCodecs,omitempty"`
	FailedMediaCount  int      `json:"failedMediaCount,omitempty"`
	PlayingMediaCount int      `json:"playingMediaCount,omitempty"`
	SuggestedEngine   string   `json:"suggestedEngine,omitempty"`
	OccurredAt        string   `json:"occurredAt"`
}

// BrowserTabDiagnostics is the sanitized diagnostic snapshot for a browser tab.
type BrowserTabDiagnostics struct {
	TabID               string                   `json:"tabId"`
	Engine              string                   `json:"engine"`
	URL                 string                   `json:"url"`
	Issues              []BrowserDiagnosticEvent `json:"issues"`
	SuggestedEngine     string                   `json:"suggestedEngine,omitempty"`
	SuggestionDismissed bool                     `json:"suggestionDismissed,omitempty"`
	RememberedEngine    string                   `json:"rememberedEngine,omitempty"`
	HasDirtyForm        bool                     `json:"hasDirtyForm"`
}

// BrowserSwitchEngineOptions configures a per-tab browser engine switch from desktop UI.
type BrowserSwitchEngineOptions struct {
	Force    bool   `json:"force,omitempty"`
	Remember bool   `json:"remember,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

// BrowserSwitchEngineResult summarizes the outcome and resulting engine capabilities
// of a per-tab browser engine switch.
type BrowserSwitchEngineResult struct {
	Tab                 BrowserTab                `json:"tab"`
	PreviousEngine      string                    `json:"previousEngine"`
	Engine              string                    `json:"engine"`
	Switched            bool                      `json:"switched"`
	NeedsConfirmation   bool                      `json:"needsConfirmation,omitempty"`
	DirtyFieldCount     int                       `json:"dirtyFieldCount,omitempty"`
	Capabilities        BrowserEngineCapabilities `json:"capabilities"`
	UnavailableFeatures []string                  `json:"unavailableFeatures,omitempty"`
	Limitations         []string                  `json:"limitations,omitempty"`
	Note                string                    `json:"note,omitempty"`
}

// BrowserEngineSwitchRequest is emitted when an AI agent requests an engine
// switch under the Ask-first policy.
type BrowserEngineSwitchRequest struct {
	RequestID     string `json:"requestId"`
	TabID         string `json:"tabId"`
	URL           string `json:"url,omitempty"`
	Host          string `json:"host,omitempty"`
	CurrentEngine string `json:"currentEngine"`
	TargetEngine  string `json:"targetEngine"`
	Reason        string `json:"reason,omitempty"`
	CreatedAt     string `json:"createdAt"`
}

// BrowserTab matches BrowserTab in frontend/src/lib/api/browser.ts.
type BrowserTab struct {
	ProjectID               string                   `json:"projectId"`
	DocumentID              string                   `json:"documentId"`
	ID                      string                   `json:"id"`
	Title                   string                   `json:"title"`
	URL                     string                   `json:"url"`
	FaviconURL              string                   `json:"faviconUrl,omitempty"`
	Active                  bool                     `json:"active"`
	ParentTabID             string                   `json:"parentTabId,omitempty"`
	Loading                 bool                     `json:"loading"`
	CanGoBack               bool                     `json:"canGoBack"`
	CanGoForward            bool                     `json:"canGoForward"`
	ZoomFactor              float64                  `json:"zoomFactor"`
	Muted                   bool                     `json:"muted"`
	Audible                 bool                     `json:"audible"`
	Appearance              string                   `json:"appearance"`
	ViewportPreset          string                   `json:"viewportPreset"`
	Engine                  string                   `json:"engine"`
	EngineGeneration        uint64                   `json:"engineGeneration"`
	CompatibilitySuggestion *BrowserCompatSuggestion `json:"compatibilitySuggestion,omitempty"`
	BlockedCount            int                      `json:"blockedCount"`
	AdBlockPaused           bool                     `json:"adBlockPaused"`
	AdBlockHost             string                   `json:"adBlockHost,omitempty"`
	Crashed                 bool                     `json:"crashed"`
	CrashReason             string                   `json:"crashReason,omitempty"`
}

// BrowserTabList matches BrowserTabList in frontend/src/lib/api/browser.ts.
type BrowserTabList struct {
	Revision        uint64       `json:"revision"`
	AgentDocumentID string       `json:"agentDocumentId,omitempty"`
	AgentBackground bool         `json:"agentBackground,omitempty"`
	AgentProjectID  string       `json:"agentProjectId,omitempty"`
	Tabs            []BrowserTab `json:"tabs"`
	ActiveTabID     *string      `json:"activeTabId"`
}

// BrowserSettings matches BrowserSettings in frontend/src/lib/api/browser.ts.
type BrowserSettings struct {
	SearchEngine            string            `json:"searchEngine"`
	CustomSearchURL         string            `json:"customSearchUrl,omitempty"`
	DefaultZoom             float64           `json:"defaultZoom"`
	DefaultAppearance       string            `json:"defaultAppearance"`
	DefaultViewportPreset   string            `json:"defaultViewportPreset"`
	AIAccessEnabled         bool              `json:"aiAccessEnabled"`
	AdBlockEnabled          bool              `json:"adBlockEnabled"`
	AdBlockAllowlist        []string          `json:"adBlockAllowlist"`
	HideAnnotationPins      bool              `json:"hideAnnotationPins"`
	DefaultEngine           string            `json:"defaultEngine"`
	AgentEngineSwitchPolicy string            `json:"agentEngineSwitchPolicy"`
	SiteEnginePreferences   map[string]string `json:"siteEnginePreferences"`
}

// BrowserSettingsPatch matches Partial<BrowserSettings> in frontend/src/lib/api/browser.ts.
type BrowserSettingsPatch struct {
	SearchEngine            *string            `json:"searchEngine,omitempty"`
	CustomSearchURL         *string            `json:"customSearchUrl,omitempty"`
	DefaultZoom             *float64           `json:"defaultZoom,omitempty"`
	DefaultAppearance       *string            `json:"defaultAppearance,omitempty"`
	DefaultViewportPreset   *string            `json:"defaultViewportPreset,omitempty"`
	AIAccessEnabled         *bool              `json:"aiAccessEnabled,omitempty"`
	AdBlockEnabled          *bool              `json:"adBlockEnabled,omitempty"`
	AdBlockAllowlist        *[]string          `json:"adBlockAllowlist,omitempty"`
	HideAnnotationPins      *bool              `json:"hideAnnotationPins,omitempty"`
	DefaultEngine           *string            `json:"defaultEngine,omitempty"`
	AgentEngineSwitchPolicy *string            `json:"agentEngineSwitchPolicy,omitempty"`
	SiteEnginePreferences   *map[string]string `json:"siteEnginePreferences,omitempty"`
}

// BrowserViewportRect matches BrowserViewportRect in frontend/src/lib/api/browser.ts.
type BrowserViewportRect struct {
	Chrome [browser.MaxChromeRects][5]float64 `json:"chrome,omitempty"`
	X      float64                            `json:"x"`
	Y      float64                            `json:"y"`
	Width  float64                            `json:"width"`
	Height float64                            `json:"height"`
	DPR    float64                            `json:"dpr"`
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
	ProjectID  string `json:"projectId,omitempty"`
	DocumentID string `json:"documentId,omitempty"`
	URL        string `json:"url,omitempty"`
	Activate   *bool  `json:"activate,omitempty"`
	Engine     string `json:"engine,omitempty"`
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

// BrowserScreenshotClip specifies a capture rectangle in CSS pixels.
type BrowserScreenshotClip struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// BrowserScreenshotOptions configures SaveTabScreenshotToVault from desktop UI.
type BrowserScreenshotOptions struct {
	Selector           string                 `json:"selector,omitempty"`
	Ref                string                 `json:"ref,omitempty"`
	Clip               *BrowserScreenshotClip `json:"clip,omitempty"`
	FullPage           bool                   `json:"fullPage,omitempty"`
	Padding            float64                `json:"padding,omitempty"`
	ScrollIntoView     *bool                  `json:"scrollIntoView,omitempty"`
	Format             string                 `json:"format,omitempty"`
	Quality            int                    `json:"quality,omitempty"`
	IncludeAnnotations bool                   `json:"includeAnnotations,omitempty"`
	Filename           string                 `json:"filename,omitempty"`
}

// BrowserSavedScreenshot describes a screenshot persisted into the open vault's
// assets/ directory by SaveTabScreenshotToVault.
type BrowserSavedScreenshot struct {
	AssetPath    string `json:"assetPath"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
	URL          string `json:"url"`
	Title        string `json:"title"`
	Selector     string `json:"selector,omitempty"`
	ElementLabel string `json:"elementLabel,omitempty"`
	TargetKind   string `json:"targetKind"`
	CapturedAt   string `json:"capturedAt"`
}

// BrowserService exposes Edzet's built-in Chromium browser to the desktop
// webview, strictly behind CoreGate.
type BrowserService struct {
	core
	manager   *browser.Manager
	workspace *app.Workspace

	mu         sync.RWMutex
	boundsMu   sync.Mutex
	lastBounds *browser.ViewportRect
	verifiedAt string
}

// NewBrowserService constructs a BrowserService bound behind gate.
func NewBrowserService(gate *CoreGate, manager *browser.Manager) *BrowserService {
	return &BrowserService{
		core:    core{gate},
		manager: manager,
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

// AttachBrowserEventEmitter wires Manager diagnostic and Ask-first switch
// request callbacks to emit Wails events through emit.
func AttachBrowserEventEmitter(s *BrowserService, emit func(name string, payload any)) {
	if s == nil || s.manager == nil || emit == nil {
		return
	}
	s.manager.SetOnDiagnostic(func(tabID string, ev browser.DiagnosticEvent) {
		EmitBrowserDiagnosticEvent(s, tabID, ev, emit)
	})
	s.manager.SetOnSwitchRequest(func(req browser.EngineSwitchApprovalRequest) {
		EmitBrowserSwitchRequestEvent(s, req, emit)
	})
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
	if mgr.Installer().Manifest().SystemManaged {
		return BrowserVerifyResult{OK: true, Message: "Microsoft Edge WebView2 Runtime is available."}, nil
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
		ProjectID:  options.ProjectID,
		DocumentID: options.DocumentID,
		URL:        targetURL,
		Background: background,
		Bounds:     bounds,
		Engine:     browser.EngineID(options.Engine),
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
	_ = s.applyActiveBounds(ctx, mgr)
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
	return s.applyActiveBounds(ctx, mgr)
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
		Chrome:            rect.Chrome,
	}
	s.mu.Lock()
	s.lastBounds = &bounds
	s.mu.Unlock()
	return s.applyActiveBounds(ctx, mgr)
}

// Visibility and resize use separate Wails calls. Read the latest geometry
// inside the write lock so an overlay restore cannot undo a newer resize.
func (s *BrowserService) applyActiveBounds(ctx context.Context, mgr *browser.Manager) error {
	s.boundsMu.Lock()
	defer s.boundsMu.Unlock()
	activeID := mgr.ActiveTabID()
	bounds := s.currentBounds()
	if activeID == "" || bounds == nil {
		return nil
	}
	return mgr.SetBounds(ctx, activeID, *bounds)
}

// SetViewportVisible controls the native browser view across tab changes.
func (s *BrowserService) SetViewportVisible(ctx context.Context, visible bool) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return err
	}
	if visible {
		if err := s.applyActiveBounds(ctx, mgr); err != nil {
			return err
		}
	}
	return mgr.SetViewportVisible(ctx, visible)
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

// SaveTabSnapshotToVault captures a user-initiated viewport snapshot of tabID
// (or the active tab when tabID is empty), persists the JPEG/PNG image into
// the active vault's assets/ directory, and returns the vault-relative asset
// path (e.g. "assets/browser-snap-....jpg"). Returns "" without error when the
// browser engine or active vault is not ready so offline/headless callers stay resilient.
func (s *BrowserService) SaveTabSnapshotToVault(ctx context.Context, tabID string) (string, error) {
	if err := s.check(ctx); err != nil {
		return "", err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return "", nil
	}
	s.mu.RLock()
	ws := s.workspace
	s.mu.RUnlock()
	if ws == nil {
		return "", nil
	}
	captureCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer cancel()
	dataURL, capErr := mgr.CaptureViewportPreview(captureCtx, tabID)
	if capErr != nil || strings.TrimSpace(dataURL) == "" {
		return "", nil
	}
	ext := "jpg"
	var payload string
	switch {
	case strings.HasPrefix(dataURL, "data:image/jpeg;base64,"):
		payload = strings.TrimPrefix(dataURL, "data:image/jpeg;base64,")
		ext = "jpg"
	case strings.HasPrefix(dataURL, "data:image/jpg;base64,"):
		payload = strings.TrimPrefix(dataURL, "data:image/jpg;base64,")
		ext = "jpg"
	case strings.HasPrefix(dataURL, "data:image/png;base64,"):
		payload = strings.TrimPrefix(dataURL, "data:image/png;base64,")
		ext = "png"
	case strings.HasPrefix(dataURL, "data:image/webp;base64,"):
		payload = strings.TrimPrefix(dataURL, "data:image/webp;base64,")
		ext = "webp"
	default:
		return "", nil
	}
	if strings.TrimSpace(payload) == "" {
		return "", nil
	}
	filename := fmt.Sprintf("browser-snap-%d.%s", time.Now().UnixMilli(), ext)
	assetPath, importErr := ws.ImportMediaBytes(filename, payload)
	if importErr != nil {
		return "", nil
	}
	return assetPath, nil
}

// SaveTabScreenshotToVault captures a viewport, full-page, element, or region
// screenshot of tabID (or the active tab when tabID is empty), saves it into
// the open vault's assets/ directory, notifies workspace media listeners, and
// returns the saved asset path and measured dimensions.
func (s *BrowserService) SaveTabScreenshotToVault(ctx context.Context, tabID string, opts BrowserScreenshotOptions) (BrowserSavedScreenshot, error) {
	if err := s.check(ctx); err != nil {
		return BrowserSavedScreenshot{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return BrowserSavedScreenshot{}, err
	}
	ws, err := s.requireWorkspace()
	if err != nil {
		return BrowserSavedScreenshot{}, err
	}
	assetsDir, err := ws.AssetsDir()
	if err != nil {
		return BrowserSavedScreenshot{}, err
	}

	domainOpts := browser.ScreenshotOptions{
		Selector:           opts.Selector,
		Ref:                opts.Ref,
		FullPage:           opts.FullPage,
		Padding:            opts.Padding,
		ScrollIntoView:     opts.ScrollIntoView,
		Format:             opts.Format,
		Quality:            opts.Quality,
		IncludeAnnotations: opts.IncludeAnnotations,
	}
	if opts.Clip != nil {
		domainOpts.Clip = &browser.ScreenshotClip{
			X:      opts.Clip.X,
			Y:      opts.Clip.Y,
			Width:  opts.Clip.Width,
			Height: opts.Clip.Height,
		}
	}

	captureCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	shot, err := mgr.CaptureScreenshot(captureCtx, tabID, domainOpts)
	if err != nil {
		return BrowserSavedScreenshot{}, err
	}

	assetPath, _, err := mgr.SaveScreenshotToVault(ctx, assetsDir, opts.Filename, shot)
	if err != nil {
		return BrowserSavedScreenshot{}, err
	}
	ws.NotifyMediaAdded(assetPath)

	return BrowserSavedScreenshot{
		AssetPath:    assetPath,
		Width:        shot.Width,
		Height:       shot.Height,
		URL:          shot.URL,
		Title:        shot.Title,
		Selector:     shot.Selector,
		ElementLabel: shot.ElementLabel,
		TargetKind:   shot.TargetKind,
		CapturedAt:   shot.CapturedAt,
	}, nil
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

// EnsureBrowserDocument reuses the selected browser or creates the first one.
func (s *BrowserService) EnsureBrowserDocument(ctx context.Context, projectID, preferredDocumentID string) (BrowserFileDTO, error) {
	if err := s.check(ctx); err != nil {
		return BrowserFileDTO{}, err
	}
	w, err := s.requireWorkspace()
	if err != nil {
		return BrowserFileDTO{}, err
	}
	doc, err := w.EnsureBrowserDocument(ctx, projectID, preferredDocumentID)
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

// ListEngines returns platform-supported browser engines, their installation
// and runtime readiness, capabilities, limitations, default engine, switch
// policy, and remembered site preferences.
func (s *BrowserService) ListEngines(ctx context.Context) (BrowserEnginesStatus, error) {
	if err := s.check(ctx); err != nil {
		return BrowserEnginesStatus{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return BrowserEnginesStatus{}, err
	}
	return s.buildEnginesStatus(mgr), nil
}

// SwitchTabEngine switches tabID to target engine while preserving tab identity
// and settings. When unsaved form input is detected and opts.Force is false,
// returns a result with NeedsConfirmation=true and nil error so the UI can
// prompt the user.
func (s *BrowserService) SwitchTabEngine(ctx context.Context, tabID, engine string, opts BrowserSwitchEngineOptions) (BrowserSwitchEngineResult, error) {
	if err := s.check(ctx); err != nil {
		return BrowserSwitchEngineResult{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return BrowserSwitchEngineResult{}, err
	}
	res, err := mgr.SwitchTabEngine(ctx, tabID, browser.EngineID(engine), browser.SwitchOptions{
		Force:    opts.Force,
		Remember: opts.Remember,
		Reason:   opts.Reason,
	})
	if err != nil {
		if res.NeedsConfirmation && errors.Is(err, browser.ErrDirtyForm) {
			return s.mapSwitchResult(res), nil
		}
		return BrowserSwitchEngineResult{}, err
	}
	if res.Switched {
		_ = s.applyActiveBounds(ctx, mgr)
	}
	return s.mapSwitchResult(res), nil
}

// GetTabDiagnostics returns sanitized compatibility diagnostics, suggestion
// state, remembered site preference, and dirty-form status for tabID (or the
// active tab when tabID is empty).
func (s *BrowserService) GetTabDiagnostics(ctx context.Context, tabID string) (BrowserTabDiagnostics, error) {
	if err := s.check(ctx); err != nil {
		return BrowserTabDiagnostics{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return BrowserTabDiagnostics{}, err
	}
	diag, err := mgr.GetTabDiagnostics(ctx, tabID)
	if err != nil {
		return BrowserTabDiagnostics{}, err
	}
	return mapTabDiagnostics(diag), nil
}

// DismissCompatibilitySuggestion dismisses the active compatibility suggestion
// banner on tabID for this session and optionally remembers the current engine
// for the tab's host.
func (s *BrowserService) DismissCompatibilitySuggestion(ctx context.Context, tabID string, remember bool) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return err
	}
	return mgr.DismissCompatibilitySuggestion(ctx, tabID, remember)
}

// SetSiteEnginePreference saves or removes (when engine is empty) a remembered
// per-host browser engine preference.
func (s *BrowserService) SetSiteEnginePreference(ctx context.Context, host, engine string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return err
	}
	return mgr.SetSiteEnginePreference(ctx, host, browser.EngineID(engine))
}

// ClearSiteEnginePreferences clears all remembered per-site engine choices.
func (s *BrowserService) ClearSiteEnginePreferences(ctx context.Context) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return err
	}
	return mgr.ClearSiteEnginePreferences(ctx)
}

// RespondEngineSwitchRequest delivers the user's approval decision for a
// pending Ask-first AI engine switch request.
func (s *BrowserService) RespondEngineSwitchRequest(ctx context.Context, requestID string, allow bool, remember bool) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return err
	}
	return mgr.RespondEngineSwitchRequest(requestID, browser.EngineSwitchApprovalDecision{
		Approved: allow,
		Remember: remember,
	})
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
	if patch.DefaultEngine != nil {
		next.DefaultEngine = browser.EngineID(strings.ToLower(strings.TrimSpace(*patch.DefaultEngine)))
	}
	if patch.AgentEngineSwitchPolicy != nil {
		next.AgentEngineSwitchPolicy = browser.AgentSwitchPolicy(strings.ToLower(strings.TrimSpace(*patch.AgentEngineSwitchPolicy)))
	}
	if patch.SiteEnginePreferences != nil {
		prefs := make(map[string]browser.EngineID, len(*patch.SiteEnginePreferences))
		for host, eng := range *patch.SiteEnginePreferences {
			prefs[host] = browser.EngineID(eng)
		}
		next.SiteEnginePreferences = prefs
	}

	if _, err := mgr.UpdateSettings(next); err != nil {
		return BrowserSettings{}, err
	}

	return s.buildSettings(mgr), nil
}

// MapBrowserDiagnosticEvent converts a domain DiagnosticEvent into the desktop DTO.
func MapBrowserDiagnosticEvent(tabID string, ev browser.DiagnosticEvent) BrowserDiagnosticEvent {
	var codecs []string
	if len(ev.UnsupportedCodecs) > 0 {
		codecs = append([]string(nil), ev.UnsupportedCodecs...)
	}
	return BrowserDiagnosticEvent{
		TabID:             tabID,
		ID:                ev.ID,
		Kind:              string(ev.Kind),
		Severity:          ev.Severity,
		Summary:           ev.Summary,
		Codec:             ev.Codec,
		MimeType:          ev.MimeType,
		MediaOrigin:       ev.MediaOrigin,
		MediaErrorCode:    ev.MediaErrorCode,
		PipelineErrorType: ev.PipelineErrorType,
		UnsupportedCodecs: codecs,
		FailedMediaCount:  ev.FailedMediaCount,
		PlayingMediaCount: ev.PlayingMediaCount,
		SuggestedEngine:   string(ev.SuggestedEngine),
		OccurredAt:        ev.OccurredAt,
	}
}

// MapBrowserEngineSwitchRequest converts a domain EngineSwitchApprovalRequest
// into the desktop DTO, attaching the tab's redacted URL when available.
func MapBrowserEngineSwitchRequest(s *BrowserService, req browser.EngineSwitchApprovalRequest) BrowserEngineSwitchRequest {
	out := BrowserEngineSwitchRequest{
		RequestID:     req.RequestID,
		TabID:         req.TabID,
		Host:          req.Host,
		CurrentEngine: string(req.CurrentEngine),
		TargetEngine:  string(req.TargetEngine),
		Reason:        req.Reason,
		CreatedAt:     req.CreatedAt,
	}
	if s != nil && s.manager != nil && req.TabID != "" {
		if tab, err := s.manager.GetTab(req.TabID); err == nil && tab.URL != "" {
			out.URL = browser.RedactURL(tab.URL)
		}
	}
	return out
}

// EmitBrowserDiagnosticEvent emits a sanitized browser:diagnostics Wails event.
func EmitBrowserDiagnosticEvent(_ *BrowserService, tabID string, ev browser.DiagnosticEvent, emit func(name string, payload any)) {
	if emit == nil {
		return
	}
	emit(BrowserDiagnosticsEvent, MapBrowserDiagnosticEvent(tabID, ev))
}

// EmitBrowserSwitchRequestEvent emits a browser:switch_request Wails event.
func EmitBrowserSwitchRequestEvent(s *BrowserService, req browser.EngineSwitchApprovalRequest, emit func(name string, payload any)) {
	if emit == nil {
		return
	}
	emit(BrowserSwitchRequestEvent, MapBrowserEngineSwitchRequest(s, req))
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
			s.mu.Unlock()
		}
		emit(BrowserStatusEvent, s.buildStatus(s.manager))
		emit(BrowserEnginesEvent, s.buildEnginesStatus(s.manager))
		emit(BrowserTabsEvent, s.buildTabList(s.manager))
	case "tab_opened", "tab_closed", "tab_activated", "agent_page", "tab_engine_switched":
		list := s.buildTabList(s.manager)
		if ev.AgentBackground || (list.ActiveTabID != nil && *list.ActiveTabID == ev.TabID) {
			list.AgentProjectID = ev.AgentProjectID
			if tab, err := s.manager.GetTab(ev.TabID); err == nil && (ev.AgentBackground || ev.AgentProjectID != "") {
				list.AgentDocumentID = tab.DocumentID
				list.AgentBackground = ev.AgentBackground
				list.AgentProjectID = tab.ProjectID
			}
		}
		emit(BrowserTabsEvent, list)
		if ev.Operation == "tab_engine_switched" {
			emit(BrowserEnginesEvent, s.buildEnginesStatus(s.manager))
		}
	case "tab_updated":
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
		emit(BrowserEnginesEvent, s.buildEnginesStatus(s.manager))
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
		SystemManaged:     manifest.SystemManaged,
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
	rawTabs, id, revision := mgr.TabSnapshot()
	tabs := make([]BrowserTab, 0, len(rawTabs))
	for _, t := range rawTabs {
		tabs = append(tabs, s.mapTab(t))
	}
	var active *string
	if id != "" {
		active = &id
	}
	return BrowserTabList{
		Revision:    revision,
		Tabs:        tabs,
		ActiveTabID: active,
	}
}

func (s *BrowserService) mapTab(t browser.TabState) BrowserTab {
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
		ID:                      t.ID,
		ProjectID:               t.ProjectID,
		DocumentID:              t.DocumentID,
		Title:                   t.Title,
		URL:                     t.URL,
		FaviconURL:              t.FaviconURL,
		Active:                  t.Active,
		ParentTabID:             t.ParentTabID,
		Loading:                 t.Status == browser.NavStatusLoading,
		CanGoBack:               t.CanGoBack,
		CanGoForward:            t.CanGoForward,
		ZoomFactor:              zoom,
		Muted:                   t.Muted,
		Audible:                 false,
		Appearance:              appearance,
		ViewportPreset:          preset,
		Engine:                  string(t.Engine),
		EngineGeneration:        t.EngineGeneration,
		CompatibilitySuggestion: mapCompatSuggestion(t.CompatibilitySuggestion),
		BlockedCount:            t.BlockedCount,
		AdBlockPaused:           t.AdBlockPaused,
		AdBlockHost:             t.AdBlockHost,
		Crashed:                 t.Status == browser.NavStatusError,
		CrashReason:             t.LastError,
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
		SearchEngine:            string(st.SearchEngine),
		CustomSearchURL:         st.CustomSearchURL,
		DefaultZoom:             st.DefaultZoom,
		DefaultAppearance:       string(st.DefaultAppearance),
		DefaultViewportPreset:   preset,
		AIAccessEnabled:         st.AllowAIAccess,
		AdBlockEnabled:          st.AdBlockEnabled,
		AdBlockAllowlist:        allowlist,
		HideAnnotationPins:      st.HideAnnotationPins,
		DefaultEngine:           string(st.DefaultEngine),
		AgentEngineSwitchPolicy: string(st.AgentEngineSwitchPolicy),
		SiteEnginePreferences:   mapSiteEnginePreferences(st.SiteEnginePreferences),
	}
}

func (s *BrowserService) buildEnginesStatus(mgr *browser.Manager) BrowserEnginesStatus {
	st := mgr.ListEngines(context.Background())
	engines := make([]BrowserEngineInfo, 0, len(st.Engines))
	for _, e := range st.Engines {
		engines = append(engines, BrowserEngineInfo{
			ID:                  string(e.ID),
			DisplayName:         e.DisplayName,
			Installed:           e.Installed,
			Ready:               e.Ready,
			SystemManaged:       e.SystemManaged,
			IsDefault:           e.IsDefault,
			Version:             e.Version,
			State:               string(e.State),
			Capabilities:        mapEngineCapabilities(e.Capabilities),
			Limitations:         append([]string(nil), e.Limitations...),
			UnavailableFeatures: append([]string(nil), e.UnavailableFeatures...),
		})
	}
	return BrowserEnginesStatus{
		Platform:          st.Platform,
		DefaultEngine:     string(st.DefaultEngine),
		AgentSwitchPolicy: string(st.AgentSwitchPolicy),
		Engines:           engines,
		SitePreferences:   mapSiteEnginePreferences(st.SitePreferences),
	}
}

func (s *BrowserService) mapSwitchResult(res browser.SwitchResult) BrowserSwitchEngineResult {
	var dirtyFields int
	if res.DirtyForm != nil {
		dirtyFields = res.DirtyForm.FieldCount
	}
	return BrowserSwitchEngineResult{
		Tab:                 s.mapTab(res.Tab),
		PreviousEngine:      string(res.PreviousEngine),
		Engine:              string(res.Engine),
		Switched:            res.Switched,
		NeedsConfirmation:   res.NeedsConfirmation,
		DirtyFieldCount:     dirtyFields,
		Capabilities:        mapEngineCapabilities(res.Capabilities),
		UnavailableFeatures: append([]string(nil), res.UnavailableFeatures...),
		Limitations:         append([]string(nil), res.Limitations...),
		Note:                res.Note,
	}
}

func mapEngineCapabilities(c browser.EngineCapabilities) BrowserEngineCapabilities {
	return BrowserEngineCapabilities{
		Snapshots:         c.Snapshots,
		Actions:           c.Actions,
		FrameAccess:       c.FrameAccess,
		Annotations:       c.Annotations,
		Filtering:         c.Filtering,
		BlockedCount:      c.BlockedCount,
		Downloads:         c.Downloads,
		Screenshots:       c.Screenshots,
		FindInPage:        c.FindInPage,
		DevTools:          c.DevTools,
		MediaCodecs:       c.MediaCodecs,
		ViewportEmulation: c.ViewportEmulation,
	}
}

func mapCompatSuggestion(c *browser.CompatibilitySuggestion) *BrowserCompatSuggestion {
	if c == nil {
		return nil
	}
	return &BrowserCompatSuggestion{
		Host:            c.Host,
		IssueKind:       string(c.IssueKind),
		Reason:          c.Reason,
		CurrentEngine:   string(c.CurrentEngine),
		SuggestedEngine: string(c.SuggestedEngine),
		OccurredAt:      c.OccurredAt,
	}
}

func mapTabDiagnostics(d browser.TabDiagnostics) BrowserTabDiagnostics {
	issues := make([]BrowserDiagnosticEvent, 0, len(d.Issues))
	for _, ev := range d.Issues {
		issues = append(issues, MapBrowserDiagnosticEvent("", ev))
	}
	return BrowserTabDiagnostics{
		TabID:               d.TabID,
		Engine:              string(d.Engine),
		URL:                 d.URL,
		Issues:              issues,
		SuggestedEngine:     string(d.SuggestedEngine),
		SuggestionDismissed: d.SuggestionDismissed,
		RememberedEngine:    string(d.RememberedEngine),
		HasDirtyForm:        d.HasDirtyForm,
	}
}

func mapSiteEnginePreferences(prefs map[string]browser.EngineID) map[string]string {
	out := make(map[string]string, len(prefs))
	for host, eng := range prefs {
		out[host] = string(eng)
	}
	return out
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
