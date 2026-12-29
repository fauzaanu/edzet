//go:build !darwin || !cgo

package recorder

import (
	"context"
	"errors"
	"runtime"
)

var errUnsupportedPlatform = errors.New("screen recorder is currently supported on macOS 15+")

func init() {
	RegisterPlatformEngine(func() Engine {
		return &stubEngine{}
	})
}

type stubEngine struct{}

func (e *stubEngine) Capabilities() Capabilities {
	return Capabilities{
		Supported: false,
		Platform:  runtime.GOOS,
		Reason:    "Screen Recorder is currently supported on macOS 15+",
	}
}

func (e *stubEngine) CheckPermissions(_ context.Context) (PermissionStatus, error) {
	return PermissionStatus{
		Granted:         false,
		ScreenRecording: "unknown",
		Microphone:      "unknown",
		Hint:            "Screen Recorder is currently supported on macOS 15+",
	}, nil
}

func (e *stubEngine) OpenScreenRecordingSettings() error {
	return errUnsupportedPlatform
}

func (e *stubEngine) SetWindowProvider(_ func() uintptr) {}

func (e *stubEngine) StartCapture(_ context.Context, _ CaptureConfig, _ CaptureCallbacks) (CaptureSession, error) {
	return nil, errUnsupportedPlatform
}

func (e *stubEngine) ExportTake(_ context.Context, _ EngineExportRequest, _ func(float64)) (EngineExportResult, error) {
	return EngineExportResult{}, errUnsupportedPlatform
}
