package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"edzet/internal/ai"
	"edzet/internal/app"
	"edzet/internal/export"
	"edzet/internal/model"
	"edzet/internal/plugins"
	"edzet/internal/recorder"
)

// RecorderShellBridge is the minimal subset of *rpc.ShellBridge needed by
// RecorderService for Electron-native macOS TCC permission checks/prompts,
// target BrowserWindow lookup, and native menu-bar Tray synchronization.
type RecorderShellBridge interface {
	Connected() bool
	Call(ctx context.Context, method string, params any, resultOut any) error
	Notify(method string, params any) error
	HandleNotification(method string, fn func(params json.RawMessage))
}

type electronPermissionResponse struct {
	Screen        string `json:"screen"`
	Microphone    string `json:"microphone"`
	Platform      string `json:"platform,omitempty"`
	NeedsRelaunch bool   `json:"needsRelaunch,omitempty"`
	Hint          string `json:"hint,omitempty"`
}

type electronTrayUpdate struct {
	Status      string `json:"status"`
	ElapsedMs   int64  `json:"elapsedMs"`
	MarkerCount int    `json:"markerCount"`
}

type electronTrayAction struct {
	Action string `json:"action"`
}

type electronBrowserFocusRect struct {
	Type       string    `json:"type"`
	Pane       string    `json:"pane,omitempty"`
	Rect       []float64 `json:"rect,omitempty"`
	TargetRect []float64 `json:"targetRect,omitempty"`
	FocusKind  string    `json:"focusKind,omitempty"`
	Label      string    `json:"label,omitempty"`
}

type electronRecordingTelemetryParams struct {
	Active bool `json:"active"`
}

// RecorderService exposes Edzet's screen recorder to the desktop frontend,
// strictly behind CoreGate.
type RecorderService struct {
	core
	manager       *recorder.Manager
	plugins       *plugins.Manager
	choose        app.SaveDialog
	onStateChange func(recorder.RecorderState)
	shell         RecorderShellBridge
	revealFn      func(path string) error
	mu            sync.RWMutex
	exported      map[string]bool
}

// NewRecorderService constructs a RecorderService bound behind gate.
func NewRecorderService(gate *CoreGate, manager *recorder.Manager, pluginsMgr *plugins.Manager, choose app.SaveDialog, onStateChange func(recorder.RecorderState)) *RecorderService {
	return &RecorderService{
		core:          core{gate},
		manager:       manager,
		plugins:       pluginsMgr,
		choose:        choose,
		onStateChange: onStateChange,
		exported:      make(map[string]bool),
	}
}

// AttachRecorderShell binds the Electron ShellBridge to svc so macOS TCC
// permissions, ScreenCaptureKit target-window lookup, and native menu-bar
// tray actions run through the signed parent Electron app bundle.
func AttachRecorderShell(svc *RecorderService, shell RecorderShellBridge) {
	if svc == nil {
		return
	}
	svc.mu.Lock()
	svc.shell = shell
	mgr := svc.manager
	svc.mu.Unlock()

	if shell == nil {
		return
	}

	if mgr != nil {
		mgr.SetTargetWindowProvider(func(ctx context.Context) recorder.TargetWindowInfo {
			if !shell.Connected() {
				return recorder.TargetWindowInfo{}
			}
			callCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			var info recorder.TargetWindowInfo
			if err := shell.Call(callCtx, "recorder.getTargetWindow", nil, &info); err != nil {
				return recorder.TargetWindowInfo{}
			}
			return info
		})
	}

	shell.HandleNotification("recorder.trayAction", func(raw json.RawMessage) {
		var payload electronTrayAction
		if err := json.Unmarshal(raw, &payload); err != nil {
			return
		}
		svc.handleTrayAction(strings.TrimSpace(payload.Action))
	})

	shell.HandleNotification("browser.recordingFocusRect", func(raw json.RawMessage) {
		if mgr == nil || !mgr.IsRecording() {
			return
		}
		var payload electronBrowserFocusRect
		if err := json.Unmarshal(raw, &payload); err != nil {
			return
		}
		markerType := strings.TrimSpace(payload.Type)
		if markerType != "browser_focus_rect" && markerType != "browser_focus_blur" {
			return
		}
		pane := strings.TrimSpace(payload.Pane)
		if pane == "" {
			pane = "workspace"
		}
		var rect []float64
		if len(payload.Rect) == 4 {
			rect = append([]float64(nil), payload.Rect...)
		}
		var targetRect []float64
		if len(payload.TargetRect) == 4 {
			targetRect = append([]float64(nil), payload.TargetRect...)
		}
		mgr.RecordGoMarker(recorder.MarkerInput{
			Src:        "go",
			Type:       markerType,
			Zone:       "workspace",
			Pane:       pane,
			Rect:       rect,
			TargetRect: targetRect,
			FocusKind:  strings.TrimSpace(payload.FocusKind),
			Label:      strings.TrimSpace(payload.Label),
		})
	})
}

var (
	recordingTelemetryMu    sync.Mutex
	recordingTelemetryState = map[RecorderShellBridge]bool{}
)

// SyncRecorderBrowserTelemetry toggles Electron's lightweight, debugger-free
// browser semantic HTML focus telemetry strictly ON while recording is active
// and strictly OFF on pause/stop/cancel/close.
func SyncRecorderBrowserTelemetry(shell RecorderShellBridge, active bool) {
	if shell == nil || !shell.Connected() {
		return
	}
	recordingTelemetryMu.Lock()
	prev, known := recordingTelemetryState[shell]
	if active {
		if known && prev {
			recordingTelemetryMu.Unlock()
			return
		}
		recordingTelemetryState[shell] = true
	} else {
		if !known || !prev {
			recordingTelemetryMu.Unlock()
			return
		}
		delete(recordingTelemetryState, shell)
	}
	recordingTelemetryMu.Unlock()

	go func(bridge RecorderShellBridge, enabled bool) {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = bridge.Call(ctx, "browser.setRecordingTelemetryEnabled", electronRecordingTelemetryParams{Active: enabled}, nil)
	}(shell, active)
}

