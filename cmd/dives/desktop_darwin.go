//go:build darwin && cgo

package main

import (
	"context"
	"encoding/json"
	"errors"

	"dives/frontend"
	"dives/internal/app"
	"dives/internal/desktop"
	"dives/internal/export"
	"dives/internal/model"
	"dives/internal/store"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func init() {
	application.RegisterEvent[model.WorkspaceChangedEvent](app.WorkspaceChanged)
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
	workspace, err := store.Open(context.Background(), dir)
	if err != nil {
		return err
	}
	defer workspace.Close()

	var desktopApp *application.App
	var window *application.WebviewWindow
	domain := app.NewWorkspace(workspace, app.EventPublisher(func(event app.WorkspaceChangedEvent) {
		desktopApp.Event.Emit(app.WorkspaceChanged, event)
	}))
	exports := app.NewExports(domain, dir)
	desktopApp = application.New(application.Options{
		Name:         "Dives",
		MarshalError: marshalWorkspaceError,
		Services: []application.Service{
			application.NewService(desktop.NewWorkspaceService(domain)),
			application.NewService(desktop.NewWritingService(domain)),
			application.NewService(desktop.NewLibraryService(domain)),
			application.NewService(desktop.NewExportService(exports, func(filename string, format export.FormatInfo) (string, error) {
				return desktopApp.Dialog.SaveFile().SetFilename(filename).AddFilter(format.Extension, "*"+format.Extension).
					CanCreateDirectories(true).AttachToWindow(window).PromptForSingleSelection()
			})),
		},
		Assets: application.AssetOptions{Handler: application.BundledAssetFileServer(frontend.Assets)},
		Mac:    application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
	})
	window = desktopApp.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:     "Dives",
		Width:     1080,
		Height:    760,
		MinWidth:  640,
		MinHeight: 480,
		URL:       "/",
	})
	return desktopApp.Run()
}
