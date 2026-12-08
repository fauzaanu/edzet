//go:build !windows

package updater

import (
	"os"
	"os/exec"
	"syscall"
)

// relaunchPipe stays open until this process exits, which is what tells the
// helper to start the updated app.
var relaunchPipe *os.File

// relaunchScript blocks until its input closes, so it needs no polling.
func relaunchScript(bundle bool) string {
	if bundle {
		return `cat >/dev/null; exec /usr/bin/open -n "$1"`
	}
	return `cat >/dev/null; exec "$1"`
}

// relaunch starts a detached helper that opens path once this process exits.
func relaunch(path string, bundle bool) error {
	read, write, err := os.Pipe()
	if err != nil {
		return err
	}
	defer read.Close()
	command := exec.Command("/bin/sh", "-c", relaunchScript(bundle), "edzet-relaunch", path)
	command.Stdin = read
	command.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := command.Start(); err != nil {
		write.Close()
		return err
	}
	relaunchPipe = write
	return command.Process.Release()
}
