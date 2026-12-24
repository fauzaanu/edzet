package remote

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"syscall"
	"time"

	"edzet/internal/app"
	"edzet/internal/model"
	"edzet/internal/remote/transport"

	qrcode "github.com/skip2/go-qrcode"
)

const (
	invitationLifetime = 2 * time.Minute
	teardownWaitLimit  = 3 * time.Second
)

var (
	namedTunnelBackoffs = []time.Duration{
		2 * time.Second,
		4 * time.Second,
		8 * time.Second,
		15 * time.Second,
		30 * time.Second,
	}
	namedTunnelHealthyThreshold = 10 * time.Second
	localRebindInterval         = 5 * time.Second
	tunnelHealthInterval        = 15 * time.Second
	tunnelWakeJumpThreshold     = 30 * time.Second
	tunnelWakeRetryDelay        = 3 * time.Second
)

// Status travels only over a gated desktop call, never an event. The PNG is
// itself a credential until the first authenticated request or expiry.
type Status struct {
	Relay              bool   `json:"relay"`
	Mode               string `json:"mode"`
	State              string `json:"state"`
	QR                 string `json:"qr"`
	Project            string `json:"project"`
	Endpoint           string `json:"endpoint,omitempty"`
	LanHint            string `json:"lanHint,omitempty"`
	LocalPort          int    `json:"localPort,omitempty"`
	Ephemeral          bool   `json:"ephemeral,omitempty"`
	ExpiresAt          int64  `json:"expiresAt"`
	Error              string `json:"error"`
	CloudflaredVersion string `json:"cloudflaredVersion,omitempty"`
	TunnelHealthy      bool   `json:"tunnelHealthy,omitempty"`
	ConnectedSince     int64  `json:"connectedSince,omitempty"`
	LastError          string `json:"lastError,omitempty"`
	SavedTunnelHost    string `json:"savedTunnelHost,omitempty"`
	SavedLocalPort     int    `json:"savedLocalPort,omitempty"`
}

// StartOptions configures how Edzet exposes a remote phone session.
type StartOptions struct {
	Mode        string `json:"mode"`
	RelayURL    string `json:"relayUrl,omitempty"`
	Hostname    string `json:"hostname,omitempty"`
	TunnelToken string `json:"tunnelToken,omitempty"`
	LocalPort   int    `json:"localPort,omitempty"`
}

// ErrSwitchBlocked indicates the desktop refused to switch projects while a
// draft, inline edit, or modal is blocking navigation.
var ErrSwitchBlocked = errors.New("project switch blocked")

// ProjectSwitcher transitions the desktop workspace to another known folder.
type ProjectSwitcher func(ctx context.Context, path string) (model.OpenFolder, error)

type Manager struct {
	ModelPreferences   ModelPreferenceReader
	Sidebar            SidebarReader
	Browser            BrowserDisplay
	TunnelStarter      TunnelStarter
	CloudflaredChecker func(context.Context) CloudflaredStatus
	SwitchProject      ProjectSwitcher

	chats     *app.Chats
	subagents *app.Subagents
	ai        assistant
	store     *PairingStore
	workspace *app.Workspace
	navigate  Navigate
	listen    func() (net.Listener, error)
	mu        sync.Mutex
	gen       uint64
	status    Status
	current   *grant
	lastDone  chan struct{}
	workers   sync.WaitGroup
}

type grant struct {
	session   *Session
	access    *access
	pairing   pairing
	peer      context.Context
	cancel    context.CancelFunc
	expiry    *time.Timer
	done      chan struct{}
	restartCh chan struct{}
	lanHint   string
	claiming  bool
}

func NewManager(w *app.Workspace, navigate Navigate, disabled bool, listen func() (net.Listener, error), store *PairingStore) *Manager {
	m := &Manager{store: store, workspace: w, navigate: navigate, listen: listen, status: Status{State: "off"}}
	if disabled {
		m.status.State = "disabled"
	}
	return m
}

func (m *Manager) startTunnel(ctx context.Context, spec TunnelSpec) (TunnelHandle, error) {
	if m.TunnelStarter != nil {
		return m.TunnelStarter(ctx, spec)
	}
	return StartCloudflared(ctx, spec)
}

func (m *Manager) CloudflaredStatus(ctx context.Context) CloudflaredStatus {
	if m.CloudflaredChecker != nil {
		return m.CloudflaredChecker(ctx)
	}
	return DetectCloudflared(ctx)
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

func (m *Manager) currentProjectName() string {
	if m.workspace == nil {
		return ""
	}
	_, proj, ok := m.workspace.ActiveProjectSnapshot()
	if !ok {
		return ""
	}
	return proj.Name
}

func (m *Manager) Status() Status {
	m.mu.Lock()
	st := m.status
	hasCurrent := m.current != nil
	m.mu.Unlock()
	if hasCurrent {
		st.Project = m.currentProjectName()
	}
	if m.store != nil {
		if host, port := m.store.loadPrefs(); host != "" || port != 0 {
			st.SavedTunnelHost = host
			st.SavedLocalPort = port
		}
	}
	return st
}

func (m *Manager) waitPreviousTeardown(ctx context.Context) {
	m.mu.Lock()
	prev := m.lastDone
	m.mu.Unlock()
	if prev == nil {
		return
	}
	timer := time.NewTimer(teardownWaitLimit)
	defer timer.Stop()
	select {
	case <-prev:
	case <-timer.C:
	case <-ctx.Done():
	}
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
		if m.current.done != nil {
			m.lastDone = m.current.done
		}
		if m.current.cancel != nil {
			m.current.cancel()
		}
		m.current = nil
	}
	m.gen++
	m.status = Status{State: state}
	return m.status
}

