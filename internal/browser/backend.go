package browser

import "context"

// TabEventKind categorizes asynchronous notifications from a Backend about a tab.
type TabEventKind string

const (
	TabEventNavigated TabEventKind = "navigated"
	TabEventTitle     TabEventKind = "title"
	TabEventFavicon   TabEventKind = "favicon"
	TabEventStatus    TabEventKind = "status"
	TabEventDialog    TabEventKind = "dialog"
	TabEventFind      TabEventKind = "find"
	TabEventClosed    TabEventKind = "closed"
	TabEventError     TabEventKind = "error"
)

// TabEvent carries backend-observed state transitions back to Manager.
type TabEvent struct {
	Kind         TabEventKind `json:"kind"`
	TabID        string       `json:"tabId"`
	URL          string       `json:"url,omitempty"`
	Title        string       `json:"title,omitempty"`
	FaviconURL   string       `json:"faviconUrl,omitempty"`
	Status       NavStatus    `json:"status,omitempty"`
	CanGoBack    *bool        `json:"canGoBack,omitempty"`
	CanGoForward *bool        `json:"canGoForward,omitempty"`
	Dialog       *DialogState `json:"dialog,omitempty"`
	Find         *FindResult  `json:"find,omitempty"`
	Error        string       `json:"error,omitempty"`
}

// PopupRequest describes a popup or target="_blank" navigation that the native
// backend asks Manager to open as a managed tab in the parent's profile.
type PopupRequest struct {
	ParentTabID    string
	ProfileID      string
	URL            string
	Background     bool
	IsOAuth        bool
	PreserveOpener bool
}

// BackendConfig supplies runtime paths, policy, and callbacks to Backend.Init.
type BackendConfig struct {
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
}

// OpenTabRequest carries parameters needed by a Backend to create a browser tab.
type OpenTabRequest struct {
	TabID      string
	ProfileID  string
	ProfileDir string
	Ephemeral  bool
	URL        string
	Zoom       float64
	Appearance Appearance
	Viewport   ViewportSetting
	Bounds     *ViewportRect
	Visible    bool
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

	ClearProfileData(ctx context.Context, profileID string) error
}

// CDPProvider is an optional automation hook wired in Wave 2 from
// internal/browser/cdp. When attached to Manager and the Backend exposes a
// DevTools WebSocket endpoint for a tab, Snapshot, Act, WaitFor, Evaluate, and
// HandleDialog delegate to CDPProvider and ref caches are invalidated whenever
// SessionControl bumps a tab's epoch.
type CDPProvider interface {
	Snapshot(ctx context.Context, endpoint, tabID string, opts SnapshotOptions) (SnapshotResult, error)
	Act(ctx context.Context, endpoint, tabID string, req ActionRequest) (ActionResult, error)
	WaitFor(ctx context.Context, endpoint, tabID string, req WaitRequest) error
	Evaluate(ctx context.Context, endpoint, tabID string, req EvalRequest) (EvalResult, error)
	HandleDialog(ctx context.Context, endpoint, tabID string, accept bool, promptText string) error
	Resize(ctx context.Context, endpoint, tabID string, viewport ViewportSetting) error
	SetAppearance(ctx context.Context, endpoint, tabID string, appearance Appearance) error
	InvalidateRefs(tabID string, epoch uint64)
	CloseTab(tabID string) error
	Close() error
}
