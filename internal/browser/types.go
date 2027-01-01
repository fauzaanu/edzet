// Package browser implements Edzet's built-in Browser domain backed by
// Electron's embedded Chromium runtime: persistent session storage, Chrome
// extension support, always-on Shadow DOM page annotations, strict URL/origin
// confinement, ref-epoch tracking, diagnostics, and tab lifecycle orchestration.
package browser

import (
	"strings"

	"edzet/internal/browser/annotations"
	"edzet/internal/model"
)

// Event names emitted to the frontend. Payloads carry only metadata,
// diagnostics, and annotation events—never cookies, credentials, or full page
// text.
const (
	ChangedEventName    = "browser:changed"
	AnnotationEventName = "browser:annotation"
	DiagnosticEventName = "browser:diagnostics"
)

// Browser-specific structured error codes built on model.ErrorCode so desktop
// RPC and MCP adapters surface consistent machine-readable errors.
const (
	ErrAIDisabled          model.ErrorCode = "ai_disabled"
	ErrExtensionAIDisabled model.ErrorCode = "extension_ai_disabled"
	ErrEngineNotInstalled  model.ErrorCode = "engine_not_installed"
	ErrPluginDisabled      model.ErrorCode = "plugin_disabled"
	ErrURLBlocked          model.ErrorCode = "url_blocked"
	ErrEngineUnsupported   model.ErrorCode = "engine_unsupported"
)

// ExtensionPopupTabIDPrefix identifies a synthetic target ID addressing the
// currently open dedicated Chrome extension popup view (`ext-popup-<id>`).
const ExtensionPopupTabIDPrefix = "ext-popup-"

// BuildExtensionPopupTabID constructs the canonical synthetic target ID for an
// extension's open popup view.
func BuildExtensionPopupTabID(extensionID string) string {
	return ExtensionPopupTabIDPrefix + strings.TrimSpace(extensionID)
}

// IsExtensionPopupTabID reports whether tabID targets an open Chrome extension
// popup rather than a regular webpage tab.
func IsExtensionPopupTabID(tabID string) bool {
	trimmed := strings.TrimSpace(tabID)
	return strings.HasPrefix(trimmed, ExtensionPopupTabIDPrefix) && len(trimmed) > len(ExtensionPopupTabIDPrefix)
}

// NewError creates a structured Edzet error carrying a stable code.
func NewError(code model.ErrorCode, message string) *model.Error {
	return &model.Error{
		Code:    code,
		Message: message,
	}
}

// EngineState describes the lifecycle state of the embedded browser engine.
type EngineState string

const (
	EngineStateNotInstalled EngineState = "not_installed"
	EngineStateReady        EngineState = "ready"
	EngineStateRunning      EngineState = "running"
	EngineStateError        EngineState = "error"
)

// DiskUsage reports disk consumption for browser user profiles.
type DiskUsage struct {
	EngineBytes   int64 `json:"engineBytes"`
	ProfilesBytes int64 `json:"profilesBytes"`
	TotalBytes    int64 `json:"totalBytes"`
}

// EngineStatus describes the current state and footprint of the browser engine.
type EngineStatus struct {
	State           EngineState `json:"state"`
	Installed       bool        `json:"installed"`
	Ready           bool        `json:"ready"`
	SystemManaged   bool        `json:"systemManaged"`
	Version         string      `json:"version,omitempty"`
	ChromiumVersion string      `json:"chromiumVersion,omitempty"`
	Platform        string      `json:"platform"`
	EngineBytes     int64       `json:"engineBytes"`
	ProfilesBytes   int64       `json:"profilesBytes"`
	Error           string      `json:"error,omitempty"`
	PluginEnabled   bool        `json:"pluginEnabled"`
}

// DefaultProfileID is the internal directory name under
// <appData>/browser-profiles/default/ used for Edzet Browser's single
// persistent Chromium session.
const (
	DefaultProfileID = "default"
)

// AnnotationEvent is emitted as browser:annotation whenever a tab's Shadow DOM
// annotation overlay sends an event over the CDP runtime binding.
type AnnotationEvent struct {
	TabID string                   `json:"tabId"`
	Event annotations.OverlayEvent `json:"event"`
}

