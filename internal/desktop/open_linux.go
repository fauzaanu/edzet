package desktop

import (
	"os/exec"
	"path/filepath"
)

// openExport opens an exported file with the desktop's default app through
// xdg-open. Reveal opens the containing folder, since xdg-open cannot select
// a file. The path is passed as one argument, never to a shell.
func openExport(path string, reveal bool) error {
	if reveal {
		path = filepath.Dir(path)
	}
	opener, err := exec.LookPath("xdg-open")
	if err != nil {
		return err
	}
	cmd := exec.Command(opener, path)
	if err := cmd.Start(); err != nil {
		return err
	}
	// Some openers stay attached to the launched app; do not block on them.
	go func() { _ = cmd.Wait() }()
	return nil
}
