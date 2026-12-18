package remote

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"sync"
	"time"

	"edzet/internal/app"
	"edzet/internal/remote/transport"

	qrcode "github.com/skip2/go-qrcode"
)

const invitationLifetime = 2 * time.Minute

// Status travels only over a gated desktop call, never an event. The PNG is
// itself a credential until the first authenticated request or expiry.
type Status struct {
	Relay     bool   `json:"relay"`
	State     string `json:"state"`
	QR        string `json:"qr"`
	Project   string `json:"project"`
	ExpiresAt int64  `json:"expiresAt"`
	Error     string `json:"error"`
}

type Manager struct {
	ModelPreferences ModelPreferenceReader
	Sidebar          SidebarReader
	Browser          BrowserDisplay
	chats            *app.Chats
	ai               assistant
	store            *PairingStore
	workspace        *app.Workspace
	navigate         Navigate
	listen           func() (net.Listener, error)
	mu               sync.Mutex
	status           Status
	current          *grant
	workers          sync.WaitGroup
}

type grant struct {
	session *Session
	access  *access
	pairing pairing
	peer    context.Context
	cancel  context.CancelFunc
	expiry  *time.Timer
}

func NewManager(w *app.Workspace, navigate Navigate, disabled bool, listen func() (net.Listener, error), store *PairingStore) *Manager {
	m := &Manager{store: store, workspace: w, navigate: navigate, listen: listen, status: Status{State: "off"}}
	if disabled {
		m.status.State = "disabled"
	}
	return m
}

// Bind one private network interface only. Prefer a physical adapter when
// virtualization or a VPN adds more addresses. Never use a wildcard listener.
func ListenLocal() (net.Listener, error) {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var fallback net.IP
	for _, nic := range interfaces {
		if nic.Flags&net.FlagUp == 0 || nic.Flags&(net.FlagLoopback|net.FlagPointToPoint) != 0 {
			continue
		}
		addrs, err := nic.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			network, ok := addr.(*net.IPNet)
			if !ok || network.IP.To4() == nil || !network.IP.IsPrivate() {
				continue
			}
			if strings.HasPrefix(nic.Name, "en") || strings.HasPrefix(nic.Name, "wl") || strings.HasPrefix(nic.Name, "Wi-Fi") {
				return net.ListenTCP("tcp4", &net.TCPAddr{IP: network.IP})
			}
			if fallback == nil {
				fallback = network.IP
			}
		}
	}
	if fallback == nil {
		return nil, errors.New("no private network")
	}
	return net.ListenTCP("tcp4", &net.TCPAddr{IP: fallback})
}

func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.status
}

func (m *Manager) finish(state string) Status {
	if m.current != nil {
		if m.current.expiry != nil {
			m.current.expiry.Stop()
		}
		if m.current.session != nil {
			m.current.session.clearCache()
		}
		if m.current.access != nil {
			m.current.access.revoke()
		}
		m.current.cancel()
		m.current = nil
	}
	m.status = Status{State: state}
	return m.status
}

// FolderOpened also runs when the user selects the current folder again.
// Preserve the grant only if both parts of its scope still match.
func (m *Manager) FolderOpened(ctx context.Context) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.current != nil {
		p := m.current.pairing
		f, err := m.workspace.GetOpenFolder(ctx)
		if err == nil && f.Workspace.ID == p.Project && f.Path == p.Path {
			return
		}
	}
	m.stopLocked()
}

func (m *Manager) Stop() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.stopLocked()
}

func (m *Manager) stopLocked() Status {
	if m.status.State == "disabled" {
		return m.status
	}
	m.finish("off")
	if err := m.store.revoke(); err != nil {
		m.status = Status{State: "error", Error: "Sharing stopped, but the saved pairing could not be fully removed. Check your system keychain."}
	}
	return m.status
}

func (m *Manager) Close() {
	m.mu.Lock()
	m.finish("disabled")
	m.mu.Unlock()
	m.workers.Wait()
}

