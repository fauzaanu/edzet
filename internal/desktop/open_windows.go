package desktop

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

// openExport opens an exported file with its associated app, or with reveal
// set selects it in File Explorer. Arguments are passed without cmd.exe so a
// file name cannot be read as shell syntax.
func openExport(path string, reveal bool) error {
	system := os.Getenv("SystemRoot")
	if system == "" || !filepath.IsAbs(system) {
		system = `C:\Windows`
	}
	var cmd *exec.Cmd
	if reveal {
		cmd = exec.Command(filepath.Join(system, "explorer.exe"))
		// explorer.exe parses its own command line; /select,"<path>" must reach
		// it as one quoted token, so set the raw line instead of Args quoting.
		cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe /select,"` + path + `"`}
	} else {
		cmd = exec.Command(filepath.Join(system, "System32", "rundll32.exe"), "url.dll,FileProtocolHandler", path)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	// Explorer can report a nonzero exit status even after opening a window.
	go func() { _ = cmd.Wait() }()
	return nil
}
