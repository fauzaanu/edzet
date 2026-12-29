package main

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"edzet/internal/app"
	"edzet/internal/desktop/rpc"
	"edzet/internal/model"
	"edzet/internal/remote"
	"edzet/internal/store"
)

// navigationBus exercises the desktop RPC event bus without launching a native window.
type navigationBus struct {
	mu        sync.RWMutex
	nextID    atomic.Uint64
	listeners map[string][]struct {
		id uint64
		fn func(rpc.Event)
	}
	onEmit func(rpc.Event)
}

func newNavigationBus(onEmit func(rpc.Event)) *navigationBus {
	return &navigationBus{
		listeners: make(map[string][]struct {
			id uint64
			fn func(rpc.Event)
		}),
		onEmit: onEmit,
	}
}

func (b *navigationBus) On(name string, fn func(rpc.Event)) func() {
	id := b.nextID.Add(1)
	b.mu.Lock()
	b.listeners[name] = append(b.listeners[name], struct {
		id uint64
		fn func(rpc.Event)
	}{id: id, fn: fn})
	b.mu.Unlock()
	return func() {
		b.mu.Lock()
		list := b.listeners[name]
		for i, item := range list {
			if item.id == id {
				list = append(list[:i], list[i+1:]...)
				break
			}
		}
		if len(list) == 0 {
			delete(b.listeners, name)
		} else {
			b.listeners[name] = list
		}
		b.mu.Unlock()
	}
}

func (b *navigationBus) Dispatch(ev rpc.Event) {
	b.mu.RLock()
	src := b.listeners[ev.Name]
	var snapshot []func(rpc.Event)
	if len(src) > 0 {
		snapshot = make([]func(rpc.Event), len(src))
		for i, item := range src {
			snapshot[i] = item.fn
		}
	}
	b.mu.RUnlock()
	for _, fn := range snapshot {
		fn(ev)
	}
}

func (b *navigationBus) Emit(name string, data ...any) bool {
	var payload any
	if len(data) == 1 {
		payload = data[0]
	} else if len(data) > 1 {
		payload = data
	}
	ev := rpc.Event{Name: name, Data: payload}
	b.Dispatch(ev)
	if b.onEmit != nil {
		b.onEmit(ev)
	}
	return false
}

func TestRemoteNavigationRequiresMatchingAcknowledgement(t *testing.T) {
	for _, opened := range []bool{true, false} {
		requests := make(chan map[string]any, 1)
		bus := newNavigationBus(func(event rpc.Event) {
			if event.Name == "remote:open" {
				requests <- event.Data.(map[string]any)
			}
		})
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		done := make(chan error, 1)
		go func() { done <- navigateRemote(ctx, bus, "project", "file") }()
		var request map[string]any
		select {
		case request = <-requests:
		case err := <-done:
			t.Fatalf("no request: %v", err)
		}
		if request["projectId"] != "project" || request["documentId"] != "file" || request["requestId"] == "" || request["expiresAt"].(int64) <= time.Now().UnixMilli() {
			t.Fatal("invalid desktop request")
		}
		ack := map[string]any{"requestId": request["requestId"], "projectId": "project", "documentId": "file", "opened": !opened}
		bus.Emit("remote:opened", maps.Clone(ack)) // not from a window
		send := func(data any) {
			t.Helper()
			bus.Dispatch(rpc.Event{Name: "remote:opened", Sender: "main", Data: data})
		}
		for _, field := range []string{"requestId", "projectId", "documentId", "opened"} {
			wrong := maps.Clone(ack)
			wrong[field] = "wrong"
			send(wrong)
		}
		ack["opened"] = opened
		send(ack)
		if err := <-done; (err == nil) != opened || errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("opened=%v: %v", opened, err)
		}
	}
}

func TestRemoteNavigationCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	events := make(chan rpc.Event, 2)
	bus := newNavigationBus(func(event rpc.Event) {
		events <- event
		cancel()
	})
	if err := navigateRemote(ctx, bus, "project", "file"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled request returned %v", err)
	}
	request := <-events
	select {
	case event := <-events:
		if event.Name != "remote:cancel" || event.Data != request.Data.(map[string]any)["requestId"] {
			t.Fatal("wrong cancellation")
		}
	case <-time.After(time.Second):
		t.Fatal("no cancellation")
	}
}

