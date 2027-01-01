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
try {
  Set-Location -LiteralPath $env:TEMP
} catch {
  $fallbackTemp = [System.IO.Path]::GetTempPath()
  if ($fallbackTemp -and (Test-Path -LiteralPath $fallbackTemp)) {
    Set-Location -LiteralPath $fallbackTemp
  }
}

$waitPid = [int]$env:EDZET_WAIT_PID
$appDir = $env:EDZET_APP_DIR
$staged = $env:EDZET_STAGED_DIR
$backup = $env:EDZET_BACKUP_DIR
$launch = $env:EDZET_RELAUNCH_PATH
$targetVersion = $env:EDZET_TARGET_VERSION
$tempRoot = if ($env:TEMP) { $env:TEMP } else { [System.IO.Path]::GetTempPath() }
$logFile = if ($tempRoot) { Join-Path $tempRoot 'edzet-update-error.log' } else { '' }

function Write-UpdateErrorLog([string]$message) {
  if (-not $logFile) { return }
  try {
    $stamp = (Get-Date).ToUniversalTime().ToString('o')
    Add-Content -LiteralPath $logFile -Value "[$stamp] $message" -Encoding UTF8 -ErrorAction SilentlyContinue
  } catch {}
}

Wait-Process -Id $waitPid -ErrorAction SilentlyContinue

if ($staged -and (Test-Path -LiteralPath $staged)) {
  try {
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
    $lastMoveErr = ''
    for ($i = 0; $i -lt 50; $i++) {
      try {
        Move-Item -LiteralPath $appDir -Destination $backup
        $moved = $true
        break
      } catch {
        $lastMoveErr = $_.Exception.Message
        Start-Sleep -Milliseconds 200
      }
    }

    if (-not $moved) {
      Write-UpdateErrorLog "Failed to move '$appDir' to '$backup' after 50 attempts: $lastMoveErr"
    } else {
      $swapped = $false
      try {
        Move-Item -LiteralPath $staged -Destination $appDir
        $swapped = $true
      } catch {
        Write-UpdateErrorLog "Failed to move staged '$staged' to '$appDir': $($_.Exception.Message)"
        Move-Item -LiteralPath $backup -Destination $appDir -ErrorAction SilentlyContinue
      }
      if ($swapped) {
        Remove-Item -LiteralPath $backup -Recurse -Force -ErrorAction SilentlyContinue
        if ($targetVersion) {
          $uninstKey = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\Edzet'
          if (Test-Path -LiteralPath $uninstKey) {
            try {
              Set-ItemProperty -LiteralPath $uninstKey -Name 'DisplayVersion' -Value $targetVersion -ErrorAction Stop
            } catch {
              Write-UpdateErrorLog "Updated app files, but failed to update DisplayVersion to '$targetVersion': $($_.Exception.Message)"
            }
          }
        }
      }
    }
  } catch {
    Write-UpdateErrorLog "Swap failed for '$appDir': $($_.Exception.Message)"
  }
}

Start-Process -FilePath $launch
`

func buildRelaunchCommand(pid int, path string) *exec.Cmd {
	command := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
		"try { Set-Location -LiteralPath $env:TEMP } catch {}; Wait-Process -Id "+strconv.Itoa(pid)+" -ErrorAction SilentlyContinue; Start-Process -FilePath $env:EDZET_RELAUNCH_PATH")
	// Detach CWD from the app installation folder so the helper never holds an
	// open directory handle on $INSTDIR while swapping or relaunching.
	command.Dir = os.TempDir()
	command.Env = append(os.Environ(), "EDZET_RELAUNCH_PATH="+path)
	// CREATE_NO_WINDOW keeps the helper's console invisible.
	command.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000}
	return command
}

func buildSwapRelaunchCommand(pid int, appDir, launchPath, stagedDir, targetVersion string) *exec.Cmd {
	command := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", windowsSwapScript)
	// Detach CWD from appDir so powershell.exe does not self-lock appDir before Move-Item.
	command.Dir = os.TempDir()
	command.Env = append(os.Environ(),
		"EDZET_WAIT_PID="+strconv.Itoa(pid),
		"EDZET_APP_DIR="+appDir,
		"EDZET_STAGED_DIR="+stagedDir,
		"EDZET_BACKUP_DIR="+appDir+backupSuffix,
		"EDZET_RELAUNCH_PATH="+launchPath,
		"EDZET_TARGET_VERSION="+targetVersion,
	)
	// CREATE_NO_WINDOW keeps the helper's console invisible.
	command.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000}
	return command
}

// relaunch starts a hidden helper that opens path once this process exits.
// The path travels in the environment, never inside the script text.
func relaunch(path string, _ bool) error {
	command := buildRelaunchCommand(os.Getpid(), path)
	if err := command.Start(); err != nil {
		return err
	}
	return command.Process.Release()
}

// relaunchApp waits for Edzet (and on Electron directory installs, swaps the
// verified staged folder into place after Electron exits) before relaunching.
func relaunchApp(appDir, launchPath, stagedDir, targetVersion string, _ bool) error {
	if stagedDir == "" {
		return relaunch(launchPath, false)
	}
	command := buildSwapRelaunchCommand(os.Getpid(), appDir, launchPath, stagedDir, targetVersion)
	if err := command.Start(); err != nil {
		return err
	}
	return command.Process.Release()
}