// FolderOpened runs whenever the desktop opens, switches, or updates its
// active project. Pairings are device-scoped, so switching projects never
// unpairs the phone — it updates Status.Project and invalidates project-scoped
// session caches while preserving active AI chat runs.
func (m *Manager) FolderOpened(ctx context.Context) {
	path, proj, ok := m.workspace.ActiveProjectSnapshot()
	name := ""
	projectID := ""
	if ok {
		name = proj.Name
		projectID = proj.ID
	} else {
		path = ""
	}
	m.mu.Lock()
	var sess *Session
	if m.current != nil {
		m.status.Project = name
		sess = m.current.session
	}
	m.mu.Unlock()

	if sess != nil {
		sess.SyncActiveProject(path, projectID)
	}
	m.NotifyProjectChanged(projectID, name, !ok)
}

func (m *Manager) Stop() Status {
	m.mu.Lock()
	if m.status.State == "disabled" {
		st := m.status
		m.mu.Unlock()
		return st
	}
	st := m.finish("off")
	gen := m.gen
	m.mu.Unlock()

	if err := m.store.revoke(); err != nil {
		m.mu.Lock()
		if m.gen == gen && m.status.State == "off" {
			m.status = Status{State: "error", Error: "Sharing stopped, but the saved pairing could not be fully removed. Check your system keychain."}
		}
		st = m.status
		m.mu.Unlock()
	}
	return st
}

func (m *Manager) Close() {
	m.mu.Lock()
	m.finish("disabled")
	m.mu.Unlock()
	m.workers.Wait()
}

// Start preserves backward compatibility for callers passing an empty string
// (local Wi-Fi) or a wss:// custom relay URL.
func (m *Manager) Start(ctx context.Context, relay string) Status {
	relay = strings.TrimSpace(relay)
	if relay == "" {
		return m.StartWithOptions(ctx, StartOptions{Mode: ModeLocal})
	}
	return m.StartWithOptions(ctx, StartOptions{Mode: ModeRelay, RelayURL: relay})
}

func (m *Manager) RestartTunnel(ctx context.Context) Status {
	m.mu.Lock()
	g := m.current
	if g == nil || m.status.State == "disabled" || m.status.State == "off" {
		st := m.status
		m.mu.Unlock()
		return st
	}
	mode := g.pairing.effectiveMode()
	if mode == ModeCloudflareQuick {
		m.status.Error = "Quick Tunnels cannot be restarted in place. Stop and start a new Quick Tunnel."
		m.status.LastError = m.status.Error
		st := m.status
		m.mu.Unlock()
		return st
	}
	if mode == ModeCloudflareNamed && m.status.State != "waiting" {
		m.status.State = "starting"
		m.status.Error = ""
		m.status.TunnelHealthy = false
	}
	select {
	case g.restartCh <- struct{}{}:
	default:
	}
	st := m.status
	m.mu.Unlock()
	if m.store != nil {
		if host, port := m.store.loadPrefs(); host != "" || port != 0 {
			st.SavedTunnelHost = host
			st.SavedLocalPort = port
		}
	}
	return st
}

func encodeInvitationQR(endpoint string, key [32]byte) (string, error) {
	return encodeInvitationQRWithHint(endpoint, key, "")
}

