//go:build windows

package ai

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"strconv"
	"syscall"
)

// Windows has no O_NOFOLLOW; openNoFollow checks for links before opening.
const noFollowFlags = 0

// createNoWindow keeps console CLIs from flashing a window under the GUI app.
const createNoWindow = 0x08000000

func setProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP | createNoWindow,
		HideWindow:    true,
	}
}

// signalProcessGroup ends the CLI and its child processes. Windows has no
// graceful group signal for windowless consoles, so both modes end the tree.
func signalProcessGroup(pid int, _ bool) error {
	kill := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(pid))
	kill.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow, HideWindow: true}
	if err := kill.Run(); err != nil {
		process, findErr := os.FindProcess(pid)
		if findErr != nil {
			return os.ErrProcessDone
		}
		if killErr := process.Kill(); killErr != nil {
			if errors.Is(killErr, os.ErrProcessDone) {
				return os.ErrProcessDone
			}
			return killErr
		}
	}
	return nil
}

func openNoFollow(path string) (*os.File, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, errors.New("expected a regular file")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	after, err := file.Stat()
	if err != nil || !os.SameFile(before, after) {
		_ = file.Close()
		return nil, errors.New("file changed while opening")
	}
	return file, nil
}

// privateOwnedFile relies on the per-user profile ACL that protects the
// Fusedocs data directory; Windows file modes do not carry owner bits.
func privateOwnedFile(info fs.FileInfo) bool { return info.Mode().IsRegular() }
