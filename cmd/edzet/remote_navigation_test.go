//go:build (darwin && cgo) || windows || (linux && (cgo || purego))

package main

import (
	"context"
	"errors"
	"maps"
	"testing"
	"time"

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