func encodeInvitationQRWithHint(endpoint string, key [32]byte, lanHint string) (string, error) {
	payload := "edzet-remote-v1\n" + endpoint + "\n" + base64.RawURLEncoding.EncodeToString(key[:])
	if lanHint != "" {
		payload += "\n" + lanHint
	}
	code, err := qrcode.Encode(payload, qrcode.Medium, -8)
	if err != nil {
		return "", err
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(code), nil
}

func (m *Manager) StartWithOptions(ctx context.Context, opts StartOptions) Status {
	m.waitPreviousTeardown(ctx)

	m.mu.Lock()
	if m.current != nil || m.status.State == "disabled" || m.status.State == "disconnected" {
		st := m.status
		m.mu.Unlock()
		return st
	}
	gen := m.gen
	m.mu.Unlock()

	fail := func(message string) Status {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.gen == gen && m.current == nil && m.status.State != "disabled" && m.status.State != "disconnected" {
			m.status = Status{State: "error", Error: message}
		}
		return m.status
	}

	mode := strings.TrimSpace(opts.Mode)
	if mode == "" {
		if strings.TrimSpace(opts.RelayURL) != "" {
			mode = ModeRelay
		} else {
			mode = ModeLocal
		}
	}

	s, err := NewSession(m.workspace, m.navigate)
	if err != nil {
		return fail("Phone sharing is unavailable in this session.")
	}
	projectName := m.currentProjectName()

	switch mode {
	case ModeLocal:
		if m.listen == nil {
			return fail("Join a Wi-Fi network and try again, or use a Cloudflare Tunnel or secure relay.")
		}
		listener, err := m.listen()
		if err != nil {
			return fail("Join a Wi-Fi network and try again, or use a Cloudflare Tunnel or secure relay.")
		}
		endpoint := "ws://" + listener.Addr().String()
		var key [32]byte
		rand.Read(key[:])
		qr, err := encodeInvitationQR(endpoint, key)
		if err != nil || ctx.Err() != nil {
			_ = listener.Close()
			return fail("Could not create the pairing code. Try again.")
		}
		m.mu.Lock()
		if m.gen != gen || m.current != nil || m.status.State == "disabled" || m.status.State == "disconnected" {
			st := m.status
			m.mu.Unlock()
			_ = listener.Close()
			return st
		}
		m.status = Status{
			State:     "waiting",
			Mode:      ModeLocal,
			Relay:     false,
			Project:   projectName,
			QR:        qr,
			ExpiresAt: time.Now().Add(invitationLifetime).UnixMilli(),
		}
		m.serveLocal(s, pairing{Mode: ModeLocal, Endpoint: endpoint, Key: key}, listener)
		st := m.status
		m.mu.Unlock()
		return st

	case ModeRelay:
		relay := strings.TrimSpace(opts.RelayURL)
		if !strings.HasPrefix(relay, "wss://") || len(relay) > 512 || !transport.ValidRelayURL(relay) {
			return fail("Enter a secure relay address such as wss://relay.example.com without a path.")
		}
		var key [32]byte
		rand.Read(key[:])
		qr, err := encodeInvitationQR(relay, key)
		if err != nil || ctx.Err() != nil {
			return fail("Could not create the pairing code. Try again.")
		}
		m.mu.Lock()
		if m.gen != gen || m.current != nil || m.status.State == "disabled" || m.status.State == "disconnected" {
			st := m.status
			m.mu.Unlock()
			return st
		}
		m.status = Status{
			State:     "waiting",
			Mode:      ModeRelay,
			Relay:     true,
			Project:   projectName,
			Endpoint:  relay,
			QR:        qr,
			ExpiresAt: time.Now().Add(invitationLifetime).UnixMilli(),
		}
		m.serveRelay(s, pairing{Mode: ModeRelay, Endpoint: relay, Key: key})
		st := m.status
		m.mu.Unlock()
		return st

	case ModeCloudflareQuick:
		cf := m.CloudflaredStatus(ctx)
		if !cf.Available {
			return fail(fmt.Sprintf("cloudflared is not installed. Install it (%s) to use Cloudflare Tunnel.", cf.InstallHint))
		}
		listener, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			return fail("Could not bind a local port for Cloudflare Tunnel.")
		}
		localPort := listener.Addr().(*net.TCPAddr).Port
		m.mu.Lock()
		if m.gen != gen || m.current != nil || m.status.State == "disabled" || m.status.State == "disconnected" {
			st := m.status
			m.mu.Unlock()
			_ = listener.Close()
			return st
		}
		m.status = Status{
			State:              "starting",
			Mode:               ModeCloudflareQuick,
			Relay:              true,
			Project:            projectName,
			LocalPort:          localPort,
			Ephemeral:          true,
			CloudflaredVersion: cf.Version,
		}
		m.serveCloudflareQuick(s, pairing{
			Mode:      ModeCloudflareQuick,
			LocalPort: localPort,
		}, listener)
		st := m.status
		m.mu.Unlock()
		return st

	case ModeCloudflareNamed:
		endpoint, err := normalizeCloudflareHostname(opts.Hostname)
		if err != nil {
			return fail(err.Error())
		}
		token, err := validateTunnelToken(opts.TunnelToken)
		if err != nil {
			return fail(err.Error())
		}
		localPort, err := validateLocalPort(opts.LocalPort)
		if err != nil {
			return fail(err.Error())
		}
		// Persist non-secret defaults immediately so UI never loses them on error.
		if m.store != nil {
			_ = m.store.savePrefs(endpoint, localPort)
		}
		cf := m.CloudflaredStatus(ctx)
		if !cf.Available {
			return fail(fmt.Sprintf("cloudflared is not installed. Install it (%s) to use Cloudflare Tunnel.", cf.InstallHint))
		}
		listener, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", localPort))
		if err != nil {
			return fail(fmt.Sprintf("Local port %d is already in use. Choose another port or stop the conflicting process.", localPort))
		}
		m.mu.Lock()
		if m.gen != gen || m.current != nil || m.status.State == "disabled" || m.status.State == "disconnected" {
			st := m.status
			m.mu.Unlock()
			_ = listener.Close()
			return st
		}
		m.status = Status{
			State:              "starting",
			Mode:               ModeCloudflareNamed,
			Relay:              true,
			Project:            projectName,
			Endpoint:           endpoint,
			LocalPort:          localPort,
			CloudflaredVersion: cf.Version,
		}
		m.serveCloudflareNamed(s, pairing{
			Mode:        ModeCloudflareNamed,
			Endpoint:    endpoint,
			LocalPort:   localPort,
			TunnelToken: token,
		}, listener, true)
		st := m.status
		m.mu.Unlock()
		return st

	default:
		return fail("Unsupported phone connection mode.")
	}
}

