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
	Project     string   `json:"Project,omitempty"`
	Path        string   `json:"Path,omitempty"`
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
	mu        sync.Mutex
	file      string
	prefsFile string
	backend   plugins.SecretBackend
}

// remotePrefs persists ONLY non-secret Named Tunnel defaults (hostname and
// local port). It MUST NEVER contain TunnelToken or pairing Key.
type remotePrefs struct {
	TunnelHost string `json:"tunnelHost,omitempty"`
	LocalPort  int    `json:"localPort,omitempty"`
}

func NewPairingStore(dir string) *PairingStore {
	return &PairingStore{
		file:      filepath.Join(dir, "edzet-phone"),
		prefsFile: filepath.Join(dir, "edzet-phone-prefs.json"),
		backend:   plugins.NewPlatformSecretBackend(filepath.Join(dir, "remote")),
	}
}

func (s *PairingStore) savePrefs(host string, port int) error {
	if s == nil || s.prefsFile == "" {
		return nil
	}
	host = strings.TrimSpace(host)
	if strings.HasPrefix(host, "wss://") {
		host = strings.TrimPrefix(host, "wss://")
	}
	if port < 1024 || port > 65535 {
		port = 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := json.Marshal(remotePrefs{TunnelHost: host, LocalPort: port})
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.prefsFile)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".edzet-phone-prefs-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, s.prefsFile); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

func (s *PairingStore) loadPrefs() (string, int) {
	if s == nil || s.prefsFile == "" {
		return "", 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, err := os.ReadFile(s.prefsFile)
	if err != nil {
		return "", 0
	}
	var p remotePrefs
	if json.Unmarshal(raw, &p) != nil {
		return "", 0
	}
	return strings.TrimSpace(p.TunnelHost), p.LocalPort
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
	if json.Unmarshal([]byte(data), &p) != nil || p.Key == [32]byte{} || !validEndpoint(p.Endpoint) {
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
