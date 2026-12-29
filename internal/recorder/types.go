// Package recorder implements Edzet's internal, off-by-default screen recorder
// engine, take store, non-destructive EDL/camera planner, and ephemeral media
// preview server.
package recorder

import (
	"context"
	"sync"
	"time"
)

const (
	// SchemaVersion is the current schema version for meta.json and cuts.json.
	SchemaVersion = 1

	// State values for RecorderState.State.
	StateIdle       = "idle"
	StateRecording  = "recording"
	StatePaused     = "paused"
	StateFinalizing = "finalizing"

	// TakeStatus values for TakeMeta.Status.
	TakeStatusRecording = "recording"
	TakeStatusReady     = "ready"
	TakeStatusError     = "error"

	// DesktopAudioScope values.
	AudioScopeEdzet = "edzet"
	AudioScopeAll   = "all"

	// CutSegment Action values.
	ActionKeep  = "keep"
	ActionCut   = "cut"
	ActionSpeed = "speed"

	// AspectRatio values.
	Aspect16x9 = "16:9"
	Aspect9x16 = "9:16"
	Aspect1x1  = "1:1"
	Aspect4x3  = "4:3"

	// VerticalFraming values.
	FramingAutoFollow = "auto-follow"
	FramingFit        = "fit"

	// Shadow presets.
	ShadowNone     = "none"
	ShadowSubtle   = "subtle"
	ShadowElevated = "elevated"

	// Export status values.
	ExportStatusRunning   = "running"
	ExportStatusDone      = "done"
	ExportStatusFailed    = "failed"
	ExportStatusCancelled = "cancelled"

	// Desktop event names.
	EventState          = "recorder:state"
	EventExportProgress = "recorder:export_progress"

	// ClockDomainMacOS is the canonical host-time clock domain on macOS.
	ClockDomainMacOS = "CMClockGetHostTimeClock"
	// ClockDomainMonotonic is the fallback clock domain on non-macOS platforms.
	ClockDomainMonotonic = "monotonic_unix_ns"
)

// Capabilities reports what the current platform build supports.
type Capabilities struct {
	Supported            bool   `json:"supported"`
	Platform             string `json:"platform"`
	OSVersion            string `json:"osVersion,omitempty"`
	Reason               string `json:"reason,omitempty"`
	SupportsDesktopAudio bool   `json:"supportsDesktopAudio"`
	SupportsMicrophone   bool   `json:"supportsMicrophone"`
	IsAdHocSigned        bool   `json:"isAdHocSigned"`
}

// PermissionStatus reports macOS TCC screen recording and microphone readiness.
type PermissionStatus struct {
	Granted         bool   `json:"granted"`
	ScreenRecording string `json:"screenRecording"` // "granted" | "denied" | "not_determined" | "unknown"
	Microphone      string `json:"microphone"`      // "granted" | "denied" | "not_determined" | "unknown"
	IsAdHocSigned   bool   `json:"isAdHocSigned"`
	NeedsRelaunch   bool   `json:"needsRelaunch,omitempty"`
	Hint            string `json:"hint,omitempty"`
}

// PermissionRequest asks the desktop host to trigger OS TCC prompts for
// screen recording and/or microphone access.
type PermissionRequest struct {
	Screen     bool `json:"screen"`
	Microphone bool `json:"microphone"`
}

// TargetWindowInfo identifies the host desktop window to capture (e.g. Electron BrowserWindow).
type TargetWindowInfo struct {
	WindowID    uint32  `json:"windowId,omitempty"`
	PID         int32   `json:"pid,omitempty"`
	ScaleFactor float64 `json:"scaleFactor,omitempty"`
}

// StartOptions configures a new capture session.
type StartOptions struct {
	Title             string `json:"title,omitempty"`
	FPS               int    `json:"fps,omitempty"`               // 30 or 60 (default 60)
	Codec             string `json:"codec,omitempty"`             // "h264" or "hevc" (default "h264")
	DesktopAudio      bool   `json:"desktopAudio"`                // capture Edzet/desktop audio
	DesktopAudioScope string `json:"desktopAudioScope,omitempty"` // "edzet" | "all" (default "edzet")
	Microphone        bool   `json:"microphone"`                  // capture microphone as separate track
}

// RecorderState is the live recording state broadcast over desktop events and RPC.
type RecorderState struct {
	State             string `json:"state"`
	TakeID            string `json:"takeId,omitempty"`
	ElapsedMs         int64  `json:"elapsedMs"`
	MarkerCount       int    `json:"markerCount,omitempty"`
	DesktopAudio      bool   `json:"desktopAudio"`
	DesktopAudioScope string `json:"desktopAudioScope,omitempty"`
	Microphone        bool   `json:"microphone"`
	Warning           string `json:"warning,omitempty"`
}