func TestSwitchProjectRemoteHandshake(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	db, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	domain := app.NewWorkspace(db, nil)
	firstPath := t.TempDir()
	secondPath := t.TempDir()
	firstOpened, err := domain.OpenFolder(ctx, firstPath)
	if err != nil {
		t.Fatal(err)
	}
	secondCanon, err := filepath.EvalSymlinks(secondPath)
	if err != nil {
		secondCanon = secondPath
	}

	// 1. Vetoed prepareSwitch returns remote.ErrSwitchBlocked and never opens target folder.
	t.Run("vetoed", func(t *testing.T) {
		var bus *navigationBus
		bus = newNavigationBus(func(event rpc.Event) {
			if event.Name == "remote:prepareSwitch" {
				payload := event.Data.(map[string]any)
				raw, _ := json.Marshal(payload)
				if strings.Contains(string(raw), secondPath) {
					t.Errorf("prepareSwitch leaked host path: %s", raw)
				}
				bus.Dispatch(rpc.Event{
					Name:   "remote:switchPrepared",
					Sender: "main",
					Data:   map[string]any{"requestId": payload["requestId"], "ready": false},
				})
			}
		})
		if _, err := switchProjectRemote(ctx, bus, domain, secondPath); !errors.Is(err, remote.ErrSwitchBlocked) {
			t.Fatalf("expected ErrSwitchBlocked, got %v", err)
		}
		if cur, _, ok := domain.ActiveProjectSnapshot(); !ok || cur != firstOpened.Path {
			t.Fatalf("vetoed switch changed active folder to %q", cur)
		}
	})

	// 2. Successful prepare -> OpenFolder -> projectSwitched -> projectSwitchDone (zero host paths).
	t.Run("success", func(t *testing.T) {
		var bus *navigationBus
		sawSwitched := make(chan string, 1)
		bus = newNavigationBus(func(event rpc.Event) {
			switch event.Name {
			case "remote:prepareSwitch":
				payload := event.Data.(map[string]any)
				// Unauthenticated sender (empty) must be ignored.
				bus.Dispatch(rpc.Event{
					Name: "remote:switchPrepared",
					Data: map[string]any{"requestId": payload["requestId"], "ready": false},
				})
				bus.Dispatch(rpc.Event{
					Name:   "remote:switchPrepared",
					Sender: "main",
					Data:   map[string]any{"requestId": payload["requestId"], "ready": true},
				})
			case "remote:projectSwitched":
				payload := event.Data.(map[string]any)
				raw, _ := json.Marshal(payload)
				if strings.Contains(string(raw), secondPath) || strings.Contains(string(raw), firstPath) {
					t.Errorf("projectSwitched leaked host path: %s", raw)
				}
				projID, _ := payload["projectId"].(string)
				sawSwitched <- projID
				bus.Dispatch(rpc.Event{
					Name:   "remote:projectSwitchDone",
					Sender: "main",
					Data:   map[string]any{"requestId": payload["requestId"], "projectId": projID},
				})
			}
		})
		opened, err := switchProjectRemote(ctx, bus, domain, secondPath)
		if err != nil {
			t.Fatalf("switchProjectRemote failed: %v", err)
		}
		if opened.Path != secondCanon || opened.Workspace.ID == "" {
			t.Fatalf("unexpected opened folder: %+v", opened)
		}
		select {
		case gotID := <-sawSwitched:
			if gotID != opened.Workspace.ID {
				t.Fatalf("projectSwitched projectId = %q, want %q", gotID, opened.Workspace.ID)
			}
		case <-time.After(time.Second):
			t.Fatal("missing remote:projectSwitched event")
		}
	})

	// 3. Cancelled context emits remote:cancel for prepareSwitch.
	t.Run("cancelled", func(t *testing.T) {
		cctx, ccancel := context.WithCancel(t.Context())
		events := make(chan rpc.Event, 2)
		bus := newNavigationBus(func(event rpc.Event) {
			events <- event
			if event.Name == "remote:prepareSwitch" {
				ccancel()
			}
		})
		var zero model.OpenFolder
		if got, err := switchProjectRemote(cctx, bus, domain, firstPath); !errors.Is(err, context.Canceled) || got != zero {
			t.Fatalf("expected context.Canceled, got folder=%+v err=%v", got, err)
		}
		req := <-events
		select {
		case ev := <-events:
			if ev.Name != "remote:cancel" || ev.Data != req.Data.(map[string]any)["requestId"] {
				t.Fatalf("unexpected cancel event: %+v", ev)
			}
		case <-time.After(time.Second):
			t.Fatal("missing remote:cancel event")
		}
	})
}
