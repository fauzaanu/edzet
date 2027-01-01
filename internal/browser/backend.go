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

// BeforeDownloadRequest carries metadata from the native browser engine when a
// download is about to start.
type BeforeDownloadRequest struct {
	TabID         string
	URL           string
	OriginalURL   string
	PageURL       string
	SuggestedName string
	MimeType      string
}

// DownloadUpdateEvent carries completion, cancellation, block, or failure
// updates from the native browser engine.
type DownloadUpdateEvent struct {
	TabID         string
	FullPath      string
	Filename      string
	MimeType      string
	State         string
	ReceivedBytes int64
	Error         string
}

// BackendConfig supplies runtime paths, policy, and callbacks to Backend.Init.
type BackendConfig struct {
	EngineID                   EngineID
	ChromiumVersion            string
	ProfilesRoot               string
	URLPolicy                  *URLPolicy
	ParentWindowHandle         uintptr
	ParentWindowHandleProvider func() uintptr
	OnTabEvent                 func(TabEvent)
	OnPopupRequested           func(PopupRequest)
	OnContextMenuAddNote       func(tabID string, x, y int)
	OnBeforeDownload           func(req BeforeDownloadRequest) (destPath string, allow bool)
	OnDownloadUpdated          func(ev DownloadUpdateEvent)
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
	Bounds            *ViewportRect
	Visible           bool
	AllowExtensionURL bool
}

// Backend abstracts the embedded browser engine (implemented by
// internal/browser/electron in production and by mock backends in tests).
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
	CaptureViewportPreview(ctx context.Context, endpoint, tabID string) (string, error)
	GetCookies(ctx context.Context, endpoint, tabID, targetURL string) ([]Cookie, error)
	InvalidateRefs(tabID string, epoch uint64)
	CloseTab(tabID string) error
	Close() error
}

// OverlayBackend is an optional capability interface for backends that host
// Shadow DOM annotations, viewport screenshots, and ref invalidation directly
// without a CDP WebSocket.
type OverlayBackend interface {
	SetAnnotationHandler(fn func(tabID, instanceToken string, ev annotations.OverlayEvent))
	EnsureOverlay(ctx context.Context, tabID string) error
	SyncAnnotations(ctx context.Context, tabID string, anns []annotations.OverlayAnnotation, visible bool, activeNodeID string) error
	StartPinMode(ctx context.Context, tabID, repinAnnotationID string) error
	CancelPinMode(ctx context.Context, tabID string) error
	AddNoteAtPoint(ctx context.Context, tabID string, x, y float64) error
	FocusAnnotation(ctx context.Context, tabID, annotationID string) error
	SetPinsVisible(ctx context.Context, tabID string, visible bool) error
	CaptureViewportPreview(ctx context.Context, tabID string) (string, error)
	InvalidateRefs(tabID string, epoch uint64)
}

// CookieBackend is an optional capability interface for backends that expose
// tab cookies directly when CDP is absent.
type CookieBackend interface {
	GetCookies(ctx context.Context, tabID, targetURL string) ([]Cookie, error)
}

// DirtyFormProbeBackend is an optional capability interface for backends that
// probe unsaved form input and beforeunload handlers.
type DirtyFormProbeBackend interface {
	CheckDirtyForm(ctx context.Context, tabID string) (DirtyFormState, error)
}

// DiagnosticsBackend is an optional capability interface for backends that
// report corroborated page diagnostics directly.
type DiagnosticsBackend interface {
	SetDiagnosticHandler(fn func(tabID, instanceToken string, ev DiagnosticEvent))
}

// CDPDiagnosticsProvider is optionally implemented by a CDPProvider (such as
// *CDPBridge) to stream sanitized page and CDP Media domain diagnostics.
type CDPDiagnosticsProvider interface {
	SetDiagnosticHandler(fn func(tabID string, ev DiagnosticEvent))
	EnsureDiagnostics(ctx context.Context, endpoint, tabID string) error
}

// CDPDetachableProvider is optionally implemented by a CDPProvider (such as
// *CDPBridge) to inspect attachment state and cleanly detach a tab's debugger
// without closing the tab.
type CDPDetachableProvider interface {
	IsTabAttached(tabID string) bool
	DetachTab(tabID string) error
}

// ViewportPreviewBackend is an optional capability interface for backends that
// capture a lightweight viewport preview natively (e.g. Electron
// webContents.capturePage) without attaching a CDP debugger.
type ViewportPreviewBackend interface {
	CaptureViewportPreview(ctx context.Context, tabID string) (string, error)
}

// CDPDirtyFormProvider is optionally implemented by a CDPProvider (such as
// *CDPBridge) to probe unsaved form state.
type CDPDirtyFormProvider interface {
	CheckDirtyForm(ctx context.Context, endpoint, tabID string) (DirtyFormState, error)
}

// CDPScreenshotProvider is optionally implemented by a CDPProvider (such as
// *CDPBridge) to capture viewport, full-page, element, or region screenshots.
type CDPScreenshotProvider interface {
	CaptureScreenshot(ctx context.Context, endpoint, tabID string, opts ScreenshotOptions) (ScreenshotResult, error)
}

// ScreenshotBackend is an optional capability interface for backends (such as
// test backends) that capture viewport, element, or region screenshots directly
// without a CDP WebSocket.
type ScreenshotBackend interface {
	CaptureScreenshot(ctx context.Context, tabID string, opts ScreenshotOptions) (ScreenshotResult, error)
}

// ExtensionBackend is an optional capability interface for backends (such as
// Electron) that manage Chrome extensions in isolated browser sessions.
type ExtensionBackend interface {
	ListExtensions(ctx context.Context) ([]ExtensionSummary, error)
	TriggerExtension(ctx context.Context, extensionID string) (ExtensionTriggerResult, error)
	SetExtensionTabOpener(fn func(ctx context.Context, extURL string) (string, error))
}

// ExtensionPopupBackend is an optional capability interface for backends that
// expose the currently open AI-authorized Chrome extension popup metadata.
type ExtensionPopupBackend interface {
	GetAIExtensionPopup(ctx context.Context) (ExtensionPopupInfo, error)
}