// PauseSpan records one pause interval in both host nanoseconds and media ms.
type PauseSpan struct {
	StartHostNs  int64 `json:"startHostNs"`
	EndHostNs    int64 `json:"endHostNs"`
	StartMediaMs int64 `json:"startMediaMs"`
	EndMediaMs   int64 `json:"endMediaMs"`
}

// CaptureMeta describes the immutable raw.mov capture parameters.
type CaptureMeta struct {
	Width             int     `json:"width"`
	Height            int     `json:"height"`
	ScaleFactor       float64 `json:"scaleFactor"`
	FPS               int     `json:"fps"`
	Codec             string  `json:"codec"`
	DesktopAudio      bool    `json:"desktopAudio"`
	DesktopAudioScope string  `json:"desktopAudioScope,omitempty"`
	Microphone        bool    `json:"microphone"`
}

// ClockMeta anchors markers.jsonl relative timestamps to Video Frame 0.
type ClockMeta struct {
	Domain     string      `json:"domain"`
	T0HostNs   int64       `json:"t0HostNs"`
	PauseSpans []PauseSpan `json:"pauseSpans"`
}

// TakeMeta is persisted as meta.json inside a take directory.
type TakeMeta struct {
	SchemaVersion   int         `json:"schemaVersion"`
	TakeID          string      `json:"takeId"`
	Title           string      `json:"title"`
	CreatedAt       string      `json:"createdAt"`
	Status          string      `json:"status"`
	DurationMediaMs int64       `json:"durationMediaMs"`
	Capture         CaptureMeta `json:"capture"`
	Clock           ClockMeta   `json:"clock"`
	RawBytes        int64       `json:"rawBytes"`
	MarkerCount     int         `json:"markerCount"`
}

// TakeSummary is a lightweight row returned by ListTakes and StartRecording.
type TakeSummary struct {
	TakeID            string `json:"takeId"`
	Title             string `json:"title"`
	CreatedAt         string `json:"createdAt"`
	Status            string `json:"status"`
	DurationMediaMs   int64  `json:"durationMediaMs"`
	Width             int    `json:"width"`
	Height            int    `json:"height"`
	FPS               int    `json:"fps"`
	DesktopAudio      bool   `json:"desktopAudio"`
	DesktopAudioScope string `json:"desktopAudioScope,omitempty"`
	Microphone        bool   `json:"microphone"`
	RawBytes          int64  `json:"rawBytes"`
	MarkerCount       int    `json:"markerCount"`
}

// Summary converts TakeMeta into a TakeSummary.
func (m TakeMeta) Summary() TakeSummary {
	return TakeSummary{
		TakeID:            m.TakeID,
		Title:             m.Title,
		CreatedAt:         m.CreatedAt,
		Status:            m.Status,
		DurationMediaMs:   m.DurationMediaMs,
		Width:             m.Capture.Width,
		Height:            m.Capture.Height,
		FPS:               m.Capture.FPS,
		DesktopAudio:      m.Capture.DesktopAudio,
		DesktopAudioScope: m.Capture.DesktopAudioScope,
		Microphone:        m.Capture.Microphone,
		RawBytes:          m.RawBytes,
		MarkerCount:       m.MarkerCount,
	}
}

// TakeDetail bundles metadata, markers, cuts, and a ready-to-play preview URL.
type TakeDetail struct {
	Meta       TakeMeta `json:"meta"`
	Markers    []Marker `json:"markers"`
	Cuts       CutsSpec `json:"cuts"`
	PreviewURL string   `json:"previewUrl,omitempty"`
}

// Marker is one line in markers.jsonl (game-recorder style event marker).
type Marker struct {
	Seq   int64     `json:"seq"`
	TMs   int64     `json:"tMs"`
	Src   string    `json:"src"` // "fe" | "go"
	Type  string    `json:"type"`
	Zone  string    `json:"zone,omitempty"` // "workspace" | "chat" | "sidebar"
	Rect  []float64 `json:"rect,omitempty"` // normalized [x, y, w, h] in 0..1
	X     *float64  `json:"x,omitempty"`    // normalized click x in 0..1
	Y     *float64  `json:"y,omitempty"`    // normalized click y in 0..1
	RunID string    `json:"runId,omitempty"`
	Tool  string    `json:"tool,omitempty"`
	Label string    `json:"label,omitempty"`
}

