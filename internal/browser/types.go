// Package browser implements Edzet's built-in Browser domain: on-demand native
// Chromium (CEF) runtime installation, persistent session storage, built-in ad
// blocking, always-on Shadow DOM page annotations, strict URL/origin
// confinement, ref-epoch tracking, and tab lifecycle orchestration.
package browser

import (
	"edzet/internal/browser/annotations"
	"edzet/internal/model"
)

// Event names emitted to the frontend over Wails events. Payloads carry only
// metadata, annotation events, and progress—never cookies, credentials, or
// full page text.
const (
	ChangedEventName        = "browser:changed"
	EngineProgressEventName = "browser:engine-progress"
	AnnotationEventName     = "browser:annotation"
	EnginesEventName        = "browser:engines"
	DiagnosticEventName     = "browser:diagnostics"
	SwitchRequestEventName  = "browser:switch_request"
)

// Browser-specific structured error codes built on model.ErrorCode so Wails and
// MCP adapters surface consistent machine-readable errors.
const (
	ErrAIDisabled         model.ErrorCode = "ai_disabled"
	ErrEngineNotInstalled model.ErrorCode = "engine_not_installed"
	ErrPluginDisabled     model.ErrorCode = "plugin_disabled"
	ErrURLBlocked         model.ErrorCode = "url_blocked"
	ErrPolicyDenied       model.ErrorCode = "policy_denied"
	ErrDirtyForm          model.ErrorCode = "dirty_form"
	ErrSwitchLoop         model.ErrorCode = "switch_loop"
	ErrApprovalRequired   model.ErrorCode = "approval_required"
	ErrApprovalDenied     model.ErrorCode = "approval_denied"
	ErrEngineUnsupported  model.ErrorCode = "engine_unsupported"
	ErrEngineUnavailable  model.ErrorCode = "engine_unavailable"
)

// NewError creates a structured Edzet error carrying a stable code.
func NewError(code model.ErrorCode, message string) *model.Error {
	return &model.Error{
		Code:    code,
		Message: message,
	}
}

// EngineState describes the lifecycle state of the on-demand browser engine.
type EngineState string

const (
	EngineStateNotInstalled EngineState = "not_installed"
	EngineStateDownloading  EngineState = "downloading"
	EngineStateVerifying    EngineState = "verifying"
	EngineStateExtracting   EngineState = "extracting"
	EngineStateReady        EngineState = "ready"
	EngineStateRunning      EngineState = "running"
	EngineStateError        EngineState = "error"
)

// EngineProgress is emitted as browser:engine-progress while installing or
// updating the on-demand Chromium runtime.
type EngineProgress struct {
	Stage           EngineState `json:"stage"`
	Version         string      `json:"version,omitempty"`
	DownloadedBytes int64       `json:"downloadedBytes"`
	TotalBytes      int64       `json:"totalBytes"`
	Percent         int         `json:"percent"`
	Message         string      `json:"message,omitempty"`
	Error           string      `json:"error,omitempty"`
}

// DiskUsage reports disk consumption separately for the browser runtime binary
// and persistent user profiles.
type DiskUsage struct {
	EngineBytes   int64 `json:"engineBytes"`
	ProfilesBytes int64 `json:"profilesBytes"`
	TotalBytes    int64 `json:"totalBytes"`
}

// EngineStatus describes the current state and footprint of the browser engine.
type EngineStatus struct {
	State           EngineState    `json:"state"`
	Installed       bool           `json:"installed"`
	Version         string         `json:"version,omitempty"`
	ChromiumVersion string         `json:"chromiumVersion,omitempty"`
	Platform        string         `json:"platform"`
	InstallDir      string         `json:"installDir,omitempty"`
	Progress        EngineProgress `json:"progress"`
	EngineBytes     int64          `json:"engineBytes"`
	ProfilesBytes   int64          `json:"profilesBytes"`
	Error           string         `json:"error,omitempty"`
	PluginEnabled   bool           `json:"pluginEnabled"`
}

// RuntimeManifest identifies a system runtime or a pinned CEF archive.
type RuntimeManifest struct {
	SystemManaged       bool     `json:"systemManaged,omitempty"`
	Platform            string   `json:"platform"`
	CEFVersion          string   `json:"cefVersion"`
	ChromiumVersion     string   `json:"chromiumVersion"`
	ReleaseTag          string   `json:"releaseTag"`
	ArchiveName         string   `json:"archiveName"`
	Size                int64    `json:"size"`
	SHA256              string   `json:"sha256"`
	DownloadURL         string   `json:"downloadUrl"`
	BinaryRelPath       string   `json:"binaryRelPath"`
	HelperRelPath       string   `json:"helperRelPath"`
	ExtraHelperRelPaths []string `json:"extraHelperRelPaths,omitempty"`
}

