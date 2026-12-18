package browser

import (
	"context"

	"edzet/internal/browser/annotations"
)

// TabEventKind categorizes asynchronous notifications from a Backend about a tab.
type TabEventKind string

const (
	TabEventNavigated  TabEventKind = "navigated"
	TabEventTitle      TabEventKind = "title"
	TabEventFavicon    TabEventKind = "favicon"
	TabEventStatus     TabEventKind = "status"
	TabEventDialog     TabEventKind = "dialog"
	TabEventFind       TabEventKind = "find"
	TabEventClosed     TabEventKind = "closed"
	TabEventError      TabEventKind = "error"
	TabEventDiagnostic TabEventKind = "diagnostic"
)

// TabEvent carries backend-observed state transitions back to Manager.
type TabEvent struct {
	Kind          TabEventKind     `json:"kind"`
	TabID         string           `json:"tabId"`
	Engine        EngineID         `json:"engine,omitempty"`
	InstanceToken string           `json:"instanceToken,omitempty"`
	URL           string           `json:"url,omitempty"`
	Title         string           `json:"title,omitempty"`
	FaviconURL    string           `json:"faviconUrl,omitempty"`
	Status        NavStatus        `json:"status,omitempty"`
	CanGoBack     *bool            `json:"canGoBack,omitempty"`
	CanGoForward  *bool            `json:"canGoForward,omitempty"`
	Dialog        *DialogState     `json:"dialog,omitempty"`
	Find          *FindResult      `json:"find,omitempty"`
	Error         string           `json:"error,omitempty"`
	Diagnostic    *DiagnosticEvent `json:"diagnostic,omitempty"`
}

// PopupRequest describes a popup or target="_blank" navigation that the native
// backend asks Manager to open as a managed tab.
type PopupRequest struct {
	ParentTabID    string
	Engine         EngineID
	InstanceToken  string
	URL            string
	Background     bool
	IsOAuth        bool
	PreserveOpener bool
}

// BackendConfig supplies runtime paths, policy, and callbacks to Backend.Init.
type BackendConfig struct {
	EngineID                   EngineID
	WebKitStoreID              string
	RuntimeDir                 string
	FrameworkPath              string
	HelperPath                 string
	ChromiumVersion            string
	ProfilesRoot               string
	URLPolicy                  *URLPolicy
	ParentWindowHandle         uintptr
	ParentWindowHandleProvider func() uintptr
	OnTabEvent                 func(TabEvent)
	OnPopupRequested           func(PopupRequest)
	OnAdBlockCheck             func(tabID, reqURL, pageURL, resourceType string) bool
	OnContextMenuAddNote       func(tabID string, x, y int)
	OnBeforeDownload           func(tabID, downloadURL, suggestedName string) (destPath string, allow bool)
	OnDownloadUpdated          func(tabID, fullPath, state string, receivedBytes int64)
	OnDiagnostic               func(tabID, instanceToken string, ev DiagnosticEvent)
}

// OpenTabRequest carries parameters needed by a Backend to create a browser tab.
type OpenTabRequest struct {
	// CheckFile revalidates the binding on native page links and redirects.
	CheckFile     func() error
	TabID         string
	InstanceToken string
	ProfileDir    string
	URL           string
	Zoom          float64
	Appearance    Appearance
	Viewport      ViewportSetting
	Bounds        *ViewportRect
	Visible       bool
}

// Backend abstracts the native browser engine (implemented by internal/browser/cef
// in production and by mock backends in tests).
type Backend interface {
	Init(ctx context.Context, cfg BackendConfig) error
	Shutdown(ctx context.Context) error

	OpenTab(ctx context.Context, req OpenTabRequest) (TabState, error)
	CloseTab(ctx context.Context, tabID string) error
	Navigate(ctx context.Context, tabID, rawURL string) error
	Reload(ctx context.Context, tabID string, ignoreCache bool) error
	Stop(ctx context.Context, tabID string) error
	GoBack(ctx context.Context, tabID string) error
	GoForward(ctx context.Context, tabID string) error

	SetZoom(ctx context.Context, tabID string, zoom float64) error
	SetMuted(ctx context.Context, tabID string, muted bool) error
	SetAppearance(ctx context.Context, tabID string, appearance Appearance) error
	SetViewport(ctx context.Context, tabID string, viewport ViewportSetting) error
	SetBounds(ctx context.Context, tabID string, bounds ViewportRect) error
	SetVisible(ctx context.Context, tabID string, visible bool) error
	FindInPage(ctx context.Context, tabID, query string, forward, matchCase bool) (FindResult, error)

	DevToolsEndpoint(ctx context.Context, tabID string) (string, error)
	Snapshot(ctx context.Context, tabID string, opts SnapshotOptions) (SnapshotResult, error)
	Act(ctx context.Context, tabID string, req ActionRequest) (ActionResult, error)
	WaitFor(ctx context.Context, tabID string, req WaitRequest) error
	Evaluate(ctx context.Context, tabID string, req EvalRequest) (EvalResult, error)
	HandleDialog(ctx context.Context, tabID string, accept bool, promptText string) error

	ClearBrowsingData(ctx context.Context) error
}