func (m *Manager) Start(ctx context.Context, relay string) Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.current != nil || m.status.State == "disabled" || m.status.State == "disconnected" {
		return m.status
	}
	fail := func(message string) Status {
		m.status = Status{State: "error", Error: message}
		return m.status
	}
	folder, err := m.workspace.GetOpenFolder(ctx)
	if err != nil {
		return fail("Open a project before connecting your phone.")
	}
	s, err := NewSession(ctx, m.workspace, folder.Path, m.navigate)
	if err != nil || s.projectID != folder.Workspace.ID {
		return fail("The active project changed. Please try again.")
	}
	var listener net.Listener
	relay = strings.TrimSpace(relay)
	if relay == "" {
		listener, err = m.listen()
		if err != nil {
			return fail("Join a Wi-Fi network and try again, or use a secure relay.")
		}
		relay = "ws://" + listener.Addr().String()
	} else if !strings.HasPrefix(relay, "wss://") || len(relay) > 512 || !transport.ValidRelayURL(relay) {
		return fail("Enter a secure relay address such as wss://relay.example.com without a path.")
	}
	var key [32]byte
	rand.Read(key[:])
	code, err := qrcode.Encode("edzet-remote-v1\n"+relay+"\n"+base64.RawURLEncoding.EncodeToString(key[:]), qrcode.Medium, -8)
	if err != nil || ctx.Err() != nil {
		if listener != nil {
			listener.Close()
		}
		return fail("Could not create the pairing code. Try again.")
	}
	m.status = Status{State: "waiting", Relay: listener == nil, Project: folder.Workspace.Name, QR: "data:image/png;base64," + base64.StdEncoding.EncodeToString(code), ExpiresAt: time.Now().Add(invitationLifetime).UnixMilli()}
	m.serve(s, pairing{Project: s.projectID, Path: s.path, Endpoint: relay, Key: key}, listener)
	return m.status
}

// Restore never opens a vault. A pairing from another project cannot silently
// follow the desktop into a new workspace, even across process restarts.
func (m *Manager) Restore(ctx context.Context) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.status.State != "off" {
		return
	}
	p, err := m.store.load()
	if err != nil {
		m.status = Status{State: "disconnected", Error: "Could not restore the saved phone. Check your system keychain or unpair the device."}
		return
	}
	if p == nil {
		return
	}
	s, err := NewSession(ctx, m.workspace, p.Path, m.navigate)
	if err != nil || s.projectID != p.Project {
		_ = m.store.revoke()
		return
	}
	project, ok := s.active(ctx)
	if !ok {
		return
	}
	m.status = Status{State: "paired", Project: project.Name, Relay: strings.HasPrefix(p.Endpoint, "wss://")}
	m.serve(s, *p, nil)
}

// Keep the original listener through phone disconnects. Only the first
// connection uses the QR secret. Each later handshake uses the saved key.
func (m *Manager) serve(s *Session, p pairing, listener net.Listener) {
	s.sidebarReader = m.Sidebar
	s.browser = m.Browser
	life, cancel := context.WithCancel(context.Background())
	g := &grant{session: s, cancel: cancel, pairing: p}
	if m.chats != nil && m.ai != nil {
		s.access = &access{preferences: m.ModelPreferences, chats: m.chats, ai: m.ai, runs: map[string]string{}}
		g.access = s.access
	}
	m.current = g
	if m.status.State == "waiting" {
		g.expiry = time.AfterFunc(invitationLifetime, func() {
			m.mu.Lock()
			defer m.mu.Unlock()
			if m.current == g && m.status.State == "waiting" {
				m.finish("expired")
			}
		})
	}
	key := func() [32]byte {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.current != g {
			return [32]byte{}
		}
		return g.pairing.Key
	}
	handle := func(peer context.Context, data []byte) []byte {
		return m.dispatch(g, s, peer, data)
	}
	m.workers.Go(func() {
		if strings.HasPrefix(p.Endpoint, "wss://") {
			_ = transport.RunPaired(life, p.Endpoint, key, handle)
			return
		}
		for {
			if listener == nil {
				listener, _ = net.Listen("tcp4", strings.TrimPrefix(p.Endpoint, "ws://"))
			}
			if listener != nil {
				m.mu.Lock()
				if m.current == g && m.status.State == "disconnected" {
					m.status.State = "paired"
				}
				m.mu.Unlock()
				_ = transport.ServeDirect(life, listener, key, handle)
				listener = nil
			}
			m.mu.Lock()
			if m.current != g {
				m.mu.Unlock()
				return
			}
			if m.status.State == "waiting" {
				m.finish("error")
				m.status.Error = "Network unavailable. Reconnect to Wi-Fi and try again."
				m.mu.Unlock()
				return
			}
			m.status.State = "disconnected"
			m.mu.Unlock()
			select {
			case <-life.Done():
				return
			case <-time.After(5 * time.Second):
			}
		}
	})
}