// DefaultProfileID is the internal directory name under
// <appData>/browser-profiles/default/ used for Edzet Browser's single
// persistent Chromium session.
const (
	DefaultProfileID = "default"
)

// AdBlockStatus reports the current built-in ad blocker state and counters.
type AdBlockStatus struct {
	Enabled      bool     `json:"enabled"`
	Paused       bool     `json:"paused"`
	Host         string   `json:"host,omitempty"`
	BlockedCount int      `json:"blockedCount"`
	Allowlist    []string `json:"allowlist"`
	RuleCount    int      `json:"ruleCount"`
}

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
	ParentTabID             string                   `json:"parentTabId,omitempty"`
	Epoch                   uint64                   `json:"epoch"`
	Engine                  EngineID                 `json:"engine"`
	EngineGeneration        uint64                   `json:"engineGeneration"`
	CompatibilitySuggestion *CompatibilitySuggestion `json:"compatibilitySuggestion,omitempty"`
	Dialog                  *DialogState             `json:"dialog,omitempty"`
	BlockedCount  int             `json:"blockedCount"`
	AdBlockPaused bool            `json:"adBlockPaused"`
	AdBlockHost   string          `json:"adBlockHost,omitempty"`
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
	TabID      string         `json:"tabId"`
	URL        string         `json:"url"`
	Title      string         `json:"title"`
	Epoch      uint64         `json:"epoch"`
	Text       string         `json:"text,omitempty"`
	Nodes      []SnapshotNode `json:"nodes,omitempty"`
	Truncated  bool           `json:"truncated,omitempty"`
	CapturedAt string         `json:"capturedAt"`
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
	OK      bool   `json:"ok"`
	URL     string `json:"url,omitempty"`
	Title   string `json:"title,omitempty"`
	Epoch   uint64 `json:"epoch"`
	Message string `json:"message,omitempty"`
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
	Value     any    `json:"value,omitempty"`
	Type      string `json:"type,omitempty"`
	Exception string `json:"exception,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
}

// FindResult summarizes an in-page text search match state.
type FindResult struct {
	Count       int  `json:"count"`
	ActiveMatch int  `json:"activeMatch"`
	Final       bool `json:"final"`
}

// BrowserSettings stores user-configurable defaults for the Browser plugin.
type BrowserSettings struct {
	AllowAIAccess           bool                `json:"allowAIAccess"`
	SearchEngine            SearchEngine        `json:"searchEngine"`
	CustomSearchURL         string              `json:"customSearchUrl,omitempty"`
	DefaultZoom             float64             `json:"defaultZoom"`
	DefaultAppearance       Appearance          `json:"defaultAppearance"`
	DefaultViewport         ViewportSetting     `json:"defaultViewport"`
	AdBlockEnabled          bool                `json:"adBlockEnabled"`
	AdBlockAllowlist        []string            `json:"adBlockAllowlist"`
	HideAnnotationPins      bool                `json:"hideAnnotationPins"`
	DefaultEngine           EngineID            `json:"defaultEngine"`
	AgentEngineSwitchPolicy AgentSwitchPolicy   `json:"agentEngineSwitchPolicy"`
	SiteEnginePreferences   map[string]EngineID `json:"siteEnginePreferences"`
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
// vault's assets/ folder.
type DownloadRequest struct {
	URL       string `json:"url"`
	TabID     string `json:"tabId,omitempty"`
	Filename  string `json:"filename,omitempty"`
	AssetsDir string `json:"assetsDir,omitempty"`
}

// DownloadResult describes a completed streaming download saved inside the
// open vault's assets/ directory.
type DownloadResult struct {
	VaultPath string `json:"vaultPath"`
	Filename  string `json:"filename"`
	MimeType  string `json:"mimeType"`
	SizeBytes int64  `json:"sizeBytes"`
	URL       string `json:"url"`
	FinalURL  string `json:"finalUrl"`
	Markdown  string `json:"markdown"`
}

// ChangedEvent is emitted as browser:changed whenever tab, ad-block, engine,
// plugin, download, or settings state changes. It never carries page content,
// cookies, or tokens.
type ChangedEvent struct {
	AgentBackground bool        `json:"agentBackground,omitempty"`
	AgentProjectID  string      `json:"agentProjectId,omitempty"`
	Operation       string      `json:"operation"`
	TabID           string      `json:"tabId,omitempty"`
	Epoch           uint64      `json:"epoch,omitempty"`
	Engine          EngineID    `json:"engine,omitempty"`
	RequestID       string      `json:"requestId,omitempty"`
	EngineState     EngineState `json:"engineState,omitempty"`
	PluginEnabled   *bool       `json:"pluginEnabled,omitempty"`
	Filename        string      `json:"filename,omitempty"`
	VaultPath       string      `json:"vaultPath,omitempty"`
	SizeBytes       int64       `json:"sizeBytes,omitempty"`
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