// NavStatus represents a tab's navigation progress state.
type NavStatus string

const (
	NavStatusIdle    NavStatus = "idle"
	NavStatusLoading NavStatus = "loading"
	NavStatusLoaded  NavStatus = "loaded"
	NavStatusError   NavStatus = "error"
)

// One control strip, up to sixteen page cards and one flyout.
const MaxChromeRects = 18

// ViewportRect specifies the bounds (in logical DIP coordinates) and optional
// device pixel ratio of a browser child view or element.
type ViewportRect struct {
	// Non-overlapping app controls in viewport-local CSS pixels (x, y, width, height, radius).
	Chrome            [MaxChromeRects][5]float64 `json:"-"`
	X                 float64                    `json:"x"`
	Y                 float64                    `json:"y"`
	Width             float64                    `json:"width"`
	Height            float64                    `json:"height"`
	DeviceScaleFactor float64                    `json:"deviceScaleFactor,omitempty"`
}

// ViewportSetting configures responsive or emulated viewport dimensions.
type ViewportSetting struct {
	Preset            string  `json:"preset,omitempty"`
	Width             int     `json:"width,omitempty"`
	Height            int     `json:"height,omitempty"`
	DeviceScaleFactor float64 `json:"deviceScaleFactor,omitempty"`
	Mobile            bool    `json:"mobile,omitempty"`
}

// Appearance controls preferred color scheme emulation for a tab or default.
type Appearance string

const (
	AppearanceSystem Appearance = "system"
	AppearanceLight  Appearance = "light"
	AppearanceDark   Appearance = "dark"
)

// SearchEngine identifies the address-bar search provider.
type SearchEngine string

const (
	SearchEngineGoogle     SearchEngine = "google"
	SearchEngineDuckDuckGo SearchEngine = "duckduckgo"
	SearchEngineBing       SearchEngine = "bing"
	SearchEngineKagi       SearchEngine = "kagi"
	SearchEngineCustom     SearchEngine = "custom"
)

// DialogState captures an active JavaScript dialog on a tab.
type DialogState struct {
	Open          bool   `json:"open"`
	Type          string `json:"type,omitempty"`
	Message       string `json:"message,omitempty"`
	DefaultPrompt string `json:"defaultPrompt,omitempty"`
	URL           string `json:"url,omitempty"`
}

// TabState is the snapshot of a browser tab exposed to the UI and MCP tools.
type TabState struct {
	ProjectID     string          `json:"projectId,omitempty"`
	DocumentID    string          `json:"documentId,omitempty"`
	ID            string          `json:"id"`
	URL           string          `json:"url"`
	Title         string          `json:"title"`
	FaviconURL    string          `json:"faviconUrl,omitempty"`
	Status        NavStatus       `json:"status"`
	CanGoBack     bool            `json:"canGoBack"`
	CanGoForward  bool            `json:"canGoForward"`
	Zoom          float64         `json:"zoom"`
	Muted         bool            `json:"muted"`
	Appearance    Appearance      `json:"appearance"`
	Viewport      ViewportSetting `json:"viewport"`
	Bounds        *ViewportRect   `json:"bounds,omitempty"`
	Active        bool            `json:"active"`
	Visible       bool            `json:"visible"`
	ParentTabID   string          `json:"parentTabId,omitempty"`
	Epoch         uint64          `json:"epoch"`
	Engine        EngineID        `json:"engine"`
	Dialog        *DialogState    `json:"dialog,omitempty"`
	LastError     string          `json:"lastError,omitempty"`
	CreatedAt     string          `json:"createdAt"`
	UpdatedAt     string          `json:"updatedAt"`
}

// SnapshotOptions configures accessibility/DOM snapshot capture for AI tools.
type SnapshotOptions struct {
	InteractiveOnly bool   `json:"interactiveOnly,omitempty"`
	MaxDepth        int    `json:"maxDepth,omitempty"`
	MaxNodes        int    `json:"maxNodes,omitempty"`
	Selector        string `json:"selector,omitempty"`
	IncludeText     bool   `json:"includeText,omitempty"`
	IncludeBounds   bool   `json:"includeBounds,omitempty"`
}

