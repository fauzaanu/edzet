//go:build windows

package main

import (
	"path/filepath"

	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/sys/windows"
)

// configurePlatform keeps WebView2 profile data beside the Fusedocs workspace
// in %APPDATA%\Fusedocs instead of a folder named after the executable.
func configurePlatform(options *application.Options, dir string) {
	options.Windows = application.WindowsOptions{
		WndClass:            "FusedocsWindow",
		WebviewUserDataPath: filepath.Join(dir, "WebView2"),
	}
}

func configureWindow(*application.WebviewWindowOptions) {}

// reportStartupError shows startup failures that a GUI-subsystem build cannot
// print to a console, such as a workspace already open in another window.
func reportStartupError(err error) {
	text, textErr := windows.UTF16PtrFromString(err.Error())
	title, titleErr := windows.UTF16PtrFromString("Fusedocs")
	if textErr != nil || titleErr != nil {
		return
	}
	_, _ = windows.MessageBox(0, text, title, windows.MB_OK|windows.MB_ICONERROR)
}
