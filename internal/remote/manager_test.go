package remote

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"edzet/internal/app"
	"edzet/internal/remote/transport/transporttest"
)

func TestPairingLifecycle(t *testing.T) {
	t.Parallel()
	w := workspace(t)
	f := openFolder(t, w)
	ctx := t.Context()
	navigate := func(context.Context, string, string) error { return nil }
	listen := func() (net.Listener, error) { return net.Listen("tcp4", "127.0.0.1:0") }
	disabled := NewManager(w, navigate, true, listen, NewPairingStore(t.TempDir()))
	if disabled.Start(ctx, "").State != "disabled" || disabled.Stop().State != "disabled" {
		t.Fatal("safe mode allowed sharing")
	}
	m := NewManager(w, navigate, false, listen, NewPairingStore(t.TempDir()))
	defer m.Close()
	if m.Status().State != "off" {
		t.Fatal("sharing on by default")
	}
	for _, address := range []string{"ws://example.org", "http://localhost", "wss://example.org/path", "wss://example.org?key=value"} {
		if result := m.Start(ctx, address); result.State != "error" || result.QR != "" {
			t.Error("accepted invalid relay")
		}
	}
	first := m.Start(ctx, "")
	png, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(first.QR, "data:image/png;base64,"))
	if err != nil || !strings.HasPrefix(string(png), "\x89PNG") || first.State != "waiting" || first.Project != f.Workspace.Name || first.ExpiresAt <= time.Now().UnixMilli() {
		t.Fatal("missing pairing invitation")
	}
	if m.Start(ctx, "") != first {
		t.Fatal("reopened pane rotated active grant")
	}
	if m.Stop().State != "off" || m.Status().QR != "" {
		t.Fatal("stop retained invitation")
	}
	second := m.Start(ctx, "")
	if second.QR == first.QR || second.QR == "" {
		t.Fatal("invitation was not rotated")
	}
	m.mu.Lock()
	m.status.ExpiresAt = 0
	g := m.current
	m.mu.Unlock()
	s, err := NewSession(w, navigate)
	if err != nil {
		t.Fatal(err)
	}
	m.dispatch(g, s, ctx, []byte(`{"op":"list"}`))
	if m.Status().State != "expired" || m.Status().QR != "" {
		t.Fatal("expired grant accepted")
	}
}