// SnapshotNode represents one node in a structured page snapshot.
type SnapshotNode struct {
	Ref         string         `json:"ref,omitempty"`
	Role        string         `json:"role"`
	Name        string         `json:"name,omitempty"`
	Value       string         `json:"value,omitempty"`
	Description string         `json:"description,omitempty"`
	Tag         string         `json:"tag,omitempty"`
	Focused     bool           `json:"focused,omitempty"`
	Disabled    bool           `json:"disabled,omitempty"`
	Checked     *bool          `json:"checked,omitempty"`
	Expanded    *bool          `json:"expanded,omitempty"`
	Selected    *bool          `json:"selected,omitempty"`
	Bounds      *ViewportRect  `json:"bounds,omitempty"`
	Children    []SnapshotNode `json:"children,omitempty"`
}

// SnapshotResult is the structured output of a page snapshot.
type SnapshotResult struct {
	TabID       string         `json:"tabId"`
	URL         string         `json:"url"`
	Title       string         `json:"title"`
	ContentType string         `json:"contentType,omitempty"`
	IsPDF       bool           `json:"isPdf,omitempty"`
	PDFURL      string         `json:"-"`
	Epoch       uint64         `json:"epoch"`
	Text        string         `json:"text,omitempty"`
	Nodes       []SnapshotNode `json:"nodes,omitempty"`
	Truncated   bool           `json:"truncated,omitempty"`
	CapturedAt  string         `json:"capturedAt"`
}

// ActionRequest describes an interactive browser action invoked by an agent.
type ActionRequest struct {
	Action     string   `json:"action"`
	Ref        string   `json:"ref,omitempty"`
	Selector   string   `json:"selector,omitempty"`
	Text       string   `json:"text,omitempty"`
	Key        string   `json:"key,omitempty"`
	Value      string   `json:"value,omitempty"`
	Values     []string `json:"values,omitempty"`
	X          *float64 `json:"x,omitempty"`
	Y          *float64 `json:"y,omitempty"`
	ToRef      string   `json:"toRef,omitempty"`
	ToSelector string   `json:"toSelector,omitempty"`
	ToX        *float64 `json:"toX,omitempty"`
	ToY        *float64 `json:"toY,omitempty"`
	DeltaX     float64  `json:"deltaX,omitempty"`
	DeltaY     float64  `json:"deltaY,omitempty"`
	Button     string   `json:"button,omitempty"`
	Modifiers  []string `json:"modifiers,omitempty"`
	Submit     bool     `json:"submit,omitempty"`
	Epoch      uint64   `json:"epoch,omitempty"`
	TimeoutMs  int      `json:"timeoutMs,omitempty"`
}

// ActionResult summarizes the outcome of an ActionRequest.
type ActionResult struct {
	OK        bool             `json:"ok"`
	URL       string           `json:"url,omitempty"`
	Title     string           `json:"title,omitempty"`
	Epoch     uint64           `json:"epoch"`
	Message   string           `json:"message,omitempty"`
	Downloads []DownloadRecord `json:"downloads,omitempty"`
}

// WaitRequest describes a wait condition for a tab.
type WaitRequest struct {
	Condition  string `json:"condition"`
	Selector   string `json:"selector,omitempty"`
	Ref        string `json:"ref,omitempty"`
	Text       string `json:"text,omitempty"`
	URLPattern string `json:"urlPattern,omitempty"`
	TimeoutMs  int    `json:"timeoutMs,omitempty"`
}

// EvalRequest describes a bounded JavaScript evaluation on a tab.
type EvalRequest struct {
	Expression    string `json:"expression"`
	AwaitPromise  bool   `json:"awaitPromise,omitempty"`
	ReturnByValue bool   `json:"returnByValue,omitempty"`
	TimeoutMs     int    `json:"timeoutMs,omitempty"`
}

// EvalResult holds the serialized result of an EvalRequest.
type EvalResult struct {
	Value     any              `json:"value,omitempty"`
	Type      string           `json:"type,omitempty"`
	Exception string           `json:"exception,omitempty"`
	Truncated bool             `json:"truncated,omitempty"`
	Downloads []DownloadRecord `json:"downloads,omitempty"`
}

