// Package version holds the Edzet release version. The VERSION file next to
// this source is the only place it is set: Go embeds it, and the Makefile,
// packaging scripts and Vite read it.
package version

import (
	_ "embed"
	"strings"
)

//go:embed VERSION
var file string

// Version is the release version, such as "0.1.0".
var Version = strings.TrimSpace(file)