// SyncRecorderTray sends the current recording state to the Electron native
// menu-bar Tray controller. Safe to call when shell is nil or disconnected.
func SyncRecorderTray(shell RecorderShellBridge, st recorder.RecorderState) {
	if shell == nil || !shell.Connected() {
		return
	}
	status := st.State
	if status == recorder.StateFinalizing {
		status = "processing"
	}
	_ = shell.Notify("recorder.trayUpdate", electronTrayUpdate{
		Status:      status,
		ElapsedMs:   st.ElapsedMs,
		MarkerCount: st.MarkerCount,
	})
	SyncRecorderBrowserTelemetry(shell, st.State == recorder.StateRecording)
}

type aiRunTapKey struct {
	mgr   *recorder.Manager
	runID string
}

type aiRunTapState struct {
	started   bool
	thinking  bool
	responded bool
}

var (
	aiRunTapMu     sync.Mutex
	aiRunTapStates = map[aiRunTapKey]aiRunTapState{}
)

// TapRecorderAIRunMarker records Go-side AI run lifecycle markers with zero
// lock overhead when no recording is active. It cleanly deduplicates repeated
// thinking/response streaming chunks and closes thinking pauses as soon as the
// first visible response token, tool call, or terminal run event arrives.
func TapRecorderAIRunMarker(mgr *recorder.Manager, event ai.Event) {
	if mgr == nil || !mgr.IsRecording() {
		return
	}
	TapRecorderAIRunMarkerWithSink(mgr, event, mgr.RecordGoMarker)
}

// TapRecorderAIRunMarkerWithSink applies the same deduplicated AI run lifecycle
// state machine as TapRecorderAIRunMarker, delivering each emitted marker to
// emit (or mgr.RecordGoMarker when emit is nil) so callers such as desktop's
// async recorderMarkerQueue can decouple disk appends from hot AI callbacks.
func TapRecorderAIRunMarkerWithSink(mgr *recorder.Manager, event ai.Event, emit func(recorder.MarkerInput)) {
	if mgr == nil || !mgr.IsRecording() {
		return
	}
	if emit == nil {
		emit = mgr.RecordGoMarker
	}
	key := aiRunTapKey{mgr: mgr, runID: event.RunID}

	switch event.Kind {
	case "start", "run_start":
		aiRunTapMu.Lock()
		if len(aiRunTapStates) > 256 {
			clear(aiRunTapStates)
		}
		aiRunTapStates[key] = aiRunTapState{started: true}
		aiRunTapMu.Unlock()
		emit(recorder.MarkerInput{
			Src:   "go",
			Type:  "ai_start",
			Zone:  "chat",
			RunID: event.RunID,
		})
	case "status":
		st := strings.ToLower(strings.TrimSpace(event.Status))
		switch st {
		case "running":
			aiRunTapMu.Lock()
			if len(aiRunTapStates) > 256 {
				clear(aiRunTapStates)
			}
			cur := aiRunTapStates[key]
			emitStart := !cur.started
			cur.started = true
			aiRunTapStates[key] = cur
			aiRunTapMu.Unlock()
			if emitStart {
				emit(recorder.MarkerInput{
					Src:   "go",
					Type:  "ai_start",
					Zone:  "chat",
					RunID: event.RunID,
				})
			}
		case "done", "failed", "error", "cancelled":
			aiRunTapMu.Lock()
			delete(aiRunTapStates, key)
			aiRunTapMu.Unlock()
			markerType := "ai_done"
			switch st {
			case "failed", "error":
				markerType = "ai_error"
			case "cancelled":
				markerType = "ai_cancelled"
			}
			emit(recorder.MarkerInput{
				Src:   "go",
				Type:  markerType,
				Zone:  "chat",
				RunID: event.RunID,
			})
		}
	case "thinking", "reasoning":
		if strings.EqualFold(strings.TrimSpace(event.Status), "done") {
			aiRunTapMu.Lock()
			cur := aiRunTapStates[key]
			cur.thinking = false
			aiRunTapStates[key] = cur
			aiRunTapMu.Unlock()
			emit(recorder.MarkerInput{
				Src:   "go",
				Type:  "ai_thinking_end",
				Zone:  "chat",
				RunID: event.RunID,
			})
			return
		}
		aiRunTapMu.Lock()
		if len(aiRunTapStates) > 256 {
			clear(aiRunTapStates)
		}
		cur := aiRunTapStates[key]
		emitStart := !cur.thinking
		cur.thinking = true
		cur.responded = false
		aiRunTapStates[key] = cur
		aiRunTapMu.Unlock()
		if emitStart {
			emit(recorder.MarkerInput{
				Src:   "go",
				Type:  "ai_thinking_start",
				Zone:  "chat",
				RunID: event.RunID,
			})
		}
	case "response", "delta", "token", "text":
		// Ignore empty reply resets emitted when commentary shifts back to thinking.
		if strings.TrimSpace(event.Text) == "" {
			return
		}
		aiRunTapMu.Lock()
		if len(aiRunTapStates) > 256 {
			clear(aiRunTapStates)
		}
		cur := aiRunTapStates[key]
		emitResponse := cur.thinking || !cur.responded
		cur.thinking = false
		cur.responded = true
		aiRunTapStates[key] = cur
		aiRunTapMu.Unlock()
		if emitResponse {
			emit(recorder.MarkerInput{
				Src:   "go",
				Type:  "ai_response",
				Zone:  "chat",
				RunID: event.RunID,
			})
		}
	case "mcp", "tool", "tool_call":
		// MCP/workspace tool_start and tool_end markers are emitted once by
		// loopback.SetFollow, so avoid duplicate tool markers here, but ensure
		// any open thinking span closes cleanly when tool execution starts.
		aiRunTapMu.Lock()
		cur := aiRunTapStates[key]
		wasThinking := cur.thinking
		cur.thinking = false
		cur.responded = false
		aiRunTapStates[key] = cur
		aiRunTapMu.Unlock()
		if wasThinking {
			emit(recorder.MarkerInput{
				Src:   "go",
				Type:  "ai_thinking_end",
				Zone:  "chat",
				RunID: event.RunID,
			})
		}
	case "done", "error", "cancelled":
		aiRunTapMu.Lock()
		delete(aiRunTapStates, key)
		aiRunTapMu.Unlock()
		markerType := "ai_done"
		switch event.Kind {
		case "error":
			markerType = "ai_error"
		case "cancelled":
			markerType = "ai_cancelled"
		}
		emit(recorder.MarkerInput{
			Src:   "go",
			Type:  markerType,
			Zone:  "chat",
			RunID: event.RunID,
		})
	}
}

