//go:build !windows

package app

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/unix"
)

var errOwnerLocked = errors.New("workspace owner lock is held")

// lockOwnerFile takes the flock that the kernel releases when the owner exits.
func lockOwnerFile(path string) (*os.File, error) {
	fd, err := unix.Open(path, unix.O_CREAT|unix.O_RDWR|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, err
	}
	lock := os.NewFile(uintptr(fd), filepath.Base(path))
	if err := unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		lock.Close()
		if errors.Is(err, unix.EWOULDBLOCK) {
			return nil, errOwnerLocked
		}
		return nil, err
	}
	return lock, nil
}

// Keep project imports confined to os.Root even if the selected entry changes.
const projectReadFlags = os.O_RDONLY | unix.O_NOFOLLOW | unix.O_NONBLOCK

// openRegularNoFollow opens path once. O_NOFOLLOW rejects a substituted
// symlink and O_NONBLOCK keeps a substituted FIFO from hanging the open.
func openRegularNoFollow(path string) (*os.File, error) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), path), nil
}

func privateOwnedFile(info fs.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && info.Mode().Perm() == 0600 && stat.Uid == uint32(os.Getuid())
}

func processAlive(pid int) error { return unix.Kill(pid, 0) }
