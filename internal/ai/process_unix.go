//go:build !windows

package ai

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/unix"
)

// noFollowFlags rejects a final symlink, and O_NONBLOCK keeps a replaced FIFO
// from stalling a native file open.
const noFollowFlags = unix.O_NOFOLLOW | unix.O_NONBLOCK

// setProcessGroup starts the CLI in its own group so cancellation reaches its children.
func setProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// signalProcessGroup terminates, or with kill set force-kills, the process group.
func signalProcessGroup(pid int, kill bool) error {
	signal := syscall.SIGTERM
	if kill {
		signal = syscall.SIGKILL
	}
	err := syscall.Kill(-pid, signal)
	if err == syscall.ESRCH {
		return os.ErrProcessDone
	}
	return err
}

func openNoFollow(path string) (*os.File, error) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_CLOEXEC|noFollowFlags, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), filepath.Base(path)), nil
}

// privateOwnedFile reports whether only the current user can read the file and
// it has no other hard links.
func privateOwnedFile(info fs.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && info.Mode().Perm() == 0600 && stat.Uid == uint32(os.Getuid()) && stat.Nlink == 1
}
