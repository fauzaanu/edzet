package app

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"syscall"

	"fusedocs/internal/model"
	"golang.org/x/sys/unix"
)

const ownerDescriptorName = "workspace-owner.json"

type OwnerDescriptor struct {
	PID   int    `json:"pid"`
	URL   string `json:"url,omitempty"`
	Token string `json:"token,omitempty"`
}

type OwnerLease struct {
	dir  string
	lock *os.File
}

// The kernel releases the lock when the owner exits, including after a crash.
// The descriptor can be replaced safely without changing the lock inode.
func AcquireOwner(dir string) (*OwnerLease, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	fd, err := unix.Open(filepath.Join(dir, "workspace-owner.lock"), unix.O_CREAT|unix.O_RDWR|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, err
	}
	lock := os.NewFile(uintptr(fd), "workspace-owner.lock")
	if err := unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		lock.Close()
		if errors.Is(err, unix.EWOULDBLOCK) {
			return nil, &model.Error{Code: model.ErrBusy, Message: "FuseDocs workspace is already open in another process"}
		}
		return nil, err
	}
	lease := &OwnerLease{dir: dir, lock: lock}
	if err := lease.Publish("", ""); err != nil {
		lease.Close()
		return nil, err
	}
	return lease, nil
}

func (l *OwnerLease) Publish(endpoint, token string) error {
	f, err := os.CreateTemp(l.dir, ".owner-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(OwnerDescriptor{PID: os.Getpid(), URL: endpoint, Token: token})
	err = errors.Join(err, f.Close())
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(l.dir, ownerDescriptorName))
}

func ReadOwner(dir string) (OwnerDescriptor, error) {
	var d OwnerDescriptor
	fd, err := unix.Open(filepath.Join(dir, ownerDescriptorName), unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return d, err
	}
	f := os.NewFile(uintptr(fd), ownerDescriptorName)
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return d, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() > 4096 ||
		info.Sys().(*syscall.Stat_t).Uid != uint32(os.Getuid()) {
		return d, errors.New("invalid workspace owner descriptor")
	}
	if err := json.NewDecoder(f).Decode(&d); err != nil || d.PID <= 0 {
		return OwnerDescriptor{}, errors.New("invalid workspace owner descriptor")
	}
	if err := unix.Kill(d.PID, 0); err != nil {
		return OwnerDescriptor{}, err
	}
	return d, nil
}

func (l *OwnerLease) Close() error {
	if l.lock == nil {
		return nil
	}
	err := os.Remove(filepath.Join(l.dir, ownerDescriptorName))
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	err = errors.Join(err, l.lock.Close())
	l.lock = nil
	return err
}
