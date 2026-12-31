//go:build darwin && cgo

package recorder

/*
#cgo CFLAGS: -x objective-c -fobjc-arc -mmacosx-version-min=15.0
#cgo LDFLAGS: -framework Foundation -framework AppKit -framework CoreMedia -framework CoreVideo -framework CoreGraphics -framework CoreText -framework CoreImage -framework Metal -framework AVFoundation -framework ScreenCaptureKit -framework AudioToolbox -framework Security

#include "engine_darwin.h"
#include <stdlib.h>
*/
import "C"

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"unsafe"
)

func init() {
	RegisterPlatformEngine(func() Engine {
		return &darwinEngine{}
	})
}

var (
	nextSessionID atomic.Uint64
	sessionCbs    sync.Map // uint64 -> CaptureCallbacks

	nextExportID atomic.Uint64
	exportStates sync.Map // uint64 -> *darwinExportState
)

type darwinExportState struct {
	ctx        context.Context
	onProgress func(float64)
}

//export edzetRecorderOnFrame0
func edzetRecorderOnFrame0(sessionID C.uint64_t, t0HostNs C.int64_t, width C.int32_t, height C.int32_t, scaleFactor C.double) {
	if v, ok := sessionCbs.Load(uint64(sessionID)); ok {
		if cb, ok := v.(CaptureCallbacks); ok && cb.OnFrame0 != nil {
			cb.OnFrame0(int64(t0HostNs), int(width), int(height), float64(scaleFactor))
		}
	}
}

//export edzetRecorderOnWarning
func edzetRecorderOnWarning(sessionID C.uint64_t, msg *C.char) {
	if v, ok := sessionCbs.Load(uint64(sessionID)); ok {
		if cb, ok := v.(CaptureCallbacks); ok && cb.OnWarning != nil {
			text := C.GoString(msg)
			// Dispatch off ObjC sampleQueue so warnings (which may emit state and
			// notify the Electron tray over WebSocket) can never stall or ABBA-deadlock
			// with edzet_recorder_stop_capture's dispatch_sync(sampleQueue).
			go cb.OnWarning(text)
		}
	}
}

//export edzetRecorderOnError
func edzetRecorderOnError(sessionID C.uint64_t, msg *C.char) {
	if v, ok := sessionCbs.Load(uint64(sessionID)); ok {
		if cb, ok := v.(CaptureCallbacks); ok && cb.OnError != nil {
			text := C.GoString(msg)
			// Dispatch off SCStreamDelegate's callback queue so error cleanup
			// (which may cancel the session or emit state) never deadlocks.
			go cb.OnError(errors.New(text))
		}
	}
}

//export edzetRecorderExportIsCancelled
func edzetRecorderExportIsCancelled(exportID C.uint64_t) C.int {
	if v, ok := exportStates.Load(uint64(exportID)); ok {
		if st, ok := v.(*darwinExportState); ok && st.ctx != nil {
			select {
			case <-st.ctx.Done():
				return 1
			default:
			}
		}
	}
	return 0
}

//export edzetRecorderExportProgress
func edzetRecorderExportProgress(exportID C.uint64_t, progress C.double) {
	if v, ok := exportStates.Load(uint64(exportID)); ok {
		if st, ok := v.(*darwinExportState); ok && st.onProgress != nil {
			st.onProgress(float64(progress))
		}
	}
}

type darwinEngine struct {
	mu             sync.RWMutex
	windowProvider func() uintptr
}

func (e *darwinEngine) isNativeCompositor() bool {
	return true
}

func (e *darwinEngine) Capabilities() Capabilities {
	var cCaps C.EdzetRecorderCapabilities
	C.edzet_recorder_get_capabilities(&cCaps)
	caps := Capabilities{
		Supported:            cCaps.supported != 0,
		Platform:             "darwin",
		OSVersion:            C.GoString(&cCaps.osVersion[0]),
		Reason:               C.GoString(&cCaps.reason[0]),
		SupportsDesktopAudio: cCaps.supportsDesktopAudio != 0,
		SupportsMicrophone:   cCaps.supportsMicrophone != 0,
		IsAdHocSigned:        cCaps.isAdHocSigned != 0,
	}
	return enrichCapabilitiesWithFFmpeg(caps)
}

