package recorder

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

// nativeCompositorEngine is optionally implemented by real platform engines
// (such as darwinEngine) that produce real video intermediates for Stage 2
// FFmpeg compression. Test mocks that write placeholder bytes omit it.
type nativeCompositorEngine interface {
	isNativeCompositor() bool
}

type activeExport struct {
	job    ExportJob
	cancel context.CancelFunc
	doneCh chan struct{}
}

const maxCompletedExportsHistory = 64

type pendingMarker struct {
	input MarkerInput
	seq   int64
}

// Manager coordinates take storage, native capture/export engine, ephemeral
// preview media server, live recording state, and marker clock rebasing.
type Manager struct {
	store   *Store
	engine  Engine
	media   *MediaServer
	onEvent func(name string, payload any)

	recording atomic.Bool

	mu                   sync.Mutex
	windowProvider       func() uintptr
	targetWindowProvider func(context.Context) TargetWindowInfo
	state                RecorderState
	session        CaptureSession
	activeTakeID    string
	activeMeta      TakeMeta
	startedAtHostNs int64
	t0HostNs        int64
	frame0Ready    bool
	pauseSpans     []PauseSpan
	pausedAtHostNs int64
	markerSeq      int64
	markerCount    int
	pendingMarkers []pendingMarker

	exportsMu        sync.Mutex
	exports          map[string]*activeExport
	completedExports map[string]ExportJob
	completedOrder   []string
}

// NewManager creates a recorder Manager. If engine is nil, it uses NewPlatformEngine().
func NewManager(appDataDir string, engine Engine, onEvent func(name string, payload any)) *Manager {
	if engine == nil {
		engine = NewPlatformEngine()
	}
	store := NewStore(appDataDir)
	return &Manager{
		store:            store,
		engine:           engine,
		media:            NewMediaServer(store),
		onEvent:          onEvent,
		state:            RecorderState{State: StateIdle},
		exports:          map[string]*activeExport{},
		completedExports: map[string]ExportJob{},
	}
}

// SetWindowProvider registers the callback that returns the native window handle.
func (m *Manager) SetWindowProvider(fn func() uintptr) {
	m.mu.Lock()
	m.windowProvider = fn
	eng := m.engine
	m.mu.Unlock()
	if eng != nil {
		eng.SetWindowProvider(fn)
	}
}

// SetTargetWindowProvider registers a callback returning the host window ID,
// owning PID, and backing scale factor (used by Electron to target its main
// BrowserWindow from the child edzet-core process).
func (m *Manager) SetTargetWindowProvider(fn func(context.Context) TargetWindowInfo) {
	m.mu.Lock()
	m.targetWindowProvider = fn
	m.mu.Unlock()
}

// StartMediaServer starts the ephemeral localhost Range preview server.
func (m *Manager) StartMediaServer() error {
	return m.media.Start()
}

// Close cancels any active recording/exports and stops the media server.
func (m *Manager) Close() error {
	_ = m.CancelRecording()
	m.CancelAllExports()
	return m.media.Close()
}

// CancelAllExports cancels all in-flight export jobs.
func (m *Manager) CancelAllExports() {
	m.exportsMu.Lock()
	for _, exp := range m.exports {
		if exp.cancel != nil {
			exp.cancel()
		}
	}
	m.exportsMu.Unlock()
}

// MediaBaseURL returns the preview server base URL, or "" if not started.
func (m *Manager) MediaBaseURL() string {
	return m.media.BaseURL()
}

// IsRecording is a lock-free fast path reporting whether a capture is active.
func (m *Manager) IsRecording() bool {
	return m != nil && m.recording.Load()
}

// State returns the current live recording state.
func (m *Manager) State() RecorderState {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.state
	st.MarkerCount = m.markerCount
	if st.State == StateRecording || st.State == StatePaused {
		st.ElapsedMs = m.elapsedMsLocked(HostClockNowNs())
	}
	return st
}

// Capabilities reports platform capture/export capabilities including FFmpeg support.
func (m *Manager) Capabilities() Capabilities {
	if m.engine == nil {
		return enrichCapabilitiesWithFFmpeg(Capabilities{
			Supported: false,
			Reason:    "no platform recorder engine registered",
		})
	}
	return enrichCapabilitiesWithFFmpeg(m.engine.Capabilities())
}

// CheckPermissions probes OS screen-recording and microphone permissions.
func (m *Manager) CheckPermissions(ctx context.Context) (PermissionStatus, error) {
	if m.engine == nil {
		return PermissionStatus{
			Granted:         false,
			ScreenRecording: "denied",
			Microphone:      "unknown",
			Hint:            "Screen recording is not supported on this platform.",
		}, nil
	}
	return m.engine.CheckPermissions(ctx)
}

// OpenScreenRecordingSettings opens the OS Screen Recording settings pane.
func (m *Manager) OpenScreenRecordingSettings() error {
	if m.engine == nil {
		return errors.New("screen recorder engine is unavailable")
	}
	return m.engine.OpenScreenRecordingSettings()
}

// SyncClock returns the current host clock timestamp in nanoseconds.
func (m *Manager) SyncClock() int64 {
	return HostClockNowNs()
}

