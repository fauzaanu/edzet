//go:build !windows

package updater

import (
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"syscall"
)

// relaunchPipe stays open until this process exits, which is what tells the
// helper to start the updated app.
var relaunchPipe *os.File

// relaunchScript blocks until its input closes, waits briefly for the parent
// Electron process to release its single-instance lock, and launches the app.
func relaunchScript(bundle bool) string {
	waitParent := `cat >/dev/null; if [ -n "${2:-}" ] && [ "$2" -gt 1 ] 2>/dev/null; then i=0; while [ "$i" -lt 50 ] && kill -0 "$2" 2>/dev/null; do sleep 0.1; i=$((i + 1)); done; fi; `
	if bundle && runtime.GOOS == "darwin" {
		return waitParent + `exec /usr/bin/open -n "$1"`
	}
	return waitParent + `exec "$1"`
}

// relaunch starts a detached helper that opens path once this process exits.
func relaunch(path string, bundle bool) error {
	read, write, err := os.Pipe()
	if err != nil {
		return err
	}
	defer read.Close()
	command := exec.Command("/bin/sh", "-c", relaunchScript(bundle), "edzet-relaunch", path, strconv.Itoa(os.Getppid()))
	command.Stdin = read
	command.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := command.Start(); err != nil {
		write.Close()
		return err
	}
	relaunchPipe = write
	return command.Process.Release()
}

func relaunchApp(_, launchPath, _, _ string, bundle bool) error {
	return relaunch(launchPath, bundle)
}
