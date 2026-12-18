package testutil

import (
	"io/fs"
	"os"
	"runtime"
	"testing"
)

// RequireDesktopSession skips tests that drive native macOS AppKit, WebKit, or
// PDFKit operations requiring a logged-in GUI session, which is absent on
// headless GitHub Actions macOS runners.
func RequireDesktopSession(t testing.TB) {
	t.Helper()
	if isHeadlessDarwinCI(runtime.GOOS, os.Getenv("GITHUB_ACTIONS")) {
		t.Skip("requires a logged-in macOS desktop session (headless GitHub Actions runner)")
	}
}

func isHeadlessDarwinCI(goos, githubActions string) bool {
	return goos == "darwin" && githubActions == "true"
}

// AssertPrivateFileMode verifies that path exists on all platforms and asserts
// its exact POSIX permission bits on non-Windows hosts. Windows synthesizes
// 0666/0777 modes from read-only attributes rather than enforcing POSIX owner
// permissions.
func AssertPrivateFileMode(t testing.TB, path string, want fs.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	if runtime.GOOS == "windows" {
		return
	}
	if got := info.Mode().Perm(); got != want {
		t.Fatalf("%s mode = %04o, want %04o", path, got, want)
	}
}