func (s *RecorderService) shellBridge() RecorderShellBridge {
	s.mu.RLock()
	sh := s.shell
	s.mu.RUnlock()
	return sh
}

func (s *RecorderService) handleTrayAction(action string) {
	mgr := s.manager
	if mgr == nil {
		return
	}
	switch action {
	case "pause":
		if s.requireEnabled() != nil {
			return
		}
		if st, err := mgr.PauseRecording(); err == nil {
			s.emitStateUpdate(st)
		}
	case "resume":
		if s.requireEnabled() != nil {
			return
		}
		if st, err := mgr.ResumeRecording(); err == nil {
			s.emitStateUpdate(st)
		}
	case "marker":
		if s.requireEnabled() != nil {
			return
		}
		_ = mgr.DropGoManualMarker("Highlight")
		s.emitStateUpdate(mgr.State())
	case "stop":
		_, _ = mgr.StopRecording()
		s.emitStateUpdate(mgr.State())
		if sh := s.shellBridge(); sh != nil && sh.Connected() {
			go func(bridge RecorderShellBridge) {
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				_ = bridge.Call(ctx, "window.show", nil, nil)
			}(sh)
		}
	case "cancel":
		_ = mgr.CancelRecording()
		s.emitStateUpdate(mgr.State())
	}
}

func (s *RecorderService) emitStateUpdate(st recorder.RecorderState) {
	if s.onStateChange != nil {
		s.onStateChange(st)
	}
	SyncRecorderTray(s.shellBridge(), st)
}

func (s *RecorderService) requireManager() (*recorder.Manager, error) {
	if s.manager == nil {
		return nil, &model.Error{Code: model.ErrUnavailable, Message: "screen recorder is unavailable"}
	}
	return s.manager, nil
}

func (s *RecorderService) requireEnabled() error {
	if s.plugins != nil && !s.plugins.RecorderEnabled() {
		return &model.Error{Code: model.ErrUnavailable, Message: "screen recorder plugin is disabled"}
	}
	return nil
}

func (s *RecorderService) rememberExport(path string) {
	clean := filepath.Clean(strings.TrimSpace(path))
	if clean == "" || clean == "." || !filepath.IsAbs(clean) {
		return
	}
	s.mu.Lock()
	if s.exported == nil {
		s.exported = make(map[string]bool)
	}
	s.exported[clean] = true
	s.mu.Unlock()
}

func (s *RecorderService) notifyState(mgr *recorder.Manager) {
	if mgr != nil {
		s.emitStateUpdate(mgr.State())
	}
}

func normalizeElectronMediaStatus(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "granted":
		return "granted"
	case "denied", "restricted":
		return "denied"
	case "not-determined", "not_determined":
		return "not_determined"
	default:
		return "unknown"
	}
}

func reconcileElectronPermissions(native recorder.PermissionStatus, shellResp electronPermissionResponse) recorder.PermissionStatus {
	out := native

	if mic := normalizeElectronMediaStatus(shellResp.Microphone); mic != "unknown" {
		out.Microphone = mic
	}

	screen := normalizeElectronMediaStatus(shellResp.Screen)
	if shellResp.NeedsRelaunch {
		out.NeedsRelaunch = true
	}

	switch {
	case native.Granted:
		out.Granted = true
		out.ScreenRecording = "granted"
		out.NeedsRelaunch = false
	case screen == "granted" && !native.Granted:
		// Parent Electron app sees Screen Recording enabled in TCC, but edzet-core's
		// ScreenCaptureKit preflight/probe does not yet have access — classic macOS
		// relaunch-required (or ad-hoc rebuild) state.
		out.Granted = false
		out.ScreenRecording = "denied"
		out.NeedsRelaunch = true
		nativeHint := strings.TrimSpace(native.Hint)
		out.NativeHint = nativeHint
		var baseHint string
		if out.IsAdHocSigned {
			baseHint = "Screen Recording is enabled in System Settings, but Edzet needs a relaunch to activate capture (for local ad-hoc builds, toggle Edzet off and on after rebuilding)."
		} else {
			baseHint = "Screen Recording is enabled in System Settings. Quit and relaunch Edzet for capture permission to take effect."
		}
		if nativeHint != "" && !strings.Contains(baseHint, nativeHint) {
			out.Hint = baseHint + " Native probe: " + nativeHint
		} else {
			out.Hint = baseHint
		}
	case screen != "unknown":
		out.Granted = false
		out.ScreenRecording = screen
		if nativeHint := strings.TrimSpace(native.Hint); nativeHint != "" {
			out.NativeHint = nativeHint
		}
		if shellResp.Hint != "" {
			out.Hint = shellResp.Hint
		} else if out.Hint == "" {
			out.Hint = "Click Allow Screen Recording to register Edzet in System Settings, then turn the switch on and relaunch."
		}
	}

	return out
}