// CDPProvider is an optional automation & overlay hook wired from
// internal/browser/cdp. When attached to Manager and the Backend exposes a
// DevTools WebSocket endpoint for a tab, automation and Shadow DOM overlay
// commands delegate to CDPProvider and ref caches are invalidated whenever
// SessionControl bumps a tab's epoch.
type CDPProvider interface {
	Snapshot(ctx context.Context, endpoint, tabID string, opts SnapshotOptions) (SnapshotResult, error)
	Act(ctx context.Context, endpoint, tabID string, req ActionRequest) (ActionResult, error)
	WaitFor(ctx context.Context, endpoint, tabID string, req WaitRequest) error
	Evaluate(ctx context.Context, endpoint, tabID string, req EvalRequest) (EvalResult, error)
	HandleDialog(ctx context.Context, endpoint, tabID string, accept bool, promptText string) error
	Resize(ctx context.Context, endpoint, tabID string, viewport ViewportSetting) error
	SetAppearance(ctx context.Context, endpoint, tabID string, appearance Appearance) error
	SetAnnotationHandler(fn func(tabID string, ev annotations.OverlayEvent))
	EnsureOverlay(ctx context.Context, endpoint, tabID string) error
	SyncAnnotations(ctx context.Context, endpoint, tabID string, anns []annotations.OverlayAnnotation, visible bool, activeNodeID string) error
	StartPinMode(ctx context.Context, endpoint, tabID, repinAnnotationID string) error
	CancelPinMode(ctx context.Context, endpoint, tabID string) error
	AddNoteAtPoint(ctx context.Context, endpoint, tabID string, x, y float64) error
	FocusAnnotation(ctx context.Context, endpoint, tabID, annotationID string) error
	SetPinsVisible(ctx context.Context, endpoint, tabID string, visible bool) error
	SyncCosmeticCSS(ctx context.Context, endpoint, tabID, css string) error
	CaptureViewportPreview(ctx context.Context, endpoint, tabID string) (string, error)
	GetCookies(ctx context.Context, endpoint, tabID, targetURL string) ([]Cookie, error)
	InvalidateRefs(tabID string, epoch uint64)
	CloseTab(tabID string) error
	Close() error
}

// OverlayBackend is an optional native capability interface for engines
// (such as macOS WebKit) that host Shadow DOM annotations, cosmetic CSS,
// viewport screenshots, and ref invalidation without a CDP WebSocket.
type OverlayBackend interface {
	SetAnnotationHandler(fn func(tabID, instanceToken string, ev annotations.OverlayEvent))
	EnsureOverlay(ctx context.Context, tabID string) error
	SyncAnnotations(ctx context.Context, tabID string, anns []annotations.OverlayAnnotation, visible bool, activeNodeID string) error
	StartPinMode(ctx context.Context, tabID, repinAnnotationID string) error
	CancelPinMode(ctx context.Context, tabID string) error
	AddNoteAtPoint(ctx context.Context, tabID string, x, y float64) error
	FocusAnnotation(ctx context.Context, tabID, annotationID string) error
	SetPinsVisible(ctx context.Context, tabID string, visible bool) error
	SyncCosmeticCSS(ctx context.Context, tabID, css string) error
	CaptureViewportPreview(ctx context.Context, tabID string) (string, error)
	InvalidateRefs(tabID string, epoch uint64)
}

// CookieBackend is an optional native capability interface for engines that
// expose tab cookies directly (e.g., WKHTTPCookieStore) when CDP is absent.
type CookieBackend interface {
	GetCookies(ctx context.Context, tabID, targetURL string) ([]Cookie, error)
}

// ContentRulesBackend is an optional native capability interface for engines
// that enforce ad-blocking rules via compiled content-blocker rule lists
// (e.g., WebKit WKContentRuleList).
type ContentRulesBackend interface {
	SyncAdBlockRules(ctx context.Context, enabled bool, rulesJSON string) error
}

// DirtyFormProbeBackend is an optional native capability interface for engines
// that probe unsaved form input and beforeunload handlers before switching.
type DirtyFormProbeBackend interface {
	CheckDirtyForm(ctx context.Context, tabID string) (DirtyFormState, error)
}

// DiagnosticsBackend is an optional native capability interface for engines
// that report corroborated compatibility diagnostics directly.
type DiagnosticsBackend interface {
	SetDiagnosticHandler(fn func(tabID, instanceToken string, ev DiagnosticEvent))
}

// CDPDiagnosticsProvider is optionally implemented by a CDPProvider (such as
// *CDPBridge) to stream sanitized page and CDP Media domain diagnostics.
type CDPDiagnosticsProvider interface {
	SetDiagnosticHandler(fn func(tabID string, ev DiagnosticEvent))
	EnsureDiagnostics(ctx context.Context, endpoint, tabID string) error
}

// CDPDirtyFormProvider is optionally implemented by a CDPProvider (such as
// *CDPBridge) to probe unsaved form state before switching engines.
type CDPDirtyFormProvider interface {
	CheckDirtyForm(ctx context.Context, endpoint, tabID string) (DirtyFormState, error)
}

// CDPScreenshotProvider is optionally implemented by a CDPProvider (such as
// *CDPBridge) to capture viewport, full-page, element, or region screenshots.
type CDPScreenshotProvider interface {
	CaptureScreenshot(ctx context.Context, endpoint, tabID string, opts ScreenshotOptions) (ScreenshotResult, error)
}

// ScreenshotBackend is an optional native capability interface for engines
// (such as macOS WebKit or test backends) that capture viewport, element, or
// region screenshots directly without a CDP WebSocket.
type ScreenshotBackend interface {
	CaptureScreenshot(ctx context.Context, tabID string, opts ScreenshotOptions) (ScreenshotResult, error)
}
