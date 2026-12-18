//go:build darwin

package plugins

import (
	"bytes"
	"encoding/base64"
	"errors"
	"os/exec"
	"strings"
)

// The macOS Keychain, through the system's own /usr/bin/security tool, so
// Edzet needs no cgo for it. Values are stored as base64: that keeps them one
// plain token for the tool, whatever characters the secret holds, and
// chunkedBackend keeps each one short enough for the tool's input line.

const (
	securityTool = "/usr/bin/security"
	// errSecItemNotFound, as the security tool's exit status.
	keychainNotFound = 44
	keychainPrefix   = "edzet-b64:"
)

func init() {
	platformSecretBackend = func(string) SecretBackend { return chunkedBackend{inner: keychainBackend{}} }
}

type keychainBackend struct{}

// keychainToken reports whether a value can be passed to the security tool
// as one unquoted word. Service and account names always can.
func keychainToken(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._:-+/=", r)) {
			return false
		}
	}
	return true
}

func (keychainBackend) Get(service, account string) (string, error) {
	if !keychainToken(service) || !keychainToken(account) {
		return "", errors.New("keychain name is not valid")
	}
	out, err := exec.Command(securityTool, "find-generic-password", "-s", service, "-a", account, "-w").Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == keychainNotFound {
			return "", ErrSecretNotFound
		}
		return "", errors.New("keychain read failed")
	}
	encoded, ok := strings.CutPrefix(strings.TrimSpace(string(out)), keychainPrefix)
	if !ok {
		return "", errors.New("keychain item is not an Edzet secret")
	}
	value, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", errors.New("keychain item is damaged")
	}
	return string(value), nil
}

func keychainLabel(service string) string {
	if service == "com.edzet.app.remote" {
		return "Edzet-remote-pairing"
	}
	return "Edzet-plugin-secret"
}

// Set hands the value to the tool on standard input, so it never appears in
// the process list, and then reads it back to be sure it was stored.
func (b keychainBackend) Set(service, account, value string) error {
	if !keychainToken(service) || !keychainToken(account) {
		return errors.New("keychain name is not valid")
	}
	encoded := keychainPrefix + base64.StdEncoding.EncodeToString([]byte(value))
	command := exec.Command(securityTool, "-i")
	command.Stdin = bytes.NewBufferString("add-generic-password -U -s " + service + " -a " + account +
		" -l " + keychainLabel(service) + " -w " + encoded + "\n")
	_ = command.Run()
	stored, err := b.Get(service, account)
	if err != nil || stored != value {
		return errors.New("keychain write failed")
	}
	return nil
}

func (keychainBackend) Delete(service, account string) error {
	if !keychainToken(service) || !keychainToken(account) {
		return errors.New("keychain name is not valid")
	}
	err := exec.Command(securityTool, "delete-generic-password", "-s", service, "-a", account).Run()
	var exit *exec.ExitError
	if err == nil || errors.As(err, &exit) && exit.ExitCode() == keychainNotFound {
		return nil
	}
	return errors.New("keychain delete failed")
}
