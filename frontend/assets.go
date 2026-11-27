// Package frontend embeds the production Vite assets.
package frontend

import "embed"

//go:embed all:dist
var Assets embed.FS