// FindResult summarizes an in-page text search match state.
type FindResult struct {
	Count       int  `json:"count"`
	ActiveMatch int  `json:"activeMatch"`
	Final       bool `json:"final"`
}

// Default agent browser viewport presets for agent-opened browser tabs.
const (
	AgentViewportDesktop = "desktop"
	AgentViewportTablet  = "tablet"
	AgentViewportMobile  = "mobile"
)

// BrowserSettings stores user-configurable defaults for the Browser plugin.
type BrowserSettings struct {
	AllowAIAccess        bool            `json:"allowAIAccess"`
	SearchEngine         SearchEngine    `json:"searchEngine"`
	CustomSearchURL      string          `json:"customSearchUrl,omitempty"`
	DefaultZoom          float64         `json:"defaultZoom"`
	DefaultAppearance    Appearance      `json:"defaultAppearance"`
	DefaultViewport      ViewportSetting `json:"defaultViewport"`
	DefaultAgentViewport string          `json:"defaultAgentViewport,omitempty"`
	HideAnnotationPins   bool            `json:"hideAnnotationPins"`
}

// Cookie represents a browser cookie fetched via CDP for authenticated
// downloads. Cookies are transient and never emitted over events or logs.
type Cookie struct {
	Name     string `json:"name"`
	Value    string `json:"value"`
	Domain   string `json:"domain,omitempty"`
	Path     string `json:"path,omitempty"`
	Secure   bool   `json:"secure,omitempty"`
	HTTPOnly bool   `json:"httpOnly,omitempty"`
}

// DownloadRequest describes a streaming asset/file download into the open
// vault's .edzet-assets/ folder.
type DownloadRequest struct {
	URL       string `json:"url"`
	TabID     string `json:"tabId,omitempty"`
	ProjectID string `json:"projectId,omitempty"`
	Filename  string `json:"filename,omitempty"`
	AssetsDir string `json:"assetsDir,omitempty"`
}

// DownloadResult describes a completed streaming download saved inside the
// open vault's .edzet-assets/ directory.
type DownloadResult struct {
	VaultPath string `json:"vaultPath"`
	FullPath  string `json:"fullPath,omitempty"`
	Filename  string `json:"filename"`
	MimeType  string `json:"mimeType"`
	SizeBytes int64  `json:"sizeBytes"`
	URL       string `json:"url"`
	FinalURL  string `json:"finalUrl"`
	Markdown  string `json:"markdown"`
}

// DownloadRecord tracks a browser download (native or agent-initiated) saved
// inside the folder's .edzet-assets/ directory or rejected/failed.
type DownloadRecord struct {
	ID          string `json:"id"`
	TabID       string `json:"tabId,omitempty"`
	ProjectID   string `json:"projectId,omitempty"`
	Filename    string `json:"filename,omitempty"`
	VaultPath   string `json:"vaultPath,omitempty"`
	FullPath    string `json:"fullPath,omitempty"`
	MimeType    string `json:"mimeType,omitempty"`
	SizeBytes   int64  `json:"sizeBytes,omitempty"`
	State       string `json:"state"`
	Error       string `json:"error,omitempty"`
	StartedAt   string `json:"startedAt"`
	CompletedAt string `json:"completedAt,omitempty"`
	seq         uint64
}

// ChangedEvent is emitted as browser:changed whenever tab, plugin,
// download, or settings state changes. It never carries page content, cookies,
// or tokens.
type ChangedEvent struct {
	AgentBackground bool     `json:"agentBackground,omitempty"`
	AgentProjectID  string   `json:"agentProjectId,omitempty"`
	Operation       string   `json:"operation"`
	TabID           string   `json:"tabId,omitempty"`
	ProjectID       string   `json:"projectId,omitempty"`
	Epoch           uint64   `json:"epoch,omitempty"`
	Engine          EngineID `json:"engine,omitempty"`
	PluginEnabled   *bool    `json:"pluginEnabled,omitempty"`
	Filename        string   `json:"filename,omitempty"`
	VaultPath       string   `json:"vaultPath,omitempty"`
	FullPath        string   `json:"fullPath,omitempty"`
	MimeType        string   `json:"mimeType,omitempty"`
	SizeBytes       int64    `json:"sizeBytes,omitempty"`
	State           string   `json:"state,omitempty"`
	Error           string   `json:"error,omitempty"`
}

