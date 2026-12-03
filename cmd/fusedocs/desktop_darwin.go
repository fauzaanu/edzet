//go:build darwin && cgo

package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"sync"

	"fusedocs/frontend"
	"fusedocs/internal/ai"
	"fusedocs/internal/app"
	"fusedocs/internal/desktop"
	"fusedocs/internal/export"
	"fusedocs/internal/mcp"
	"fusedocs/internal/model"
	"fusedocs/internal/plugins"
	"fusedocs/internal/store"
	"fusedocs/internal/vault"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func init() {
	application.RegisterEvent[model.WorkspaceChangedEvent](app.WorkspaceChanged)
	application.RegisterEvent[ai.Event](ai.RunEvent)
	application.RegisterEvent[plugins.ChangedEvent](plugins.Changed)
}

func marshalWorkspaceError(err error) []byte {
	var domain *model.Error
	if !errors.As(err, &domain) {
		domain = &model.Error{Code: model.ErrUnavailable, Message: "workspace operation failed"}
	}
	data, _ := json.Marshal(domain)
	return data
}

func runDesktop() error {
	dir, err := store.DefaultDirectory()
	if err != nil {
		return err
	}
	lease, err := app.AcquireOwner(dir)
	if err != nil {
		return err
	}
	workspace, err := store.Open(context.Background(), dir)
	if err != nil {
		_ = lease.Close()
		return err
	}

	var desktopApp *application.App
	var window *application.WebviewWindow
	domain := app.NewWorkspace(workspace, app.EventPublisher(func(event app.WorkspaceChangedEvent) {
		if desktopApp != nil {
			desktopApp.Event.Emit(app.WorkspaceChanged, event)
		}
	}))
	if err := domain.InitVault(context.Background()); err != nil {
		_ = workspace.Close()
		_ = lease.Close()
		return err
	}
	exports := app.NewExports(domain, dir)
	// Registry changes made over MCP reach the open webview through this event.
	pluginManager := plugins.NewManager(dir, func(event plugins.ChangedEvent) {
		if desktopApp != nil {
			desktopApp.Event.Emit(plugins.Changed, event)
		}
	})
	loopback, err := mcp.StartLoopback(domain, exports, pluginManager)
	if err != nil {
		_ = workspace.Close()
		_ = lease.Close()
		return err
	}
	runner := ai.NewRunner(dir, loopback.Grant, func(event ai.Event) { desktopApp.Event.Emit(ai.RunEvent, event) }, workspace)
	// AppKit can terminate the process before Run returns. The shutdown hook
	// releases the workspace on native quit, and the defer covers startup errors.
	watchCtx, stopWatching := context.WithCancel(context.Background())
	watchDone := make(chan struct{})
	closeWorkspace := sync.OnceFunc(func() {
		stopWatching()
		<-watchDone
		runner.Close()
		_ = loopback.Close()
		_ = workspace.Close()
		_ = lease.Close()
	})
	defer closeWorkspace()
	desktopApp = application.New(application.Options{
		Name: "FuseDocs",
		// Wails debug logs include binding arguments such as the OpenRouter key.
		LogLevel:     slog.LevelInfo,
		MarshalError: marshalWorkspaceError,
		OnShutdown:   closeWorkspace,
		Services: []application.Service{
			application.NewService(desktop.NewWorkspaceService(domain, func() (string, error) {
				return desktopApp.Dialog.OpenFile().CanChooseFiles(false).CanChooseDirectories(true).
					CanCreateDirectories(true).AttachToWindow(window).PromptForSingleSelection()
			}, func(kind, pattern string) (string, error) {
				return desktopApp.Dialog.OpenFile().CanChooseFiles(true).CanChooseDirectories(false).
					AddFilter(kind, pattern).AttachToWindow(window).PromptForSingleSelection()
			})),
			application.NewService(desktop.NewAIService(app.NewAI(domain, runner), func() ([]string, error) {
				return desktopApp.Dialog.OpenFile().CanChooseFiles(true).CanChooseDirectories(false).
					AddFilter("Chat attachments", ai.ChatAttachmentFilter()).AttachToWindow(window).PromptForMultipleSelection()
			})),
			application.NewService(desktop.NewWritingService(domain)),
			application.NewService(desktop.NewLibraryService(domain)),
			application.NewService(desktop.NewPluginService(pluginManager, func() (string, error) {
				return desktopApp.Dialog.OpenFile().CanChooseFiles(false).CanChooseDirectories(true).
					AttachToWindow(window).PromptForSingleSelection()
			})),
			application.NewService(desktop.NewExportService(exports, func(filename string, format export.FormatInfo) (string, error) {
				return desktopApp.Dialog.SaveFile().SetFilename(filename).AddFilter(format.Extension, "*"+format.Extension).
					CanCreateDirectories(true).AttachToWindow(window).PromptForSingleSelection()
			})),
		},
		Assets: application.AssetOptions{
			Handler: application.BundledAssetFileServer(frontend.Assets),
			Middleware: func(next http.Handler) http.Handler {
				return vault.MediaMiddleware(domain.OpenMediaVault, pluginManager.Middleware(next))
			},
		},
		Mac: application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
	})
	window = desktopApp.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:     "FuseDocs",
		Width:     1080,
		Height:    760,
		MinWidth:  640,
		MinHeight: 480,
		URL:       "/",
	})
	go func() {
		defer close(watchDone)
		domain.WatchVault(watchCtx)
	}()
	if err := lease.Publish(loopback.URL, loopback.Token); err != nil {
		return err
	}
	return desktopApp.Run()
}
