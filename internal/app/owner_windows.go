//go:build windows

package app

import (
	"errors"
	"io/fs"
	"os"

	"golang.org/x/sys/windows"
)

var errOwnerLocked = errors.New("workspace owner lock is held")

// lockOwnerFile takes an exclusive byte-range lock that Windows releases when
// the owning process exits, including after a crash.
func lockOwnerFile(path string) (*os.File, error) {
	if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
		return nil, errors.New("workspace owner lock is not a regular file")
	}
	lock, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	overlapped := new(windows.Overlapped)
	flags := uint32(windows.LOCKFILE_EXCLUSIVE_LOCK | windows.LOCKFILE_FAIL_IMMEDIATELY)
	if err := windows.LockFileEx(windows.Handle(lock.Fd()), flags, 0, 1, 0, overlapped); err != nil {
		lock.Close()
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			return nil, errOwnerLocked
		}
		return nil, err
	}
	return lock, nil
}

// Keep project imports confined to os.Root even if the selected entry changes.
const projectReadFlags = os.O_RDONLY

// openRegularNoFollow rejects links and non-regular files, then confirms the
// opened handle is the file that was checked.
func openRegularNoFollow(path string) (*os.File, error) {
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

// privateOwnedFile relies on the per-user ACL of the Edzet data directory;
// Windows file modes do not carry owner bits.
func privateOwnedFile(info fs.FileInfo) bool { return info.Mode().IsRegular() }

// processAlive reports an error unless pid names a running process.
func processAlive(pid int) error {
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return err
	}
	defer windows.CloseHandle(handle)
	var code uint32
	if err := windows.GetExitCodeProcess(handle, &code); err != nil {
		return err
	}
	if code != 259 { // STILL_ACTIVE
		return os.ErrProcessDone
	}
	return nil
}
