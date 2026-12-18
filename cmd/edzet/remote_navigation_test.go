//go:build (darwin && cgo) || windows || (linux && (cgo || purego))

package main

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"edzet/internal/app"
	"edzet/internal/model"
	"edzet/internal/remote"
	"edzet/internal/store"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// Exercise the Wails event processor without launching a native window.
type navigationBus struct {
	*application.EventProcessor
}

func (b navigationBus) Emit(name string, data ...any) bool {
	return b.EventProcessor.Emit(&application.CustomEvent{Name: name, Data: data[0]}) != nil
}

func TestRemoteNavigationRequiresMatchingAcknowledgement(t *testing.T) {
	for _, opened := range []bool{true, false} {
		requests := make(chan map[string]any, 1)
		bus := navigationBus{application.NewWailsEventProcessor(func(event *application.CustomEvent) {
			if event.Name == "remote:open" {
				requests <- event.Data.(map[string]any)
			}
		})}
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
			if err := bus.EventProcessor.Emit(&application.CustomEvent{Name: "remote:opened", Sender: "main", Data: data}); err != nil {
				t.Fatal(err)
			}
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
	events := make(chan *application.CustomEvent, 2)
	bus := navigationBus{application.NewWailsEventProcessor(func(event *application.CustomEvent) {
		events <- event
		cancel()
	})}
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
		var bus navigationBus
		bus = navigationBus{application.NewWailsEventProcessor(func(event *application.CustomEvent) {
			if event.Name == "remote:prepareSwitch" {
				payload := event.Data.(map[string]any)
				raw, _ := json.Marshal(payload)
				if strings.Contains(string(raw), secondPath) {
					t.Errorf("prepareSwitch leaked host path: %s", raw)
				}
				_ = bus.EventProcessor.Emit(&application.CustomEvent{
					Name:   "remote:switchPrepared",
					Sender: "main",
					Data:   map[string]any{"requestId": payload["requestId"], "ready": false},
				})
			}
		})}
		if _, err := switchProjectRemote(ctx, bus, domain, secondPath); !errors.Is(err, remote.ErrSwitchBlocked) {
			t.Fatalf("expected ErrSwitchBlocked, got %v", err)
		}
		if cur, _, ok := domain.ActiveProjectSnapshot(); !ok || cur != firstOpened.Path {
			t.Fatalf("vetoed switch changed active folder to %q", cur)
		}
	})

	// 2. Successful prepare -> OpenFolder -> projectSwitched -> projectSwitchDone (zero host paths).
	t.Run("success", func(t *testing.T) {
		var bus navigationBus
		sawSwitched := make(chan string, 1)
		bus = navigationBus{application.NewWailsEventProcessor(func(event *application.CustomEvent) {
			switch event.Name {
			case "remote:prepareSwitch":
				payload := event.Data.(map[string]any)
				// Unauthenticated sender (empty) must be ignored.
				_ = bus.EventProcessor.Emit(&application.CustomEvent{
					Name: "remote:switchPrepared",
					Data: map[string]any{"requestId": payload["requestId"], "ready": false},
				})
				_ = bus.EventProcessor.Emit(&application.CustomEvent{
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
				_ = bus.EventProcessor.Emit(&application.CustomEvent{
					Name:   "remote:projectSwitchDone",
					Sender: "main",
					Data:   map[string]any{"requestId": payload["requestId"], "projectId": projID},
				})
			}
		})}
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
		events := make(chan *application.CustomEvent, 2)
		bus := navigationBus{application.NewWailsEventProcessor(func(event *application.CustomEvent) {
			events <- event
			if event.Name == "remote:prepareSwitch" {
				ccancel()
			}
		})}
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
