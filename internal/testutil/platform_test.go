package testutil

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestRequireDesktopSession(t *testing.T) {
	for _, tc := range []struct {
		goos, gha string
		want      bool
	}{
		{"darwin", "true", true},
		{"darwin", "", false},
		{"darwin", "false", false},
		{"linux", "true", false},
		{"windows", "true", false},
	} {
		if got := isHeadlessDarwinCI(tc.goos, tc.gha); got != tc.want {
			t.Errorf("isHeadlessDarwinCI(%q, %q) = %v, want %v", tc.goos, tc.gha, got, tc.want)
		}
	}

	t.Run("runs_without_github_actions", func(t *testing.T) {
		t.Setenv("GITHUB_ACTIONS", "")
		RequireDesktopSession(t)
	})

	if runtime.GOOS == "darwin" {
		var skipped bool
		t.Run("skips_on_darwin_github_actions", func(t *testing.T) {
			t.Setenv("GITHUB_ACTIONS", "true")
			defer func() { skipped = t.Skipped() }()
			RequireDesktopSession(t)
			t.Fatal("expected RequireDesktopSession to skip under GITHUB_ACTIONS=true on darwin")
		})
		if !skipped {
			t.Fatal("expected darwin GITHUB_ACTIONS subtest to skip")
		}
	}
}

func TestAssertPrivateFileMode(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "private")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "secret.json")
	if err := os.WriteFile(file, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	AssertPrivateFileMode(t, dir, 0o700)
	AssertPrivateFileMode(t, file, 0o600)
}