// Restore restores a saved device-scoped pairing regardless of which project
// (or no project) is open on startup. Ephemeral Quick Tunnel entries are revoked.
func (m *Manager) Restore(ctx context.Context) {
	m.waitPreviousTeardown(ctx)

	m.mu.Lock()
	if m.status.State != "off" {
		m.mu.Unlock()
		return
	}
	gen := m.gen
	m.mu.Unlock()

	p, err := m.store.load()
	if err != nil {
		m.mu.Lock()
		if m.gen == gen && m.status.State == "off" {
			m.status = Status{State: "disconnected", Error: "Could not restore the saved phone. Check your system keychain or unpair the device."}
		}
		m.mu.Unlock()
		return
	}
	if p == nil {
		return
	}
	mode := p.effectiveMode()
	if mode == ModeCloudflareQuick {
		_ = m.store.revoke()
		return
	}
	s, err := NewSession(m.workspace, m.navigate)
	if err != nil {
		return
	}
	projectName := m.currentProjectName()

	switch mode {
	case ModeLocal:
		m.mu.Lock()
		if m.gen != gen || m.status.State != "off" {
			m.mu.Unlock()
			return
		}
		m.status = Status{State: "paired", Mode: ModeLocal, Relay: false, Project: projectName}
		m.serveLocal(s, *p, nil)
		m.mu.Unlock()

	case ModeRelay:
		m.mu.Lock()
		if m.gen != gen || m.status.State != "off" {
			m.mu.Unlock()
			return
		}
		m.status = Status{State: "paired", Mode: ModeRelay, Relay: true, Project: projectName, Endpoint: p.Endpoint}
		m.serveRelay(s, *p)
		m.mu.Unlock()

	case ModeCloudflareNamed:
		cf := m.CloudflaredStatus(ctx)
		if !cf.Available {
			m.mu.Lock()
			if m.gen == gen && m.status.State == "off" {
				m.status = Status{
					State:     "disconnected",
					Mode:      ModeCloudflareNamed,
					Relay:     true,
					Project:   projectName,
					Endpoint:  p.Endpoint,
					LocalPort: p.LocalPort,
					Error:     fmt.Sprintf("cloudflared is not installed. Install it (%s) to reconnect this Cloudflare Tunnel, or unpair the device.", cf.InstallHint),
				}
			}
			m.mu.Unlock()
			return
		}
		listener, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", p.LocalPort))
		if err != nil {
			m.mu.Lock()
			if m.gen == gen && m.status.State == "off" {
				m.status = Status{
					State:     "disconnected",
					Mode:      ModeCloudflareNamed,
					Relay:     true,
					Project:   projectName,
					Endpoint:  p.Endpoint,
					LocalPort: p.LocalPort,
					Error:     fmt.Sprintf("Could not bind local port %d for Cloudflare Tunnel. Stop the conflicting process or unpair and choose another port.", p.LocalPort),
				}
			}
			m.mu.Unlock()
			return
		}
		m.mu.Lock()
		if m.gen != gen || m.status.State != "off" {
			m.mu.Unlock()
			_ = listener.Close()
			return
		}
		m.status = Status{
			State:              "starting",
			Mode:               ModeCloudflareNamed,
			Relay:              true,
			Project:            projectName,
			Endpoint:           p.Endpoint,
			LocalPort:          p.LocalPort,
			CloudflaredVersion: cf.Version,
		}
		m.serveCloudflareNamed(s, *p, listener, false)
		m.mu.Unlock()
	}
}

func (m *Manager) newGrantLocked(s *Session, p pairing) (*grant, context.Context, func() [32]byte, func(context.Context, []byte) []byte) {
	s.sidebarReader = m.Sidebar
	s.browser = m.Browser
	s.switchProject = m.SwitchProject
	life, cancel := context.WithCancel(context.Background())
	g := &grant{
		session:   s,
		cancel:    cancel,
		pairing:   p,
		done:      make(chan struct{}),
		restartCh: make(chan struct{}, 1),
	}
	if m.chats != nil && m.ai != nil {
		s.access = &access{preferences: m.ModelPreferences, chats: m.chats, subagents: m.subagents, ai: m.ai, runs: map[string]string{}}
		g.access = s.access
	}
	m.current = g
	if m.status.State == "waiting" {
		m.armExpiryLocked(g)
	}
	keyFn := func() [32]byte {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.current != g {
			return [32]byte{}
		}
		return g.pairing.Key
	}
	handleFn := func(peer context.Context, data []byte) []byte {
		return m.dispatch(g, s, peer, data)
	}
	return g, life, keyFn, handleFn
}

func (m *Manager) armExpiryLocked(g *grant) {
	g.expiry = time.AfterFunc(invitationLifetime, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.current == g && m.status.State == "waiting" {
			m.finish("expired")
		}
	})
}