// StartRecording starts a new capture session and creates the take folder.
func (m *Manager) StartRecording(ctx context.Context, opts StartOptions) (TakeSummary, error) {
	if m.engine == nil {
		return TakeSummary{}, errors.New("screen recorder engine is unavailable")
	}
	if caps := m.engine.Capabilities(); !caps.Supported {
		reason := caps.Reason
		if reason == "" {
			reason = "screen recording is not supported on this platform"
		}
		return TakeSummary{}, errors.New(reason)
	}

	m.mu.Lock()
	if m.state.State != StateIdle {
		m.mu.Unlock()
		return TakeSummary{}, fmt.Errorf("recorder is busy (%s)", m.state.State)
	}
	targetWindowFn := m.targetWindowProvider
	m.mu.Unlock()

	var targetWin TargetWindowInfo
	if targetWindowFn != nil {
		targetWin = targetWindowFn(ctx)
	}

	m.mu.Lock()
	if m.state.State != StateIdle {
		m.mu.Unlock()
		return TakeSummary{}, fmt.Errorf("recorder is busy (%s)", m.state.State)
	}

	fps := opts.FPS
	if fps != 30 && fps != 60 {
		fps = 60
	}
	codec := opts.Codec
	if codec != "h264" && codec != "hevc" {
		codec = "h264"
	}
	audioScope := opts.DesktopAudioScope
	if audioScope != AudioScopeEdzet && audioScope != AudioScopeAll {
		audioScope = AudioScopeEdzet
	}
	title := opts.Title
	if title == "" {
		title = "Untitled Recording"
	}

	takeID := generateTakeID()
	meta := TakeMeta{
		SchemaVersion: SchemaVersion,
		TakeID:        takeID,
		Title:         title,
		CreatedAt:     time.Now().UTC().Format(time.RFC3339),
		Status:        TakeStatusRecording,
		Capture: CaptureMeta{
			FPS:               fps,
			Codec:             codec,
			DesktopAudio:      opts.DesktopAudio,
			DesktopAudioScope: audioScope,
			Microphone:        opts.Microphone,
		},
		Clock: ClockMeta{
			Domain:     HostClockDomain(),
			PauseSpans: []PauseSpan{},
		},
	}

	if _, err := m.store.CreateTake(takeID, meta); err != nil {
		m.mu.Unlock()
		return TakeSummary{}, err
	}
	rawPath, err := m.store.RawMovPath(takeID)
	if err != nil {
		m.mu.Unlock()
		return TakeSummary{}, err
	}
	framesPath, err := m.store.FramesIdxPath(takeID)
	if err != nil {
		m.mu.Unlock()
		return TakeSummary{}, err
	}

	var winHandle uintptr
	if m.windowProvider != nil {
		winHandle = m.windowProvider()
	}

	cfg := CaptureConfig{
		TakeID:            takeID,
		OutputMovPath:     rawPath,
		FramesIdxPath:     framesPath,
		FPS:               fps,
		Codec:             codec,
		DesktopAudio:      opts.DesktopAudio,
		DesktopAudioScope: audioScope,
		Microphone:        opts.Microphone,
		WindowHandle:      winHandle,
		TargetWindowID:    targetWin.WindowID,
		TargetPID:         targetWin.PID,
		TargetScaleFactor: targetWin.ScaleFactor,
	}

	// Mark active before StartCapture so callbacks (OnFrame0) can fire synchronously.
	m.activeTakeID = takeID
	m.activeMeta = meta
	m.startedAtHostNs = HostClockNowNs()
	m.t0HostNs = 0
	m.frame0Ready = false
	m.pauseSpans = nil
	m.pausedAtHostNs = 0
	m.markerSeq = 0
	m.markerCount = 0
	m.pendingMarkers = nil
	m.state = RecorderState{
		State:             StateRecording,
		TakeID:            takeID,
		ElapsedMs:         0,
		DesktopAudio:      opts.DesktopAudio,
		DesktopAudioScope: audioScope,
		Microphone:        opts.Microphone,
		HideFloatingHUD:   opts.HideFloatingHUD,
	}
	m.recording.Store(true)
	m.mu.Unlock()

	callbacks := CaptureCallbacks{
		OnFrame0: func(t0HostNs int64, width, height int, scaleFactor float64) {
			m.handleFrame0(takeID, t0HostNs, width, height, scaleFactor)
		},
		OnWarning: func(msg string) {
			m.mu.Lock()
			if m.activeTakeID == takeID {
				m.state.Warning = msg
				if m.state.State == StateRecording || m.state.State == StatePaused {
					m.state.ElapsedMs = m.elapsedMsLocked(HostClockNowNs())
				}
				st := m.state
				m.mu.Unlock()
				m.emit(EventState, st)
				return
			}
			m.mu.Unlock()
		},
		OnError: func(err error) {
			if err == nil {
				return
			}
			m.mu.Lock()
			if m.activeTakeID == takeID && (m.state.State == StateRecording || m.state.State == StatePaused) {
				sessToCancel := m.session
				m.resetActiveLocked()
				m.state.Warning = err.Error()
				st := m.state
				m.mu.Unlock()
				if sessToCancel != nil {
					go func() {
						_ = sessToCancel.Cancel()
					}()
				}
				m.emit(EventState, st)
				return
			}
			m.mu.Unlock()
		},
	}

	sess, err := m.engine.StartCapture(ctx, cfg, callbacks)
	if err != nil {
		m.mu.Lock()
		if m.activeTakeID == takeID {
			m.resetActiveLocked()
		}
		idleState := m.state
		m.mu.Unlock()
		_ = m.store.DeleteTake(takeID)
		m.emit(EventState, idleState)
		return TakeSummary{}, err
	}

	m.mu.Lock()
	if m.activeTakeID != takeID {
		m.mu.Unlock()
		if sess != nil {
			_ = sess.Cancel()
		}
		return TakeSummary{}, errors.New("recording was cancelled")
	}
	m.session = sess
	st := m.state
	summary := m.activeMeta.Summary()
	m.mu.Unlock()

	m.emit(EventState, st)
	return summary, nil
}

