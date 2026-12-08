package updater

import (
	"os"
	"os/exec"
	"strconv"
	"syscall"
)

// relaunch starts a hidden helper that opens path once this process exits.
// The path travels in the environment, never inside the script text.
func relaunch(path string, _ bool) error {
	command := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
		"Wait-Process -Id "+strconv.Itoa(os.Getpid())+" -ErrorAction SilentlyContinue; Start-Process -FilePath $env:EDZET_RELAUNCH_PATH")
	command.Env = append(os.Environ(), "EDZET_RELAUNCH_PATH="+path)
	// CREATE_NO_WINDOW keeps the helper's console invisible.
	command.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000}
	if err := command.Start(); err != nil {
		return err
	}
	return command.Process.Release()
}