func (m *Manager) serveLocal(s *Session, p pairing, listener net.Listener) {
	g, life, keyFn, handleFn := m.newGrantLocked(s, p)
	m.workers.Go(func() {
		defer close(g.done)
		addr := strings.TrimPrefix(p.Endpoint, "ws://")
		for {
			var listenErr error
			if listener == nil {
				listener, listenErr = net.Listen("tcp4", addr)
			}
			if listener != nil {
				m.mu.Lock()
				if m.current == g && m.status.State == "disconnected" {
					m.status.State = "paired"
					m.status.Error = ""
				}
				m.mu.Unlock()
				_ = transport.ServeDirect(life, listener, keyFn, handleFn)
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
			if isAddrNotAvail(listenErr) {
				m.status.Error = "Your Wi-Fi IP address changed since pairing. Unpair and reconnect, or switch to a Cloudflare Tunnel."
			} else {
				m.status.Error = ""
			}
			m.mu.Unlock()
			select {
			case <-life.Done():
				return
			case <-g.restartCh:
			case <-time.After(localRebindInterval):
			}
		}
	})
}

func isAddrNotAvail(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, syscall.EADDRNOTAVAIL) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "assign requested address")
}

func conciseDialError(err error) string {
	if err == nil {
		return ""
	}
	msg := strings.TrimSpace(err.Error())
	if len(msg) > 160 {
		msg = msg[:160] + "…"
	}
	return msg
}

func (m *Manager) serveRelay(s *Session, p pairing) {
	g, life, keyFn, handleFn := m.newGrantLocked(s, p)
	m.workers.Go(func() {
		defer close(g.done)
		for life.Err() == nil {
			runCtx, cancelRun := context.WithCancel(life)
			restartDone := make(chan struct{})
			go func() {
				defer close(restartDone)
				select {
				case <-runCtx.Done():
				case <-g.restartCh:
					cancelRun()
				}
			}()
			err := transport.RunPairedWithHooks(runCtx, p.Endpoint, keyFn, handleFn, transport.PairedHooks{
				OnDialError: func(dialErr error) {
					m.mu.Lock()
					defer m.mu.Unlock()
					if m.current != g {
						return
					}
					msg := conciseDialError(dialErr)
					m.status.LastError = msg
					if m.status.State == "waiting" {
						m.status.Error = "Could not reach relay (" + msg + "). Retrying…"
					} else if m.status.State == "paired" {
						m.status.State = "disconnected"
					}
				},
				OnConnected: func() {
					m.mu.Lock()
					defer m.mu.Unlock()
					if m.current != g {
						return
					}
					if m.status.State == "waiting" {
						m.status.Error = ""
					} else if m.status.State == "disconnected" {
						if g.peer != nil {
							m.status.State = "connected"
						} else {
							m.status.State = "paired"
						}
						m.status.Error = ""
					}
				},
			})
			cancelRun()
			<-restartDone
			if life.Err() != nil {
				return
			}
			if errors.Is(err, context.Canceled) {
				// Manual RestartTunnel canceled runCtx; immediately redial.
				continue
			}
			if err != nil {
				m.mu.Lock()
				if m.current == g {
					m.finish("error")
					m.status.Error = "Relay connection stopped: " + conciseDialError(err)
					m.status.LastError = m.status.Error
				}
				m.mu.Unlock()
			}
			return
		}
	})
}

func (m *Manager) tryListenLAN() (net.Listener, string) {
	if m.listen == nil {
		return nil, ""
	}
	l, err := m.listen()
	if err != nil || l == nil {
		return nil, ""
	}
	return l, "ws://" + l.Addr().String()
}

