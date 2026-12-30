//go:build windows

package spreadsheets

import "os/exec"

func configureWorkerProcess(_ *exec.Cmd) {}

func killWorkerProcess(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = cmd.Process.Kill()
}