func (m *Manager) handleFrame0(takeID string, t0HostNs int64, width, height int, scaleFactor float64) {
	m.mu.Lock()
	if m.activeTakeID != takeID {
		m.mu.Unlock()
		return
	}
	m.t0HostNs = t0HostNs
	m.frame0Ready = true
	m.activeMeta.Clock.T0HostNs = t0HostNs
	if width > 0 {
		m.activeMeta.Capture.Width = width
	}
	if height > 0 {
		m.activeMeta.Capture.Height = height
	}
	if scaleFactor > 0 {
		m.activeMeta.Capture.ScaleFactor = scaleFactor
	}
	pending := m.pendingMarkers
	m.pendingMarkers = nil

	flushed := make([]Marker, 0, len(pending))
	for _, pm := range pending {
		flushed = append(flushed, m.materializeMarkerLocked(pm.seq, pm.input))
	}
	m.markerCount += len(flushed)
	m.state.MarkerCount = m.markerCount
	metaCopy := m.activeMeta
	m.mu.Unlock()

	if len(flushed) > 0 {
		_ = m.store.AppendMarkers(takeID, flushed)
	}
	_ = m.store.SaveMeta(metaCopy)
}

// PauseRecording pauses the active capture session.
func (m *Manager) PauseRecording() (RecorderState, error) {
	m.mu.Lock()
	if m.state.State != StateRecording || m.session == nil {
		m.mu.Unlock()
		return RecorderState{}, errors.New("no active recording to pause")
	}
	takeID := m.activeTakeID
	sess := m.session
	m.mu.Unlock()

	if err := sess.Pause(); err != nil {
		return RecorderState{}, err
	}

	m.mu.Lock()
	if m.activeTakeID != takeID || m.session != sess {
		m.mu.Unlock()
		return RecorderState{}, errors.New("recording was cancelled")
	}
	m.pausedAtHostNs = HostClockNowNs()
	m.state.State = StatePaused
	m.state.ElapsedMs = m.elapsedMsLocked(m.pausedAtHostNs)
	st := m.state
	m.mu.Unlock()

	m.emit(EventState, st)
	return st, nil
}

// ResumeRecording resumes a paused capture session.
func (m *Manager) ResumeRecording() (RecorderState, error) {
	m.mu.Lock()
	if m.state.State != StatePaused || m.session == nil {
		m.mu.Unlock()
		return RecorderState{}, errors.New("recording is not paused")
	}
	takeID := m.activeTakeID
	sess := m.session
	m.mu.Unlock()

	if err := sess.Resume(); err != nil {
		return RecorderState{}, err
	}

	m.mu.Lock()
	if m.activeTakeID != takeID || m.session != sess {
		m.mu.Unlock()
		return RecorderState{}, errors.New("recording was cancelled")
	}
	nowNs := HostClockNowNs()
	if m.pausedAtHostNs > 0 && nowNs > m.pausedAtHostNs {
		startMs := m.hostToMediaMsLocked(m.pausedAtHostNs)
		m.pauseSpans = append(m.pauseSpans, PauseSpan{
			StartHostNs:  m.pausedAtHostNs,
			EndHostNs:    nowNs,
			StartMediaMs: startMs,
			EndMediaMs:   startMs,
		})
	}
	m.pausedAtHostNs = 0
	m.state.State = StateRecording
	m.state.ElapsedMs = m.elapsedMsLocked(nowNs)
	st := m.state
	m.mu.Unlock()

	m.emit(EventState, st)
	return st, nil
}

// StopRecording finalizes the active capture, persists metadata/cuts, and returns TakeDetail.
func (m *Manager) StopRecording() (TakeDetail, error) {
	m.mu.Lock()
	if (m.state.State != StateRecording && m.state.State != StatePaused) || m.session == nil {
		m.mu.Unlock()
		return TakeDetail{}, errors.New("no active recording to stop")
	}
	sess := m.session
	takeID := m.activeTakeID
	// Clear the lock-free recording flag immediately so concurrent AI/workspace/browser
	// event taps stop hammering m.mu while native capture is finalizing.
	m.recording.Store(false)
	m.state.State = StateFinalizing
	finalizingState := m.state
	m.mu.Unlock()

	m.emit(EventState, finalizingState)

	res, err := sess.Stop()

	m.mu.Lock()
	if m.activeTakeID != takeID || m.session != sess {
		m.mu.Unlock()
		return TakeDetail{}, errors.New("recording was cancelled")
	}
	// Flush any remaining pre-Frame-0 markers using stop result's T0HostNs if available.
	if !m.frame0Ready && res.T0HostNs > 0 {
		m.t0HostNs = res.T0HostNs
		m.frame0Ready = true
	}
	pending := m.pendingMarkers
	m.pendingMarkers = nil
	flushed := make([]Marker, 0, len(pending))
	for _, pm := range pending {
		flushed = append(flushed, m.materializeMarkerLocked(pm.seq, pm.input))
	}
	m.markerCount += len(flushed)

	meta := m.activeMeta
	if res.DurationMediaMs > 0 {
		meta.DurationMediaMs = res.DurationMediaMs
	} else {
		meta.DurationMediaMs = m.elapsedMsLocked(HostClockNowNs())
	}
	if res.Width > 0 {
		meta.Capture.Width = res.Width
	}
	if res.Height > 0 {
		meta.Capture.Height = res.Height
	}
	if res.ScaleFactor > 0 {
		meta.Capture.ScaleFactor = res.ScaleFactor
	}
	if res.T0HostNs > 0 {
		meta.Clock.T0HostNs = res.T0HostNs
	} else if m.t0HostNs > 0 {
		meta.Clock.T0HostNs = m.t0HostNs
	}
	if len(res.PauseSpans) > 0 {
		meta.Clock.PauseSpans = res.PauseSpans
	} else if len(m.pauseSpans) > 0 {
		meta.Clock.PauseSpans = append([]PauseSpan(nil), m.pauseSpans...)
	}
	meta.RawBytes = res.RawBytes
	if meta.RawBytes == 0 {
		if f, oErr := m.store.OpenRawMov(takeID); oErr == nil {
			if info, sErr := f.Stat(); sErr == nil {
				meta.RawBytes = info.Size()
			}
			_ = f.Close()
		}
	}
	meta.MarkerCount = m.markerCount
	if err != nil {
		meta.Status = TakeStatusError
	} else {
		meta.Status = TakeStatusReady
	}
	m.resetActiveLocked()
	if err != nil {
		m.state.Warning = err.Error()
	}
	idleState := m.state
	m.mu.Unlock()

	if len(flushed) > 0 {
		_ = m.store.AppendMarkers(takeID, flushed)
	}
	_ = m.store.SaveMeta(meta)
	cuts := DefaultCutsSpec(takeID, meta.DurationMediaMs)
	_ = m.store.SaveCuts(cuts)

	m.emit(EventState, idleState)

	if err != nil {
		return TakeDetail{}, err
	}
	return m.GetTake(takeID)
}

