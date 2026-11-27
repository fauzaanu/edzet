//go:build !darwin

package desktop

import (
	"os/exec"
	"path/filepath"
	"runtime"
)

func openExport(path string, reveal bool) error {
	if runtime.GOOS == "windows" {
		cmd := exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", path)
		if reveal {
			cmd = exec.Command("explorer.exe", "/select,", path)
		}
		if err := cmd.Start(); err != nil {
			return err
		}
		// Explorer can report a nonzero exit status even after opening a window.
		go func() { _ = cmd.Wait() }()
		return nil
	}
	if reveal {
		path = filepath.Dir(path)
	}
	return exec.Command("xdg-open", path).Run()
}
