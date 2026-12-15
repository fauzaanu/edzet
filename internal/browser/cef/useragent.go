// Package cef implements Edzet's native Chromium Embedded Framework (CEF)
// Chrome-runtime backend with zero link-time CEF library dependency. The
// runtime library is loaded dynamically at runtime via dlopen / LoadLibrary
// from the on-demand installation under <appData>/browser-runtime/.
package cef

import (
	"fmt"
	"runtime"
	"strings"

	"edzet/internal/browser"
)

// ChromiumMajorVersion extracts the major version number from a full Chromium
// version string (e.g. "134.0.6998.178" -> "134").
func ChromiumMajorVersion(chromiumVersion string) string {
	v := strings.TrimSpace(chromiumVersion)
	if v == "" {
		v = browser.DefaultChromiumVersion
	}
	if dot := strings.IndexByte(v, '.'); dot > 0 {
		return v[:dot]
	}
	return v
}

// BuildUserAgent constructs a standard Chromium Chrome-runtime User-Agent
// string for the given Chromium version and platform without leaking app or
// headless identifiers that trigger bot/OAuth blocks.
func BuildUserAgent(chromiumVersion, goos, goarch string) string {
	major := ChromiumMajorVersion(chromiumVersion)
	if goos == "" {
		goos = runtime.GOOS
	}
	if goarch == "" {
		goarch = runtime.GOARCH
	}

	var osToken string
	switch goos {
	case "darwin":
		osToken = "Macintosh; Intel Mac OS X 10_15_7"
	case "windows":
		osToken = "Windows NT 10.0; Win64; x64"
	case "linux":
		if goarch == "arm64" {
			osToken = "X11; Linux aarch64"
		} else {
			osToken = "X11; Linux x86_64"
		}
	default:
		osToken = "X11; Linux x86_64"
	}

	return fmt.Sprintf("Mozilla/5.0 (%s) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/%s.0.0.0 Safari/537.36", osToken, major)
}

// BuildClientHints constructs Sec-CH-UA User-Agent Client Hints headers that
// match BuildUserAgent for the given Chromium version and platform.
func BuildClientHints(chromiumVersion, goos, goarch string) map[string]string {
	full := strings.TrimSpace(chromiumVersion)
	if full == "" {
		full = browser.DefaultChromiumVersion
	}
	major := ChromiumMajorVersion(full)
	if goos == "" {
		goos = runtime.GOOS
	}
	if goarch == "" {
		goarch = runtime.GOARCH
	}

	var platform string
	switch goos {
	case "darwin":
		platform = `"macOS"`
	case "windows":
		platform = `"Windows"`
	case "linux":
		platform = `"Linux"`
	default:
		platform = `"Unknown"`
	}

	arch := `"x86"`
	if goarch == "arm64" {
		arch = `"arm"`
	}

	return map[string]string{
		"Sec-CH-UA":                   fmt.Sprintf(`"Chromium";v="%s", "Not:A-Brand";v="24", "Google Chrome";v="%s"`, major, major),
		"Sec-CH-UA-Mobile":            "?0",
		"Sec-CH-UA-Platform":          platform,
		"Sec-CH-UA-Arch":              arch,
		"Sec-CH-UA-Bitness":           `"64"`,
		"Sec-CH-UA-Full-Version-List": fmt.Sprintf(`"Chromium";v="%s", "Not:A-Brand";v="24.0.0.0", "Google Chrome";v="%s"`, full, full),
	}
}