func (e *darwinEngine) CheckPermissions(_ context.Context) (PermissionStatus, error) {
	var cPerms C.EdzetRecorderPermissions
	C.edzet_recorder_check_permissions(&cPerms)
	return PermissionStatus{
		Granted:         cPerms.granted != 0,
		ScreenRecording: C.GoString(&cPerms.screenRecording[0]),
		Microphone:      C.GoString(&cPerms.microphone[0]),
		IsAdHocSigned:   cPerms.isAdHocSigned != 0,
		Hint:            C.GoString(&cPerms.hint[0]),
	}, nil
}

func (e *darwinEngine) OpenScreenRecordingSettings() error {
	if rc := C.edzet_recorder_open_screen_recording_settings(); rc != 0 {
		return errors.New("failed to open macOS Screen Recording settings")
	}
	return nil
}

func (e *darwinEngine) SetWindowProvider(fn func() uintptr) {
	e.mu.Lock()
	e.windowProvider = fn
	e.mu.Unlock()
}

func (e *darwinEngine) StartCapture(_ context.Context, cfg CaptureConfig, callbacks CaptureCallbacks) (CaptureSession, error) {
	winHandle := cfg.WindowHandle
	if winHandle == 0 {
		e.mu.RLock()
		wp := e.windowProvider
		e.mu.RUnlock()
		if wp != nil {
			winHandle = wp()
		}
	}

	sid := nextSessionID.Add(1)
	sessionCbs.Store(sid, callbacks)

	cOutMov := C.CString(cfg.OutputMovPath)
	defer C.free(unsafe.Pointer(cOutMov))
	cFramesIdx := C.CString(cfg.FramesIdxPath)
	defer C.free(unsafe.Pointer(cFramesIdx))
	cCodec := C.CString(cfg.Codec)
	defer C.free(unsafe.Pointer(cCodec))
	cScope := C.CString(cfg.DesktopAudioScope)
	defer C.free(unsafe.Pointer(cScope))

	var cCfg C.EdzetCaptureConfig
	cCfg.sessionID = C.uint64_t(sid)
	cCfg.outputMovPath = cOutMov
	cCfg.framesIdxPath = cFramesIdx
	cCfg.fps = C.int(cfg.FPS)
	cCfg.codec = cCodec
	if cfg.DesktopAudio {
		cCfg.desktopAudio = 1
	}
	cCfg.desktopAudioScope = cScope
	if cfg.Microphone {
		cCfg.microphone = 1
	}
	cCfg.windowHandle = C.uintptr_t(winHandle)
	cCfg.targetWindowID = C.uint32_t(cfg.TargetWindowID)
	cCfg.targetPID = C.int32_t(cfg.TargetPID)
	cCfg.targetScaleFactor = C.double(cfg.TargetScaleFactor)

	var cErr *C.char
	handle := C.edzet_recorder_start_capture(&cCfg, &cErr)
	if handle == nil {
		sessionCbs.Delete(sid)
		msg := "failed to start native capture"
		if cErr != nil {
			msg = C.GoString(cErr)
			C.edzet_recorder_free_string(cErr)
		}
		return nil, errors.New(msg)
	}

	return &darwinCaptureSession{
		sessionID: sid,
		handle:    handle,
	}, nil
}

type darwinCaptureSession struct {
	mu        sync.Mutex
	sessionID uint64
	handle    unsafe.Pointer
	closed    bool
}

func (s *darwinCaptureSession) Pause() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.handle == nil {
		return errors.New("capture session already closed")
	}
	var cErr *C.char
	if rc := C.edzet_recorder_pause_capture(s.handle, &cErr); rc != 0 {
		msg := "pause failed"
		if cErr != nil {
			msg = C.GoString(cErr)
			C.edzet_recorder_free_string(cErr)
		}
		return errors.New(msg)
	}
	return nil
}

