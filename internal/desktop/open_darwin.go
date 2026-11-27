package desktop

import "os/exec"

func openExport(path string, reveal bool) error {
	if reveal {
		return exec.Command("/usr/bin/open", "-R", path).Run()
	}
	return exec.Command("/usr/bin/open", path).Run()
}
