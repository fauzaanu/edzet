package cef

import (
	"edzet/internal/browser"
)

// RuntimeHandle represents a dynamically loaded CEF shared library handle.
type RuntimeHandle struct {
	Handle        uintptr
	FrameworkPath string
	HelperPath    string
	HasLoadSymbol bool
	HasPumpSymbol bool
	Initialized   bool
}

// Loader abstracts platform-specific dynamic loading of the CEF shared library,
// external message pump scheduling, and native child-view management.
type Loader interface {
	LoadRuntime(frameworkPath, helperPath string) (*RuntimeHandle, error)
	UnloadRuntime(handle *RuntimeHandle) error
	ScheduleMessagePumpWork(delayMs int64)
	CreateChildView(parentHandle uintptr, bounds browser.ViewportRect) (uintptr, error)
	SetChildViewBounds(childHandle uintptr, bounds browser.ViewportRect) error
	SetChildViewVisible(childHandle uintptr, visible bool) error
	DestroyChildView(childHandle uintptr) error
}