func (s *darwinCaptureSession) Resume() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.handle == nil {
		return errors.New("capture session already closed")
	}
	var cErr *C.char
	if rc := C.edzet_recorder_resume_capture(s.handle, &cErr); rc != 0 {
		msg := "resume failed"
		if cErr != nil {
			msg = C.GoString(cErr)
			C.edzet_recorder_free_string(cErr)
		}
		return errors.New(msg)
	}
	return nil
}

func (s *darwinCaptureSession) Stop() (CaptureStopResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.handle == nil {
		return CaptureStopResult{}, errors.New("capture session already closed")
	}
	var cOut C.EdzetCaptureStopResult
	var cErr *C.char
	rc := C.edzet_recorder_stop_capture(s.handle, &cOut, &cErr)
	C.edzet_recorder_free_capture(s.handle)
	s.handle = nil
	s.closed = true
	sessionCbs.Delete(s.sessionID)

	if rc != 0 {
		msg := "stop failed"
		if cErr != nil {
			msg = C.GoString(cErr)
			C.edzet_recorder_free_string(cErr)
		}
		return CaptureStopResult{}, errors.New(msg)
	}

	res := CaptureStopResult{
		DurationMediaMs: int64(cOut.durationMediaMs),
		Width:           int(cOut.width),
		Height:          int(cOut.height),
		ScaleFactor:     float64(cOut.scaleFactor),
		T0HostNs:        int64(cOut.t0HostNs),
		FrameCount:      int64(cOut.frameCount),
		RawBytes:        int64(cOut.rawBytes),
	}
	if cOut.pauseSpansJSON != nil {
		_ = json.Unmarshal([]byte(C.GoString(cOut.pauseSpansJSON)), &res.PauseSpans)
		C.edzet_recorder_free_string(cOut.pauseSpansJSON)
	}
	if cOut.warning != nil {
		res.Warning = C.GoString(cOut.warning)
		C.edzet_recorder_free_string(cOut.warning)
	}
	return res, nil
}

func (s *darwinCaptureSession) Cancel() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.handle == nil {
		return nil
	}
	var cErr *C.char
	rc := C.edzet_recorder_cancel_capture(s.handle, &cErr)
	C.edzet_recorder_free_capture(s.handle)
	s.handle = nil
	s.closed = true
	sessionCbs.Delete(s.sessionID)
	if rc != 0 {
		msg := "cancel failed"
		if cErr != nil {
			msg = C.GoString(cErr)
			C.edzet_recorder_free_string(cErr)
		}
		return errors.New(msg)
	}
	return nil
}

type darwinExportSpec struct {
	RawMovPath      string      `json:"rawMovPath"`
	OutputPath      string      `json:"outputPath"`
	Quality         string      `json:"quality"`
	Codec           string      `json:"codec,omitempty"`
	TargetVideoKbps int         `json:"targetVideoKbps,omitempty"`
	IncludeAudio    *bool       `json:"includeAudio,omitempty"`
	AudioTracks     []string    `json:"audioTracks,omitempty"`
	Cuts            CutsSpec    `json:"cuts"`
	Plan            CompiledEDL `json:"plan"`
}

