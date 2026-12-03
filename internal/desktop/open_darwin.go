package desktop

import "os/exec"

// openExport opens an exported file in its default app, or with reveal set
// selects it in Finder. Paths are absolute, so they cannot read as flags.
func openExport(path string, reveal bool) error {
	if reveal {
		return exec.Command("/usr/bin/open", "-R", path).Run()
	}
	return exec.Command("/usr/bin/open", path).Run()
}
