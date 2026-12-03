//go:build darwin && cgo

package main

import "github.com/wailsapp/wails/v3/pkg/application"

func configurePlatform(options *application.Options, _ string) {
	options.Mac = application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true}
}

func configureWindow(*application.WebviewWindowOptions) {}

func reportStartupError(error) {}
