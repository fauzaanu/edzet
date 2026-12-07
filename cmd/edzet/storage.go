//go:build (darwin && cgo) || windows || (linux && (cgo || purego))

package main

import (
	"fmt"
	"os"

	"edzet/internal/legacy"
)

// adoptWebStorage copies webview storage (chat history, model choices, layout
// and imported fonts) from the name the app had before. It runs while this
// process holds the workspace lease, so the earlier app is not writing to it,
// and before the first webview creates storage under the new name.
func adoptWebStorage() {
	parent, old, current := webStorage()
	if parent == "" {
		return
	}
	if err := legacy.AdoptDirectory(parent, old, current); err != nil {
		fmt.Fprintln(os.Stderr, "Edzet: could not copy earlier webview storage:", err)
	}
}