func TestPairedActionsBoundToLiveProject(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	w := workspace(t)
	f := openFolder(t, w)
	p := f.Workspace.ID
	store := NewPairingStore(t.TempDir())
	newManager := func() *Manager {
		m := NewManager(w, func(context.Context, string, string) error {
			t.Error("unexpected navigation")
			return nil
		}, false, func() (net.Listener, error) { return net.Listen("tcp4", "127.0.0.1:0") }, store)
		t.Cleanup(m.Close)
		m.ConfigureChat(app.NewChats(w, nil), phoneAI{})
		return m
	}
	m := newManager()
	if m.Start(ctx, "").State != "waiting" {
		t.Fatal("missing invitation")
	}
	m.mu.Lock()
	invite, pending := m.current.pairing, m.current.access
	m.mu.Unlock()
	dial := func(p pairing) *transporttest.Phone {
		t.Helper()
		for ctx.Err() == nil {
			if phone, err := transporttest.Dial(ctx, p.Endpoint, p.Key); err == nil {
				t.Cleanup(func() { _ = phone.Close() })
				return phone
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("unable to connect")
		return nil
	}
	phone := dial(invite)
	call := func(q command, want, actions bool) {
		t.Helper()
		data, err := phone.Request(ctx, encode(q))
		var reply struct{ OK, Actions bool }
		if err != nil || json.Unmarshal(data, &reply) != nil || reply.OK != want || reply.Actions != actions {
			t.Fatalf("unexpected %s result", q.Op)
		}
	}
	list := command{request: request{Op: "list"}}
	threads := command{request: request{Op: "threads", ProjectID: p}}
	create := command{request: request{Op: "create", ProjectID: p}, Kind: "note", Message: "Synthetic"}
	call(create, false, false)
	call(threads, false, false)
	call(command{request: request{Op: "list", ProjectID: p}}, false, false)
	if pending.permission() != nil || m.Status().State != "waiting" {
		t.Fatal("enabled actions for pending invitation")
	}
	call(list, true, true)
	call(threads, true, false)
	call(create, true, false)
	call(command{request: request{Op: "threads", ProjectID: "other"}}, false, false)
	saved, err := store.load()
	if err != nil || saved == nil {
		t.Fatal("pairing was not saved")
	}
	phone.Close()
	for m.Status().State == "connected" && ctx.Err() == nil {
		time.Sleep(time.Millisecond)
	}
	phone = dial(*saved)
	call(threads, false, false)
	call(list, true, true)
	call(threads, true, false)
	phone.Close()
	m.Close()
	m = newManager()
	m.Restore(ctx)
	phone = dial(*saved)
	call(threads, false, false)
	call(list, true, true)
	call(threads, true, false)
	m.mu.Lock()
	access := m.current.access
	m.mu.Unlock()
	life := access.permission()
	docs, err := w.ListProjectDocuments(ctx, p)
	if err != nil || len(docs) != 1 {
		t.Fatal("unexpected mutation count")
	}
	next := openFolder(t, w)
	if _, err := w.DuplicateProjectDocument(ctx, p, docs[0].ID, docs[0].Version); err == nil {
		t.Fatal("duplicated a file in an inactive project")
	}
	call(threads, false, false)
	call(create, false, false)
	m.FolderOpened(ctx)
	if st := m.Status(); st.State != "connected" || st.Project != next.Workspace.Name || life == nil || life.Err() != nil || access.permission() == nil {
		t.Fatalf("project switch dropped device-scoped grant: %+v", st)
	}
	call(list, true, true)
	call(command{request: request{Op: "threads", ProjectID: next.Workspace.ID}}, true, false)
}

func TestPairingSaveFailureDeniesActions(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w := workspace(t)
	openFolder(t, w)
	store := NewPairingStore(t.TempDir())
	// Force marker creation to fail without touching the system keychain.
	store.file = t.TempDir()
	navigate := func(context.Context, string, string) error { return nil }
	m := NewManager(w, navigate, false, func() (net.Listener, error) { return net.Listen("tcp4", "127.0.0.1:0") }, store)
	defer m.Close()
	m.ConfigureChat(app.NewChats(w, nil), phoneAI{})
	if m.Start(ctx, "").State != "waiting" {
		t.Fatal("missing invitation")
	}
	m.mu.Lock()
	g := m.current
	m.mu.Unlock()
	s, err := NewSession(w, navigate)
	if err != nil {
		t.Fatal(err)
	}
	s.access = g.access
	answer := m.dispatch(g, s, ctx, []byte(`{"op":"list"}`))
	if string(answer) != string(failure("unavailable")) || m.Status().State != "error" || s.allowed() {
		t.Fatal("failed pairing granted access")
	}
}

type fakeTunnelHandle struct {
	endpoint    string
	metricsAddr string
	readyFn     func(context.Context) bool
	done        chan struct{}
	closeOnce   sync.Once
	mu          sync.Mutex
	err         error
}

func newFakeTunnelHandle(endpoint string) *fakeTunnelHandle {
	return &fakeTunnelHandle{endpoint: endpoint, done: make(chan struct{})}
}

func (f *fakeTunnelHandle) Endpoint() string    { return f.endpoint }
func (f *fakeTunnelHandle) MetricsAddr() string { return f.metricsAddr }
func (f *fakeTunnelHandle) Ready(ctx context.Context) bool {
	select {
	case <-f.done:
		return false
	default:
	}
	if f.readyFn != nil {
		return f.readyFn(ctx)
	}
	return true
}
func (f *fakeTunnelHandle) Done() <-chan struct{} { return f.done }
func (f *fakeTunnelHandle) Err() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.err
}
func (f *fakeTunnelHandle) crash(err error) {
	f.mu.Lock()
	if f.err == nil {
		f.err = err
	}
	f.mu.Unlock()
	f.closeOnce.Do(func() { close(f.done) })
}
func (f *fakeTunnelHandle) Close() error {
	f.closeOnce.Do(func() { close(f.done) })
	return nil
}

func waitStatus(t *testing.T, m *Manager, timeout time.Duration, pred func(Status) bool) Status {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		st := m.Status()
		if pred(st) {
			return st
		}
		time.Sleep(10 * time.Millisecond)
	}
	st := m.Status()
	t.Fatalf("timed out waiting for status condition; last status = %+v", st)
	return st
}

func pickFreePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	_ = l.Close()
	return port
}

