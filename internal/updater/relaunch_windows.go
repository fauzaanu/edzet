package updater

import (
	"os"
	"os/exec"
	"strconv"
	"syscall"
)

// windowsSwapScript runs in a hidden PowerShell helper after Edzet quits.
// Every path travels through environment variables, never interpolated into
// script text.
const windowsSwapScript = `
$ErrorActionPreference = 'Stop'
$waitPid = [int]$env:EDZET_WAIT_PID
$appDir = $env:EDZET_APP_DIR
$staged = $env:EDZET_STAGED_DIR
$backup = $env:EDZET_BACKUP_DIR
$launch = $env:EDZET_RELAUNCH_PATH

Wait-Process -Id $waitPid -ErrorAction SilentlyContinue

if ($staged -and (Test-Path -LiteralPath $staged)) {
  $prefix = ($appDir.TrimEnd('\','/') + '\').ToLowerInvariant()
  for ($i = 0; $i -lt 75; $i++) {
    $alive = Get-CimInstance Win32_Process -ErrorAction SilentlyContinue | Where-Object {
      $_.ExecutablePath -and $_.ExecutablePath.ToLowerInvariant().StartsWith($prefix)
    }
    if (-not $alive) { break }
    Start-Sleep -Milliseconds 200
  }

  if (Test-Path -LiteralPath $backup) {
    Remove-Item -LiteralPath $backup -Recurse -Force -ErrorAction SilentlyContinue
  }

  $moved = $false
  for ($i = 0; $i -lt 50; $i++) {
    try {
      Move-Item -LiteralPath $appDir -Destination $backup
      $moved = $true
      break
    } catch {
      Start-Sleep -Milliseconds 200
    }
  }

  if ($moved) {
    try {
      Move-Item -LiteralPath $staged -Destination $appDir
    } catch {
      Move-Item -LiteralPath $backup -Destination $appDir -ErrorAction SilentlyContinue
      throw
    }
    Remove-Item -LiteralPath $backup -Recurse -Force -ErrorAction SilentlyContinue
  }
}

Start-Process -FilePath $launch
`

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

// relaunchApp waits for Edzet (and on Electron directory installs, swaps the
// verified staged folder into place after Electron exits) before relaunching.
func relaunchApp(appDir, launchPath, stagedDir string, _ bool) error {
	if stagedDir == "" {
		return relaunch(launchPath, false)
	}
	command := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", windowsSwapScript)
	command.Env = append(os.Environ(),
		"EDZET_WAIT_PID="+strconv.Itoa(os.Getpid()),
		"EDZET_APP_DIR="+appDir,
		"EDZET_STAGED_DIR="+stagedDir,
		"EDZET_BACKUP_DIR="+appDir+backupSuffix,
		"EDZET_RELAUNCH_PATH="+launchPath,
	)
	// CREATE_NO_WINDOW keeps the helper's console invisible.
	command.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000}
	if err := command.Start(); err != nil {
		return err
	}
	return command.Process.Release()
}
