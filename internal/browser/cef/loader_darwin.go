//go:build darwin && cgo

package cef

/*
#cgo darwin CFLAGS: -fobjc-arc
#cgo darwin LDFLAGS: -framework Cocoa -framework Foundation
#include "loader_darwin.h"
#include <stdlib.h>
*/
import "C"

import (
	"fmt"
	"os"
	"unsafe"

	"edzet/internal/browser"
	"edzet/internal/model"
)

// InstallAppProtocolHook installs the lightweight CefAppProtocol swizzle on
// NSApplication during startup with zero link-time CEF library dependency.
func InstallAppProtocolHook() error {
	if C.edzet_cef_install_app_protocol_hook() != 0 {
		return browser.NewError(model.ErrUnavailable, "failed to install macOS CefAppProtocol hook on NSApplication")
	}
	return nil
}

// AppProtocolHookInstalled reports whether InstallAppProtocolHook has run.
func AppProtocolHookInstalled() bool {
	return C.edzet_cef_app_protocol_hook_installed() != 0
}

// IsHandlingSendEvent reports the current CefAppProtocol sendEvent state.
func IsHandlingSendEvent() bool {
	return C.edzet_cef_is_handling_send_event() != 0
}

// SetHandlingSendEvent sets the CefAppProtocol sendEvent state.
func SetHandlingSendEvent(handling bool) {
	v := C.int(0)
	if handling {
		v = 1
	}
	C.edzet_cef_set_handling_send_event(v)
}

// EnterModalLoop increments the modal-loop nesting guard so the CEF external
// message pump yields while a native macOS modal dialog or sheet is active.
func EnterModalLoop() {
	C.edzet_cef_enter_modal_loop()
}

// LeaveModalLoop decrements the modal-loop nesting guard and resumes external
// message pump scheduling once nesting returns to zero.
func LeaveModalLoop() {
	C.edzet_cef_leave_modal_loop()
}

// ModalLoopDepth returns the current modal-loop nesting depth.
func ModalLoopDepth() int {
	return int(C.edzet_cef_modal_loop_depth())
}

type darwinLoader struct{}

func newNativeLoader() Loader {
	return darwinLoader{}
}

func (darwinLoader) LoadRuntime(frameworkPath, helperPath string) (*RuntimeHandle, error) {
	if frameworkPath == "" {
		return nil, browser.NewError(browser.ErrEngineNotInstalled, "CEF framework path is empty")
	}
	if _, err := os.Stat(frameworkPath); err != nil {
		return nil, browser.NewError(browser.ErrEngineNotInstalled, fmt.Sprintf("CEF framework is not installed at %s", frameworkPath))
	}

	cPath := C.CString(frameworkPath)
	defer C.free(unsafe.Pointer(cPath))

	var hasLoad, hasPump C.int
	var errBuf [512]C.char
	handle := C.edzet_cef_load_runtime(cPath, &hasLoad, &hasPump, &errBuf[0], C.size_t(len(errBuf)))
	if handle == 0 {
		msg := C.GoString(&errBuf[0])
		if msg == "" {
			msg = "unknown dlopen failure"
		}
		return nil, browser.NewError(model.ErrUnavailable, "failed to load CEF runtime: "+msg)
	}
	return &RuntimeHandle{
		Handle:        uintptr(handle),
		FrameworkPath: frameworkPath,
		HelperPath:    helperPath,
		HasLoadSymbol: hasLoad != 0,
		HasPumpSymbol: hasPump != 0,
		Initialized:   C.edzet_cef_is_initialized() != 0,
	}, nil
}

func computeDarwinFlippedY(parentHeight float64, parentIsFlipped bool, y, height float64) float64 {
	flipped := C.int(0)
	if parentIsFlipped {
		flipped = 1
	}
	return float64(C.edzet_cef_flip_y(C.double(parentHeight), flipped, C.double(y), C.double(height)))
}

func (darwinLoader) UnloadRuntime(handle *RuntimeHandle) error {
	if handle == nil || handle.Handle == 0 {
		return nil
	}
	C.edzet_cef_unload_runtime(C.uintptr_t(handle.Handle))
	handle.Handle = 0
	return nil
}

func (darwinLoader) ScheduleMessagePumpWork(delayMs int64) {
	C.edzet_cef_schedule_message_pump_work(C.int64_t(delayMs))
}

func (darwinLoader) CreateChildView(parentHandle uintptr, bounds browser.ViewportRect) (uintptr, error) {
	if parentHandle == 0 {
		return 0, nil
	}
	child := C.edzet_cef_create_child_view(
		C.uintptr_t(parentHandle),
		C.double(bounds.X),
		C.double(bounds.Y),
		C.double(bounds.Width),
		C.double(bounds.Height),
	)
	return uintptr(child), nil
}

func (darwinLoader) SetChildViewBounds(childHandle uintptr, bounds browser.ViewportRect) error {
	if childHandle == 0 {
		return nil
	}
	C.edzet_cef_set_child_view_bounds(
		C.uintptr_t(childHandle),
		C.double(bounds.X),
		C.double(bounds.Y),
		C.double(bounds.Width),
		C.double(bounds.Height),
	)
	return nil
}

func (darwinLoader) SetChildViewVisible(childHandle uintptr, visible bool) error {
	if childHandle == 0 {
		return nil
	}
	v := C.int(0)
	if visible {
		v = 1
	}
	C.edzet_cef_set_child_view_visible(C.uintptr_t(childHandle), v)
	return nil
}

func (darwinLoader) DestroyChildView(childHandle uintptr) error {
	if childHandle == 0 {
		return nil
	}
	C.edzet_cef_destroy_child_view(C.uintptr_t(childHandle))
	return nil
}
