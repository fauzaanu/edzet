//go:build windows

package main

import (
	"path/filepath"

	"edzet/internal/browser"
	"edzet/internal/browser/cef"

	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/sys/windows"
)

// configurePlatform keeps WebView2 profile data beside the Edzet workspace
// in %APPDATA%\Edzet instead of a folder named after the executable.
func configurePlatform(options *application.Options, dir string) {
	options.Windows = application.WindowsOptions{
		WndClass:            "EdzetWindow",
		WebviewUserDataPath: filepath.Join(dir, "WebView2"),
	}
}

// webStorage has nothing to adopt: the WebView2 profile lives in the data
// directory, which keeps its place.
func webStorage() (parent, old, current string) { return "", "", "" }

func configureWindow(*application.WebviewWindowOptions) {}

// reportStartupError shows startup failures that a GUI-subsystem build cannot
// print to a console, such as a workspace already open in another window.
func reportStartupError(err error) {
	text, textErr := windows.UTF16PtrFromString(err.Error())
	title, titleErr := windows.UTF16PtrFromString("Edzet")
	if textErr != nil || titleErr != nil {
		return
	}
	_, _ = windows.MessageBox(0, text, title, windows.MB_OK|windows.MB_ICONERROR)
}

func browserBackends() []browser.EngineRegistration {
	cefBackend := cef.NewBackend(cef.BackendOptions{})
	return []browser.EngineRegistration{
		{
			ID:      browser.EngineWebView2,
			Backend: cefBackend,
			CDP:     cefBackend.CDPProvider(),
		},
	}
}
