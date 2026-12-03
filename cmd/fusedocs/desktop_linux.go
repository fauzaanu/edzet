//go:build linux && (cgo || purego)

package main

import "github.com/wailsapp/wails/v3/pkg/application"

// configurePlatform matches the GTK program name and Wayland app id to
// fusedocs.desktop so the launcher icon groups the running window.
func configurePlatform(options *application.Options, _ string) {
	options.Linux = application.LinuxOptions{ProgramName: "fusedocs"}
}

func configureWindow(window *application.WebviewWindowOptions) {
	window.Linux.Icon = appIcon
	window.Linux.WebviewGpuPolicy = application.WebviewGpuPolicyOnDemand
}

func reportStartupError(error) {}