// CancelRecording aborts any active capture and deletes its temporary take directory.
func (m *Manager) CancelRecording() error {
	m.mu.Lock()
	if m.state.State == StateIdle {
		m.mu.Unlock()
		return nil
	}
	sess := m.session
	takeID := m.activeTakeID
	m.resetActiveLocked()
	idleState := m.state
	m.mu.Unlock()

	var cancelErr error
	if sess != nil {
		cancelErr = sess.Cancel()
	}
	if takeID != "" {
		_ = m.store.DeleteTake(takeID)
	}
	m.emit(EventState, idleState)
	return cancelErr
}

// DropManualMarker appends a frontend manual_marker at the current host clock time.
func (m *Manager) DropManualMarker(label string) error {
	return m.DropManualMarkerFrom("fe", label)
}

// DropGoManualMarker appends a Go/tray manual_marker at the current host clock time.
func (m *Manager) DropGoManualMarker(label string) error {
	return m.DropManualMarkerFrom("go", label)
}

// DropManualMarkerFrom appends a manual_marker from src ("fe" or "go") at the current host clock time.
func (m *Manager) DropManualMarkerFrom(src, label string) error {
	m.mu.Lock()
	takeID := m.activeTakeID
	active := m.state.State == StateRecording || m.state.State == StatePaused
	m.mu.Unlock()
	if !active || takeID == "" {
		return errors.New("no active recording")
	}
	if src == "" {
		src = "fe"
	}
	if label == "" {
		label = "Highlight"
	}
	if err := m.IngestMarkers(takeID, []MarkerInput{{
		HostTimeNs: HostClockNowNs(),
		Src:        src,
		Type:       "manual_marker",
		Zone:       "workspace",
		Label:      label,
	}}); err != nil {
		return err
	}
	m.emit(EventState, m.State())
	return nil
}

// RecordGoMarker records a Go-side marker with zero lock contention when idle.
func (m *Manager) RecordGoMarker(input MarkerInput) {
	if !m.IsRecording() {
		return
	}
	if input.Src == "" {
		input.Src = "go"
	}
	if input.HostTimeNs == 0 && input.TMs == nil {
		input.HostTimeNs = HostClockNowNs()
	}

	m.mu.Lock()
	if m.activeTakeID == "" || (m.state.State != StateRecording && m.state.State != StatePaused) {
		m.mu.Unlock()
		return
	}
	takeID := m.activeTakeID
	if !m.frame0Ready {
		m.markerSeq++
		m.pendingMarkers = append(m.pendingMarkers, pendingMarker{
			input: input,
			seq:   m.markerSeq,
		})
		m.state.MarkerCount = m.markerCount + len(m.pendingMarkers)
		m.mu.Unlock()
		return
	}
	m.markerSeq++
	marker := m.materializeMarkerLocked(m.markerSeq, input)
	m.markerCount++
	m.state.MarkerCount = m.markerCount
	m.mu.Unlock()

	_ = m.store.AppendMarkers(takeID, []Marker{marker})
}

