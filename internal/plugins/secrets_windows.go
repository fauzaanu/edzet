//go:build windows

package plugins

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows Credential Manager, through advapi32 with no cgo. One credential
// holds at most 2560 bytes, so chunkedBackend splits a longer secret.

const (
	credTypeGeneric         = 1
	credPersistLocalMachine = 2
)

var (
	advapi32       = windows.NewLazySystemDLL("advapi32.dll")
	procCredRead   = advapi32.NewProc("CredReadW")
	procCredWrite  = advapi32.NewProc("CredWriteW")
	procCredDelete = advapi32.NewProc("CredDeleteW")
	procCredFree   = advapi32.NewProc("CredFree")
)

// credential mirrors the Win32 CREDENTIALW structure.
type credential struct {
	Flags              uint32
	Type               uint32
	TargetName         *uint16
	Comment            *uint16
	LastWritten        windows.Filetime
	CredentialBlobSize uint32
	CredentialBlob     *byte
	Persist            uint32
	AttributeCount     uint32
	Attributes         uintptr
	TargetAlias        *uint16
	UserName           *uint16
}

func init() {
	platformSecretBackend = func(string) SecretBackend { return chunkedBackend{inner: credentialBackend{}} }
}

type credentialBackend struct{}

func credRead(target string) ([]byte, error) {
	name, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return nil, err
	}
	var found *credential
	ok, _, callErr := procCredRead.Call(uintptr(unsafe.Pointer(name)), credTypeGeneric, 0, uintptr(unsafe.Pointer(&found)))
	if ok == 0 {
		if errors.Is(callErr, windows.ERROR_NOT_FOUND) {
			return nil, ErrSecretNotFound
		}
		return nil, errors.New("credential read failed")
	}
	defer procCredFree.Call(uintptr(unsafe.Pointer(found)))
	if found.CredentialBlobSize == 0 || found.CredentialBlob == nil {
		return []byte{}, nil
	}
	return append([]byte{}, unsafe.Slice(found.CredentialBlob, found.CredentialBlobSize)...), nil
}

func credWrite(target string, blob []byte) error {
	name, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	user, _ := windows.UTF16PtrFromString("Edzet")
	item := credential{Type: credTypeGeneric, TargetName: name, Persist: credPersistLocalMachine, UserName: user,
		CredentialBlobSize: uint32(len(blob))}
	if len(blob) > 0 {
		item.CredentialBlob = &blob[0]
	}
	if ok, _, _ := procCredWrite.Call(uintptr(unsafe.Pointer(&item)), 0); ok == 0 {
		return errors.New("credential write failed")
	}
	return nil
}

func credDelete(target string) error {
	name, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	ok, _, callErr := procCredDelete.Call(uintptr(unsafe.Pointer(name)), credTypeGeneric, 0)
	if ok == 0 && !errors.Is(callErr, windows.ERROR_NOT_FOUND) {
		return errors.New("credential delete failed")
	}
	return nil
}

func (credentialBackend) Get(service, account string) (string, error) {
	blob, err := credRead(service + "/" + account)
	if err != nil {
		return "", err
	}
	return string(blob), nil
}

func (credentialBackend) Set(service, account, value string) error {
	return credWrite(service+"/"+account, []byte(value))
}

func (credentialBackend) Delete(service, account string) error {
	return credDelete(service + "/" + account)
}
