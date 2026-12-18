//go:build darwin && cgo

package main

import (
	"os"
	"path/filepath"
	"strings"

	"edzet/internal/browser"
	"edzet/internal/browser/cef"
	"edzet/internal/browser/webkit"
	"edzet/internal/legacy"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// webStorage names WebKit's storage folders: by bundle identifier for the app
// bundle and by executable name for an unbundled build.
func webStorage() (parent, old, current string) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", "", ""
	}
	parent = filepath.Join(home, "Library", "WebKit")
	if executable, err := os.Executable(); err == nil && strings.Contains(executable, ".app/Contents/MacOS/") {
		return parent, legacy.BundleID, "com.edzet.app"
	}
	return parent, legacy.ProgramName, "edzet"
}

func configurePlatform(options *application.Options, _ string) {
	options.Mac = application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true}
}

func configureWindow(window *application.WebviewWindowOptions) {
	// Enable HTML element fullscreen (PresentMode / AudienceView requestFullscreen)
	// in macOS WKWebView; it defaults to false unless explicitly opted in.
	window.Mac.WebviewPreferences.FullscreenEnabled.Set(true)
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
		{
			ID:      browser.EngineWebKit,
			Backend: webkit.NewBackend(),
		},
	}
}
