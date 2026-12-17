//go:build (darwin && cgo) || windows || (linux && (cgo || purego))

package main

import (
	"context"
	"crypto/rand"
	"errors"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

type remoteEvents interface {
	On(string, func(*application.CustomEvent)) func()
	Emit(string, ...any) bool
}

// Only local identifiers cross the existing desktop event bus. A successful
// dispatch isn't a successful open: the editor can refuse to leave a draft.
func navigateRemote(ctx context.Context, events remoteEvents, projectID, documentID string) error {
	return requestDesktop(ctx, events, projectID, documentID, false)
}

func requestDesktop(ctx context.Context, events remoteEvents, projectID, documentID string, prepareChat bool) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return err
	}
	deadline, _ := ctx.Deadline()
	id := rand.Text()
	result := make(chan bool, 1)
	off := events.On("remote:opened", func(event *application.CustomEvent) {
		ack, ok := event.Data.(map[string]any)
		if !ok || event.Sender == "" || ack["requestId"] != id || ack["projectId"] != projectID || ack["documentId"] != documentID {
			return
		}
		if opened, ok := ack["opened"].(bool); ok {
			select {
			case result <- opened:
			default:
			}
		}
	})
	defer off()
	if events.Emit("remote:open", map[string]any{
		"prepareChat": prepareChat, "requestId": id, "projectId": projectID, "documentId": documentID, "expiresAt": deadline.UnixMilli(),
	}) {
		return errors.New("remote navigation cancelled")
	}
	select {
	case <-ctx.Done():
		events.Emit("remote:cancel", id)
		return ctx.Err()
	case opened := <-result:
		if !opened {
			return errors.New("desktop could not open document")
		}
		return ctx.Err()
	}
}
