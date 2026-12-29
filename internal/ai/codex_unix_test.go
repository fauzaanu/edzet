//go:build !windows

package ai

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestCodexCancelIgnoresInterruptAndKillsProcessGroup(t *testing.T) {
	t.Setenv("PATH", fakeCodexDir(t, "stuck")+":/usr/bin:/bin")
	workDir := t.TempDir()
	events := make(chan Event, 64)
	runner := NewRunner(t.TempDir(), func(context.Context, bool, []AttachedFile, func(Event)) (Access, func()) {
		return Access{URL: "http://127.0.0.1:12345/mcp", Token: fakeACPToken}, func() {}
	}, func(event Event) { events <- event }, nil)
	defer runner.Close()

	id, err := runner.Start(Request{Harness: "codex", Dir: workDir, Prompt: "stuck"})
	if err != nil {
		t.Fatal(err)
	}
	pidFile := filepath.Join(workDir, "child.pid")
	deadline := time.After(5 * time.Second)
	var childPID int
	for childPID == 0 {
		if data, err := os.ReadFile(pidFile); err == nil {
			if n, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil && n > 0 {
				childPID = n
				break
			}
		}
		select {
		case <-deadline:
			t.Fatal("stuck fixture never spawned child process")
		case <-time.After(20 * time.Millisecond):
		}
	}

	cancelStart := time.Now()
	if err := runner.Cancel(id); err != nil {
		t.Fatal(err)
	}
	cancelDeadline := time.After(3 * time.Second)
	for {
		select {
		case event := <-events:
			if event.RunID == id && event.Kind == "status" && event.Status == "cancelled" {
				if elapsed := time.Since(cancelStart); elapsed > 2500*time.Millisecond {
					t.Fatalf("Codex cancel took %v, expected < 2.5s", elapsed)
				}
				// Verify the grandchild in the process group was also killed.
				waitDead := time.Now().Add(time.Second)
				for time.Now().Before(waitDead) {
					if err := syscall.Kill(childPID, 0); err == syscall.ESRCH {
						return
					}
					time.Sleep(25 * time.Millisecond)
				}
				_ = syscall.Kill(childPID, syscall.SIGKILL)
				t.Fatalf("grandchild process %d survived Codex cancel", childPID)
			}
		case <-cancelDeadline:
			_ = syscall.Kill(childPID, syscall.SIGKILL)
			t.Fatal("stuck Codex run did not settle as cancelled within 3s")
		}
	}
}
