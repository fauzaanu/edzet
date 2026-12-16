//go:build darwin && cgo

package cef

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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

func TestDarwinPackagedRuntimeArchiveSymbolsAndCodeSignHeadless(t *testing.T) {
	// Locate the locally packaged macOS arm64 CEF 156 archive if present.
	archivePath := filepath.Join("..", "..", "..", "release", "browser-runtime", "Edzet-browser-runtime-macos-arm64.tar.gz")
	info, err := os.Stat(archivePath)
	if err != nil {
		t.Skipf("local packaged CEF runtime archive not present at %s (expected in CI without CEF): %v", archivePath, err)
	}

	manifest, err := browser.ManifestForPlatform("darwin", "arm64")
	if err != nil {
		t.Fatalf("ManifestForPlatform darwin/arm64: %v", err)
	}

	// 1. Verify archive size and SHA-256 match pinned manifest verbatim.
	if info.Size() != manifest.Size {
		t.Fatalf("archive size = %d, pinned manifest Size = %d", info.Size(), manifest.Size)
	}
	raw, err := os.ReadFile(archivePath)
	if err != nil {
		t.Fatalf("read archive: %v", err)
	}
	sum := sha256.Sum256(raw)
	gotHex := hex.EncodeToString(sum[:])
	if !strings.EqualFold(gotHex, manifest.SHA256) {
		t.Fatalf("archive SHA-256 = %s, pinned manifest SHA256 = %s", gotHex, manifest.SHA256)
	}

	// 2. Install via real browser.Installer over loopback HTTP and verify layout count.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/"+manifest.ArchiveName {
			http.NotFound(w, r)
			return
		}
		http.ServeFile(w, r, archivePath)
	}))
	defer srv.Close()

	appData := t.TempDir()
	inst, err := browser.NewInstaller(browser.InstallerOptions{
		AppDataDir: appData,
		GOOS:       "darwin",
		GOARCH:     "arm64",
		BaseURL:    srv.URL,
	})
	if err != nil {
		t.Fatalf("NewInstaller: %v", err)
	}
	st, err := inst.Install(context.Background())
	if err != nil {
		t.Fatalf("Installer.Install against real CEF 156 archive failed: %v", err)
	}
	if !st.Installed || st.State != browser.EngineStateReady {
		t.Fatalf("unexpected installed status: %+v", st)
	}
	checked, err := manifest.VerifyLayoutCount(inst.InstallDir())
	if err != nil || checked != 6 {
		t.Fatalf("VerifyLayoutCount = (%d, %v), want (6, nil)", checked, err)
	}

	// 3. Verify all 5 macOS helper bundles are arm64 Mach-O and pass codesign --verify --strict.
	helpers := []struct {
		bundle string
		exe    string
	}{
		{"Edzet Helper.app", "Edzet Helper"},
		{"Edzet Helper (GPU).app", "Edzet Helper (GPU)"},
		{"Edzet Helper (Renderer).app", "Edzet Helper (Renderer)"},
		{"Edzet Helper (Plugin).app", "Edzet Helper (Plugin)"},
		{"Edzet Helper (Alerts).app", "Edzet Helper (Alerts)"},
	}
	for _, h := range helpers {
		bundlePath := filepath.Join(inst.InstallDir(), h.bundle)
		exePath := filepath.Join(bundlePath, "Contents", "MacOS", h.exe)

		fileOut, err := exec.Command("file", exePath).CombinedOutput()
		if err != nil {
			t.Fatalf("file %s: %v (%s)", exePath, err, string(fileOut))
		}
		if !strings.Contains(string(fileOut), "Mach-O 64-bit executable arm64") {
			t.Fatalf("unexpected Mach-O type for %s: %s", exePath, string(fileOut))
		}

		csOut, err := exec.Command("codesign", "--verify", "--strict", bundlePath).CombinedOutput()
		if err != nil {
			t.Fatalf("codesign --verify --strict %s failed: %v (%s)", bundlePath, err, string(csOut))
		}

		plistPath := filepath.Join(bundlePath, "Contents", "Info.plist")
		bidOut, err := exec.Command("plutil", "-extract", "CFBundleIdentifier", "raw", plistPath).CombinedOutput()
		if err != nil {
			t.Fatalf("plutil CFBundleIdentifier %s failed: %v (%s)", plistPath, err, string(bidOut))
		}
		if gotBID := strings.TrimSpace(string(bidOut)); gotBID != "com.edzet.app" {
			t.Fatalf("%s CFBundleIdentifier = %q, want %q (must match Edzet.app for MachPortRendezvous)", h.bundle, gotBID, "com.edzet.app")
		}
	}
	fwBundle := filepath.Join(inst.InstallDir(), "Chromium Embedded Framework.framework")
	if csOut, err := exec.Command("codesign", "--verify", "--strict", fwBundle).CombinedOutput(); err != nil {
		t.Fatalf("codesign --verify --strict framework failed: %v (%s)", err, string(csOut))
	}

	// 4. Dynamically load the real CEF 156 framework via dlopen and verify all core C-API symbols resolve.
	loader := newNativeLoader()
	handle, err := loader.LoadRuntime(manifest.ExpectedBinaryPath(inst.InstallDir()), manifest.ExpectedHelperPath(inst.InstallDir()))
	if err != nil {
		t.Fatalf("LoadRuntime against real CEF 156 framework failed: %v", err)
	}
	defer func() {
		_ = loader.UnloadRuntime(handle)
	}()
	if !handle.HasLoadSymbol || !handle.HasPumpSymbol {
		t.Fatalf("expected HasLoadSymbol and HasPumpSymbol == true, got %+v", handle)
	}
	if err := ProbeCoreSymbols(handle); err != nil {
		t.Fatalf("ProbeCoreSymbols failed on real CEF 156 framework: %v", err)
	}
}

func TestDetachedPageHostRouting(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "page-host")
	build := exec.Command("clang", "-fobjc-arc", "-framework", "Cocoa", "-framework", "QuartzCore",
		"-I.", "page_host_darwin.m", "testdata/page_host.m", "-o", binary)
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build headless host test: %v\n%s", err, out)
	}
	if out, err := exec.Command(binary).CombinedOutput(); err != nil {
		t.Fatalf("page host routing: %v\n%s", err, out)
	}
}
