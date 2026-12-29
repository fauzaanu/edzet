//go:build (darwin && cgo) || windows || (linux && (cgo || purego))

package main

import (
	"sync"

	"edzet/internal/ai"
	"edzet/internal/recorder"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// recorderTrayController manages a Wails SystemTray recording HUD that exists
// ONLY while a capture is recording or paused. Destroying it on idle/close
// ensures macOS ApplicationShouldTerminateAfterLastWindowClosed keeps working.
type recorderTrayController struct {
	mu        sync.Mutex
	app       *application.App
	manager   *recorder.Manager
	window    *application.WebviewWindow
	tray      *application.SystemTray
	lastState string
}

func newRecorderTrayController(manager *recorder.Manager) *recorderTrayController {
	return &recorderTrayController{manager: manager}
}

func (c *recorderTrayController) Attach(app *application.App, window *application.WebviewWindow) {
	c.mu.Lock()
	c.app = app
	c.window = window
	c.mu.Unlock()
}

func (c *recorderTrayController) Sync(st recorder.RecorderState) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if st.State != recorder.StateRecording && st.State != recorder.StatePaused {
		c.destroyLocked()
		return
	}
	if c.app == nil || c.manager == nil {
		return
	}
	if c.tray != nil && c.lastState == st.State {
		return
	}
	if c.tray == nil {
		c.tray = c.app.SystemTray.New()
	}
	c.lastState = st.State

	statusLabel := "● Recording"
	toggleLabel := "Pause Recording"
	isPaused := st.State == recorder.StatePaused
	if isPaused {
		statusLabel = "⏸ Paused"
		toggleLabel = "Resume Recording"
	}

	c.tray.SetLabel(statusLabel)
	c.tray.SetTooltip("Edzet Screen Recorder — " + statusLabel)

	menu := c.app.NewMenu()
	statusItem := menu.Add(statusLabel)
	statusItem.SetEnabled(false)
	menu.AddSeparator()

	menu.Add(toggleLabel).OnClick(func(_ *application.Context) {
		go func() {
			if isPaused {
				_, _ = c.manager.ResumeRecording()
			} else {
				_, _ = c.manager.PauseRecording()
			}
		}()
	})
	menu.Add("Drop Marker").OnClick(func(_ *application.Context) {
		go func() {
			c.manager.RecordGoMarker(recorder.MarkerInput{
				Src:   "go",
				Type:  "manual",
				Zone:  "workspace",
				Label: "Highlight",
			})
		}()
	})
	menu.Add("Stop & Open Studio").OnClick(func(_ *application.Context) {
		go func() {
			_, _ = c.manager.StopRecording()
			c.mu.Lock()
			win := c.window
			c.mu.Unlock()
			if win != nil {
				win.Focus()
			}
		}()
	})
	menu.AddSeparator()
	menu.Add("Cancel Recording").OnClick(func(_ *application.Context) {
		go func() {
			_ = c.manager.CancelRecording()
		}()
	})

	c.tray.SetMenu(menu)
}

func (c *recorderTrayController) Destroy() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.destroyLocked()
}

func (c *recorderTrayController) destroyLocked() {
	if c.tray != nil {
		c.tray.Destroy()
		c.tray = nil
	}
	c.lastState = ""
}

// tapAIRunMarker records Go-side AI run lifecycle markers with zero lock
// overhead when no recording is active.
func tapAIRunMarker(mgr *recorder.Manager, event ai.Event) {
	if !mgr.IsRecording() {
		return
	}
	switch event.Kind {
	case "start", "run_start":
		mgr.RecordGoMarker(recorder.MarkerInput{
			Src:   "go",
			Type:  "ai_start",
			Zone:  "chat",
			RunID: event.RunID,
		})
	case "thinking", "reasoning":
		markerType := "ai_thinking_start"
		if event.Status == "Done" || event.Status == "done" {
			markerType = "ai_thinking_end"
		}
		mgr.RecordGoMarker(recorder.MarkerInput{
			Src:   "go",
			Type:  markerType,
			Zone:  "chat",
			RunID: event.RunID,
		})
	// Note: MCP/workspace tool_start and tool_end markers are emitted once by
	// loopback.SetFollow in desktop.go, so we intentionally skip "mcp"/"tool"
	// events here to avoid double-emitting tool markers.
	case "done", "error", "cancelled":
		mgr.RecordGoMarker(recorder.MarkerInput{
			Src:   "go",
			Type:  "ai_end",
			Zone:  "chat",
			RunID: event.RunID,
		})
	}
}
