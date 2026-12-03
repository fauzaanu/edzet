//go:build !darwin && !windows && !linux

package desktop

import (
	"os/exec"
	"path/filepath"
)

func openExport(path string, reveal bool) error {
	if reveal {
		path = filepath.Dir(path)
	}
	return exec.Command("xdg-open", path).Run()
}