func TestCloudflareQuickTunnelEndToEndAndCrash(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	w := workspace(t)
	f := openFolder(t, w)
	store := NewPairingStore(t.TempDir())
	m := NewManager(w, func(context.Context, string, string) error { return nil }, false, nil, store)
	defer m.Close()

	var handle *fakeTunnelHandle
	startGate := make(chan struct{})
	m.CloudflaredChecker = func(context.Context) CloudflaredStatus {
		return CloudflaredStatus{Available: true, Version: "cloudflared 2025.4.0"}
	}
	m.TunnelStarter = func(tctx context.Context, spec TunnelSpec) (TunnelHandle, error) {
		if spec.Mode != ModeCloudflareQuick || !strings.HasPrefix(spec.LocalURL, "http://127.0.0.1:") {
			return nil, fmt.Errorf("unexpected spec: %+v", spec)
		}
		select {
		case <-startGate:
		case <-tctx.Done():
			return nil, tctx.Err()
		}
		handle = newFakeTunnelHandle("wss://quick-test.trycloudflare.com")
		return handle, nil
	}

	st := m.StartWithOptions(ctx, StartOptions{Mode: ModeCloudflareQuick})
	if st.State != "starting" || st.Mode != ModeCloudflareQuick || !st.Ephemeral || st.LocalPort == 0 {
		t.Fatalf("expected non-blocking starting status, got %+v", st)
	}
	close(startGate)

	waiting := waitStatus(t, m, 3*time.Second, func(s Status) bool { return s.State == "waiting" })
	if waiting.Endpoint != "wss://quick-test.trycloudflare.com" || waiting.QR == "" || !waiting.Ephemeral {
		t.Fatalf("unexpected waiting status: %+v", waiting)
	}

	m.mu.Lock()
	initialKey := m.current.pairing.Key
	localPort := m.current.pairing.LocalPort
	m.mu.Unlock()

	// Dial the local loopback listener (simulating cloudflared forwarding to 127.0.0.1:<localPort>).
	localEndpoint := fmt.Sprintf("ws://127.0.0.1:%d", localPort)
	var phone *transporttest.Phone
	for ctx.Err() == nil {
		p, err := transporttest.Dial(ctx, localEndpoint, initialKey)
		if err == nil {
			phone = p
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if phone == nil {
		t.Fatal("failed to connect to Quick Tunnel loopback listener")
	}
	defer phone.Close()

	reply, err := phone.Request(ctx, []byte(`{"op":"list"}`))
	var res struct {
		OK        bool
		ProjectID string
		ResumeKey string
	}
	if err != nil || json.Unmarshal(reply, &res) != nil || !res.OK || res.ProjectID != f.Workspace.ID || res.ResumeKey == "" {
		t.Fatalf("unexpected list reply: err=%v body=%s", err, reply)
	}
	connected := waitStatus(t, m, 2*time.Second, func(s Status) bool { return s.State == "connected" })
	if !connected.Ephemeral || connected.Mode != ModeCloudflareQuick {
		t.Fatalf("unexpected connected status: %+v", connected)
	}
	// Quick Tunnel MUST NEVER be persisted to PairingStore.
	if saved, err := store.load(); err != nil || saved != nil {
		t.Fatalf("Quick Tunnel was unexpectedly persisted: saved=%+v err=%v", saved, err)
	}

	// Simulate unexpected cloudflared crash -> transitions cleanly to error.
	handle.crash(errors.New("cloudflared exited"))
	errored := waitStatus(t, m, 3*time.Second, func(s Status) bool { return s.State == "error" })
	if !strings.Contains(errored.Error, "Temporary Cloudflare Tunnel ended") {
		t.Fatalf("unexpected crash error: %+v", errored)
	}
}

func TestCloudflareCancelWhileStarting(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	w := workspace(t)
	openFolder(t, w)
	m := NewManager(w, func(context.Context, string, string) error { return nil }, false, nil, NewPairingStore(t.TempDir()))
	defer m.Close()

	cancelled := make(chan struct{})
	m.CloudflaredChecker = func(context.Context) CloudflaredStatus {
		return CloudflaredStatus{Available: true}
	}
	m.TunnelStarter = func(tctx context.Context, _ TunnelSpec) (TunnelHandle, error) {
		<-tctx.Done()
		close(cancelled)
		return nil, tctx.Err()
	}

	st := m.StartWithOptions(ctx, StartOptions{Mode: ModeCloudflareQuick})
	if st.State != "starting" {
		t.Fatalf("expected starting, got %+v", st)
	}
	if stopped := m.Stop(); stopped.State != "off" {
		t.Fatalf("Stop during starting failed: %+v", stopped)
	}
	select {
	case <-cancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("Stop did not cancel in-flight TunnelStarter context")
	}
}

func TestCloudflareNamedTunnelPersistRestoreCrashRecoveryAndRevoke(t *testing.T) {
	// Mutates package-global namedTunnelBackoffs; must not run in parallel with
	// other tests that read or override namedTunnelBackoffs.
	origBackoffs := namedTunnelBackoffs
	namedTunnelBackoffs = []time.Duration{20 * time.Millisecond, 40 * time.Millisecond}
	t.Cleanup(func() { namedTunnelBackoffs = origBackoffs })

	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()

	w := workspace(t)
	f := openFolder(t, w)
	store := NewPairingStore(t.TempDir())
	port := pickFreePort(t)
	const tunnelSecret = "cf-named-tunnel-secret-token-xyz"

	var (
		mu      sync.Mutex
		handles []*fakeTunnelHandle
		starts  atomic.Int32
	)
	newMgr := func() *Manager {
		m := NewManager(w, func(context.Context, string, string) error { return nil }, false, nil, store)
		m.CloudflaredChecker = func(context.Context) CloudflaredStatus {
			return CloudflaredStatus{Available: true, Version: "cloudflared 2025.4.0"}
		}
		m.TunnelStarter = func(_ context.Context, spec TunnelSpec) (TunnelHandle, error) {
			if spec.Mode != ModeCloudflareNamed || spec.Hostname != "wss://edzet.example.com" || spec.Token != tunnelSecret {
				return nil, fmt.Errorf("unexpected named spec: %+v", spec)
			}
			starts.Add(1)
			h := newFakeTunnelHandle("wss://edzet.example.com")
			mu.Lock()
			handles = append(handles, h)
			mu.Unlock()
			return h, nil
		}
		return m
	}

	m := newMgr()
	st := m.StartWithOptions(ctx, StartOptions{
		Mode:        ModeCloudflareNamed,
		Hostname:    "edzet.example.com",
		TunnelToken: tunnelSecret,
		LocalPort:   port,
	})
	if st.State != "starting" || st.Mode != ModeCloudflareNamed || st.LocalPort != port || st.Ephemeral {
		t.Fatalf("unexpected starting status: %+v", st)
	}
	waitStatus(t, m, 3*time.Second, func(s Status) bool { return s.State == "waiting" })

	m.mu.Lock()
	initialKey := m.current.pairing.Key
	m.mu.Unlock()

	localEndpoint := fmt.Sprintf("ws://127.0.0.1:%d", port)
	var phone *transporttest.Phone
	for ctx.Err() == nil {
		p, err := transporttest.Dial(ctx, localEndpoint, initialKey)
		if err == nil {
			phone = p
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if phone == nil {
		t.Fatal("failed to connect to Named Tunnel loopback listener")
	}

	reply, err := phone.Request(ctx, []byte(`{"op":"list"}`))
	var res struct {
		OK        bool
		ProjectID string
		ResumeKey string
	}
	if err != nil || json.Unmarshal(reply, &res) != nil || !res.OK || res.ProjectID != f.Workspace.ID {
		t.Fatalf("initial named tunnel list failed: err=%v body=%s", err, reply)
	}
	rawKey, err := base64.RawURLEncoding.DecodeString(res.ResumeKey)
	if err != nil || len(rawKey) != 32 {
		t.Fatalf("invalid resumeKey: %v", err)
	}
	resumeKey := [32]byte(rawKey)
	waitStatus(t, m, 2*time.Second, func(s Status) bool { return s.State == "connected" })

	// Verify marker file NEVER contains the token, while keychain PairingStore persisted it.
	markerData, err := os.ReadFile(store.file)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(markerData), tunnelSecret) {
		t.Fatal("tunnel token leaked into workspace marker file")
	}
	saved, err := store.load()
	if err != nil || saved == nil || saved.Mode != ModeCloudflareNamed || saved.TunnelToken != tunnelSecret || saved.LocalPort != port {
		t.Fatalf("persisted named pairing mismatch: %+v err=%v", saved, err)
	}

	// Disconnect phone and simulate cloudflared crash -> disconnected -> backoff restart -> paired.
	phone.Close()
	waitStatus(t, m, 2*time.Second, func(s Status) bool { return s.State == "paired" })

	mu.Lock()
	firstHandle := handles[0]
	mu.Unlock()
	firstHandle.crash(errors.New("transient network drop"))

	waitStatus(t, m, 5*time.Second, func(s Status) bool { return starts.Load() >= 2 && s.State == "paired" })

	// Restart Manager and verify Restore() restarts Named Tunnel and accepts resumeKey.
	m.Close()
	m2 := newMgr()
	defer m2.Close()
	m2.Restore(ctx)
	waitStatus(t, m2, 3*time.Second, func(s Status) bool { return s.State == "paired" && s.Mode == ModeCloudflareNamed && s.LocalPort == port })

	var phone2 *transporttest.Phone
	for ctx.Err() == nil {
		p, err := transporttest.Dial(ctx, localEndpoint, resumeKey)
		if err == nil {
			phone2 = p
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if phone2 == nil {
		t.Fatal("failed to reconnect with resumeKey after Restore")
	}
	defer phone2.Close()
	reply2, err := phone2.Request(ctx, []byte(`{"op":"list"}`))
	if err != nil || !strings.Contains(string(reply2), `"ok":true`) {
		t.Fatalf("restored list failed: err=%v body=%s", err, reply2)
	}

	// FolderOpened to another project must keep the named tunnel paired and update Project.
	nextFolder := openFolder(t, w)
	m2.FolderOpened(ctx)
	if st := m2.Status(); (st.State != "connected" && st.State != "paired") || st.Project != nextFolder.Workspace.Name {
		t.Fatalf("FolderOpened did not preserve named tunnel or update project: %+v", st)
	}
	if loaded, err := store.load(); err != nil || loaded == nil {
		t.Fatalf("FolderOpened unexpectedly revoked named tunnel pairing: %+v err=%v", loaded, err)
	}
	// Explicit Stop revokes the persisted token.
	if m2.Stop().State != "off" {
		t.Fatalf("Stop did not stop named tunnel: %+v", m2.Status())
	}
	if loaded, err := store.load(); err != nil || loaded != nil {
		t.Fatalf("Stop did not revoke named tunnel pairing: %+v err=%v", loaded, err)
	}
}

func TestStartWithOptionsAllowsNoOpenProject(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	w := workspace(t)
	m := NewManager(w, func(context.Context, string, string) error { return nil }, false,
		func() (net.Listener, error) { return net.Listen("tcp4", "127.0.0.1:0") }, NewPairingStore(t.TempDir()))
	defer m.Close()

	st := m.StartWithOptions(ctx, StartOptions{Mode: ModeLocal})
	if st.State != "waiting" || st.Project != "" || st.QR == "" {
		t.Fatalf("expected waiting with no open project, got %+v", st)
	}
	m.mu.Lock()
	p := m.current.pairing
	m.mu.Unlock()

	var phone *transporttest.Phone
	for ctx.Err() == nil {
		c, err := transporttest.Dial(ctx, p.Endpoint, p.Key)
		if err == nil {
			phone = c
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if phone == nil {
		t.Fatal("failed to dial local listener with no open project")
	}
	defer phone.Close()

	reply, err := phone.Request(ctx, []byte(`{"op":"list","caps":["projects"]}`))
	var res struct {
		OK          bool
		NoProject   bool
		ProjectID   string
		ProjectName string
		Rev         string
		ResumeKey   string
		Caps        []string
	}
	if err != nil || json.Unmarshal(reply, &res) != nil || !res.OK || !res.NoProject || res.ProjectID != "" || res.ProjectName != "" || res.Rev == "" || res.ResumeKey == "" {
		t.Fatalf("unexpected noProject list reply: err=%v body=%s", err, reply)
	}
	if st := m.Status(); st.State != "connected" || st.Project != "" {
		t.Fatalf("expected connected status with empty project, got %+v", st)
	}
	// Repeating list with matching rev returns unchanged: true.
	reply2, err := phone.Request(ctx, encode(command{request: request{Op: "list"}, Rev: res.Rev}))
	if err != nil || !strings.Contains(string(reply2), `"unchanged":true`) {
		t.Fatalf("expected unchanged for noProject list, got err=%v body=%s", err, reply2)
	}
}

func TestRelayDialErrorSurfacedWhileWaiting(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	w := workspace(t)
	openFolder(t, w)
	m := NewManager(w, func(context.Context, string, string) error { return nil }, false, nil, NewPairingStore(t.TempDir()))
	defer m.Close()

	// Pick an unbound loopback port so dialing fails immediately with connection refused.
	deadPort := pickFreePort(t)
	st := m.Start(ctx, fmt.Sprintf("wss://127.0.0.1:%d", deadPort))
	if st.State != "waiting" || st.Mode != ModeRelay {
		t.Fatalf("expected waiting relay status, got %+v", st)
	}
	// Dial failure must surface in Status.Error instead of silently staying empty forever.
	withErr := waitStatus(t, m, 3*time.Second, func(s Status) bool {
		return s.State == "waiting" && strings.Contains(s.Error, "Could not reach relay")
	})
	if withErr.Error == "" {
		t.Fatal("expected relay dial error diagnostic")
	}
}
