//go:build !((darwin && cgo) || windows || (linux && (cgo || purego)))

package main

import "errors"

func runDesktop() error {
	return errors.New("Edzet desktop requires macOS with CGO, Windows, or Linux with CGO or the purego build tag; run `edzet mcp` for the headless MCP server")
}

func reportStartupError(error) {}
