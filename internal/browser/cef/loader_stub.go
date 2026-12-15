//go:build (!darwin && !windows && !linux) || ((darwin || linux) && !cgo)

package cef

import (
	"fmt"
	"runtime"
	"sync/atomic"

	"edzet/internal/browser"
	"edzet/internal/model"
)

var stubModalDepth atomic.Int32

// InstallAppProtocolHook is a no-op on unsupported or non-CGo builds.
func InstallAppProtocolHook() error { return nil }

// AppProtocolHookInstalled reports false on unsupported or non-CGo builds.
func AppProtocolHookInstalled() bool { return false }

// EnterModalLoop increments the modal-loop nesting guard.
func EnterModalLoop() { stubModalDepth.Add(1) }

// LeaveModalLoop decrements the modal-loop nesting guard.
func LeaveModalLoop() {
	if stubModalDepth.Add(-1) < 0 {
		stubModalDepth.Store(0)
	}
}

// ModalLoopDepth returns the current modal-loop nesting depth.
func ModalLoopDepth() int { return int(stubModalDepth.Load()) }

type stubLoader struct{}

func newNativeLoader() Loader { return stubLoader{} }

func (stubLoader) LoadRuntime(_, _ string) (*RuntimeHandle, error) {
	return nil, browser.NewError(model.ErrUnavailable, fmt.Sprintf("native CEF dynamic loader is unavailable on %s/%s without CGO", runtime.GOOS, runtime.GOARCH))
}

func (stubLoader) UnloadRuntime(*RuntimeHandle) error { return nil }

func (stubLoader) ScheduleMessagePumpWork(int64) {}

func (stubLoader) CreateChildView(uintptr, browser.ViewportRect) (uintptr, error) { return 0, nil }

func (stubLoader) SetChildViewBounds(uintptr, browser.ViewportRect) error { return nil }

func (stubLoader) SetChildViewVisible(uintptr, bool) error { return nil }

func (stubLoader) DestroyChildView(uintptr) error { return nil }
