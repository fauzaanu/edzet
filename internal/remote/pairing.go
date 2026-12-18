package remote

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"edzet/internal/plugins"
	"edzet/internal/remote/transport"
)

const remoteService = "com.edzet.app.remote"

type pairing struct {
	Mode        string   `json:"Mode,omitempty"`
	Project     string   `json:"Project"`
	Path        string   `json:"Path"`
	Endpoint    string   `json:"Endpoint"`
	Key         [32]byte `json:"Key"`
	LocalPort   int      `json:"LocalPort,omitempty"`
	TunnelToken string   `json:"TunnelToken,omitempty"`
}

func (p pairing) effectiveMode() string {
	if p.Mode != "" {
		return p.Mode
	}
	if strings.HasPrefix(p.Endpoint, "wss://") {
		return ModeRelay
	}
	return ModeLocal
}

// The workspace holds only an opaque reference. Pairing credentials (including
// any Cloudflare Named Tunnel token) live solely inside the OS credential store
// under a namespace inaccessible to plugin secret APIs.
type PairingStore struct {
	mu      sync.Mutex
	file    string
	backend plugins.SecretBackend
}

func NewPairingStore(dir string) *PairingStore {
	return &PairingStore{
		file:    filepath.Join(dir, "edzet-phone"),
		backend: plugins.NewPlatformSecretBackend(filepath.Join(dir, "remote")),
	}
}

func (s *PairingStore) save(p pairing) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	oldRefBytes, readErr := os.ReadFile(s.file)
	oldRef := ""
	if readErr == nil {
		oldRef = strings.TrimSpace(string(oldRefBytes))
	}

	account := rand.Text()
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	if err = s.backend.Set(remoteService, account, string(data)); err != nil {
		return err
	}

	dir := filepath.Dir(s.file)
	tmp, err := os.CreateTemp(dir, ".edzet-phone-*")
	if err != nil {
		_ = s.backend.Delete(remoteService, account)
		return err
	}
	tmpPath := tmp.Name()
	cleanupTmp := func() {
		_ = os.Remove(tmpPath)
		_ = s.backend.Delete(remoteService, account)
	}
	if err = tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		cleanupTmp()
		return err
	}
	if _, err = tmp.WriteString(account); err != nil {
		_ = tmp.Close()
		cleanupTmp()
		return err
	}
	if err = tmp.Close(); err != nil {
		cleanupTmp()
		return err
	}
	if err = os.Rename(tmpPath, s.file); err != nil {
		cleanupTmp()
		return err
	}
	if oldRef != "" && oldRef != account {
		_ = s.backend.Delete(remoteService, oldRef)
	}
	return nil
}

func (s *PairingStore) load() (*pairing, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	ref, err := os.ReadFile(s.file)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	data, err := s.backend.Get(remoteService, strings.TrimSpace(string(ref)))
	if err != nil {
		return nil, err
	}
	var p pairing
	if json.Unmarshal([]byte(data), &p) != nil || p.Key == [32]byte{} || p.Project == "" || p.Path == "" || !validEndpoint(p.Endpoint) {
		return nil, errors.New("invalid Edzet pairing")
	}
	switch p.effectiveMode() {
	case ModeLocal:
		if !strings.HasPrefix(p.Endpoint, "ws://") {
			return nil, errors.New("invalid Edzet pairing")
		}
	case ModeRelay:
		if !strings.HasPrefix(p.Endpoint, "wss://") {
			return nil, errors.New("invalid Edzet pairing")
		}
	case ModeCloudflareNamed:
		if !strings.HasPrefix(p.Endpoint, "wss://") || p.TunnelToken == "" || p.LocalPort < 1024 || p.LocalPort > 65535 {
			return nil, errors.New("invalid Edzet pairing")
		}
	case ModeCloudflareQuick:
		// Quick tunnels are ephemeral and should never be persisted; allow
		// Restore to see and immediately revoke any unexpected entry.
	default:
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
	s.mu.Lock()
	defer s.mu.Unlock()

	ref, err := os.ReadFile(s.file)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	// Remove the restore path even when the OS keychain is unavailable.
	removeErr := os.Remove(s.file)
	return errors.Join(removeErr, s.backend.Delete(remoteService, strings.TrimSpace(string(ref))))
}
