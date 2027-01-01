//go:build windows

package updater

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWindowsRelaunchCommandDetachesCWDAndPassesEnv(t *testing.T) {
	t.Parallel()
	appDir := filepath.Join(t.TempDir(), "Edzet")
	launchPath := filepath.Join(appDir, "Edzet.exe")
	stagedDir := appDir + stagedSuffix

	simple := buildRelaunchCommand(1234, launchPath)
	if simple.Dir != os.TempDir() {
		t.Fatalf("buildRelaunchCommand Dir = %q, want %q", simple.Dir, os.TempDir())
	}
	if strings.EqualFold(filepath.Clean(simple.Dir), filepath.Clean(appDir)) {
		t.Fatalf("buildRelaunchCommand Dir must not be appDir (%q)", appDir)
	}

	swap := buildSwapRelaunchCommand(1234, appDir, launchPath, stagedDir, "0.7.4")
	if swap.Dir != os.TempDir() {
		t.Fatalf("buildSwapRelaunchCommand Dir = %q, want %q", swap.Dir, os.TempDir())
	}
	if strings.EqualFold(filepath.Clean(swap.Dir), filepath.Clean(appDir)) {
		t.Fatalf("buildSwapRelaunchCommand Dir must not be appDir (%q)", appDir)
	}

	envMap := make(map[string]string, len(swap.Env))
	for _, kv := range swap.Env {
		if k, v, ok := strings.Cut(kv, "="); ok {
			envMap[k] = v
		}
	}
	for k, want := range map[string]string{
		"EDZET_WAIT_PID":       "1234",
		"EDZET_APP_DIR":        appDir,
		"EDZET_STAGED_DIR":     stagedDir,
		"EDZET_BACKUP_DIR":     appDir + backupSuffix,
		"EDZET_RELAUNCH_PATH":  launchPath,
		"EDZET_TARGET_VERSION": "0.7.4",
	} {
		if got := envMap[k]; got != want {
			t.Errorf("env %s = %q, want %q", k, got, want)
		}
	}
}
