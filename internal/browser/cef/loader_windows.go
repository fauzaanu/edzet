//go:build windows

package cef

import (
	"fmt"
	"math"
	"os"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"edzet/internal/browser"
	"edzet/internal/model"
)

var (
	user32DLL         = syscall.NewLazyDLL("user32.dll")
	procCreateWindow  = user32DLL.NewProc("CreateWindowExW")
	procSetWindowPos  = user32DLL.NewProc("SetWindowPos")
	procShowWindow    = user32DLL.NewProc("ShowWindow")
	procDestroyWindow = user32DLL.NewProc("DestroyWindow")
)

const (
	wsChild          = 0x40000000
	wsVisible        = 0x10000000
	wsClipChildren   = 0x02000000
	wsClipSiblings   = 0x04000000
	swpNoZOrder      = 0x0004
	swpNoActivate    = 0x0010
	swHide           = 0
	swShowNoActivate = 4
)

var modalLoopDepth atomic.Int32

// InstallAppProtocolHook is a macOS-only hook; on Windows it is a no-op.
func InstallAppProtocolHook() error { return nil }

// AppProtocolHookInstalled reports false on Windows.
func AppProtocolHookInstalled() bool { return false }

// EnterModalLoop increments the modal-loop nesting guard.
func EnterModalLoop() { modalLoopDepth.Add(1) }

// LeaveModalLoop decrements the modal-loop nesting guard.
func LeaveModalLoop() {
	if modalLoopDepth.Add(-1) < 0 {
		modalLoopDepth.Store(0)
	}
}

// ModalLoopDepth returns the current modal-loop nesting depth.
func ModalLoopDepth() int { return int(modalLoopDepth.Load()) }

type windowsLoader struct {
	mu          sync.Mutex
	pumpMu      sync.Mutex
	loaded      map[uintptr]*syscall.DLL
	pumpProc    *syscall.Proc
	initialized bool
}

func newNativeLoader() Loader {
	return &windowsLoader{
		loaded: make(map[uintptr]*syscall.DLL),
	}
}

func (l *windowsLoader) LoadRuntime(frameworkPath, helperPath string) (*RuntimeHandle, error) {
	if frameworkPath == "" {
		return nil, browser.NewError(browser.ErrEngineNotInstalled, "CEF library path is empty")
	}
	if _, err := os.Stat(frameworkPath); err != nil {
		return nil, browser.NewError(browser.ErrEngineNotInstalled, fmt.Sprintf("libcef.dll is not installed at %s", frameworkPath))
	}

	dll, err := syscall.LoadDLL(frameworkPath)
	if err != nil {
		return nil, browser.NewError(model.ErrUnavailable, fmt.Sprintf("failed to load libcef.dll: %v", err))
	}

	initProc, initErr := dll.FindProc("cef_initialize")
	verProc, verErr := dll.FindProc("cef_version_info")
	pumpProc, pumpErr := dll.FindProc("cef_do_message_loop_work")
	if initErr != nil && verErr != nil {
		_ = dll.Release()
		return nil, browser.NewError(model.ErrUnavailable, "libcef.dll does not export CEF runtime symbols")
	}
	_ = initProc
	_ = verProc

	h := uintptr(dll.Handle)
	l.mu.Lock()
	l.loaded[h] = dll
	l.initialized = false
	if pumpErr == nil {
		l.pumpProc = pumpProc
	}
	l.mu.Unlock()

	return &RuntimeHandle{
		Handle:        h,
		FrameworkPath: frameworkPath,
		HelperPath:    helperPath,
		HasLoadSymbol: initErr == nil,
		HasPumpSymbol: pumpErr == nil,
		Initialized:   false,
	}, nil
}

func (l *windowsLoader) UnloadRuntime(handle *RuntimeHandle) error {
	if handle == nil || handle.Handle == 0 {
		return nil
	}
	l.mu.Lock()
	dll := l.loaded[handle.Handle]
	delete(l.loaded, handle.Handle)
	if len(l.loaded) == 0 {
		l.initialized = false
		l.pumpProc = nil
	}
	l.mu.Unlock()

	// Synchronize with any in-flight pump tick before FreeLibrary.
	l.pumpMu.Lock()
	l.pumpMu.Unlock()

	handle.Handle = 0
	if dll != nil {
		return dll.Release()
	}
	return nil
}

func (l *windowsLoader) ScheduleMessagePumpWork(_ int64) {
	if modalLoopDepth.Load() > 0 {
		return
	}
	l.pumpMu.Lock()
	defer l.pumpMu.Unlock()

	l.mu.Lock()
	var pump *syscall.Proc
	if l.initialized {
		pump = l.pumpProc
	}
	l.mu.Unlock()
	if pump != nil {
		_, _, _ = pump.Call()
	}
}

func (l *windowsLoader) CreateChildView(parentHandle uintptr, bounds browser.ViewportRect) (uintptr, error) {
	if parentHandle == 0 {
		return 0, nil
	}
	className, _ := syscall.UTF16PtrFromString("STATIC")
	w := int(math.Max(0, math.Round(bounds.Width)))
	h := int(math.Max(0, math.Round(bounds.Height)))
	x := int(math.Round(bounds.X))
	y := int(math.Round(bounds.Y))

	hwnd, _, err := procCreateWindow.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		0,
		wsChild|wsVisible|wsClipChildren|wsClipSiblings,
		uintptr(x),
		uintptr(y),
		uintptr(w),
		uintptr(h),
		parentHandle,
		0,
		0,
		0,
	)
	if hwnd == 0 {
		return 0, fmt.Errorf("CreateWindowExW failed: %w", err)
	}
	return hwnd, nil
}

func (l *windowsLoader) SetChildViewBounds(childHandle uintptr, bounds browser.ViewportRect) error {
	if childHandle == 0 {
		return nil
	}
	w := int(math.Max(0, math.Round(bounds.Width)))
	h := int(math.Max(0, math.Round(bounds.Height)))
	x := int(math.Round(bounds.X))
	y := int(math.Round(bounds.Y))
	_, _, _ = procSetWindowPos.Call(childHandle, 0, uintptr(x), uintptr(y), uintptr(w), uintptr(h), swpNoZOrder|swpNoActivate)
	return nil
}

func (l *windowsLoader) SetChildViewVisible(childHandle uintptr, visible bool) error {
	if childHandle == 0 {
		return nil
	}
	cmd := uintptr(swHide)
	if visible {
		cmd = swShowNoActivate
	}
	_, _, _ = procShowWindow.Call(childHandle, cmd)
	return nil
}

func (l *windowsLoader) DestroyChildView(childHandle uintptr) error {
	if childHandle == 0 {
		return nil
	}
	_, _, _ = procDestroyWindow.Call(childHandle)
	return nil
}
