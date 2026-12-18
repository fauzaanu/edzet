package remote

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net"
	"os"
	"runtime"
	"testing"
	"time"

	"edzet/internal/app"
	"edzet/internal/remote/transport/transporttest"
	"edzet/internal/store"
)

func TestResumeAcrossRestart(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	dir := t.TempDir()
	credentials := NewPairingStore(dir)
	listen := func() (net.Listener, error) { return net.Listen("tcp4", "127.0.0.1:0") }
	navigate := func(context.Context, string, string) error { t.Error("unexpected navigation"); return nil }
	start := func() (*app.Workspace, *Manager, func()) {
		db, err := store.Open(ctx, dir)
		if err != nil {
			t.Fatal(err)
		}
		w := app.NewWorkspace(db, nil)
		m := NewManager(w, navigate, false, listen, credentials)
		return w, m, func() { m.Close(); db.Close() }
	}
	w, m, shutdown := start()
	defer func() { shutdown() }()
	folder := openFolder(t, w)
	if m.Start(ctx, "").State != "waiting" {
		t.Fatal("missing invitation")
	}
	m.mu.Lock()
	initial := m.current.pairing
	m.mu.Unlock()
	dial := func(key [32]byte) *transporttest.Phone {
		t.Helper()
		for ctx.Err() == nil {
			phone, err := transporttest.Dial(ctx, initial.Endpoint, key)
			if err == nil {
				return phone
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("phone could not connect")
		return nil
	}
	list := func(phone *transporttest.Phone) string {
		t.Helper()
		reply, err := phone.Request(ctx, []byte(`{"op":"list"}`))
		var result struct {
			OK                   bool
			ProjectID, ResumeKey string
		}
		if err != nil || json.Unmarshal(reply, &result) != nil || !result.OK || result.ProjectID != folder.Workspace.ID || m.Status().State != "connected" || m.Status().QR != "" {
			t.Fatal("invalid project listing")
		}
		return result.ResumeKey
	}
	disconnect := func(phone *transporttest.Phone) {
		t.Helper()
		phone.Close()
		for m.Status().State == "connected" && ctx.Err() == nil {
			time.Sleep(time.Millisecond)
		}
		if m.Status().State != "paired" {
			t.Fatal("disconnect lost pairing")
		}
	}
	phone := dial(initial.Key)
	raw, err := base64.RawURLEncoding.DecodeString(list(phone))
	if err != nil || len(raw) != 32 || [32]byte(raw) == initial.Key {
		t.Fatal("missing or reused resume credential")
	}
	key := [32]byte(raw)
	disconnect(phone)
	if other, err := transporttest.Dial(ctx, initial.Endpoint, initial.Key); err == nil {
		other.Close()
		t.Fatal("used QR still accepted")
	}
	phone = dial(key)
	if list(phone) != "" {
		t.Fatal("resume credential sent twice")
	}
	disconnect(phone)
	shutdown()
	w, m, shutdown = start()
	t.Setenv("EDZET_VAULT_DIR", folder.Path)
	if err := w.InitVault(ctx); err != nil {
		t.Fatal(err)
	}
	m.Restore(ctx)
	phone = dial(key)
	defer phone.Close()
	if list(phone) != "" {
		t.Fatal("unexpected bootstrap after restart")
	}
	if m.Stop().State != "off" {
		t.Fatal("unpair failed")
	}
	if _, err := phone.Request(ctx, []byte(`{"op":"list"}`)); err == nil {
		t.Fatal("unpair left connection active")
	}
	m.Restore(ctx)
	if m.Status().State != "off" {
		t.Fatal("unpaired phone restored")
	}
	if _, err := os.Stat(credentials.file); !os.IsNotExist(err) {
		t.Fatal("unpair left a restore marker")
	}
}

func TestRestoreDeviceScopedAcrossProjectsAndNoProject(t *testing.T) {
	ctx := t.Context()
	// Legacy entry with Project/Path restores cleanly even when a different project is open.
	w := workspace(t)
	other := openFolder(t, w)
	current := openFolder(t, w)
	for _, tc := range []struct {
		name string
		p    pairing
	}{
		{
			name: "legacy-mismatched-project",
			p:    pairing{Mode: ModeLocal, Project: other.Workspace.ID, Path: other.Path, Endpoint: "ws://127.0.0.1:12345", Key: [32]byte{1}},
		},
		{
			name: "device-scoped-without-project-or-path",
			p:    pairing{Mode: ModeLocal, Endpoint: "ws://127.0.0.1:12346", Key: [32]byte{2}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			credentials := NewPairingStore(t.TempDir())
			if err := credentials.save(tc.p); err != nil {
				t.Fatal(err)
			}
			m := NewManager(w, func(context.Context, string, string) error { return nil }, false, nil, credentials)
			defer m.Close()
			m.Restore(ctx)
			st := m.Status()
			if st.State != "paired" && st.State != "disconnected" {
				t.Fatalf("did not restore device-scoped pairing: %+v", st)
			}
			if st.Project != current.Workspace.Name {
				t.Fatalf("Status.Project = %q, want %q", st.Project, current.Workspace.Name)
			}
		})
	}

	// Device-scoped entry also restores cleanly when NO project is open.
	emptyWS := workspace(t)
	credentials := NewPairingStore(t.TempDir())
	if err := credentials.save(pairing{
		Mode:     ModeLocal,
		Endpoint: "ws://127.0.0.1:12347",
		Key:      [32]byte{3},
	}); err != nil {
		t.Fatal(err)
	}
	m := NewManager(emptyWS, func(context.Context, string, string) error { return nil }, false, nil, credentials)
	defer m.Close()
	m.Restore(ctx)
	st := m.Status()
	if st.State != "paired" && st.State != "disconnected" {
		t.Fatalf("did not restore with no project open: %+v", st)
	}
	if st.Project != "" {
		t.Fatalf("expected empty project name with no open folder, got %q", st.Project)
	}
}

func TestFolderOpenedPreservesGrantUpdatesProjectAndClearsCaches(t *testing.T) {
	w := workspace(t)
	f := openFolder(t, w)
	m := NewManager(w, func(context.Context, string, string) error { return nil }, false, func() (net.Listener, error) { return net.Listen("tcp4", "127.0.0.1:0") }, NewPairingStore(t.TempDir()))
	defer m.Close()
	m.ConfigureChat(app.NewChats(w, nil), &slowPhoneAI{cancelled: make(chan string, 4)})
	ctx := t.Context()
	status := m.Start(ctx, "")
	if status.State != "waiting" || status.Project != f.Workspace.Name {
		t.Fatalf("unexpected initial status: %+v", status)
	}
	m.mu.Lock()
	sess := m.current.session
	acc := m.current.access
	m.mu.Unlock()
	acc.enabled.Store(true)
	acc.mu.Lock()
	acc.runs["thread-1"] = "run-1"
	acc.upload = &chatUpload{token: "tok", timer: time.AfterFunc(time.Minute, func() {})}
	acc.mu.Unlock()
	sess.getCache().Put(metricCacheKey{projectID: f.Workspace.ID, docID: "d1", version: 1}, "1 word", 16)

	if _, err := w.OpenFolder(ctx, f.Path); err != nil {
		t.Fatal(err)
	}
	m.FolderOpened(ctx)
	if m.Status().State != "waiting" || sess.getCache().Size() == 0 {
		t.Fatal("same folder unexpectedly reset state")
	}

	next := openFolder(t, w)
	m.FolderOpened(ctx)
	after := m.Status()
	if after.State != "waiting" || after.Project != next.Workspace.Name {
		t.Fatalf("folder switch did not preserve grant or update project: %+v", after)
	}
	if sess.getCache().Size() != 0 {
		t.Fatal("render cache was not cleared on folder switch")
	}
	acc.mu.Lock()
	defer acc.mu.Unlock()
	if acc.upload != nil {
		t.Fatal("transient staged upload was not cleared on folder switch")
	}
	if acc.runs["thread-1"] != "run-1" || !acc.enabled.Load() {
		t.Fatal("active chat run or grant was lost on folder switch")
	}
}

func TestUnreadablePairingRequiresUnpair(t *testing.T) {
	w := workspace(t)
	openFolder(t, w)
	credentials := NewPairingStore(t.TempDir())
	if err := os.WriteFile(credentials.file, []byte("missing"), 0600); err != nil {
		t.Fatal(err)
	}
	m := NewManager(w, func(context.Context, string, string) error { return nil }, false, nil, credentials)
	defer m.Close()
	m.Restore(t.Context())
	if status := m.Start(t.Context(), ""); status.State != "disconnected" || status.Error == "" || status.QR != "" {
		t.Fatal("missing credential did not fail closed")
	}
	if m.Stop().State != "off" {
		t.Fatal("could not clear stale pairing")
	}
}

func TestPairingStoreOverwritesStaleMarkerAndCleansOrphan(t *testing.T) {
	store := NewPairingStore(t.TempDir())
	p1 := pairing{
		Mode:        ModeCloudflareNamed,
		Project:     "proj-1",
		Path:        "/tmp/p1",
		Endpoint:    "wss://first.example.com",
		Key:         [32]byte{1},
		LocalPort:   18787,
		TunnelToken: "secret-token-one",
	}
	if err := store.save(p1); err != nil {
		t.Fatalf("first save failed: %v", err)
	}
	oldRef, err := os.ReadFile(store.file)
	if err != nil {
		t.Fatal(err)
	}
	// Verify marker file NEVER contains the tunnel token.
	if string(oldRef) == "" || string(oldRef) == p1.TunnelToken {
		t.Fatal("marker file unexpected")
	}

	// Second save without prior revoke MUST succeed (regression test for O_EXCL lockout bug).
	p2 := pairing{
		Mode:        ModeCloudflareNamed,
		Project:     "proj-2",
		Path:        "/tmp/p2",
		Endpoint:    "wss://second.example.com",
		Key:         [32]byte{2},
		LocalPort:   18888,
		TunnelToken: "secret-token-two",
	}
	if err := store.save(p2); err != nil {
		t.Fatalf("second save over existing marker failed: %v", err)
	}
	markerContent, err := os.ReadFile(store.file)
	if err != nil {
		t.Fatal(err)
	}
	if string(markerContent) == string(oldRef) {
		t.Fatal("marker was not rotated")
	}
	info, err := os.Stat(store.file)
	if err != nil {
		t.Fatalf("stat marker: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("marker permissions = %v, want 0600", info.Mode().Perm())
	}
	// Old keychain secret must have been cleaned up.
	if _, err := store.backend.Get(remoteService, string(oldRef)); err == nil {
		t.Fatal("orphaned keychain entry was not deleted")
	}
	loaded, err := store.load()
	if err != nil || loaded == nil || loaded.Endpoint != p2.Endpoint || loaded.TunnelToken != p2.TunnelToken || loaded.LocalPort != p2.LocalPort {
		t.Fatalf("loaded mismatch: %+v, err=%v", loaded, err)
	}
}

func TestRestoreRevokesUnexpectedQuickTunnelPairing(t *testing.T) {
	w := workspace(t)
	f := openFolder(t, w)
	credentials := NewPairingStore(t.TempDir())
	if err := credentials.save(pairing{
		Mode:     ModeCloudflareQuick,
		Project:  f.Workspace.ID,
		Path:     f.Path,
		Endpoint: "wss://ephemeral.trycloudflare.com",
		Key:      [32]byte{9},
	}); err != nil {
		t.Fatal(err)
	}
	m := NewManager(w, func(context.Context, string, string) error { return nil }, false, nil, credentials)
	defer m.Close()
	m.Restore(t.Context())
	if m.Status().State != "off" {
		t.Fatalf("unexpectedly restored quick tunnel: %+v", m.Status())
	}
	if saved, err := credentials.load(); err != nil || saved != nil {
		t.Fatalf("quick tunnel pairing was not revoked: saved=%+v err=%v", saved, err)
	}
}