// IngestMarkers translates and persists a batch of event markers for takeID.
func (m *Manager) IngestMarkers(takeID string, batch []MarkerInput) error {
	if len(batch) == 0 {
		return nil
	}
	if err := ValidateTakeID(takeID); err != nil {
		return err
	}

	m.mu.Lock()
	if m.activeTakeID == takeID && (m.state.State == StateRecording || m.state.State == StatePaused || m.state.State == StateFinalizing) {
		if !m.frame0Ready {
			for _, in := range batch {
				m.markerSeq++
				m.pendingMarkers = append(m.pendingMarkers, pendingMarker{
					input: in,
					seq:   m.markerSeq,
				})
			}
			m.state.MarkerCount = m.markerCount + len(m.pendingMarkers)
			m.mu.Unlock()
			return nil
		}
		out := make([]Marker, 0, len(batch))
		for _, in := range batch {
			m.markerSeq++
			out = append(out, m.materializeMarkerLocked(m.markerSeq, in))
		}
		m.markerCount += len(out)
		m.state.MarkerCount = m.markerCount
		m.mu.Unlock()
		return m.store.AppendMarkers(takeID, out)
	}
	m.mu.Unlock()

	// Offline/post-recording append: use explicit TMs or 0.
	existing, err := m.store.LoadMarkers(takeID)
	if err != nil {
		return err
	}
	seq := int64(len(existing))
	out := make([]Marker, 0, len(batch))
	for _, in := range batch {
		seq++
		tMs := int64(0)
		if in.TMs != nil {
			tMs = *in.TMs
		}
		if tMs < 0 {
			tMs = 0
		}
		src := in.Src
		if src == "" {
			src = "fe"
		}
		out = append(out, Marker{
			Seq:         seq,
			TMs:         tMs,
			Src:         src,
			Type:        in.Type,
			Zone:        in.Zone,
			Pane:        in.Pane,
			Rect:        in.Rect,
			TargetRect:  in.TargetRect,
			FocusKind:   in.FocusKind,
			LayoutRects: cloneLayoutRectsInput(in.LayoutRects),
			X:           in.X,
			Y:           in.Y,
			RunID:       in.RunID,
			Tool:        in.Tool,
			Label:       in.Label,
		})
	}
	return m.store.AppendMarkers(takeID, out)
}

// ListTakes returns all takes sorted newest-first.
func (m *Manager) ListTakes() ([]TakeSummary, error) {
	return m.store.ListTakes()
}

// GetTake loads full take metadata, markers, cuts, detected categories (fast,
// using cached visual static spans when present), and preview URL.
func (m *Manager) GetTake(takeID string) (TakeDetail, error) {
	meta, err := m.store.LoadMeta(takeID)
	if err != nil {
		return TakeDetail{}, err
	}
	markers, err := m.store.LoadMarkers(takeID)
	if err != nil {
		return TakeDetail{}, err
	}
	cuts, err := m.store.LoadCuts(takeID)
	if err != nil {
		return TakeDetail{}, err
	}
	cachedStatic := LoadCachedStaticSpans(m.store, takeID, meta.DurationMediaMs, defaultStaticDetectMinMs)
	categories := AnalyzeCategories(meta, markers, cachedStatic, AutoTrimOptions{})
	previewURL, _ := m.media.URLForTake(takeID)
	return TakeDetail{
		Meta:       meta,
		Markers:    markers,
		Cuts:       cuts,
		Categories: categories,
		PreviewURL: previewURL,
	}, nil
}

// GetPreviewURL returns the ephemeral Range preview URL for takeID.
func (m *Manager) GetPreviewURL(takeID string) (string, error) {
	return m.media.URLForTake(takeID)
}

// RawMovPath returns the absolute confined path to raw.mov for takeID.
func (m *Manager) RawMovPath(takeID string) (string, error) {
	return m.store.RawMovPath(takeID)
}

// ExportsDir returns the absolute path to the confined recorder exports directory.
func (m *Manager) ExportsDir() string {
	return m.store.ExportsDir()
}

// ExtractFramePNG extracts a crisp lossless PNG frame from videoPath into outputPath.
func (m *Manager) ExtractFramePNG(ctx context.Context, videoPath, outputPath string, atMs int64, fromEnd bool) (FrameExtractResult, error) {
	return ExtractFramePNG(ctx, videoPath, outputPath, atMs, fromEnd)
}

// SaveCuts validates, normalizes, and persists cuts.json for takeID.
func (m *Manager) SaveCuts(takeID string, cuts CutsSpec) (CutsSpec, error) {
	meta, err := m.store.LoadMeta(takeID)
	if err != nil {
		return CutsSpec{}, err
	}
	cuts.TakeID = takeID
	norm, err := ValidateAndNormalizeCuts(cuts, meta.DurationMediaMs)
	if err != nil {
		return CutsSpec{}, err
	}
	if err := m.store.SaveCuts(norm); err != nil {
		return CutsSpec{}, err
	}
	return norm, nil
}

// AnalyzeTakeActivity runs (or returns cached) visual zero-activity / static-screen
// detection and computes per-take detected activity categories.
func (m *Manager) AnalyzeTakeActivity(ctx context.Context, takeID string) (TakeActivityAnalysis, error) {
	return m.AnalyzeTakeActivityWithMinMs(ctx, takeID, 0)
}

// AnalyzeTakeActivityWithMinMs runs (or returns cached) visual zero-activity /
// static-screen detection using staticMinMs (or default when <= 0) and computes
// per-take detected activity categories.
func (m *Manager) AnalyzeTakeActivityWithMinMs(ctx context.Context, takeID string, staticMinMs int64) (TakeActivityAnalysis, error) {
	return m.AnalyzeTakeActivityWithOptions(ctx, takeID, staticMinMs, AutoTrimOptions{})
}

// AnalyzeTakeActivityWithOptions runs (or returns cached) visual zero-activity /
// static-screen detection using staticMinMs (or default when <= 0) and computes
// per-take detected activity categories and preset defaults using opts.
func (m *Manager) AnalyzeTakeActivityWithOptions(ctx context.Context, takeID string, staticMinMs int64, opts AutoTrimOptions) (TakeActivityAnalysis, error) {
	meta, err := m.store.LoadMeta(takeID)
	if err != nil {
		return TakeActivityAnalysis{}, err
	}
	if staticMinMs <= 0 {
		staticMinMs = defaultStaticDetectMinMs
	}
	analysis, detectErr := DetectStaticSpans(ctx, m.store, takeID, meta.DurationMediaMs, staticMinMs)
	if markers, mErr := m.store.LoadMarkers(takeID); mErr == nil {
		analysis.Categories = AnalyzeCategories(meta, markers, analysis.StaticSpans, opts)
	}
	return analysis, detectErr
}