func (e *darwinEngine) ExportTake(ctx context.Context, req EngineExportRequest, onProgress func(float64)) (EngineExportResult, error) {
	var audioTracks []string
	includeAudio := req.IncludeAudio == nil || *req.IncludeAudio
	if includeAudio {
		if req.Meta.Capture.DesktopAudio {
			audioTracks = append(audioTracks, "desktop")
		}
		if req.Meta.Capture.Microphone {
			audioTracks = append(audioTracks, "mic")
		}
	}
	spec := darwinExportSpec{
		RawMovPath:      req.RawMovPath,
		OutputPath:      req.OutputPath,
		Quality:         req.Quality,
		Codec:           req.Codec,
		TargetVideoKbps: req.TargetVideoKbps,
		IncludeAudio:    req.IncludeAudio,
		AudioTracks:     audioTracks,
		Cuts:            req.Cuts,
		Plan:            req.Plan,
	}
	rawJSON, err := json.Marshal(spec)
	if err != nil {
		return EngineExportResult{}, fmt.Errorf("marshal export spec: %w", err)
	}

	eid := nextExportID.Add(1)
	exportStates.Store(eid, &darwinExportState{
		ctx:        ctx,
		onProgress: onProgress,
	})
	defer exportStates.Delete(eid)

	cSpec := C.CString(string(rawJSON))
	defer C.free(unsafe.Pointer(cSpec))

	var cOut C.EdzetExportResult
	var cErr *C.char
	rc := C.edzet_recorder_export_take(C.uint64_t(eid), cSpec, &cOut, &cErr)
	if rc != 0 {
		msg := "native Metal export failed"
		if cErr != nil {
			msg = C.GoString(cErr)
			C.edzet_recorder_free_string(cErr)
		}
		return EngineExportResult{}, errors.New(msg)
	}

	return EngineExportResult{
		OutputPath: req.OutputPath,
		DurationMs: int64(cOut.durationMs),
		Bytes:      int64(cOut.bytes),
		Width:      int(cOut.width),
		Height:     int(cOut.height),
		FrameCount: int64(cOut.frameCount),
	}, nil
}

// Headless test bridge helpers (used only by engine_darwin_test.go).

func testCreateSyntheticMov(path string, width, height, fps, frameCount int, withAudio bool) error {
	cPath := C.CString(path)
	defer C.free(unsafe.Pointer(cPath))
	audioFlag := C.int(0)
	if withAudio {
		audioFlag = 1
	}
	var cErr *C.char
	if rc := C.edzet_recorder_test_create_synthetic_mov(cPath, C.int(width), C.int(height), C.int(fps), C.int(frameCount), audioFlag, &cErr); rc != 0 {
		msg := "synthetic mov creation failed"
		if cErr != nil {
			msg = C.GoString(cErr)
			C.edzet_recorder_free_string(cErr)
		}
		return errors.New(msg)
	}
	return nil
}

type testMP4Inspection struct {
	Width       int
	Height      int
	DurationSec float64
	VideoFrames int
	HasAudio    bool
	CenterRGBA  [4]uint8
	CornerRGBA  [4]uint8
}

func testInspectMP4(path string, sampleTimeSec float64) (testMP4Inspection, error) {
	cPath := C.CString(path)
	defer C.free(unsafe.Pointer(cPath))
	var w, h, frames, hasAudio C.int
	var dur C.double
	var center, corner [4]C.uint8_t
	var cErr *C.char
	rc := C.edzet_recorder_test_inspect_mp4(
		cPath,
		C.double(sampleTimeSec),
		&w, &h, &dur, &frames, &hasAudio,
		&center[0], &corner[0],
		&cErr,
	)
	if rc != 0 {
		msg := "inspect mp4 failed"
		if cErr != nil {
			msg = C.GoString(cErr)
			C.edzet_recorder_free_string(cErr)
		}
		return testMP4Inspection{}, errors.New(msg)
	}
	return testMP4Inspection{
		Width:       int(w),
		Height:      int(h),
		DurationSec: float64(dur),
		VideoFrames: int(frames),
		HasAudio:    hasAudio != 0,
		CenterRGBA:  [4]uint8{uint8(center[0]), uint8(center[1]), uint8(center[2]), uint8(center[3])},
		CornerRGBA:  [4]uint8{uint8(corner[0]), uint8(corner[1]), uint8(corner[2]), uint8(corner[3])},
	}, nil
}

func testFirstShareableWindowID() uint32 {
	return uint32(C.edzet_recorder_test_first_shareable_window_id())
}
