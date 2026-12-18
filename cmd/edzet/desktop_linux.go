//go:build linux && (cgo || purego)

package main

import (
	"os"
	"path/filepath"

	"edzet/internal/browser"
	"edzet/internal/browser/cef"
	"edzet/internal/legacy"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// webStorage names WebKitGTK's data folders, which follow the program name.
func webStorage() (parent, old, current string) {
	parent = os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(parent) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", "", ""
		}
		parent = filepath.Join(home, ".local", "share")
	}
	return parent, legacy.ProgramName, "edzet"
}

// configurePlatform matches the GTK program name and Wayland app id to
// edzet.desktop so the launcher icon groups the running window.
func configurePlatform(options *application.Options, _ string) {
	options.Linux = application.LinuxOptions{ProgramName: "edzet"}
}

func configureWindow(window *application.WebviewWindowOptions) {
	window.Linux.Icon = appIcon
	window.Linux.WebviewGpuPolicy = application.WebviewGpuPolicyOnDemand
}

func reportStartupError(error) {}

func browserBackends() []browser.EngineRegistration {
	cefBackend := cef.NewBackend(cef.BackendOptions{})
	return []browser.EngineRegistration{
		{
			ID:      browser.EngineChromium,
			Backend: cefBackend,
			CDP:     cefBackend.CDPProvider(),
		},
	}
}
