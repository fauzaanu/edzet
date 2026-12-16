//go:build !windows

package browser

// Cross-platform status checks cannot detect another OS's runtime.
func webView2Version() (string, error) { return "", nil }