func (m *Manager) serveCloudflareQuick(s *Session, p pairing, listener net.Listener) {
	g, life, keyFn, handleFn := m.newGrantLocked(s, p)
	m.workers.Go(func() {
		defer close(g.done)
		defer listener.Close()

		lanListener, lanHint := m.tryListenLAN()
		if lanListener != nil {
			defer lanListener.Close()
		}

		handle, err := m.startTunnel(life, TunnelSpec{
			Mode:     ModeCloudflareQuick,
			LocalURL: fmt.Sprintf("http://127.0.0.1:%d", p.LocalPort),
		})
		if err != nil {
			if life.Err() != nil {
				return
			}
			m.mu.Lock()
			if m.current == g {
				m.finish("error")
				m.status.Error = err.Error()
				m.status.LastError = err.Error()
			}
			m.mu.Unlock()
			return
		}

		stopTunnel := context.AfterFunc(life, func() { _ = handle.Close() })
		defer func() {
			stopTunnel()
			_ = handle.Close()
		}()

		endpoint := handle.Endpoint()
		// Readiness warm-up before emitting QR so Android doesn't hit NXDOMAIN/502.
		_ = WaitTunnelReady(life, handle, 4*time.Second)
		if m.TunnelStarter == nil && life.Err() == nil {
			warmQuickTunnelDNS(life, endpoint, 3*time.Second)
		}
		if life.Err() != nil {
			return
		}

		var key [32]byte
		rand.Read(key[:])
		qr, err := encodeInvitationQRWithHint(endpoint, key, lanHint)
		if err != nil {
			m.mu.Lock()
			if m.current == g {
				m.finish("error")
				m.status.Error = "Could not create the pairing code. Try again."
			}
			m.mu.Unlock()
			return
		}

		m.mu.Lock()
		if m.current != g || life.Err() != nil {
			m.mu.Unlock()
			return
		}
		g.pairing.Endpoint = endpoint
		g.pairing.Key = key
		g.lanHint = lanHint
		m.status = Status{
			State:              "waiting",
			Mode:               ModeCloudflareQuick,
			Relay:              true,
			Project:            m.status.Project,
			Endpoint:           endpoint,
			LanHint:            lanHint,
			LocalPort:          p.LocalPort,
			Ephemeral:          true,
			QR:                 qr,
			ExpiresAt:          time.Now().Add(invitationLifetime).UnixMilli(),
			CloudflaredVersion: m.status.CloudflaredVersion,
			TunnelHealthy:      true,
		}
		m.armExpiryLocked(g)
		m.mu.Unlock()

		serveCtx, cancelServe := context.WithCancel(life)
		var lanWG sync.WaitGroup
		if lanListener != nil {
			lanWG.Add(1)
			go func() {
				defer lanWG.Done()
				_ = transport.ServeDirect(serveCtx, lanListener, keyFn, handleFn)
			}()
		}

		monitorDone := make(chan struct{})
		go func() {
			defer close(monitorDone)
			ticker := time.NewTicker(tunnelHealthInterval)
			defer ticker.Stop()
			for {
				select {
				case <-serveCtx.Done():
					return
				case <-ticker.C:
					healthy := handle.Ready(serveCtx)
					m.mu.Lock()
					if m.current == g {
						m.status.TunnelHealthy = healthy
					}
					m.mu.Unlock()
				case <-handle.Done():
					cancelServe()
					if life.Err() != nil {
						return
					}
					msg := "Temporary Cloudflare Tunnel ended. Start a new Quick Tunnel or switch to a Named Tunnel for automatic reconnect."
					lastErr := msg
					if exitErr := handle.Err(); exitErr != nil {
						lastErr = redactTunnelLine(conciseDialError(exitErr), "")
					}
					m.mu.Lock()
					if m.current == g {
						m.finish("error")
						m.status.Error = msg
						m.status.LastError = lastErr
					}
					m.mu.Unlock()
					return
				}
			}
		}()

		_ = transport.ServeDirect(serveCtx, listener, keyFn, handleFn)
		cancelServe()
		lanWG.Wait()
		<-monitorDone
	})
}

