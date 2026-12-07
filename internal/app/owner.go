package app

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"fusedocs/internal/model"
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
	lock, err := lockOwnerFile(filepath.Join(dir, "workspace-owner.lock"))
	if err != nil {
		if errors.Is(err, errOwnerLocked) {
			return nil, &model.Error{Code: model.ErrBusy, Message: "Fusedocs workspace is already open in another process"}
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
	f, err := openRegularNoFollow(filepath.Join(dir, ownerDescriptorName))
	if err != nil {
		return d, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return d, err
	}
	if !info.Mode().IsRegular() || !privateOwnedFile(info) || info.Size() > 4096 {
		return d, errors.New("invalid workspace owner descriptor")
	}
	if err := json.NewDecoder(f).Decode(&d); err != nil || d.PID <= 0 {
		return OwnerDescriptor{}, errors.New("invalid workspace owner descriptor")
	}
	if err := processAlive(d.PID); err != nil {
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
