package remote

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"

	"edzet/internal/app"
	"edzet/internal/remote/transport/transporttest"
)

func TestPairingLifecycle(t *testing.T) {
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
	s, err := NewSession(ctx, w, f.Path, navigate)
	if err != nil {
		t.Fatal(err)
	}
	m.dispatch(g, s, ctx, []byte(`{"op":"list"}`))
	if m.Status().State != "expired" || m.Status().QR != "" {
		t.Fatal("expired grant accepted")
	}
}

func TestPairedActionsBoundToLiveProject(t *testing.T) {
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
	openFolder(t, w)
	if _, err := w.DuplicateProjectDocument(ctx, p, docs[0].ID, docs[0].Version); err == nil {
		t.Fatal("duplicated a file in an inactive project")
	}
	call(list, false, false)
	call(threads, false, false)
	call(create, false, false)
	m.FolderOpened(ctx)
	if m.Status().State != "off" || life == nil || life.Err() == nil || access.permission() != nil {
		t.Fatal("project switch retained grant")
	}
}

func TestPairingSaveFailureDeniesActions(t *testing.T) {
	ctx := t.Context()
	w := workspace(t)
	f := openFolder(t, w)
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
	s, err := NewSession(ctx, w, f.Path, navigate)
	if err != nil {
		t.Fatal(err)
	}
	s.access = g.access
	answer := m.dispatch(g, s, ctx, []byte(`{"op":"list"}`))
	if string(answer) != string(failure("unavailable")) || m.Status().State != "error" || s.allowed() {
		t.Fatal("failed pairing granted access")
	}
}
