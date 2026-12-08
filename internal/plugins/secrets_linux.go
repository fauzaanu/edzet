//go:build linux

package plugins

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"strings"
)

// On Linux, secrets go to the desktop keyring (GNOME Keyring, KWallet and
// other Secret Service providers) through libsecret's secret-tool, with no
// cgo. Without that tool or a running keyring, as on a headless machine, they
// go to the encrypted file store instead.

func init() {
	platformSecretBackend = func(dir string) SecretBackend {
		tool, err := exec.LookPath("secret-tool")
		if err != nil || os.Getenv("DBUS_SESSION_BUS_ADDRESS") == "" {
			return nil
		}
		return &secretToolBackend{tool: tool, fallback: newFileSecretBackend(dir)}
	}
}

// secretToolBackend falls back to the file store whenever the keyring does
// not answer, and reads from both, so a secret saved while the keyring was
// away is still found.
type secretToolBackend struct {
	tool     string
	fallback *fileSecretBackend
}

func (b *secretToolBackend) Get(service, account string) (string, error) {
	out, err := exec.Command(b.tool, "lookup", "service", service, "account", account).Output()
	if err == nil && len(out) > 0 {
		return strings.TrimSuffix(string(out), "\n"), nil
	}
	return b.fallback.Get(service, account)
}

func (b *secretToolBackend) Set(service, account, value string) error {
	command := exec.Command(b.tool, "store", "--label=Edzet plugin secret", "service", service, "account", account)
	// secret-tool reads the secret from standard input, so it is not in the process list.
	command.Stdin = bytes.NewBufferString(value)
	if command.Run() == nil {
		if stored, err := b.Get(service, account); err == nil && stored == value {
			_ = b.fallback.Delete(service, account)
			return nil
		}
	}
	return b.fallback.Set(service, account, value)
}

func (b *secretToolBackend) Delete(service, account string) error {
	// secret-tool exits non-zero when nothing matched, which is not a failure.
	_ = exec.Command(b.tool, "clear", "service", service, "account", account).Run()
	if err := b.fallback.Delete(service, account); err != nil {
		return err
	}
	if _, err := b.Get(service, account); err == nil {
		return errors.New("keyring delete failed")
	}
	return nil
}
