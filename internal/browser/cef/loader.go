package cef

import (
	"edzet/internal/browser"
)

// RuntimeHandle represents a dynamically loaded CEF shared library handle.
type RuntimeHandle struct {
	Handle        uintptr
	FrameworkPath string
	HelperPath    string
	HasLoadSymbol bool
	HasPumpSymbol bool
	Initialized   bool
}

// Loader abstracts platform-specific dynamic loading of the CEF shared library,
// external message pump scheduling, and native child-view management.
type Loader interface {
	LoadRuntime(frameworkPath, helperPath string) (*RuntimeHandle, error)
	UnloadRuntime(handle *RuntimeHandle) error
	ScheduleMessagePumpWork(delayMs int64)
	CreateChildView(parentHandle uintptr, bounds browser.ViewportRect) (uintptr, error)
	SetChildViewBounds(childHandle uintptr, bounds browser.ViewportRect) error
	SetChildViewVisible(childHandle uintptr, visible bool) error
	DestroyChildView(childHandle uintptr) error
}

// LiveInitConfig configures live CEF browser-process initialization via the
// platform C-API bridge (with zero link-time CEF dependency).
type LiveInitConfig struct {
	RuntimeDir      string
	FrameworkDir    string
	HelperPath      string
	RootCachePath   string
	UserAgent       string
	RemoteDebugPort int
}

// LiveTabConfig configures opening a live embedded CEF browser tab.
type LiveTabConfig struct {
	TabID              string
	InstanceToken      string
	ProfileID          string
	CachePath          string
	Ephemeral          bool
	URL                string
	ParentWindowHandle uintptr
	Bounds             browser.ViewportRect
	Visible            bool
}

// LiveCallbacks routes asynchronous and policy callbacks from the live CEF
// C-API bridge back to cef.Backend.
type LiveCallbacks struct {
	OnAfterCreated            func(tabID string, browserID int, viewHandle uintptr)
	OnBeforeClose             func(tabID string)
	OnAddressChange           func(tabID, url string)
	OnTitleChange             func(tabID, title string)
	OnFaviconChange           func(tabID, faviconURL string)
	OnFullscreenChange        func(tabID string, fullscreen bool)
	OnLoadingStateChange      func(tabID string, isLoading, canGoBack, canGoForward bool)
	OnLoadError               func(tabID string, errorCode int, errorText, failedURL string)
	OnBeforeBrowse            func(tabID, url string, isMainFrame, userGesture, isRedirect bool) bool
	OnBeforeResourceLoad      func(tabID, url, resourceType string) bool
	OnBeforePopup             func(tabID, targetURL string, disposition PopupDisposition, userGesture bool) bool
	OnRenderProcessTerminated func(tabID string, status, errorCode int, errorText string)
	OnFindResult              func(tabID string, count, activeMatch int, finalUpdate bool)
	OnJSDialog                func(tabID, originURL, dialogType, message, defaultPrompt string)
	OnDialogClosed            func(tabID string)
	OnContextMenuAddNote      func(tabID string, x, y int)
	OnBeforeDownload          func(tabID, downloadURL, originalURL, suggestedName, mimeType string) (destPath string, allow bool)
	OnDownloadUpdated         func(tabID, fullPath, state string, receivedBytes int64)
}

// LiveBridge is optionally implemented by platform Loaders that support full
// live CEF C-API browser creation and control (implemented on macOS arm64).
type LiveBridge interface {
	InitCEF(handle *RuntimeHandle, cfg LiveInitConfig, cb LiveCallbacks) error
	ShutdownCEF() error
	OpenLiveTab(cfg LiveTabConfig) error
	CloseLiveTab(tabID string) error
	NavigateLiveTab(tabID, url string) error
	GoBackLiveTab(tabID string) error
	GoForwardLiveTab(tabID string) error
	ReloadLiveTab(tabID string, ignoreCache bool) error
	StopLiveTab(tabID string) error
	SetZoomLiveTab(tabID string, zoomLevel float64) error
	SetMutedLiveTab(tabID string, muted bool) error
	FindLiveTab(tabID, query string, forward, matchCase, findNext bool) error
	StopFindLiveTab(tabID string, clearSelection bool) error
	SetBoundsLiveTab(tabID string, bounds browser.ViewportRect) error
	SetVisibleLiveTab(tabID string, visible bool) error
	ResolveJSDialogLiveTab(tabID string, accept bool, promptText string) error
	ClearProfileLive(profileID string) error
}
