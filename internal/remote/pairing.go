package remote

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"strings"

	"edzet/internal/plugins"
	"edzet/internal/remote/transport"
)

const remoteService = "com.edzet.app.remote"

type pairing struct {
	Project  string
	Path     string
	Endpoint string
	Key      [32]byte
}

// The workspace holds only an opaque reference. Pairing credentials use a
// separate OS credential namespace inaccessible to plugin secret APIs.
type PairingStore struct {
	file    string
	backend plugins.SecretBackend
}

func NewPairingStore(dir string) *PairingStore {
	return &PairingStore{filepath.Join(dir, "edzet-phone"), plugins.NewPlatformSecretBackend(filepath.Join(dir, "remote"))}
}

func (s *PairingStore) save(p pairing) error {
	account := rand.Text()
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	if err = s.backend.Set(remoteService, account, string(data)); err != nil {
		return err
	}
	marker, err := os.OpenFile(s.file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err == nil {
		_, err = marker.WriteString(account)
		if closeErr := marker.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			_ = os.Remove(s.file)
		}
	}
	if err != nil {
		_ = s.backend.Delete(remoteService, account)
	}
	return err
}

func (s *PairingStore) load() (*pairing, error) {
	ref, err := os.ReadFile(s.file)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	data, err := s.backend.Get(remoteService, string(ref))
	if err != nil {
		return nil, err
	}
	var p pairing
	if json.Unmarshal([]byte(data), &p) != nil || p.Key == [32]byte{} || p.Project == "" || p.Path == "" || !validEndpoint(p.Endpoint) {
		return nil, errors.New("invalid Edzet pairing")
	}
	return &p, nil
}

func validEndpoint(origin string) bool {
	if strings.HasPrefix(origin, "wss://") {
		return transport.ValidRelayURL(origin)
	}
	if !strings.HasPrefix(origin, "ws://") {
		return false
	}
	addr, err := netip.ParseAddrPort(strings.TrimPrefix(origin, "ws://"))
	return err == nil && addr.Addr().Is4() && (addr.Addr().IsPrivate() || addr.Addr().IsLoopback()) && addr.Port() != 0
}

func (s *PairingStore) revoke() error {
	ref, err := os.ReadFile(s.file)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	// Remove the restore path even when the OS keychain is unavailable.
	removeErr := os.Remove(s.file)
	return errors.Join(removeErr, s.backend.Delete(remoteService, string(ref)))
}
