//go:build windows

package browser

// In Electron mode the host supplies Chromium's version via InstallerOptions.SystemVersion.
func webView2Version() (string, error) { return "", nil }
