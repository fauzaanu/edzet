//go:build darwin && cgo

package cef

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"edzet/internal/browser"
	"edzet/internal/model"
)

func TestDarwinAppProtocolHookAndModalGuardHeadless(t *testing.T) {
	// Must succeed idempotently without launching any macOS GUI window.
	if err := InstallAppProtocolHook(); err != nil {
		t.Fatalf("InstallAppProtocolHook (1st): %v", err)
	}
	if err := InstallAppProtocolHook(); err != nil {
		t.Fatalf("InstallAppProtocolHook (2nd): %v", err)
	}
	if !AppProtocolHookInstalled() {
		t.Fatalf("expected AppProtocolHookInstalled() == true")
	}

	SetHandlingSendEvent(true)
	if !IsHandlingSendEvent() {
		t.Fatalf("expected IsHandlingSendEvent() == true")
	}
	SetHandlingSendEvent(false)
	if IsHandlingSendEvent() {
		t.Fatalf("expected IsHandlingSendEvent() == false")
	}

	// Modal loop nesting guard.
	if ModalLoopDepth() != 0 {
		t.Fatalf("expected initial modal depth 0, got %d", ModalLoopDepth())
	}
	EnterModalLoop()
	EnterModalLoop()
	if ModalLoopDepth() != 2 {
		t.Fatalf("expected modal depth 2, got %d", ModalLoopDepth())
	}
	LeaveModalLoop()
	LeaveModalLoop()
	LeaveModalLoop() // Guard against underflow.
	if ModalLoopDepth() != 0 {
		t.Fatalf("expected modal depth clamped at 0, got %d", ModalLoopDepth())
	}
}

func TestDarwinNativeLoaderMissingAndInvalidBinary(t *testing.T) {
	loader := newNativeLoader()

	// Missing binary returns ErrEngineNotInstalled.
	if _, err := loader.LoadRuntime(filepath.Join(t.TempDir(), "missing.dylib"), ""); !errors.Is(err, browser.ErrEngineNotInstalled) {
		t.Fatalf("expected ErrEngineNotInstalled, got %v", err)
	}

	// Non-library file returns ErrUnavailable cleanly via dlopen failure.
	bad := filepath.Join(t.TempDir(), "not-a-dylib")
	if err := os.WriteFile(bad, []byte("not mach-o"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := loader.LoadRuntime(bad, ""); !errors.Is(err, model.ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable for non-library file, got %v", err)
	}
}

func TestDarwinFlipYAndUninitializedPumpGuard(t *testing.T) {
	// Non-flipped AppKit parent (origin bottom-left): y_ns = parentHeight - y_css - h.
	if got := computeDarwinFlippedY(800, false, 40, 600); got != 160 {
		t.Fatalf("non-flipped y = %v, want 160", got)
	}
	if got := computeDarwinFlippedY(800, false, 0, 800); got != 0 {
		t.Fatalf("full-height non-flipped y = %v, want 0", got)
	}
	// Flipped parent (origin top-left): y_ns = y_css.
	if got := computeDarwinFlippedY(800, true, 40, 600); got != 40 {
		t.Fatalf("flipped y = %v, want 40", got)
	}

	// Scheduling pump work when CEF is not initialized must be a safe no-op.
	loader := newNativeLoader()
	loader.ScheduleMessagePumpWork(0)
	loader.ScheduleMessagePumpWork(10)
}