// AutoTrim computes and saves non-destructive cuts for takeID.
func (m *Manager) AutoTrim(takeID string, opts AutoTrimOptions) (CutsSpec, error) {
	return m.AutoTrimContext(context.Background(), takeID, opts)
}

// AutoTrimContext computes and saves non-destructive cuts for takeID, optionally
// incorporating cached or freshly detected visual static spans via ffmpeg.
func (m *Manager) AutoTrimContext(ctx context.Context, takeID string, opts AutoTrimOptions) (CutsSpec, error) {
	meta, err := m.store.LoadMeta(takeID)
	if err != nil {
		return CutsSpec{}, err
	}
	markers, err := m.store.LoadMarkers(takeID)
	if err != nil {
		return CutsSpec{}, err
	}
	current, err := m.store.LoadCuts(takeID)
	if err != nil {
		return CutsSpec{}, err
	}

	var staticSpans []StaticSpan
	useVisual := opts.UseVisualStatic == nil || *opts.UseVisualStatic
	rules := resolveAutoTrimRules(opts)
	if useVisual && !(opts.Preset == "raw" && rules.allKeep()) {
		minMs := opts.StaticMinMs
		if minMs <= 0 {
			minMs = rules.idle.MinMs
		}
		if minMs <= 0 {
			minMs = defaultStaticDetectMinMs
		}
		detectCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		if analysis, dErr := DetectStaticSpans(detectCtx, m.store, takeID, meta.DurationMediaMs, minMs); dErr == nil {
			staticSpans = analysis.StaticSpans
		}
		cancel()
	}

	updated := AutoTrimWithStaticSpans(meta, markers, current, opts, staticSpans)
	if err := m.store.SaveCuts(updated); err != nil {
		return CutsSpec{}, err
	}
	return updated, nil
}

// GenerateCamera computes camera keyframes for takeID and persists them into cuts.json.
func (m *Manager) GenerateCamera(takeID string, aspectRatio, mode string) ([]CameraKeyframe, error) {
	meta, err := m.store.LoadMeta(takeID)
	if err != nil {
		return nil, err
	}
	markers, err := m.store.LoadMarkers(takeID)
	if err != nil {
		return nil, err
	}
	cuts, err := m.store.LoadCuts(takeID)
	if err != nil {
		return nil, err
	}
	if aspectRatio != "" {
		cuts.Canvas.AspectRatio = aspectRatio
	}
	if mode != "" {
		cuts.Canvas.VerticalFraming = mode
	}
	keyframes := GenerateCameraWithCanvas(meta, markers, cuts.Canvas, cuts.Segments)
	cuts.Camera = keyframes
	norm, err := ValidateAndNormalizeCuts(cuts, meta.DurationMediaMs)
	if err != nil {
		return nil, err
	}
	if err := m.store.SaveCuts(norm); err != nil {
		return nil, err
	}
	return norm.Camera, nil
}

// EstimateExport computes calibrated output dimensions, bitrates, and size estimates.
func (m *Manager) EstimateExport(_ context.Context, req ExportRequest) (ExportEstimate, error) {
	meta, err := m.store.LoadMeta(req.TakeID)
	if err != nil {
		return ExportEstimate{}, err
	}
	cuts, err := m.store.LoadCuts(req.TakeID)
	if err != nil {
		return ExportEstimate{}, err
	}
	markers, err := m.store.LoadMarkers(req.TakeID)
	if err != nil {
		return ExportEstimate{}, err
	}
	return EstimateExportForTakeWithMarkers(meta, cuts, markers, req, ProbeFFmpeg())
}