// MarkerInput is sent by frontend telemetry or Go taps to record a marker.
type MarkerInput struct {
	HostTimeNs int64     `json:"hostTimeNs,omitempty"`
	TMs        *int64    `json:"tMs,omitempty"`
	Src        string    `json:"src,omitempty"`
	Type       string    `json:"type"`
	Zone       string    `json:"zone,omitempty"`
	Rect       []float64 `json:"rect,omitempty"`
	X          *float64  `json:"x,omitempty"`
	Y          *float64  `json:"y,omitempty"`
	RunID      string    `json:"runId,omitempty"`
	Tool       string    `json:"tool,omitempty"`
	Label      string    `json:"label,omitempty"`
}

// FrameIndexEntry is one line in frames.idx describing a captured VFR video frame.
type FrameIndexEntry struct {
	MediaNs     int64      `json:"mediaNs"`
	ContentRect [4]float64 `json:"contentRect,omitempty"` // optional normalized [x, y, w, h]
}

// BackgroundSpec defines the canvas backdrop behind the recorded Edzet window.
type BackgroundSpec struct {
	Kind     string   `json:"kind"` // "gradient" | "solid"
	PresetID string   `json:"presetId,omitempty"`
	Colors   []string `json:"colors"`
	AngleDeg float64  `json:"angleDeg"`
}

// BackgroundPreset is a curated background option shared by Studio and Export.
type BackgroundPreset struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Kind     string   `json:"kind"`
	Colors   []string `json:"colors"`
	AngleDeg float64  `json:"angleDeg"`
}

// BackgroundPresets returns the curated built-in background presets.
func BackgroundPresets() []BackgroundPreset {
	return []BackgroundPreset{
		{ID: "twilight", Name: "Twilight", Kind: "gradient", Colors: []string{"#0f172a", "#1e3a5f", "#0d9488"}, AngleDeg: 135},
		{ID: "sunset-coral", Name: "Sunset Coral", Kind: "gradient", Colors: []string{"#4c1d95", "#be185d", "#fb923c"}, AngleDeg: 135},
		{ID: "emerald-mist", Name: "Emerald Mist", Kind: "gradient", Colors: []string{"#064e3b", "#047857", "#6ee7b7"}, AngleDeg: 140},
		{ID: "obsidian-slate", Name: "Obsidian Slate", Kind: "gradient", Colors: []string{"#09090b", "#18181b", "#3f3f46"}, AngleDeg: 150},
		{ID: "warm-linen", Name: "Warm Linen", Kind: "gradient", Colors: []string{"#f5f0e6", "#e7dccb", "#d6c5ad"}, AngleDeg: 135},
		{ID: "ocean-glass", Name: "Ocean Glass", Kind: "gradient", Colors: []string{"#0c4a6e", "#0284c7", "#38bdf8"}, AngleDeg: 135},
		{ID: "midnight-violet", Name: "Midnight Violet", Kind: "gradient", Colors: []string{"#1e1b4b", "#4c1d95", "#7c3aed"}, AngleDeg: 130},
		{ID: "solid-dark", Name: "Solid Dark", Kind: "solid", Colors: []string{"#111318"}, AngleDeg: 0},
		{ID: "solid-light", Name: "Solid Light", Kind: "solid", Colors: []string{"#f4f4f6"}, AngleDeg: 0},
	}
}

// CanvasSpec configures output framing, background, padding, rounded corners, and shadow.
type CanvasSpec struct {
	AspectRatio     string         `json:"aspectRatio"`               // "16:9" | "9:16" | "1:1" | "4:3"
	VerticalFraming string         `json:"verticalFraming,omitempty"` // "auto-follow" | "fit"
	Background      BackgroundSpec `json:"background"`
	PaddingPct      float64        `json:"paddingPct"`
	CornerRadiusPx  float64        `json:"cornerRadiusPx"`
	Shadow          string         `json:"shadow"` // "none" | "subtle" | "elevated"
}

// AudioMixSpec configures export audio balance and speedup muting.
type AudioMixSpec struct {
	DesktopVolume  float64 `json:"desktopVolume"`
	MicVolume      float64 `json:"micVolume"`
	MuteAboveSpeed float64 `json:"muteAboveSpeed"`
}

