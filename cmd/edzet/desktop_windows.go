//go:build windows

package main

import "golang.org/x/sys/windows"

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