func (m *Manager) dispatch(g *grant, s *Session, ctx context.Context, data []byte) []byte {
	peer := peerOf(ctx)
	m.mu.Lock()
	if g != m.current || peer.Err() != nil {
		m.mu.Unlock()
		return failure("denied")
	}
	if g.peer == peer {
		m.mu.Unlock()
		return s.Handle(ctx, data)
	}
	// Every fresh connection starts with a list. Never execute an open as a
	// handshake, including when another peer is finishing its disconnect.
	var hello struct {
		Op string `json:"op"`
	}
	hdrJSON, _, _, unpackErr := transport.UnpackFrame(data, 4096)
	if (g.peer != nil && g.peer.Err() == nil) || unpackErr != nil || len(hdrJSON) > 4096 || json.Unmarshal(hdrJSON, &hello) != nil || hello.Op != "list" {
		m.mu.Unlock()
		return failure("denied")
	}
	m.mu.Unlock()
	answer := s.Handle(ctx, data)
	answerJSON, _, _, err := transport.UnpackFrame(answer, transport.MaxFramePayload)
	if err != nil {
		return answer
	}
	var list map[string]json.RawMessage
	if json.Unmarshal(answerJSON, &list) != nil || string(list["ok"]) != "true" {
		return answer
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.current != g || peer.Err() != nil || (g.peer != nil && g.peer.Err() == nil) {
		return failure("denied")
	}
	// The list may have taken long enough for the desktop to change folders.
	if _, ok := s.active(ctx); !ok {
		return failure("denied")
	}
	// Advertise the paired capabilities on the very first list, but keep
	// the session locked until the invitation has been saved successfully.
	waiting := m.status.State == "waiting"
	var next [32]byte
	if waiting {
		if time.Now().UnixMilli() >= m.status.ExpiresAt {
			m.finish("expired")
			return failure("denied")
		}
		rand.Read(next[:])
		list["resumeKey"], _ = json.Marshal(base64.RawURLEncoding.EncodeToString(next[:]))
	}
	if g.access != nil {
		list["actions"] = json.RawMessage("true")
	}
	answerJSON, err = json.Marshal(list)
	if err != nil {
		return failure("too_large")
	}
	// Never gzip replies containing resumeKey (spec invariant).
	if waiting {
		if len(answerJSON) > 1<<20 {
			return failure("too_large")
		}
		answer = answerJSON
	} else {
		answer = s.packJSON(ctx, answerJSON)
		if len(answer) > 1<<20 {
			return failure("too_large")
		}
	}
	if waiting {
		g.pairing.Key = next
		if err := m.store.save(g.pairing); err != nil {
			m.finish("error")
			m.status.Error = "Could not save the pairing. Check your system keychain and try again."
			return failure("unavailable")
		}
		g.expiry.Stop()
	}
	if g.access != nil {
		g.access.enabled.Store(true)
	}
	g.peer = peer
	m.status = Status{State: "connected", Project: m.status.Project, Relay: m.status.Relay}
	context.AfterFunc(peer, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.current == g && g.peer == peer {
			g.peer = nil
			m.status.State = "paired"
		}
	})
	return answer
}