// CutSegment describes one contiguous source time span in cuts.json.
type CutSegment struct {
	ID         string  `json:"id"`
	SrcStartMs int64   `json:"srcStartMs"`
	SrcEndMs   int64   `json:"srcEndMs"`
	Action     string  `json:"action"` // "keep" | "cut" | "speed"
	Speed      float64 `json:"speed"`  // 1.0..10.0
	Reason     string  `json:"reason,omitempty"`
}

// CameraKeyframe describes an eased zoom/pan target in normalized source space.
type CameraKeyframe struct {
	SrcTimeMs int64   `json:"srcTimeMs"`
	Zoom      float64 `json:"zoom"`
	CX        float64 `json:"cx"`
	CY        float64 `json:"cy"`
	EaseMs    int64   `json:"easeMs"`
}

// CutsSpec is persisted as cuts.json and shared verbatim by Studio Preview and Metal Export.
type CutsSpec struct {
	SchemaVersion int              `json:"schemaVersion"`
	TakeID        string           `json:"takeId"`
	Canvas        CanvasSpec       `json:"canvas"`
	Audio         AudioMixSpec     `json:"audio"`
	Segments      []CutSegment     `json:"segments"`
	Camera        []CameraKeyframe `json:"camera"`
}

// DefaultCutsSpec returns a clean non-destructive default CutsSpec for a take.
func DefaultCutsSpec(takeID string, durationMs int64) CutsSpec {
	if durationMs < 0 {
		durationMs = 0
	}
	segments := []CutSegment{}
	if durationMs > 0 {
		segments = append(segments, CutSegment{
			ID:         "s1",
			SrcStartMs: 0,
			SrcEndMs:   durationMs,
			Action:     ActionKeep,
			Speed:      1.0,
			Reason:     "full",
		})
	}
	return CutsSpec{
		SchemaVersion: SchemaVersion,
		TakeID:        takeID,
		Canvas: CanvasSpec{
			AspectRatio:     Aspect16x9,
			VerticalFraming: FramingAutoFollow,
			Background: BackgroundSpec{
				Kind:     "gradient",
				PresetID: "twilight",
				Colors:   []string{"#0f172a", "#1e3a5f", "#0d9488"},
				AngleDeg: 135,
			},
			PaddingPct:     0.06,
			CornerRadiusPx: 18,
			Shadow:         ShadowElevated,
		},
		Audio: AudioMixSpec{
			DesktopVolume:  0.8,
			MicVolume:      1.0,
			MuteAboveSpeed: 2.0,
		},
		Segments: segments,
		Camera: []CameraKeyframe{
			{SrcTimeMs: 0, Zoom: 1.0, CX: 0.5, CY: 0.5, EaseMs: 450},
		},
	}
}

// AutoTrimOptions controls 1-click Auto-Trim heuristics over markers.jsonl.
type AutoTrimOptions struct {
	Preset           string  `json:"preset,omitempty"` // "balanced" | "tight" | "gentle"
	CutIdleMs        int64   `json:"cutIdleMs,omitempty"`
	SpeedTyping      float64 `json:"speedTyping,omitempty"`
	SpeedAIThinking  float64 `json:"speedAiThinking,omitempty"`
	RegenerateCamera bool    `json:"regenerateCamera,omitempty"`
}

// ExportRequest asks the recorder to render a take to an MP4 file.
type ExportRequest struct {
	TakeID      string `json:"takeId"`
	OutputPath  string `json:"outputPath,omitempty"`
	AspectRatio string `json:"aspectRatio,omitempty"` // optional override of cuts.canvas.aspectRatio
	Quality     string `json:"quality,omitempty"`     // "standard" | "high"
	FPS         int    `json:"fps,omitempty"`         // 30 or 60 (default: source fps, capped at 60)
}

// ExportJob describes a running or completed export job.
type ExportJob struct {
	JobID      string  `json:"jobId"`
	TakeID     string  `json:"takeId"`
	Status     string  `json:"status"`
	Progress   float64 `json:"progress"`
	OutputPath string  `json:"outputPath,omitempty"`
	Error      string  `json:"error,omitempty"`
}

// ExportProgressEvent is emitted over desktop events as recorder:export_progress.
type ExportProgressEvent = ExportJob

// CompiledSegment is one kept or sped-up output interval in a CompiledEDL.
type CompiledSegment struct {
	ID             string  `json:"id"`
	SrcStartMs     int64   `json:"srcStartMs"`
	SrcEndMs       int64   `json:"srcEndMs"`
	OutStartMs     int64   `json:"outStartMs"`
	OutEndMs       int64   `json:"outEndMs"`
	Speed          float64 `json:"speed"`
	MuteAudio      bool    `json:"muteAudio"`
	CrossfadeInMs  int64   `json:"crossfadeInMs"`
	CrossfadeOutMs int64   `json:"crossfadeOutMs"`
}