const (
	// MaxScreenshotBytes caps the raw encoded PNG/JPEG bytes returned by CaptureScreenshot.
	MaxScreenshotBytes = 16 << 20
	// MaxScreenshotDimension caps screenshot clip/image width and height.
	MaxScreenshotDimension = 16384
	// MaxScreenshotPadding caps extra padding around an element screenshot in CSS pixels.
	MaxScreenshotPadding = 200.0
	// DefaultScreenshotQuality is the default JPEG quality (1..100).
	DefaultScreenshotQuality = 85
)

// ScreenshotClip specifies a capture rectangle in CSS pixels.
type ScreenshotClip struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// ScreenshotOptions configures a browser screenshot capture.
type ScreenshotOptions struct {
	Selector           string          `json:"selector,omitempty"`
	Ref                string          `json:"ref,omitempty"`
	Clip               *ScreenshotClip `json:"clip,omitempty"`
	FullPage           bool            `json:"fullPage,omitempty"`
	Padding            float64         `json:"padding,omitempty"`
	ScrollIntoView     *bool           `json:"scrollIntoView,omitempty"`
	Format             string          `json:"format,omitempty"`
	Quality            int             `json:"quality,omitempty"`
	IncludeAnnotations bool            `json:"includeAnnotations,omitempty"`
	Epoch              uint64          `json:"epoch,omitempty"`
}

// ScreenshotResult contains the captured image bytes and normalized metadata.
type ScreenshotResult struct {
	TabID        string          `json:"tabId"`
	DocumentID   string          `json:"documentId,omitempty"`
	URL          string          `json:"url"`
	Title        string          `json:"title"`
	Engine       EngineID        `json:"engine"`
	Format       string          `json:"format"`
	MIMEType     string          `json:"mimeType"`
	Data         []byte          `json:"-"`
	Width        int             `json:"width"`
	Height       int             `json:"height"`
	Bytes        int             `json:"bytes"`
	CapturedAt   string          `json:"capturedAt"`
	TargetKind   string          `json:"targetKind"`
	Selector     string          `json:"selector,omitempty"`
	Ref          string          `json:"ref,omitempty"`
	ElementLabel string          `json:"elementLabel,omitempty"`
	Clip         *ScreenshotClip `json:"clip,omitempty"`
}

// ExtensionSummary describes safe, read-only metadata for an installed Chrome
// extension exposed to Go and opt-in Edzet Chat tools.
type ExtensionSummary struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Version     string `json:"version"`
	Description string `json:"description"`
	Enabled     bool   `json:"enabled"`
	AllowAIChat  bool   `json:"allowAiChat"`
	HasPopup     bool   `json:"hasPopup"`
	HasSidePanel bool   `json:"hasSidePanel,omitempty"`
	HasOptions   bool   `json:"hasOptions"`
}

// ExtensionPopupInfo describes the currently open Chrome extension popup when
// its extension has been explicitly opted in to Allow AI Chat by the user.
type ExtensionPopupInfo struct {
	Open        bool   `json:"open"`
	TabID       string `json:"tabId,omitempty"`
	ExtensionID string `json:"extensionId,omitempty"`
	Name        string `json:"name,omitempty"`
	Title       string `json:"title,omitempty"`
	URL         string `json:"url,omitempty"`
	AllowAIChat bool   `json:"allowAiChat,omitempty"`
}

// ExtensionTriggerResult describes the outcome of triggering an installed
// Chrome extension (e.g. opening its popup or options page).
type ExtensionTriggerResult struct {
	OK        bool   `json:"ok"`
	ID        string `json:"id"`
	Name      string `json:"name"`
	Action    string `json:"action"`
	URL       string `json:"url,omitempty"`
	Title     string `json:"title,omitempty"`
	TabID     string `json:"tabId,omitempty"`
	PopupOpen bool   `json:"popupOpen,omitempty"`
	Message   string `json:"message,omitempty"`
}