func (m *Manager) serveCloudflareNamed(s *Session, p pairing, listener net.Listener, isNew bool) {
	g, life, keyFn, handleFn := m.newGrantLocked(s, p)
	spec := TunnelSpec{
		Mode:     ModeCloudflareNamed,
		Hostname: p.Endpoint,
		Token:    p.TunnelToken,
	}
	m.workers.Go(func() {
		defer close(g.done)
		defer listener.Close()

		lanListener, lanHint := m.tryListenLAN()
		if lanListener != nil {
			defer lanListener.Close()
		}
		m.mu.Lock()
		if m.current == g {
			g.lanHint = lanHint
			m.status.LanHint = lanHint
		}
		m.mu.Unlock()

		var (
			handle    TunnelHandle
			startedAt time.Time
			attempt   int
		)

		startAttempt := func() (TunnelHandle, error) {
			h, err := m.startTunnel(life, spec)
			if err != nil {
				return nil, err
			}
			startedAt = time.Now()
			return h, nil
		}

		if isNew {
			var err error
			handle, err = startAttempt()
			if err != nil {
				if life.Err() != nil {
					return
				}
				msg := redactTunnelLine(err.Error(), p.TunnelToken)
				m.mu.Lock()
				if m.current == g {
					m.finish("error")
					m.status.Error = msg
					m.status.LastError = msg
				}
				m.mu.Unlock()
				return
			}
			var key [32]byte
			rand.Read(key[:])
			qr, err := encodeInvitationQRWithHint(p.Endpoint, key, lanHint)
			if err != nil {
				_ = handle.Close()
				m.mu.Lock()
				if m.current == g {
					m.finish("error")
					m.status.Error = "Could not create the pairing code. Try again."
				}
				m.mu.Unlock()
				return
			}
			m.mu.Lock()
			if m.current != g || life.Err() != nil {
				m.mu.Unlock()
				_ = handle.Close()
				return
			}
			g.pairing.Key = key
			m.status = Status{
				State:              "waiting",
				Mode:               ModeCloudflareNamed,
				Relay:              true,
				Project:            m.status.Project,
				Endpoint:           p.Endpoint,
				LanHint:            lanHint,
				LocalPort:          p.LocalPort,
				QR:                 qr,
				ExpiresAt:          time.Now().Add(invitationLifetime).UnixMilli(),
				CloudflaredVersion: m.status.CloudflaredVersion,
				TunnelHealthy:      true,
			}
			m.armExpiryLocked(g)
			m.mu.Unlock()
		} else {
			var err error
			handle, err = startAttempt()
			if err != nil {
				if life.Err() != nil {
					return
				}
				msg := redactTunnelLine(conciseDialError(err), p.TunnelToken)
				if errors.Is(err, ErrInvalidTunnelToken) {
					m.mu.Lock()
					if m.current == g {
						m.status.State = "disconnected"
						m.status.Error = err.Error()
						m.status.LastError = err.Error()
						m.status.TunnelHealthy = false
					}
					m.mu.Unlock()
					<-life.Done()
					return
				}
				m.mu.Lock()
				if m.current == g {
					m.status.State = "disconnected"
					m.status.Error = msg
					m.status.LastError = msg
					m.status.TunnelHealthy = false
				}
				m.mu.Unlock()
			} else {
				m.mu.Lock()
				if m.current == g && (m.status.State == "starting" || m.status.State == "disconnected") {
					m.status.State = "paired"
					m.status.Error = ""
					m.status.TunnelHealthy = true
				}
				m.mu.Unlock()
			}
		}

		// Keep ServeDirect running continuously on 127.0.0.1:<LocalPort> (and
		// optional LAN listener) while cloudflared reconnects across outages.
		var serveWG sync.WaitGroup
		serveWG.Add(1)
		go func() {
			defer serveWG.Done()
			_ = transport.ServeDirect(life, listener, keyFn, handleFn)
		}()
		if lanListener != nil {
			serveWG.Add(1)
			go func() {
				defer serveWG.Done()
				_ = transport.ServeDirect(life, lanListener, keyFn, handleFn)
			}()
		}
		defer func() {
			if handle != nil {
				_ = handle.Close()
			}
			serveWG.Wait()
		}()

		for life.Err() == nil {
			manualRestart := false
			if handle != nil {
				stopCurrent := context.AfterFunc(life, func() { _ = handle.Close() })
				healthTicker := time.NewTicker(tunnelHealthInterval)
				lastTick := time.Now()
				consecutiveUnhealthy := 0
				wedged := false

			watchLoop:
				for {
					select {
					case <-life.Done():
						healthTicker.Stop()
						stopCurrent()
						return
					case <-g.restartCh:
						manualRestart = true
						attempt = 0
						_ = handle.Close()
						break watchLoop
					case <-handle.Done():
						break watchLoop
					case now := <-healthTicker.C:
						wakeJump := now.Sub(lastTick) > tunnelWakeJumpThreshold
						lastTick = now
						if handle.Ready(life) {
							consecutiveUnhealthy = 0
							m.mu.Lock()
							if m.current == g {
								m.status.TunnelHealthy = true
								if m.status.State == "connected" || m.status.State == "paired" {
									m.status.Error = ""
								}
							}
							m.mu.Unlock()
							continue
						}
						consecutiveUnhealthy++
						m.mu.Lock()
						if m.current == g {
							m.status.TunnelHealthy = false
						}
						m.mu.Unlock()

						if wakeJump {
							// Post-sleep/wake: retry once briefly before forcing restart.
							retryTimer := time.NewTimer(tunnelWakeRetryDelay)
							select {
							case <-life.Done():
								retryTimer.Stop()
								healthTicker.Stop()
								stopCurrent()
								return
							case <-handle.Done():
								retryTimer.Stop()
								break watchLoop
							case <-retryTimer.C:
							}
							if handle.Ready(life) {
								consecutiveUnhealthy = 0
								m.mu.Lock()
								if m.current == g {
									m.status.TunnelHealthy = true
								}
								m.mu.Unlock()
								continue
							}
							wedged = true
							_ = handle.Close()
							break watchLoop
						}
						if consecutiveUnhealthy >= 3 {
							wedged = true
							_ = handle.Close()
							break watchLoop
						}
					}
				}
				healthTicker.Stop()
				stopCurrent()
				if life.Err() != nil {
					return
				}
				exitErr := handle.Err()
				handle = nil
				if time.Since(startedAt) >= namedTunnelHealthyThreshold {
					attempt = 0
				}

				m.mu.Lock()
				if m.current != g {
					m.mu.Unlock()
					return
				}
				if m.status.State == "waiting" {
					m.finish("error")
					if errors.Is(exitErr, ErrInvalidTunnelToken) {
						m.status.Error = ErrInvalidTunnelToken.Error()
					} else {
						m.status.Error = "Cloudflare Tunnel stopped before pairing completed. Check your connection and try again."
					}
					m.status.LastError = m.status.Error
					m.mu.Unlock()
					return
				}
				if errors.Is(exitErr, ErrInvalidTunnelToken) {
					m.status.State = "disconnected"
					m.status.Error = ErrInvalidTunnelToken.Error()
					m.status.LastError = ErrInvalidTunnelToken.Error()
					m.status.TunnelHealthy = false
					m.mu.Unlock()
					<-life.Done()
					return
				}
				m.status.TunnelHealthy = false
				if manualRestart {
					m.status.State = "starting"
					m.status.Error = ""
				} else {
					m.status.State = "disconnected"
					msg := "Cloudflare Tunnel disconnected; retrying…"
					if wedged {
						msg = "Cloudflare Tunnel lost edge connectivity; restarting…"
					} else if exitErr != nil {
						msg = redactTunnelLine(conciseDialError(exitErr), p.TunnelToken)
					}
					m.status.Error = msg
					m.status.LastError = msg
				}
				m.mu.Unlock()
			}

			if !manualRestart {
				delay := namedTunnelBackoffs[min(attempt, len(namedTunnelBackoffs)-1)]
				attempt++
				timer := time.NewTimer(delay)
				select {
				case <-life.Done():
					timer.Stop()
					return
				case <-g.restartCh:
					timer.Stop()
					attempt = 0
				case <-timer.C:
				}
			}

			nextHandle, err := startAttempt()
			if err != nil {
				if life.Err() != nil {
					return
				}
				msg := redactTunnelLine(conciseDialError(err), p.TunnelToken)
				if errors.Is(err, ErrInvalidTunnelToken) {
					m.mu.Lock()
					if m.current == g {
						m.status.State = "disconnected"
						m.status.Error = err.Error()
						m.status.LastError = err.Error()
						m.status.TunnelHealthy = false
					}
					m.mu.Unlock()
					<-life.Done()
					return
				}
				m.mu.Lock()
				if m.current == g {
					m.status.State = "disconnected"
					m.status.Error = msg
					m.status.LastError = msg
					m.status.TunnelHealthy = false
				}
				m.mu.Unlock()
				continue
			}
			handle = nextHandle
			m.mu.Lock()
			if m.current == g && (m.status.State == "disconnected" || m.status.State == "starting") {
				if g.peer != nil {
					m.status.State = "connected"
				} else {
					m.status.State = "paired"
				}
				m.status.Error = ""
				m.status.TunnelHealthy = true
			}
			m.mu.Unlock()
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
	// During initial pairing ("waiting"), keep strict single-claimer semantics.
	// Once already paired, allow an authenticated resumed-key peer to take over
	// cleanly from a stale peer.
	var hello struct {
		Op string `json:"op"`
	}
	hdrJSON, _, _, unpackErr := transport.UnpackFrame(data, 4096)
	waitingInitial := m.status.State == "waiting"
	peerBlocked := g.claiming || (waitingInitial && g.peer != nil && g.peer.Err() == nil)
	if peerBlocked || unpackErr != nil || len(hdrJSON) > 4096 || json.Unmarshal(hdrJSON, &hello) != nil || hello.Op != "list" {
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
	waiting := m.status.State == "waiting"
	if m.current != g || peer.Err() != nil || g.claiming || (waiting && g.peer != nil && g.peer.Err() == nil) {
		m.mu.Unlock()
		return failure("denied")
	}
	// Advertise the paired capabilities on the very first list, but keep
	// the session locked until the invitation has been saved successfully.
	mode := g.pairing.effectiveMode()
	var next [32]byte
	if waiting {
		if time.Now().UnixMilli() >= m.status.ExpiresAt {
			m.finish("expired")
			m.mu.Unlock()
			return failure("denied")
		}
		rand.Read(next[:])
		list["resumeKey"], _ = json.Marshal(base64.RawURLEncoding.EncodeToString(next[:]))
	}
	if g.access != nil {
		list["actions"] = json.RawMessage("true")
	}
	list["mode"], _ = json.Marshal(mode)
	list["ephemeral"], _ = json.Marshal(mode == ModeCloudflareQuick)
	if g.lanHint != "" {
		list["lanHint"], _ = json.Marshal(g.lanHint)
	}
	answerJSON, err = json.Marshal(list)
	if err != nil {
		m.mu.Unlock()
		return failure("too_large")
	}
	// Never gzip replies containing resumeKey (spec invariant).
	if waiting {
		if len(answerJSON) > 1<<20 {
			m.mu.Unlock()
			return failure("too_large")
		}
		answer = answerJSON
	} else {
		answer = s.packJSON(ctx, answerJSON)
		if len(answer) > 1<<20 {
			m.mu.Unlock()
			return failure("too_large")
		}
	}

	if waiting && mode != ModeCloudflareQuick {
		g.claiming = true
		toSave := g.pairing
		toSave.Key = next
		m.mu.Unlock()

		saveErr := m.store.save(toSave)

		m.mu.Lock()
		g.claiming = false
		if m.current != g || peer.Err() != nil {
			m.mu.Unlock()
			if saveErr == nil {
				_ = m.store.revoke()
			}
			return failure("denied")
		}
		if saveErr != nil {
			m.finish("error")
			m.status.Error = "Could not save the pairing. Check your system keychain and try again."
			m.mu.Unlock()
			return failure("unavailable")
		}
	}

	if waiting {
		g.pairing.Key = next
		if g.expiry != nil {
			g.expiry.Stop()
		}
	}
	if g.access != nil {
		g.access.enabled.Store(true)
	}
	g.peer = peer
	if s.push != nil {
		s.push.AttachPeer(peer, s.capsFor(ctx))
	}
	m.status = Status{
		State:              "connected",
		Mode:               mode,
		Project:            m.status.Project,
		Relay:              m.status.Relay,
		Endpoint:           m.status.Endpoint,
		LanHint:            g.lanHint,
		LocalPort:          m.status.LocalPort,
		Ephemeral:          mode == ModeCloudflareQuick,
		CloudflaredVersion: m.status.CloudflaredVersion,
		TunnelHealthy:      m.status.TunnelHealthy,
		ConnectedSince:     time.Now().UnixMilli(),
		LastError:          m.status.LastError,
	}
	m.mu.Unlock()

	context.AfterFunc(peer, func() {
		if s.push != nil {
			s.push.DetachPeer(peer)
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.current == g && g.peer == peer {
			g.peer = nil
			if m.status.State == "connected" {
				m.status.State = "paired"
			}
		}
	})
	return answer
}