func (s *RecorderService) GetCapabilities(ctx context.Context) (recorder.Capabilities, error) {
	if err := s.check(ctx); err != nil {
		return recorder.Capabilities{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return recorder.Capabilities{}, err
	}
	return mgr.Capabilities(), nil
}

func (s *RecorderService) GetState(ctx context.Context) (recorder.RecorderState, error) {
	if err := s.check(ctx); err != nil {
		return recorder.RecorderState{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return recorder.RecorderState{}, err
	}
	return mgr.State(), nil
}

func (s *RecorderService) CheckPermissions(ctx context.Context) (recorder.PermissionStatus, error) {
	if err := s.check(ctx); err != nil {
		return recorder.PermissionStatus{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return recorder.PermissionStatus{}, err
	}
	native, err := mgr.CheckPermissions(ctx)
	if err != nil {
		return recorder.PermissionStatus{}, err
	}
	sh := s.shellBridge()
	if sh == nil || !sh.Connected() {
		return native, nil
	}
	callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var shellResp electronPermissionResponse
	if callErr := sh.Call(callCtx, "recorder.checkPermissions", nil, &shellResp); callErr != nil {
		return native, nil
	}
	return reconcileElectronPermissions(native, shellResp), nil
}

func (s *RecorderService) RequestPermissions(ctx context.Context, req recorder.PermissionRequest) (recorder.PermissionStatus, error) {
	if err := s.check(ctx); err != nil {
		return recorder.PermissionStatus{}, err
	}
	if err := s.requireEnabled(); err != nil {
		return recorder.PermissionStatus{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return recorder.PermissionStatus{}, err
	}
	// Default to requesting screen permission when neither flag is explicitly set.
	if !req.Screen && !req.Microphone {
		req.Screen = true
	}

	sh := s.shellBridge()
	if sh != nil && sh.Connected() {
		callCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		var shellResp electronPermissionResponse
		if err := sh.Call(callCtx, "recorder.requestPermissions", req, &shellResp); err != nil {
			return recorder.PermissionStatus{}, err
		}
		native, nativeErr := mgr.CheckPermissions(ctx)
		if nativeErr != nil {
			return recorder.PermissionStatus{
				Granted:         normalizeElectronMediaStatus(shellResp.Screen) == "granted" && !shellResp.NeedsRelaunch,
				ScreenRecording: normalizeElectronMediaStatus(shellResp.Screen),
				Microphone:      normalizeElectronMediaStatus(shellResp.Microphone),
				NeedsRelaunch:   shellResp.NeedsRelaunch,
				Hint:            shellResp.Hint,
			}, nil
		}
		return reconcileElectronPermissions(native, shellResp), nil
	}

	if req.Screen {
		_ = mgr.OpenScreenRecordingSettings()
	}
	return mgr.CheckPermissions(ctx)
}

func (s *RecorderService) OpenScreenRecordingSettings(ctx context.Context) error {
	return s.OpenPermissionSettings(ctx, "screen")
}

func (s *RecorderService) OpenPermissionSettings(ctx context.Context, pane string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	if err := s.requireEnabled(); err != nil {
		return err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return err
	}
	normalizedPane := "screen"
	if strings.EqualFold(strings.TrimSpace(pane), "microphone") {
		normalizedPane = "microphone"
	}
	if sh := s.shellBridge(); sh != nil && sh.Connected() {
		callCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		return sh.Call(callCtx, "recorder.openScreenSettings", map[string]string{"pane": normalizedPane}, nil)
	}
	return mgr.OpenScreenRecordingSettings()
}

func (s *RecorderService) StartRecording(ctx context.Context, opts recorder.StartOptions) (recorder.TakeSummary, error) {
	if err := s.check(ctx); err != nil {
		return recorder.TakeSummary{}, err
	}
	if err := s.requireEnabled(); err != nil {
		return recorder.TakeSummary{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return recorder.TakeSummary{}, err
	}
	// Under Electron, trigger microphone TCC from the signed parent app bundle
	// before edzet-core starts ScreenCaptureKit so macOS attributes the prompt
	// cleanly to Edzet.app.
	if opts.Microphone {
		if sh := s.shellBridge(); sh != nil && sh.Connected() {
			checkCtx, cancelCheck := context.WithTimeout(ctx, 3*time.Second)
			var status electronPermissionResponse
			checkErr := sh.Call(checkCtx, "recorder.checkPermissions", nil, &status)
			cancelCheck()
			if checkErr == nil && normalizeElectronMediaStatus(status.Microphone) == "not_determined" {
				reqCtx, cancelReq := context.WithTimeout(ctx, 30*time.Second)
				_ = sh.Call(reqCtx, "recorder.requestPermissions", recorder.PermissionRequest{Microphone: true}, nil)
				cancelReq()
			}
		}
	}
	summary, err := mgr.StartRecording(ctx, opts)
	if err != nil {
		return recorder.TakeSummary{}, s.wrapStartRecordingError(ctx, err)
	}
	s.notifyState(mgr)
	return summary, nil
}

func looksLikeRecorderPermissionError(err error) bool {
	if err == nil {
		return false
	}
	low := strings.ToLower(err.Error())
	return strings.Contains(low, "screen recording") ||
		strings.Contains(low, "permission") ||
		strings.Contains(low, "declined") ||
		strings.Contains(low, "relaunch") ||
		strings.Contains(low, "tcc") ||
		strings.Contains(low, "screencapturekit")
}

func (s *RecorderService) wrapStartRecordingError(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	var domain *model.Error
	if errors.As(err, &domain) {
		return err
	}

	needsRelaunch := false
	isPermErr := looksLikeRecorderPermissionError(err)
	if isPermErr {
		checkCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		if perms, pErr := s.CheckPermissions(checkCtx); pErr == nil && perms.NeedsRelaunch {
			needsRelaunch = true
		}
		cancel()
	}

	msg := strings.TrimSpace(err.Error())
	low := strings.ToLower(msg)
	if needsRelaunch {
		return &model.Error{
			Code:    model.ErrUnavailable,
			Message: "Screen Recording permission requires quitting and reopening Edzet (toggle Edzet off and on in System Settings after rebuilding).",
		}
	}
	if isPermErr {
		if (strings.Contains(low, "relaunch") || strings.Contains(low, "system settings")) && !strings.ContainsAny(msg, `/\`) {
			return &model.Error{Code: model.ErrUnavailable, Message: msg}
		}
		return &model.Error{
			Code:    model.ErrUnavailable,
			Message: "Screen Recording permission requires quitting and reopening Edzet (toggle Edzet off and on in System Settings after rebuilding).",
		}
	}
	if strings.Contains(low, "recorder is busy") {
		return &model.Error{Code: model.ErrBusy, Message: "A screen recording is already in progress."}
	}
	if msg != "" && !strings.ContainsAny(msg, `/\`) {
		return &model.Error{Code: model.ErrUnavailable, Message: msg}
	}
	return &model.Error{Code: model.ErrUnavailable, Message: "Could not start screen recording."}
}

func (s *RecorderService) PauseRecording(ctx context.Context) (recorder.RecorderState, error) {
	if err := s.check(ctx); err != nil {
		return recorder.RecorderState{}, err
	}
	if err := s.requireEnabled(); err != nil {
		return recorder.RecorderState{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return recorder.RecorderState{}, err
	}
	st, err := mgr.PauseRecording()
	if err != nil {
		return recorder.RecorderState{}, err
	}
	s.emitStateUpdate(st)
	return st, nil
}

func (s *RecorderService) ResumeRecording(ctx context.Context) (recorder.RecorderState, error) {
	if err := s.check(ctx); err != nil {
		return recorder.RecorderState{}, err
	}
	if err := s.requireEnabled(); err != nil {
		return recorder.RecorderState{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return recorder.RecorderState{}, err
	}
	st, err := mgr.ResumeRecording()
	if err != nil {
		return recorder.RecorderState{}, err
	}
	s.emitStateUpdate(st)
	return st, nil
}

func (s *RecorderService) StopRecording(ctx context.Context) (recorder.TakeDetail, error) {
	if err := s.check(ctx); err != nil {
		return recorder.TakeDetail{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return recorder.TakeDetail{}, err
	}
	detail, err := mgr.StopRecording()
	s.notifyState(mgr)
	if err != nil {
		return recorder.TakeDetail{}, err
	}
	return detail, nil
}

func (s *RecorderService) CancelRecording(ctx context.Context) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return err
	}
	err = mgr.CancelRecording()
	s.notifyState(mgr)
	return err
}

func (s *RecorderService) DropManualMarker(ctx context.Context, label string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	if err := s.requireEnabled(); err != nil {
		return err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return err
	}
	if err := mgr.DropManualMarker(label); err != nil {
		return err
	}
	s.notifyState(mgr)
	return nil
}

func (s *RecorderService) SyncClock(ctx context.Context) (int64, error) {
	if err := s.check(ctx); err != nil {
		return 0, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return 0, err
	}
	return mgr.SyncClock(), nil
}

func (s *RecorderService) IngestMarkers(ctx context.Context, takeID string, batch []recorder.MarkerInput) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	if err := s.requireEnabled(); err != nil {
		return err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return err
	}
	return mgr.IngestMarkers(takeID, batch)
}

func (s *RecorderService) ListTakes(ctx context.Context) ([]recorder.TakeSummary, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return nil, err
	}
	return mgr.ListTakes()
}

func (s *RecorderService) GetTake(ctx context.Context, takeID string) (recorder.TakeDetail, error) {
	if err := s.check(ctx); err != nil {
		return recorder.TakeDetail{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return recorder.TakeDetail{}, err
	}
	return mgr.GetTake(takeID)
}

func (s *RecorderService) GetPreviewURL(ctx context.Context, takeID string) (string, error) {
	if err := s.check(ctx); err != nil {
		return "", err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return "", err
	}
	return mgr.GetPreviewURL(takeID)
}

func (s *RecorderService) SaveCuts(ctx context.Context, takeID string, cuts recorder.CutsSpec) (recorder.CutsSpec, error) {
	if err := s.check(ctx); err != nil {
		return recorder.CutsSpec{}, err
	}
	if err := s.requireEnabled(); err != nil {
		return recorder.CutsSpec{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return recorder.CutsSpec{}, err
	}
	return mgr.SaveCuts(takeID, cuts)
}

func (s *RecorderService) AutoTrim(ctx context.Context, takeID string, opts recorder.AutoTrimOptions) (recorder.CutsSpec, error) {
	if err := s.check(ctx); err != nil {
		return recorder.CutsSpec{}, err
	}
	if err := s.requireEnabled(); err != nil {
		return recorder.CutsSpec{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return recorder.CutsSpec{}, err
	}
	return mgr.AutoTrimContext(ctx, takeID, opts)
}

func (s *RecorderService) AnalyzeTakeActivity(ctx context.Context, takeID string) (recorder.TakeActivityAnalysis, error) {
	if err := s.check(ctx); err != nil {
		return recorder.TakeActivityAnalysis{}, err
	}
	if err := s.requireEnabled(); err != nil {
		return recorder.TakeActivityAnalysis{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return recorder.TakeActivityAnalysis{}, err
	}
	return mgr.AnalyzeTakeActivity(ctx, takeID)
}

func (s *RecorderService) EstimateExport(ctx context.Context, req recorder.ExportRequest) (recorder.ExportEstimate, error) {
	if err := s.check(ctx); err != nil {
		return recorder.ExportEstimate{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return recorder.ExportEstimate{}, err
	}
	return mgr.EstimateExport(ctx, req)
}

func (s *RecorderService) GenerateCamera(ctx context.Context, takeID string, aspectRatio string, mode string) ([]recorder.CameraKeyframe, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	if err := s.requireEnabled(); err != nil {
		return nil, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return nil, err
	}
	return mgr.GenerateCamera(takeID, aspectRatio, mode)
}

func (s *RecorderService) StartExport(ctx context.Context, req recorder.ExportRequest) (recorder.ExportJob, error) {
	if err := s.check(ctx); err != nil {
		return recorder.ExportJob{}, err
	}
	if err := s.requireEnabled(); err != nil {
		return recorder.ExportJob{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return recorder.ExportJob{}, err
	}
	if !mgr.Capabilities().Supported {
		return recorder.ExportJob{}, &model.Error{Code: model.ErrUnavailable, Message: "screen recorder export is not supported on this platform"}
	}
	req, err = recorder.ApplyExportProfile(req)
	if err != nil {
		return recorder.ExportJob{}, &model.Error{Code: model.ErrValidation, Message: err.Error()}
	}
	if strings.TrimSpace(req.OutputPath) == "" {
		if s.choose == nil {
			return recorder.ExportJob{}, &model.Error{Code: model.ErrUnavailable, Message: "save dialog is unavailable"}
		}
		fmtInfo := recorderExportFormatInfo(req.Format)
		defaultName := "recording" + fmtInfo.Extension
		if detail, dErr := mgr.GetTake(req.TakeID); dErr == nil {
			if name := sanitizeRecorderFilename(detail.Meta.Title); name != "" {
				defaultName = name + fmtInfo.Extension
			}
		}
		picked, err := s.choose(ctx, defaultName, fmtInfo)
		if err != nil {
			return recorder.ExportJob{}, err
		}
		if strings.TrimSpace(picked) == "" {
			return recorder.ExportJob{
				TakeID: req.TakeID,
				Status: recorder.ExportStatusCancelled,
			}, nil
		}
		req.OutputPath = picked
	}
	job, err := mgr.StartExport(ctx, req)
	if err != nil {
		return recorder.ExportJob{}, err
	}
	if job.Status != recorder.ExportStatusCancelled {
		s.rememberExport(req.OutputPath)
		s.rememberExport(job.OutputPath)
	}
	return job, nil
}

func (s *RecorderService) CancelExport(ctx context.Context, jobID string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return err
	}
	return mgr.CancelExport(jobID)
}

func (s *RecorderService) ExtractFrame(ctx context.Context, req recorder.ExtractFrameRequest) (recorder.FrameExtractResult, error) {
	if err := s.check(ctx); err != nil {
		return recorder.FrameExtractResult{}, err
	}
	if err := s.requireEnabled(); err != nil {
		return recorder.FrameExtractResult{}, err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return recorder.FrameExtractResult{}, err
	}
	srcPath, baseName, err := s.resolveExtractSource(mgr, req.TakeID, req.SourcePath)
	if err != nil {
		return recorder.FrameExtractResult{}, err
	}
	atMs, fromEnd, err := parseRecorderExtractAtMs(req.AtMs)
	if err != nil {
		return recorder.FrameExtractResult{}, err
	}
	outPath, err := resolveRecorderConfinedPNGPath(mgr.ExportsDir(), baseName+"_frame", req.OutputPath)
	if err != nil {
		return recorder.FrameExtractResult{}, err
	}
	res, err := mgr.ExtractFramePNG(ctx, srcPath, outPath, atMs, fromEnd)
	if err != nil {
		return recorder.FrameExtractResult{}, err
	}
	s.rememberExport(res.OutputPath)
	return res, nil
}

func (s *RecorderService) isSessionExport(cleanPath string) bool {
	s.mu.RLock()
	allowed := s.exported[cleanPath]
	s.mu.RUnlock()
	return allowed
}

func (s *RecorderService) resolveExtractSource(mgr *recorder.Manager, takeIDRaw, sourcePathRaw string) (srcPath, baseName string, err error) {
	sourcePath := strings.TrimSpace(sourcePathRaw)
	if sourcePath != "" {
		if strings.HasPrefix(sourcePath, "~") || strings.ContainsAny(sourcePath, "\x00") {
			return "", "", &model.Error{Code: model.ErrValidation, Message: "sourcePath must be a confined video path inside the recorder exports directory"}
		}
		for _, seg := range strings.FieldsFunc(sourcePath, func(r rune) bool { return r == '/' || r == '\\' }) {
			if seg == ".." {
				return "", "", &model.Error{Code: model.ErrValidation, Message: "sourcePath must not contain '..' path traversal"}
			}
		}
		switch strings.ToLower(filepath.Ext(sourcePath)) {
		case ".mp4", ".mov", ".webm":
		default:
			return "", "", &model.Error{Code: model.ErrValidation, Message: "sourcePath must be a .mp4, .mov, or .webm video"}
		}

		exportsDir := mgr.ExportsDir()
		var candidate string
		if filepath.IsAbs(sourcePath) {
			candidate = filepath.Clean(sourcePath)
		} else {
			candidate = filepath.Join(exportsDir, filepath.Clean(sourcePath))
		}
		info, lErr := os.Lstat(candidate)
		if lErr != nil || !info.Mode().IsRegular() {
			return "", "", &model.Error{Code: model.ErrNotFound, Message: "sourcePath video file does not exist"}
		}
		resolvedSrc, err := filepath.EvalSymlinks(candidate)
		if err != nil {
			return "", "", &model.Error{Code: model.ErrValidation, Message: "sourcePath could not be resolved"}
		}

		allowed := false
		if s.isSessionExport(candidate) && resolvedSrc == candidate {
			allowed = true
		} else if resolvedRoot, rErr := filepath.EvalSymlinks(exportsDir); rErr == nil {
			rel, relErr := filepath.Rel(resolvedRoot, resolvedSrc)
			if relErr == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				allowed = true
			}
		}
		if !allowed {
			return "", "", &model.Error{Code: model.ErrValidation, Message: "sourcePath must be strictly inside the recorder exports directory or exported in this session"}
		}
		stem := strings.TrimSuffix(filepath.Base(resolvedSrc), filepath.Ext(resolvedSrc))
		if stem == "" {
			stem = "video"
		}
		return resolvedSrc, stem, nil
	}

	takeID := strings.TrimSpace(takeIDRaw)
	if takeID == "" {
		return "", "", &model.Error{Code: model.ErrValidation, Message: "takeId or sourcePath is required"}
	}
	rawMov, err := mgr.RawMovPath(takeID)
	if err != nil {
		return "", "", &model.Error{Code: model.ErrValidation, Message: err.Error()}
	}
	info, lErr := os.Lstat(rawMov)
	if lErr != nil || !info.Mode().IsRegular() {
		return "", "", &model.Error{Code: model.ErrNotFound, Message: fmt.Sprintf("raw recording for take %q is unavailable", takeID)}
	}
	return rawMov, takeID, nil
}

func parseRecorderExtractAtMs(raw any) (atMs int64, fromEnd bool, err error) {
	if raw == nil {
		return 0, true, nil
	}
	switch v := raw.(type) {
	case string:
		s := strings.TrimSpace(v)
		if s == "" || strings.EqualFold(s, "end") {
			return 0, true, nil
		}
		n, parseErr := strconv.ParseInt(s, 10, 64)
		if parseErr != nil || n < 0 {
			return 0, false, &model.Error{Code: model.ErrValidation, Message: "atMs must be a non-negative integer or \"end\""}
		}
		return n, false, nil
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
			return 0, false, &model.Error{Code: model.ErrValidation, Message: "atMs must be a non-negative integer or \"end\""}
		}
		return int64(math.Round(v)), false, nil
	case int:
		if v < 0 {
			return 0, false, &model.Error{Code: model.ErrValidation, Message: "atMs must be a non-negative integer or \"end\""}
		}
		return int64(v), false, nil
	case int64:
		if v < 0 {
			return 0, false, &model.Error{Code: model.ErrValidation, Message: "atMs must be a non-negative integer or \"end\""}
		}
		return v, false, nil
	case json.Number:
		n, parseErr := v.Int64()
		if parseErr == nil && n >= 0 {
			return n, false, nil
		}
		f, fErr := v.Float64()
		if fErr != nil || math.IsNaN(f) || math.IsInf(f, 0) || f < 0 {
			return 0, false, &model.Error{Code: model.ErrValidation, Message: "atMs must be a non-negative integer or \"end\""}
		}
		return int64(math.Round(f)), false, nil
	default:
		return 0, false, &model.Error{Code: model.ErrValidation, Message: "atMs must be a non-negative integer or \"end\""}
	}
}

func resolveRecorderConfinedPNGPath(exportsDir, nameStem, rawOutput string) (string, error) {
	if strings.TrimSpace(exportsDir) == "" {
		return "", &model.Error{Code: model.ErrUnavailable, Message: "recorder export directory is unavailable"}
	}
	raw := strings.TrimSpace(rawOutput)
	if raw == "" {
		if err := os.MkdirAll(exportsDir, 0o700); err != nil {
			return "", &model.Error{Code: model.ErrUnavailable, Message: "could not create recorder exports directory"}
		}
		resolvedDir, err := filepath.EvalSymlinks(exportsDir)
		if err != nil {
			return "", &model.Error{Code: model.ErrUnavailable, Message: "could not resolve recorder exports directory"}
		}
		safeStem := strings.Map(func(r rune) rune {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
				return r
			}
			return '_'
		}, nameStem)
		if safeStem == "" {
			safeStem = "frame"
		}
		return filepath.Join(resolvedDir, fmt.Sprintf("%s_%d.png", safeStem, time.Now().UTC().UnixNano())), nil
	}

	if strings.HasPrefix(raw, "~") || strings.ContainsAny(raw, "\x00") {
		return "", &model.Error{Code: model.ErrValidation, Message: "outputPath must be a confined .png path inside the recorder exports directory"}
	}
	for _, seg := range strings.FieldsFunc(raw, func(r rune) bool { return r == '/' || r == '\\' }) {
		if seg == ".." {
			return "", &model.Error{Code: model.ErrValidation, Message: "outputPath must not contain '..' path traversal"}
		}
	}
	if !strings.EqualFold(filepath.Ext(raw), ".png") {
		return "", &model.Error{Code: model.ErrValidation, Message: "outputPath must have a .png extension"}
	}

	var candidate string
	if filepath.IsAbs(raw) {
		candidate = filepath.Clean(raw)
	} else {
		candidate = filepath.Join(exportsDir, filepath.Clean(raw))
	}
	if _, err := os.Lstat(candidate); err == nil {
		return "", &model.Error{Code: model.ErrValidation, Message: "outputPath already exists and will not be overwritten"}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", &model.Error{Code: model.ErrValidation, Message: "outputPath could not be inspected"}
	}

	if err := os.MkdirAll(exportsDir, 0o700); err != nil {
		return "", &model.Error{Code: model.ErrUnavailable, Message: "could not create recorder exports directory"}
	}
	resolvedRoot, err := filepath.EvalSymlinks(exportsDir)
	if err != nil {
		return "", &model.Error{Code: model.ErrUnavailable, Message: "could not resolve recorder exports directory"}
	}
	resolvedTarget, err := resolveDesktopPathWithoutSymlinks(candidate)
	if err != nil {
		return "", &model.Error{Code: model.ErrValidation, Message: "outputPath contains an invalid or symlinked directory"}
	}
	rel, err := filepath.Rel(resolvedRoot, resolvedTarget)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", &model.Error{Code: model.ErrValidation, Message: "outputPath must be strictly inside the recorder exports directory"}
	}
	if err := os.MkdirAll(filepath.Dir(resolvedTarget), 0o700); err != nil {
		return "", &model.Error{Code: model.ErrUnavailable, Message: "could not create export directory"}
	}
	if _, err := os.Lstat(resolvedTarget); err == nil {
		return "", &model.Error{Code: model.ErrValidation, Message: "outputPath already exists and will not be overwritten"}
	}
	return resolvedTarget, nil
}

func resolveDesktopPathWithoutSymlinks(target string) (string, error) {
	clean := filepath.Clean(target)
	var suffix []string
	cur := clean
	for {
		info, err := os.Lstat(cur)
		if err == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				return "", errors.New("symlink not allowed")
			}
			resolved, err := filepath.EvalSymlinks(cur)
			if err != nil {
				return "", err
			}
			for i := len(suffix) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, suffix[i])
			}
			return resolved, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", err
		}
		suffix = append(suffix, filepath.Base(cur))
		cur = parent
	}
}

func (s *RecorderService) DeleteTake(ctx context.Context, takeID string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	if err := s.requireEnabled(); err != nil {
		return err
	}
	mgr, err := s.requireManager()
	if err != nil {
		return err
	}
	return mgr.DeleteTake(takeID)
}

func (s *RecorderService) RevealFile(ctx context.Context, path string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	if err := s.requireEnabled(); err != nil {
		return err
	}
	raw := strings.TrimSpace(path)
	if raw == "" {
		return &model.Error{Code: model.ErrValidation, Message: "path is required"}
	}
	clean := filepath.Clean(raw)
	if !filepath.IsAbs(clean) {
		return &model.Error{Code: model.ErrValidation, Message: "path must be absolute"}
	}
	if runtime.GOOS == "windows" && strings.Contains(clean, "\"") {
		return &model.Error{Code: model.ErrValidation, Message: "path contains invalid characters"}
	}
	s.mu.RLock()
	allowed := s.exported[clean]
	s.mu.RUnlock()
	if !allowed {
		return &model.Error{Code: model.ErrValidation, Message: "path was not exported in this session"}
	}
	info, err := os.Lstat(clean)
	if err != nil || !info.Mode().IsRegular() {
		return &model.Error{Code: model.ErrValidation, Message: "exported file is unavailable"}
	}
	resolved, err := filepath.EvalSymlinks(clean)
	if err != nil || resolved != clean {
		return &model.Error{Code: model.ErrValidation, Message: "exported file path has changed"}
	}
	if s.revealFn != nil {
		return s.revealFn(clean)
	}
	return openExport(clean, true)
}

func recorderExportFormatInfo(format string) export.FormatInfo {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case recorder.ExportFormatWebM:
		return export.FormatInfo{Extension: ".webm", MediaType: "video/webm"}
	case recorder.ExportFormatGIF:
		return export.FormatInfo{Extension: ".gif", MediaType: "image/gif"}
	case recorder.ExportFormatWebP:
		return export.FormatInfo{Extension: ".webp", MediaType: "image/webp"}
	default:
		return export.FormatInfo{Extension: ".mp4", MediaType: "video/mp4"}
	}
}

func isWindowsReservedDeviceName(name string) bool {
	upper := strings.ToUpper(strings.TrimRight(strings.TrimSpace(name), ". "))
	switch upper {
	case "CON", "PRN", "AUX", "NUL",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return true
	}
	return false
}

func sanitizeRecorderFilename(title string) string {
	title = strings.TrimSpace(title)
	if title == "" {
		return ""
	}
	var b strings.Builder
	for _, r := range title {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == ' ':
			b.WriteRune(r)
		}
	}
	out := strings.TrimSpace(b.String())
	if len(out) > 64 {
		out = strings.TrimSpace(out[:64])
	}
	if out == "" {
		return ""
	}
	if isWindowsReservedDeviceName(out) {
		return "edzet-recording"
	}
	return out
}
