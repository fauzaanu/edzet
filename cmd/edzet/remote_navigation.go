//go:build (darwin && cgo) || windows || (linux && (cgo || purego))

package main

import (
	"context"
	"crypto/rand"
	"errors"
	"time"

	"edzet/internal/app"
	"edzet/internal/model"
	"edzet/internal/remote"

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

// switchProjectRemote coordinates a three-step live-follow handshake with the
// desktop UI so unsaved edits flush before switching, the desktop main view
// switches to the new project, and raw filesystem paths never cross Wails events.
func switchProjectRemote(ctx context.Context, events remoteEvents, domain *app.Workspace, targetPath string) (model.OpenFolder, error) {
	// Step 1: Ask the desktop UI to flush edits/browser state and confirm readiness.
	prepCtx, prepCancel := context.WithTimeout(ctx, 10*time.Second)
	defer prepCancel()
	if err := prepCtx.Err(); err != nil {
		return model.OpenFolder{}, err
	}
	prepDeadline, _ := prepCtx.Deadline()
	prepID := rand.Text()
	prepResult := make(chan bool, 1)
	offPrep := events.On("remote:switchPrepared", func(event *application.CustomEvent) {
		ack, ok := event.Data.(map[string]any)
		if !ok || event.Sender == "" || ack["requestId"] != prepID {
			return
		}
		if ready, ok := ack["ready"].(bool); ok {
			select {
			case prepResult <- ready:
			default:
			}
		}
	})
	if events.Emit("remote:prepareSwitch", map[string]any{
		"requestId": prepID,
		"expiresAt": prepDeadline.UnixMilli(),
	}) {
		offPrep()
		return model.OpenFolder{}, remote.ErrSwitchBlocked
	}
	select {
	case <-prepCtx.Done():
		offPrep()
		events.Emit("remote:cancel", prepID)
		return model.OpenFolder{}, prepCtx.Err()
	case ready := <-prepResult:
		offPrep()
		if !ready {
			return model.OpenFolder{}, remote.ErrSwitchBlocked
		}
	}

	// Step 2: Open the verified project folder on the backend (emits workspace:changed).
	opened, err := domain.OpenFolder(ctx, targetPath)
	if err != nil {
		return model.OpenFolder{}, err
	}

	// Step 3: Notify the desktop UI with the opaque project ID and wait up to 5s
	// for the main view to follow the new project.
	followCtx, followCancel := context.WithTimeout(ctx, 5*time.Second)
	defer followCancel()
	if followCtx.Err() != nil {
		return opened, nil
	}
	followDeadline, _ := followCtx.Deadline()
	followID := rand.Text()
	followDone := make(chan struct{}, 1)
	offFollow := events.On("remote:projectSwitchDone", func(event *application.CustomEvent) {
		ack, ok := event.Data.(map[string]any)
		if !ok || event.Sender == "" || ack["requestId"] != followID || ack["projectId"] != opened.Workspace.ID {
			return
		}
		select {
		case followDone <- struct{}{}:
		default:
		}
	})
	defer offFollow()
	if events.Emit("remote:projectSwitched", map[string]any{
		"requestId": followID,
		"projectId": opened.Workspace.ID,
		"expiresAt": followDeadline.UnixMilli(),
	}) {
		return opened, nil
	}
	select {
	case <-followCtx.Done():
		events.Emit("remote:cancel", followID)
	case <-followDone:
	}
	return opened, nil
}