// StartExport compiles the EDL and runs the export asynchronously (hybrid Metal
// composite -> FFmpeg compression when available, or tuned VideoToolbox fallback).
func (m *Manager) StartExport(ctx context.Context, req ExportRequest) (ExportJob, error) {
	if m.engine == nil {
		return ExportJob{}, errors.New("screen recorder engine is unavailable")
	}
	if caps := m.engine.Capabilities(); !caps.Supported {
		reason := caps.Reason
		if reason == "" {
			reason = "screen recording export is not supported on this platform"
		}
		return ExportJob{}, errors.New(reason)
	}
	if req.OutputPath == "" {
		return ExportJob{}, errors.New("outputPath is required")
	}
	meta, err := m.store.LoadMeta(req.TakeID)
	if err != nil {
		return ExportJob{}, err
	}
	cuts, err := m.store.LoadCuts(req.TakeID)
	if err != nil {
		return ExportJob{}, err
	}
	markers, err := m.store.LoadMarkers(req.TakeID)
	if err != nil {
		return ExportJob{}, err
	}
	profile, plan, err := ResolveExportProfileWithMarkers(req, meta, cuts, markers, ProbeFFmpeg())
	if err != nil {
		return ExportJob{}, err
	}
	// Apply per-export overrides onto a local copy of cuts so the native
	// compositor honors req.AspectRatio and req.EndCard without mutating cuts.json.
	exportCuts := cuts
	if req.AspectRatio != "" {
		exportCuts.Canvas.AspectRatio = req.AspectRatio
	}
	if req.EndCard != nil {
		if normEndCard, nErr := NormalizeOutroSpec(req.EndCard); nErr == nil {
			exportCuts.Canvas.Outro = normEndCard
		}
	}
	takeDir, err := m.store.TakeDir(req.TakeID)
	if err != nil {
		return ExportJob{}, err
	}
	rawPath, err := m.store.RawMovPath(req.TakeID)
	if err != nil {
		return ExportJob{}, err
	}
	framesPath, err := m.store.FramesIdxPath(req.TakeID)
	if err != nil {
		return ExportJob{}, err
	}

	// Only run the 2-stage intermediate -> FFmpeg pipeline when backed by a real
	// native compositor engine (or when encoder:"ffmpeg" is explicitly forced).
	isNative := false
	if nc, ok := m.engine.(nativeCompositorEngine); ok && nc.isNativeCompositor() {
		isNative = true
	}
	useTwoStageFFmpeg := profile.Encoder == "ffmpeg" && (isNative || req.Encoder == "ffmpeg")
	effectiveEncoder := profile.Encoder
	if !useTwoStageFFmpeg && profile.Format == ExportFormatMP4 {
		effectiveEncoder = "videotoolbox"
	}

	initialStage := ExportStageEncoding
	if useTwoStageFFmpeg {
		initialStage = ExportStageCompositing
	}

	jobID := generateJobID()
	job := ExportJob{
		JobID:      jobID,
		TakeID:     req.TakeID,
		Status:     ExportStatusRunning,
		Stage:      initialStage,
		Progress:   0,
		OutputPath: req.OutputPath,
		RawBytes:   meta.RawBytes,
		Encoder:    effectiveEncoder,
	}

	exportCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	doneCh := make(chan struct{})
	m.exportsMu.Lock()
	m.exports[jobID] = &activeExport{job: job, cancel: cancel, doneCh: doneCh}
	m.exportsMu.Unlock()

	m.emit(EventExportProgress, job)

	updateProgress := func(stage string, progress float64) {
		progress = clampFloat(progress, 0, 1)
		m.exportsMu.Lock()
		if exp, ok := m.exports[jobID]; ok {
			if stage != "" {
				exp.job.Stage = stage
			}
			exp.job.Progress = progress
			ev := exp.job
			m.exportsMu.Unlock()
			m.emit(EventExportProgress, ev)
			return
		}
		m.exportsMu.Unlock()
	}

	go func() {
		defer cancel()
		var runErr error

		if useTwoStageFFmpeg {
			intermediatePath := filepath.Join(os.TempDir(), fmt.Sprintf("edzet-intermediate-%s.mp4", jobID))
			defer os.Remove(intermediatePath)

			stage1Req := EngineExportRequest{
				TakeDir:      takeDir,
				RawMovPath:   rawPath,
				FramesIdx:    framesPath,
				OutputPath:   intermediatePath,
				Meta:         meta,
				Cuts:         exportCuts,
				Plan:         plan,
				Quality:      "intermediate",
				Codec:        ExportCodecH264,
				IncludeAudio: req.IncludeAudio,
			}
			_, runErr = m.engine.ExportTake(exportCtx, stage1Req, func(p float64) {
				updateProgress(ExportStageCompositing, clampFloat(p, 0, 1)*0.55)
			})
			if runErr == nil && exportCtx.Err() == nil {
				updateProgress(ExportStageEncoding, 0.55)
				runErr = EncodeWithFFmpeg(exportCtx, intermediatePath, req.OutputPath, profile, plan.TotalOutMs, profile.HasAudio, func(p float64) {
					updateProgress(ExportStageEncoding, 0.55+clampFloat(p, 0, 1)*0.44)
				})
			}
		} else {
			vtTargetKbps := 0
			if profile.Quality == "target_size" {
				vtTargetKbps = profile.VideoKbps
			}
			engineReq := EngineExportRequest{
				TakeDir:         takeDir,
				RawMovPath:      rawPath,
				FramesIdx:       framesPath,
				OutputPath:      req.OutputPath,
				Meta:            meta,
				Cuts:            exportCuts,
				Plan:            plan,
				Quality:         profile.Quality,
				Codec:           profile.Codec,
				TargetVideoKbps: vtTargetKbps,
				IncludeAudio:    req.IncludeAudio,
			}
			_, runErr = m.engine.ExportTake(exportCtx, engineReq, func(p float64) {
				updateProgress(ExportStageEncoding, clampFloat(p, 0, 1)*0.99)
			})
		}

		var outBytes int64
		if runErr == nil {
			if st, sErr := os.Stat(req.OutputPath); sErr == nil {
				outBytes = st.Size()
			}
		}

		m.exportsMu.Lock()
		exp, ok := m.exports[jobID]
		if ok {
			switch {
			case errors.Is(runErr, context.Canceled) || exportCtx.Err() != nil:
				exp.job.Status = ExportStatusCancelled
				exp.job.Error = ""
			case runErr != nil:
				exp.job.Status = ExportStatusFailed
				exp.job.Error = runErr.Error()
			default:
				exp.job.Status = ExportStatusDone
				exp.job.Stage = ExportStageDone
				exp.job.Progress = 1.0
				exp.job.OutputBytes = outBytes
				exp.job.Error = ""
			}
			finalEv := exp.job
			delete(m.exports, jobID)
			m.recordCompletedExportLocked(finalEv)
			close(exp.doneCh)
			m.exportsMu.Unlock()
			m.emit(EventExportProgress, finalEv)
			return
		}
		close(doneCh)
		m.exportsMu.Unlock()
	}()

	return job, nil
}

func (m *Manager) recordCompletedExportLocked(job ExportJob) {
	if m.completedExports == nil {
		m.completedExports = map[string]ExportJob{}
	}
	if _, exists := m.completedExports[job.JobID]; !exists {
		m.completedOrder = append(m.completedOrder, job.JobID)
		for len(m.completedOrder) > maxCompletedExportsHistory {
			oldest := m.completedOrder[0]
			m.completedOrder = m.completedOrder[1:]
			delete(m.completedExports, oldest)
		}
	}
	m.completedExports[job.JobID] = job
}

