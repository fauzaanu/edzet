//go:build darwin && cgo

package main

import (
	"context"

	"dives/frontend"
	"dives/internal/desktop"
	"dives/internal/store"

	"github.com/wailsapp/wails/v3/pkg/application"
)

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

	app := application.New(application.Options{
		Name: "Dives",
		Services: []application.Service{
			application.NewService(desktop.NewWorkspaceService(workspace)),
		},
		Assets: application.AssetOptions{Handler: application.BundledAssetFileServer(frontend.Assets)},
		Mac:    application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
	})
	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:     "Dives",
		Width:     1080,
		Height:    760,
		MinWidth:  640,
		MinHeight: 480,
		URL:       "/",
	})
	return app.Run()
}