// CompiledEDL is the deterministic timeline compiled from CutsSpec for export.
type CompiledEDL struct {
	OutWidth   int               `json:"outWidth"`
	OutHeight  int               `json:"outHeight"`
	FPS        int               `json:"fps"`
	TotalOutMs int64             `json:"totalOutMs"`
	Segments   []CompiledSegment `json:"segments"`
	Camera     []CameraKeyframe  `json:"camera"`
}

// CaptureConfig specifies native capture parameters passed to Engine.StartCapture.
type CaptureConfig struct {
	TakeID            string
	OutputMovPath     string
	FramesIdxPath     string
	FPS               int
	Codec             string
	DesktopAudio      bool
	DesktopAudioScope string
	Microphone        bool
	WindowHandle      uintptr
	TargetWindowID    uint32
	TargetPID         int32
	TargetScaleFactor float64
}

// CaptureCallbacks receives asynchronous capture lifecycle events from Engine.
type CaptureCallbacks struct {
	OnFrame0  func(t0HostNs int64, width, height int, scaleFactor float64)
	OnWarning func(msg string)
	OnError   func(err error)
}

// CaptureStopResult holds final capture metrics returned by CaptureSession.Stop.
type CaptureStopResult struct {
	DurationMediaMs int64
	Width           int
	Height          int
	ScaleFactor     float64
	T0HostNs        int64
	PauseSpans      []PauseSpan
	FrameCount      int64
	RawBytes        int64
	Warning         string
}

// CaptureSession controls an active native screen recording.
type CaptureSession interface {
	Pause() error
	Resume() error
	Stop() (CaptureStopResult, error)
	Cancel() error
}

// EngineExportRequest specifies inputs for native Metal export rendering.
type EngineExportRequest struct {
	TakeDir    string
	RawMovPath string
	FramesIdx  string
	OutputPath string
	Meta       TakeMeta
	Cuts       CutsSpec
	Plan       CompiledEDL
	Quality    string
}

// EngineExportResult holds final exported MP4 metrics.
type EngineExportResult struct {
	OutputPath string
	DurationMs int64
	Bytes      int64
	Width      int
	Height     int
	FrameCount int64
}

// Engine abstracts platform-specific capture and export rendering.
type Engine interface {
	Capabilities() Capabilities
	CheckPermissions(ctx context.Context) (PermissionStatus, error)
	OpenScreenRecordingSettings() error
	SetWindowProvider(fn func() uintptr)
	StartCapture(ctx context.Context, cfg CaptureConfig, callbacks CaptureCallbacks) (CaptureSession, error)
	ExportTake(ctx context.Context, req EngineExportRequest, onProgress func(float64)) (EngineExportResult, error)
}

var (
	platformHooksMu   sync.RWMutex
	platformClockNow  = func() int64 { return time.Now().UnixNano() }
	platformClockName = ClockDomainMonotonic
	platformEngineNew func() Engine
)

// RegisterPlatformClock registers the OS-native host clock provider (called from init).
func RegisterPlatformClock(domain string, nowFn func() int64) {
	platformHooksMu.Lock()
	defer platformHooksMu.Unlock()
	if domain != "" {
		platformClockName = domain
	}
	if nowFn != nil {
		platformClockNow = nowFn
	}
}

// HostClockNowNs returns the current host clock timestamp in nanoseconds.
// On macOS this reads CMClockGetHostTimeClock(); elsewhere it falls back to UnixNano.
func HostClockNowNs() int64 {
	platformHooksMu.RLock()
	fn := platformClockNow
	platformHooksMu.RUnlock()
	return fn()
}

// HostClockDomain returns the active clock domain identifier.
func HostClockDomain() string {
	platformHooksMu.RLock()
	domain := platformClockName
	platformHooksMu.RUnlock()
	return domain
}

// RegisterPlatformEngine registers the OS-native Engine factory (called from init).
func RegisterPlatformEngine(factory func() Engine) {
	platformHooksMu.Lock()
	defer platformHooksMu.Unlock()
	platformEngineNew = factory
}

// NewPlatformEngine creates the platform Engine (or nil if none registered).
func NewPlatformEngine() Engine {
	platformHooksMu.RLock()
	fn := platformEngineNew
	platformHooksMu.RUnlock()
	if fn == nil {
		return nil
	}
	return fn()
}