// GetExportJob returns the live or recently completed ExportJob for jobID.
func (m *Manager) GetExportJob(jobID string) (ExportJob, bool) {
	m.exportsMu.Lock()
	defer m.exportsMu.Unlock()
	if exp, ok := m.exports[jobID]; ok {
		return exp.job, true
	}
	if done, ok := m.completedExports[jobID]; ok {
		return done, true
	}
	return ExportJob{}, false
}

// WaitExport blocks until jobID reaches a terminal state or ctx expires.
func (m *Manager) WaitExport(ctx context.Context, jobID string) (ExportJob, error) {
	m.exportsMu.Lock()
	if done, ok := m.completedExports[jobID]; ok {
		m.exportsMu.Unlock()
		return done, nil
	}
	exp, ok := m.exports[jobID]
	if !ok {
		m.exportsMu.Unlock()
		return ExportJob{}, fmt.Errorf("export job %q not found", jobID)
	}
	doneCh := exp.doneCh
	m.exportsMu.Unlock()

	select {
	case <-doneCh:
		if job, found := m.GetExportJob(jobID); found {
			return job, nil
		}
		return ExportJob{}, fmt.Errorf("export job %q not found", jobID)
	case <-ctx.Done():
		job, _ := m.GetExportJob(jobID)
		return job, ctx.Err()
	}
}

// CancelExport cancels an in-flight export job.
func (m *Manager) CancelExport(jobID string) error {
	m.exportsMu.Lock()
	exp, ok := m.exports[jobID]
	m.exportsMu.Unlock()
	if !ok {
		return fmt.Errorf("export job %q not found", jobID)
	}
	if exp.cancel != nil {
		exp.cancel()
	}
	return nil
}

// DeleteTake removes a take from storage unless it is currently being recorded.
func (m *Manager) DeleteTake(takeID string) error {
	m.mu.Lock()
	if m.activeTakeID == takeID && m.state.State != StateIdle {
		m.mu.Unlock()
		return errors.New("cannot delete take while recording is active")
	}
	m.mu.Unlock()
	return m.store.DeleteTake(takeID)
}

func (m *Manager) resetActiveLocked() {
	m.recording.Store(false)
	m.session = nil
	m.activeTakeID = ""
	m.activeMeta = TakeMeta{}
	m.startedAtHostNs = 0
	m.t0HostNs = 0
	m.frame0Ready = false
	m.pauseSpans = nil
	m.pausedAtHostNs = 0
	m.markerSeq = 0
	m.markerCount = 0
	m.pendingMarkers = nil
	m.state = RecorderState{State: StateIdle}
}

func (m *Manager) materializeMarkerLocked(seq int64, in MarkerInput) Marker {
	var tMs int64
	if in.TMs != nil {
		tMs = *in.TMs
	} else {
		hostNs := in.HostTimeNs
		if hostNs == 0 {
			hostNs = HostClockNowNs()
		}
		tMs = m.hostToMediaMsLocked(hostNs)
	}
	if tMs < 0 {
		tMs = 0
	}
	src := in.Src
	if src == "" {
		src = "fe"
	}
	return Marker{
		Seq:         seq,
		TMs:         tMs,
		Src:         src,
		Type:        in.Type,
		Zone:        in.Zone,
		Pane:        in.Pane,
		Rect:        in.Rect,
		TargetRect:  in.TargetRect,
		FocusKind:   in.FocusKind,
		LayoutRects: cloneLayoutRectsInput(in.LayoutRects),
		X:           in.X,
		Y:           in.Y,
		RunID:       in.RunID,
		Tool:        in.Tool,
		Label:       in.Label,
	}
}

func cloneLayoutRectsInput(in map[string][4]float64) map[string][4]float64 {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string][4]float64, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func (m *Manager) elapsedSinceLocked(originHostNs, hostNs int64) int64 {
	if originHostNs <= 0 {
		return 0
	}
	var pausedNs int64
	for _, span := range m.pauseSpans {
		if hostNs <= span.StartHostNs {
			continue
		}
		end := span.EndHostNs
		if hostNs < end {
			end = hostNs
		}
		if end > span.StartHostNs {
			pausedNs += end - span.StartHostNs
		}
	}
	if m.pausedAtHostNs > 0 && hostNs > m.pausedAtHostNs {
		pausedNs += hostNs - m.pausedAtHostNs
	}
	deltaNs := hostNs - originHostNs - pausedNs
	if deltaNs < 0 {
		return 0
	}
	return deltaNs / int64(time.Millisecond)
}

func (m *Manager) hostToMediaMsLocked(hostNs int64) int64 {
	if !m.frame0Ready || m.t0HostNs == 0 {
		return 0
	}
	return m.elapsedSinceLocked(m.t0HostNs, hostNs)
}

func (m *Manager) elapsedMsLocked(nowHostNs int64) int64 {
	if m.frame0Ready && m.t0HostNs > 0 {
		return m.elapsedSinceLocked(m.t0HostNs, nowHostNs)
	}
	return m.elapsedSinceLocked(m.startedAtHostNs, nowHostNs)
}

func (m *Manager) emit(name string, payload any) {
	if m.onEvent != nil {
		m.onEvent(name, payload)
	}
}

func generateTakeID() string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	return fmt.Sprintf("rec_%s_%s", time.Now().UTC().Format("20060102_150405"), hex.EncodeToString(b))
}

func generateJobID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return "exp_" + hex.EncodeToString(b)
}
