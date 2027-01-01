<#
.SYNOPSIS
    Native Windows local build and test script for Edzet (PowerShell 5.1+ and pwsh).

.DESCRIPTION
    Builds and stages a full local Windows Electron bundle at:
      release\Edzet-windows-<arch>\
        Edzet.exe                (PE icon + version stamped & verified)
        resources\app\           (package.json, dist\, production node_modules\)
        resources\bin\edzet-core.exe
        Edzet.ico
        README.txt

    Zero Git Bash, WSL, Cygwin, NSIS, or C compiler (CGO_ENABLED=0) required.
    Reuses electron\node_modules\electron\dist when its version and architecture
    match electron\package-lock.json, avoiding 110 MB re-downloads.

.PARAMETER Arch
    Target Windows architecture: auto (default), amd64, or arm64.

.PARAMETER SkipFrontend
    Reuse existing frontend\dist instead of rebuilding the frontend.

.PARAMETER SkipGo
    Reuse existing release\Edzet-windows-<arch>\resources\bin\edzet-core.exe
    for ultra-fast Electron shell iteration. (Omit when frontend assets change,
    since Go embeds frontend\dist.)

.PARAMETER PrebuiltCore
    Path to a prebuilt edzet-core.exe matching the target architecture. Allows
    testing frontend/Electron changes without Go installed.

.PARAMETER CleanDeps
    Force fresh npm ci for frontend\ and electron\ even when node_modules is
    already up to date.

.PARAMETER Test
    Run frontend typecheck, Electron unit tests, and targeted Go tests before
    staging the bundle.

.PARAMETER Zip
    Also create and verify release\Edzet-windows-<arch>.zip.

.PARAMETER Run
    Launch release\Edzet-windows-<arch>\Edzet.exe in an isolated dev profile
    under %TEMP%\edzet-local-dev (EDZET_DATA_DIR, EDZET_USER_DATA,
    EDZET_VAULT_DIR) so personal Edzet data and installed instances are never
    touched.

.PARAMETER CleanProfile
    Wipe %TEMP%\edzet-local-dev before launching (or standalone to reset the
    isolated test profile).

.EXAMPLE
    powershell -ExecutionPolicy Bypass -File build/windows/build.ps1

.EXAMPLE
    powershell -ExecutionPolicy Bypass -File build/windows/build.ps1 -Test -Run

.EXAMPLE
    powershell -ExecutionPolicy Bypass -File build/windows/build.ps1 -SkipFrontend -SkipGo -Run
#>
[CmdletBinding()]
param(
    [ValidateSet('auto', 'amd64', 'arm64')]
    [string]$Arch = 'auto',

    [switch]$SkipFrontend,

    [switch]$SkipGo,

    [string]$PrebuiltCore = '',

    [switch]$CleanDeps,

    [switch]$Test,

    [switch]$Zip,

    [switch]$Run,

    [switch]$CleanProfile
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

Add-Type -AssemblyName System.IO.Compression.FileSystem

$stopwatch = [System.Diagnostics.Stopwatch]::StartNew()

function Write-Step {
    param([Parameter(Mandatory = $true)][string]$Message)
    Write-Host "==> $Message" -ForegroundColor Cyan
}

function Write-Info {
    param([Parameter(Mandatory = $true)][string]$Message)
    Write-Host "    $Message"
}

function Invoke-Checked {
    param(
        [Parameter(Mandatory = $true)][string]$Command,
        [Parameter(Mandatory = $true)][string[]]$Arguments,
        [string]$Label = $Command
    )
    & $Command @Arguments
    $code = $LASTEXITCODE
    if ($code -ne 0) {
        throw "$Label failed with exit code $code."
    }
}

function Resolve-TargetArch {
    param([string]$Requested)
    if ($Requested -eq 'amd64' -or $Requested -eq 'arm64') {
        return $Requested
    }

    $detected = $null
    try {
        $osArch = [System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString()
        switch ($osArch.ToLowerInvariant()) {
            'x64'   { $detected = 'amd64' }
            'arm64' { $detected = 'arm64' }
        }
    } catch {
        $detected = $null
    }

    if (-not $detected) {
        $rawArch = $env:PROCESSOR_ARCHITEW6432
        if ([string]::IsNullOrWhiteSpace($rawArch)) {
            $rawArch = $env:PROCESSOR_ARCHITECTURE
        }
        switch (($rawArch + '').ToUpperInvariant()) {
            'AMD64' { $detected = 'amd64' }
            'ARM64' { $detected = 'arm64' }
        }
    }

    if (-not $detected) {
        throw "Unable to detect host Windows architecture. Pass -Arch amd64 or -Arch arm64 explicitly."
    }
    return $detected
}

function Get-PeArchitecture {
    param([Parameter(Mandatory = $true)][string]$ExePath)
    if (-not (Test-Path -LiteralPath $ExePath -PathType Leaf)) {
        throw "PE executable not found: $ExePath"
    }

    $stream = [System.IO.File]::Open(
        $ExePath,
        [System.IO.FileMode]::Open,
        [System.IO.FileAccess]::Read,
        [System.IO.FileShare]::ReadWrite
    )
    try {
        $reader = New-Object System.IO.BinaryReader($stream)
        try {
            if ($stream.Length -lt 64) {
                throw "File is too small to be a Windows PE executable: $ExePath"
            }
            $mz = $reader.ReadUInt16()
            if ($mz -ne 0x5A4D) {
                throw "Missing MZ header in PE executable: $ExePath"
            }
            [void]$stream.Seek(0x3C, [System.IO.SeekOrigin]::Begin)
            $peOffset = $reader.ReadUInt32()
            if ($peOffset + 26 -gt $stream.Length) {
                throw "Truncated PE header in executable: $ExePath"
            }
            [void]$stream.Seek($peOffset, [System.IO.SeekOrigin]::Begin)
            $peSig = $reader.ReadUInt32()
            if ($peSig -ne 0x00004550) {
                throw "Missing PE signature in executable: $ExePath"
            }
            $machine = $reader.ReadUInt16()
            # Optional header starts at peOffset + 24 (4 sig + 20 COFF header)
            [void]$stream.Seek($peOffset + 24, [System.IO.SeekOrigin]::Begin)
            $optMagic = $reader.ReadUInt16()
            if ($optMagic -ne 0x020B) {
                throw "Expected 64-bit PE32+ executable (magic 0x020B), got 0x$($optMagic.ToString('X4')): $ExePath"
            }
            switch ($machine) {
                0x8664 { return 'amd64' }
                0xAA64 { return 'arm64' }
                default {
                    throw "Unsupported PE32+ machine 0x$($machine.ToString('X4')) in: $ExePath"
                }
            }
        } finally {
            $reader.Dispose()
        }
    } finally {
        $stream.Dispose()
    }
}

function Assert-TargetNotLocked {
    param([Parameter(Mandatory = $true)][string]$ReleaseDir)
    if (-not (Test-Path -LiteralPath $ReleaseDir)) {
        return
    }

    $resolvedDir = (Resolve-Path -LiteralPath $ReleaseDir).Path.TrimEnd('\') + '\'
    $runningHits = @()

    $procs = Get-Process -Name 'Edzet', 'edzet-core' -ErrorAction SilentlyContinue
    foreach ($proc in @($procs)) {
        if ($null -eq $proc) {
            continue
        }
        $procPath = $null
        try {
            $procPath = $proc.Path
        } catch {
            $procPath = $null
        }
        if (-not [string]::IsNullOrWhiteSpace($procPath) -and
            $procPath.StartsWith($resolvedDir, [System.StringComparison]::OrdinalIgnoreCase)) {
            $runningHits += "$($proc.ProcessName) (PID $($proc.Id))"
        }
    }

    $lockedFiles = @()
    $probePaths = @(
        (Join-Path $ReleaseDir 'Edzet.exe'),
        (Join-Path $ReleaseDir 'resources\bin\edzet-core.exe')
    )
    foreach ($probe in $probePaths) {
        if (-not (Test-Path -LiteralPath $probe -PathType Leaf)) {
            continue
        }
        try {
            $fs = [System.IO.File]::Open(
                $probe,
                [System.IO.FileMode]::Open,
                [System.IO.FileAccess]::ReadWrite,
                [System.IO.FileShare]::None
            )
            $fs.Dispose()
        } catch {
            $lockedFiles += $probe
        }
    }

    if (@($runningHits).Count -gt 0 -or @($lockedFiles).Count -gt 0) {
        $details = @()
        if (@($runningHits).Count -gt 0) {
            $details += "running processes: $($runningHits -join ', ')"
        }
        if (@($lockedFiles).Count -gt 0) {
            $details += "locked binaries: $($lockedFiles -join ', ')"
        }
        throw (
            "Cannot replace '$ReleaseDir' because it is currently in use ($($details -join '; ')).`n" +
            "Close that running local Edzet test window and re-run build/windows/build.ps1."
        )
    }
}

function Test-DepsNeedInstall {
    param(
        [Parameter(Mandatory = $true)][string]$ProjectDir,
        [switch]$Force,
        [string[]]$RequiredSubpaths = @()
    )
    if ($Force) {
        return $true
    }
    $nodeModules = Join-Path $ProjectDir 'node_modules'
    $installedLock = Join-Path $nodeModules '.package-lock.json'
    $sourceLock = Join-Path $ProjectDir 'package-lock.json'

    if (-not (Test-Path -LiteralPath $nodeModules -PathType Container)) {
        return $true
    }
    if (-not (Test-Path -LiteralPath $installedLock -PathType Leaf)) {
        return $true
    }
    foreach ($sub in $RequiredSubpaths) {
        $candidate = Join-Path $nodeModules $sub
        if (-not (Test-Path -LiteralPath $candidate)) {
            return $true
        }
    }
    if (Test-Path -LiteralPath $sourceLock -PathType Leaf) {
        $srcTime = (Get-Item -LiteralPath $sourceLock).LastWriteTimeUtc
        $dstTime = (Get-Item -LiteralPath $installedLock).LastWriteTimeUtc
        if ($srcTime -gt $dstTime) {
            return $true
        }
    }
    return $false
}

function Resolve-EdzetVersion {
    param([Parameter(Mandatory = $true)][string]$RepoRoot)
    $rawVersion = $env:EDZET_VERSION
    if ([string]::IsNullOrWhiteSpace($rawVersion)) {
        $versionFile = Join-Path $RepoRoot 'internal\version\VERSION'
        if (-not (Test-Path -LiteralPath $versionFile -PathType Leaf)) {
            throw "Version file not found: $versionFile"
        }
        $rawVersion = [System.IO.File]::ReadAllText($versionFile, [System.Text.UTF8Encoding]::new($false))
    }
    $version = $rawVersion.Trim()
    $numericHead = ($version -split '[-+]')[0]
    if ($numericHead -notmatch '^[0-9]+(\.[0-9]+){0,3}$') {
        throw "EDZET_VERSION must start with a numeric version such as 0.1.0 (got '$version')."
    }
    $parts = @($numericHead -split '\.')
    while ($parts.Count -lt 4) {
        $parts += '0'
    }
    $version4 = ($parts[0..3] -join '.')
    return @{
        Version  = $version
        Version4 = $version4
    }
}

function Resolve-ElectronVersion {
    param([Parameter(Mandatory = $true)][string]$RepoRoot)
    $stageHelper = Join-Path $RepoRoot 'build\windows\stage-app.mjs'
    $electronDir = Join-Path $RepoRoot 'electron'
    $output = & node $stageHelper '--print-electron-version' '--electron-dir' $electronDir
    if ($LASTEXITCODE -ne 0) {
        throw "Failed to resolve Electron version via build/windows/stage-app.mjs."
    }
    $ver = (($output -join '') + '').Trim()
    if ([string]::IsNullOrWhiteSpace($ver)) {
        throw "Resolved Electron version is empty."
    }
    return $ver
}

function Get-ExpectedElectronSha256 {
    param(
        [Parameter(Mandatory = $true)][string]$SumsPath,
        [Parameter(Mandatory = $true)][string]$ZipName
    )
    if (-not (Test-Path -LiteralPath $SumsPath -PathType Leaf)) {
        return $null
    }
    foreach ($line in [System.IO.File]::ReadAllLines($SumsPath)) {
        if ($line -match '^\s*([0-9a-fA-F]{64})\s+\*?(.+?)\s*$') {
            $hash = $Matches[1].ToLowerInvariant()
            $name = $Matches[2]
            if ($name -eq $ZipName) {
                return $hash
            }
        }
    }
    return $null
}

function Invoke-DownloadFile {
    param(
        [Parameter(Mandatory = $true)][string]$Url,
        [Parameter(Mandatory = $true)][string]$OutFile
    )
    [Net.ServicePointManager]::SecurityProtocol = (
        [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
    )
    $prevProgress = $ProgressPreference
    $ProgressPreference = 'SilentlyContinue'
    try {
        $maxAttempts = 3
        for ($attempt = 1; $attempt -le $maxAttempts; $attempt++) {
            try {
                Invoke-WebRequest -Uri $Url -OutFile $OutFile -UseBasicParsing
                return
            } catch {
                if ($attempt -eq $maxAttempts) {
                    throw "Failed to download $Url after $maxAttempts attempts: $($_.Exception.Message)"
                }
                Start-Sleep -Seconds 2
            }
        }
    } finally {
        $ProgressPreference = $prevProgress
    }
}

function Get-ElectronZip {
    param(
        [Parameter(Mandatory = $true)][string]$ElectronVersion,
        [Parameter(Mandatory = $true)][string]$ElectronArch,
        [Parameter(Mandatory = $true)][string]$CacheDir,
        [Parameter(Mandatory = $true)][string]$StageDir
    )
    New-Item -ItemType Directory -Path $CacheDir -Force | Out-Null

    $zipName = "electron-v$ElectronVersion-win32-$ElectronArch.zip"
    $sumsCache = Join-Path $CacheDir "SHASUMS256-v$ElectronVersion.txt"
    $zipCache = Join-Path $CacheDir $zipName
    $baseUrl = "https://github.com/electron/electron/releases/download/v$ElectronVersion"

    $wantSha = Get-ExpectedElectronSha256 -SumsPath $sumsCache -ZipName $zipName
    if (-not $wantSha) {
        $sumsTmp = Join-Path $StageDir 'SHASUMS256.txt.tmp'
        Write-Info "Downloading SHASUMS256.txt for Electron v$ElectronVersion..."
        Invoke-DownloadFile -Url "$baseUrl/SHASUMS256.txt" -OutFile $sumsTmp
        Move-Item -LiteralPath $sumsTmp -Destination $sumsCache -Force
        $wantSha = Get-ExpectedElectronSha256 -SumsPath $sumsCache -ZipName $zipName
        if (-not $wantSha) {
            throw "Could not find SHA-256 entry for $zipName in $baseUrl/SHASUMS256.txt"
        }
    }

    if (Test-Path -LiteralPath $zipCache -PathType Leaf) {
        $gotSha = (Get-FileHash -LiteralPath $zipCache -Algorithm SHA256).Hash.ToLowerInvariant()
        if ($gotSha -ne $wantSha) {
            Write-Warning "Cached $zipName failed SHA-256 verification; re-downloading..."
            Remove-Item -LiteralPath $zipCache -Force
        }
    }

    if (-not (Test-Path -LiteralPath $zipCache -PathType Leaf)) {
        $zipTmp = Join-Path $StageDir "$zipName.tmp"
        Write-Info "Downloading $zipName..."
        Invoke-DownloadFile -Url "$baseUrl/$zipName" -OutFile $zipTmp
        $gotSha = (Get-FileHash -LiteralPath $zipTmp -Algorithm SHA256).Hash.ToLowerInvariant()
        if ($gotSha -ne $wantSha) {
            Remove-Item -LiteralPath $zipTmp -Force -ErrorAction SilentlyContinue
            throw "SHA-256 mismatch for ${zipName}: got $gotSha, expected $wantSha"
        }
        Move-Item -LiteralPath $zipTmp -Destination $zipCache -Force
    } else {
        Write-Info "Using verified cached Electron zip: $zipCache"
    }

    return $zipCache
}

function Stage-ElectronRuntime {
    param(
        [Parameter(Mandatory = $true)][string]$RepoRoot,
        [Parameter(Mandatory = $true)][string]$ElectronVersion,
        [Parameter(Mandatory = $true)][string]$TargetArch,
        [Parameter(Mandatory = $true)][string]$ElectronArch,
        [Parameter(Mandatory = $true)][string]$DestDir,
        [Parameter(Mandatory = $true)][string]$CacheDir,
        [Parameter(Mandatory = $true)][string]$StageDir
    )
    $localDist = Join-Path $RepoRoot 'electron\node_modules\electron\dist'
    $localExe = Join-Path $localDist 'electron.exe'
    $localVerFile = Join-Path $localDist 'version'

    $canReuseLocal = $false
    $reuseSkipReason = 'electron\node_modules\electron\dist not present'

    if ((Test-Path -LiteralPath $localExe -PathType Leaf) -and
        (Test-Path -LiteralPath $localVerFile -PathType Leaf)) {
        $installedVer = ([System.IO.File]::ReadAllText($localVerFile, [System.Text.UTF8Encoding]::new($false))).Trim()
        if ($installedVer.StartsWith('v')) {
            $installedVer = $installedVer.Substring(1)
        }
        if ($installedVer -ne $ElectronVersion) {
            $reuseSkipReason = "installed Electron version ($installedVer) != expected ($ElectronVersion)"
        } else {
            try {
                $installedArch = Get-PeArchitecture -ExePath $localExe
                if ($installedArch -eq $TargetArch) {
                    $canReuseLocal = $true
                } else {
                    $reuseSkipReason = "installed Electron arch ($installedArch) != target ($TargetArch)"
                }
            } catch {
                $reuseSkipReason = "unable to inspect local electron.exe ($($_.Exception.Message))"
            }
        }
    }

    New-Item -ItemType Directory -Path $DestDir -Force | Out-Null

    if ($canReuseLocal) {
        Write-Info "Reusing installed Electron v$ElectronVersion ($TargetArch) from electron\node_modules\electron\dist (zero download)"
        Get-ChildItem -LiteralPath $localDist -Force | ForEach-Object {
            Copy-Item -LiteralPath $_.FullName -Destination $DestDir -Recurse -Force
        }
        return
    }

    Write-Info "Fetching official Electron v$ElectronVersion ($ElectronArch) zip ($reuseSkipReason)..."
    $zipPath = Get-ElectronZip `
        -ElectronVersion $ElectronVersion `
        -ElectronArch $ElectronArch `
        -CacheDir $CacheDir `
        -StageDir $StageDir
    [System.IO.Compression.ZipFile]::ExtractToDirectory($zipPath, $DestDir)
}

function Build-GoCore {
    param(
        [Parameter(Mandatory = $true)][string]$TargetArch,
        [Parameter(Mandatory = $true)][string]$OutExe
    )
    $prevGoos = $env:GOOS
    $prevGoarch = $env:GOARCH
    $prevCgo = $env:CGO_ENABLED
    try {
        $env:GOOS = 'windows'
        $env:GOARCH = $TargetArch
        $env:CGO_ENABLED = '0'
        Invoke-Checked -Command 'go' -Arguments @(
            'build',
            '-tags', 'production',
            '-trimpath',
            '-ldflags', '-s -w',
            '-o', $OutExe,
            './cmd/edzet'
        ) -Label 'go build ./cmd/edzet'
    } finally {
        if ($null -eq $prevGoos) { Remove-Item Env:GOOS -ErrorAction SilentlyContinue } else { $env:GOOS = $prevGoos }
        if ($null -eq $prevGoarch) { Remove-Item Env:GOARCH -ErrorAction SilentlyContinue } else { $env:GOARCH = $prevGoarch }
        if ($null -eq $prevCgo) { Remove-Item Env:CGO_ENABLED -ErrorAction SilentlyContinue } else { $env:CGO_ENABLED = $prevCgo }
    }
}

function Start-IsolatedEdzet {
    param(
        [Parameter(Mandatory = $true)][string]$ExePath,
        [Parameter(Mandatory = $true)][string]$WorkingDir,
        [Parameter(Mandatory = $true)][string]$ProfileRoot
    )
    $dataDir = Join-Path $ProfileRoot 'data'
    $userDataDir = Join-Path $ProfileRoot 'user-data'
    $vaultDir = Join-Path $ProfileRoot 'vault'

    New-Item -ItemType Directory -Path $dataDir -Force | Out-Null
    New-Item -ItemType Directory -Path $userDataDir -Force | Out-Null
    New-Item -ItemType Directory -Path $vaultDir -Force | Out-Null

    $psi = New-Object System.Diagnostics.ProcessStartInfo
    $psi.FileName = $ExePath
    $psi.WorkingDirectory = $WorkingDir
    $psi.UseShellExecute = $false
    # Strip ELECTRON_RUN_AS_NODE so launching from Electron-hosted shells (T3 Code, VS Code) starts GUI mode.
    if ($psi.EnvironmentVariables.ContainsKey('ELECTRON_RUN_AS_NODE')) {
        $psi.EnvironmentVariables.Remove('ELECTRON_RUN_AS_NODE')
    }
    $psi.EnvironmentVariables['EDZET_DATA_DIR'] = $dataDir
    $psi.EnvironmentVariables['EDZET_USER_DATA'] = $userDataDir
    $psi.EnvironmentVariables['EDZET_VAULT_DIR'] = $vaultDir

    $proc = [System.Diagnostics.Process]::Start($psi)
    if ($null -eq $proc) {
        throw "Failed to launch $ExePath."
    }

    Write-Step "Launched isolated local Edzet test instance (PID $($proc.Id))"
    Write-Info "Executable:      $ExePath"
    Write-Info "EDZET_DATA_DIR:  $dataDir"
    Write-Info "EDZET_USER_DATA: $userDataDir"
    Write-Info "EDZET_VAULT_DIR: $vaultDir"
    Write-Info "Personal Edzet data and installed Edzet instances are untouched."
}

# Resolve -PrebuiltCore relative to the caller's working directory before switching to repo root.
$resolvedPrebuiltCore = ''
if (-not [string]::IsNullOrWhiteSpace($PrebuiltCore)) {
    if (-not (Test-Path -LiteralPath $PrebuiltCore -PathType Leaf)) {
        throw "Prebuilt edzet-core.exe not found at: $PrebuiltCore"
    }
    $resolvedPrebuiltCore = (Resolve-Path -LiteralPath $PrebuiltCore).Path
}

$repoRoot = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '..\..')).Path
$targetArch = Resolve-TargetArch -Requested $Arch
$electronArch = if ($targetArch -eq 'arm64') { 'arm64' } else { 'x64' }
$bundleName = "Edzet-windows-$targetArch"
$releaseRoot = Join-Path $repoRoot 'release'
$finalOutDir = Join-Path $releaseRoot $bundleName
$finalZipPath = Join-Path $releaseRoot "$bundleName.zip"
$devProfileRoot = Join-Path $env:TEMP 'edzet-local-dev'
$stageDir = $null

Push-Location -LiteralPath $repoRoot
try {
    # -------------------------------------------------------------------------
    # 1. Prerequisite checks & early lock check
    # -------------------------------------------------------------------------
    Write-Step "Checking prerequisites (target: windows/$targetArch)"

    if (-not (Get-Command node -ErrorAction SilentlyContinue)) {
        throw (
            "Node.js ('node') was not found on PATH.`n" +
            "Install Node.js LTS on Windows with:`n" +
            "  winget install -e --id OpenJS.NodeJS.LTS`n" +
            "Then reopen PowerShell and re-run build/windows/build.ps1."
        )
    }
    if (-not (Get-Command npm -ErrorAction SilentlyContinue)) {
        throw (
            "npm was not found on PATH.`n" +
            "Install Node.js LTS (includes npm) with:`n" +
            "  winget install -e --id OpenJS.NodeJS.LTS`n" +
            "Then reopen PowerShell and re-run build/windows/build.ps1."
        )
    }

    $hasGo = [bool](Get-Command go -ErrorAction SilentlyContinue)
    $needsGoBuild = (-not $SkipGo) -and ([string]::IsNullOrWhiteSpace($resolvedPrebuiltCore))
    if ($needsGoBuild -and -not $hasGo) {
        throw (
            "Go ('go') was not found on PATH.`n" +
            "Install Go on Windows with:`n" +
            "  winget install -e --id GoLang.Go`n" +
            "Then reopen PowerShell and re-run build/windows/build.ps1.`n" +
            "(Tip: You can also test frontend/Electron changes without Go by passing -PrebuiltCore <path-to-edzet-core.exe>.)"
        )
    }

    $nodeVer = ((& node -v) -join '').Trim()
    if ($hasGo) {
        $goVer = ((& go version) -join '').Trim()
        Write-Info "node $nodeVer | $goVer"
    } else {
        Write-Info "node $nodeVer | go not installed (using prebuilt/existing edzet-core.exe)"
    }

    $requiredFiles = @(
        'build\windows\patch-pe.mjs',
        'build\windows\stage-app.mjs',
        'build\windows\Edzet.ico',
        'build\windows\README.txt',
        'electron\package.json'
    )
    foreach ($rel in $requiredFiles) {
        $abs = Join-Path $repoRoot $rel
        if (-not (Test-Path -LiteralPath $abs -PathType Leaf)) {
            throw "Required build file is missing: $rel"
        }
    }

    # Validate existing core binary early when -SkipGo or -PrebuiltCore is used.
    $coreSourcePath = ''
    if (-not [string]::IsNullOrWhiteSpace($resolvedPrebuiltCore)) {
        $coreArch = Get-PeArchitecture -ExePath $resolvedPrebuiltCore
        if ($coreArch -ne $targetArch) {
            throw "Prebuilt edzet-core.exe architecture mismatch: got $coreArch, expected $targetArch ($resolvedPrebuiltCore)."
        }
        $coreSourcePath = $resolvedPrebuiltCore
    } elseif ($SkipGo) {
        $existingCore = Join-Path $finalOutDir 'resources\bin\edzet-core.exe'
        if (-not (Test-Path -LiteralPath $existingCore -PathType Leaf)) {
            throw (
                "Cannot use -SkipGo because no previous edzet-core.exe exists at:`n" +
                "  $existingCore`n" +
                "Run once without -SkipGo (or pass -PrebuiltCore <path-to-edzet-core.exe>)."
            )
        }
        $coreArch = Get-PeArchitecture -ExePath $existingCore
        if ($coreArch -ne $targetArch) {
            throw "Existing edzet-core.exe architecture mismatch: got $coreArch, expected $targetArch ($existingCore)."
        }
        $coreSourcePath = $existingCore
    }

    # Fail fast before spending build time if the target release folder is locked.
    Assert-TargetNotLocked -ReleaseDir $finalOutDir

    $verInfo = Resolve-EdzetVersion -RepoRoot $repoRoot
    $version = $verInfo.Version
    $version4 = $verInfo.Version4
    $electronVersion = Resolve-ElectronVersion -RepoRoot $repoRoot
    Write-Info "Edzet $version ($version4) | Electron $electronVersion | output: release\$bundleName\"

    # -------------------------------------------------------------------------
    # 2. Dependencies (smart npm ci)
    # -------------------------------------------------------------------------
    $frontendDir = Join-Path $repoRoot 'frontend'
    $electronDir = Join-Path $repoRoot 'electron'

    if ((-not $SkipFrontend) -or $Test) {
        if (Test-DepsNeedInstall -ProjectDir $frontendDir -Force:$CleanDeps) {
            Write-Step 'Installing frontend dependencies (npm ci --prefix frontend)'
            Invoke-Checked -Command 'npm' -Arguments @('ci', '--prefix', 'frontend') -Label 'npm ci --prefix frontend'
        } else {
            Write-Info 'frontend\node_modules is up to date (pass -CleanDeps to reinstall)'
        }
    }

    if (Test-DepsNeedInstall -ProjectDir $electronDir -Force:$CleanDeps -RequiredSubpaths @('resedit')) {
        Write-Step 'Installing Electron dependencies (npm ci --prefix electron)'
        Invoke-Checked -Command 'npm' -Arguments @('ci', '--prefix', 'electron') -Label 'npm ci --prefix electron'
    } else {
        Write-Info 'electron\node_modules is up to date (pass -CleanDeps to reinstall)'
    }

    # -------------------------------------------------------------------------
    # 3. Build frontend & Electron
    # -------------------------------------------------------------------------
    $frontendIndex = Join-Path $repoRoot 'frontend\dist\index.html'
    if ($SkipFrontend) {
        if (-not (Test-Path -LiteralPath $frontendIndex -PathType Leaf)) {
            throw "Cannot use -SkipFrontend because frontend\dist\index.html does not exist. Run without -SkipFrontend first."
        }
        Write-Info 'Skipping frontend build (-SkipFrontend); reusing existing frontend\dist'
    } else {
        Write-Step 'Building frontend (npm run build --prefix frontend)'
        Invoke-Checked -Command 'npm' -Arguments @('run', 'build', '--prefix', 'frontend') -Label 'npm run build --prefix frontend'
        if (-not (Test-Path -LiteralPath $frontendIndex -PathType Leaf)) {
            throw "Frontend build succeeded but frontend\dist\index.html is missing."
        }
    }

    Write-Step 'Building Electron TypeScript shell (npm run build --prefix electron)'
    Invoke-Checked -Command 'npm' -Arguments @('run', 'build', '--prefix', 'electron') -Label 'npm run build --prefix electron'
    if (-not (Test-Path -LiteralPath (Join-Path $repoRoot 'electron\dist\main.js') -PathType Leaf)) {
        throw "Electron build succeeded but electron\dist\main.js is missing."
    }

    # -------------------------------------------------------------------------
    # 4. Optional pre-staging test suite (-Test)
    # -------------------------------------------------------------------------
    if ($Test) {
        Write-Step 'Running frontend typecheck (npm run check --prefix frontend)'
        Invoke-Checked -Command 'npm' -Arguments @('run', 'check', '--prefix', 'frontend') -Label 'npm run check --prefix frontend'

        Write-Step 'Running Electron unit tests (npm test --prefix electron)'
        Invoke-Checked -Command 'npm' -Arguments @('test', '--prefix', 'electron') -Label 'npm test --prefix electron'

        if ($hasGo) {
            Write-Step 'Running targeted Go tests (browser, canvas, app, desktop)'
            Invoke-Checked -Command 'go' -Arguments @(
                'test',
                './internal/browser/...',
                './internal/canvas/...',
                './internal/app/...',
                './internal/desktop/...'
            ) -Label 'go test (targeted)'
        } else {
            Write-Warning 'Skipping Go tests under -Test because Go is not installed and -PrebuiltCore/-SkipGo was supplied.'
        }
    }

    # -------------------------------------------------------------------------
    # 5. Stage complete bundle inside release\.edzet-windows-local.*
    # -------------------------------------------------------------------------
    New-Item -ItemType Directory -Path $releaseRoot -Force | Out-Null
    $stageId = [System.Guid]::NewGuid().ToString('N').Substring(0, 8)
    $stageDir = Join-Path $releaseRoot ".edzet-windows-local.$PID.$stageId"
    $stageOut = Join-Path $stageDir $bundleName
    New-Item -ItemType Directory -Path $stageDir -Force | Out-Null

    $cacheDir = $env:EDZET_ELECTRON_CACHE
    if ([string]::IsNullOrWhiteSpace($cacheDir)) {
        $homeBase = $env:USERPROFILE
        if ([string]::IsNullOrWhiteSpace($homeBase)) {
            $homeBase = $HOME
        }
        $cacheDir = Join-Path $homeBase '.cache\edzet-electron'
    }

    Write-Step "Staging Electron runtime for windows/$targetArch"
    Stage-ElectronRuntime `
        -RepoRoot $repoRoot `
        -ElectronVersion $electronVersion `
        -TargetArch $targetArch `
        -ElectronArch $electronArch `
        -DestDir $stageOut `
        -CacheDir $cacheDir `
        -StageDir $stageDir

    $electronExe = Join-Path $stageOut 'electron.exe'
    $edzetExe = Join-Path $stageOut 'Edzet.exe'
    if (-not (Test-Path -LiteralPath $electronExe -PathType Leaf)) {
        throw "Electron runtime did not contain electron.exe in $stageOut"
    }
    Move-Item -LiteralPath $electronExe -Destination $edzetExe -Force

    $defaultAsar = Join-Path $stageOut 'resources\default_app.asar'
    if (Test-Path -LiteralPath $defaultAsar) {
        Remove-Item -LiteralPath $defaultAsar -Force
    }

    Write-Step 'Stamping and verifying PE icon & version metadata on Edzet.exe'
    Invoke-Checked -Command 'node' -Arguments @(
        'build\windows\patch-pe.mjs',
        '--exe', $edzetExe,
        '--icon', 'build\windows\Edzet.ico',
        '--version', $version,
        '--version4', $version4
    ) -Label 'patch-pe.mjs'

    $shellArch = Get-PeArchitecture -ExePath $edzetExe
    if ($shellArch -ne $targetArch) {
        throw "$bundleName\Edzet.exe is $shellArch, expected $targetArch."
    }

    Invoke-Checked -Command 'node' -Arguments @(
        'build\windows\patch-pe.mjs',
        '--verify',
        '--exe', $edzetExe,
        '--expect-icon', 'build\windows\Edzet.ico',
        '--expect-version', $version,
        '--expect-version4', $version4,
        '--expect-product', 'Edzet',
        '--expect-original-filename', 'Edzet.exe'
    ) -Label 'patch-pe.mjs --verify'

    Write-Step 'Staging Electron app payload (resources\app)'
    $stageAppDir = Join-Path $stageOut 'resources\app'
    Invoke-Checked -Command 'node' -Arguments @(
        'build\windows\stage-app.mjs',
        '--electron-dir', 'electron',
        '--out', $stageAppDir
    ) -Label 'stage-app.mjs'

    $stageBinDir = Join-Path $stageOut 'resources\bin'
    $stageCoreExe = Join-Path $stageBinDir 'edzet-core.exe'
    New-Item -ItemType Directory -Path $stageBinDir -Force | Out-Null

    if (-not [string]::IsNullOrWhiteSpace($coreSourcePath)) {
        if (-not [string]::IsNullOrWhiteSpace($resolvedPrebuiltCore)) {
            Write-Step "Copying prebuilt edzet-core.exe ($targetArch)"
        } else {
            Write-Step "Reusing existing edzet-core.exe (-SkipGo)"
            if (-not $SkipFrontend) {
                Write-Info 'Note: -SkipGo reuses the previous edzet-core.exe; omit -SkipGo when frontend changes need re-embedding.'
            }
        }
        Copy-Item -LiteralPath $coreSourcePath -Destination $stageCoreExe -Force
    } else {
        Write-Step "Building Go core binary (GOOS=windows GOARCH=$targetArch CGO_ENABLED=0)"
        Build-GoCore -TargetArch $targetArch -OutExe $stageCoreExe
    }

    $stagedCoreArch = Get-PeArchitecture -ExePath $stageCoreExe
    if ($stagedCoreArch -ne $targetArch) {
        throw "$bundleName\resources\bin\edzet-core.exe is $stagedCoreArch, expected $targetArch."
    }

    Copy-Item -LiteralPath (Join-Path $repoRoot 'build\windows\Edzet.ico') -Destination (Join-Path $stageOut 'Edzet.ico') -Force
    Copy-Item -LiteralPath (Join-Path $repoRoot 'build\windows\README.txt') -Destination (Join-Path $stageOut 'README.txt') -Force

    # Verify packaged layout before archiving or swapping.
    $mustExistNonEmpty = @(
        $edzetExe,
        $stageCoreExe,
        (Join-Path $stageAppDir 'package.json'),
        (Join-Path $stageAppDir 'dist\main.js'),
        (Join-Path $stageOut 'Edzet.ico'),
        (Join-Path $stageOut 'README.txt')
    )
    foreach ($f in $mustExistNonEmpty) {
        if (-not (Test-Path -LiteralPath $f -PathType Leaf) -or (Get-Item -LiteralPath $f).Length -le 0) {
            throw "Packaged layout verification failed; missing or empty file: $f"
        }
    }
    if (Test-Path -LiteralPath $defaultAsar) {
        throw "Packaged layout verification failed; default_app.asar was not removed."
    }
    if (Test-Path -LiteralPath $electronExe) {
        throw "Packaged layout verification failed; electron.exe was not renamed to Edzet.exe."
    }

    $stageZipPath = ''
    if ($Zip) {
        Write-Step "Creating and verifying release\$bundleName.zip"
        $stageZipPath = Join-Path $stageDir "$bundleName.zip"
        [System.IO.Compression.ZipFile]::CreateFromDirectory(
            $stageOut,
            $stageZipPath,
            [System.IO.Compression.CompressionLevel]::Optimal,
            $true
        )
        $archive = [System.IO.Compression.ZipFile]::OpenRead($stageZipPath)
        try {
            $hasEdzetEntry = $false
            foreach ($entry in $archive.Entries) {
                $normName = $entry.FullName.Replace('\', '/')
                if ($normName -eq "$bundleName/Edzet.exe") {
                    $hasEdzetEntry = $true
                    break
                }
            }
            if (-not $hasEdzetEntry) {
                throw "Zip verification failed: $bundleName/Edzet.exe not found in $stageZipPath"
            }
        } finally {
            $archive.Dispose()
        }
    }

    # -------------------------------------------------------------------------
    # 6. Atomic publish swap (with rollback if replacement fails)
    # -------------------------------------------------------------------------
    Write-Step "Publishing release\$bundleName\"
    Assert-TargetNotLocked -ReleaseDir $finalOutDir

    $previousBackup = Join-Path $stageDir "previous-$targetArch"
    $movedPrevious = $false
    try {
        if (Test-Path -LiteralPath $finalOutDir) {
            Move-Item -LiteralPath $finalOutDir -Destination $previousBackup -Force
            $movedPrevious = $true
        }
        Move-Item -LiteralPath $stageOut -Destination $finalOutDir -Force
    } catch {
        if ($movedPrevious -and (Test-Path -LiteralPath $previousBackup) -and (-not (Test-Path -LiteralPath $finalOutDir))) {
            try {
                Move-Item -LiteralPath $previousBackup -Destination $finalOutDir -Force
            } catch {
                Write-Warning "Rollback failed while restoring ${finalOutDir}: $($_.Exception.Message)"
            }
        }
        throw
    }

    if ($Zip -and -not [string]::IsNullOrWhiteSpace($stageZipPath)) {
        Move-Item -LiteralPath $stageZipPath -Destination $finalZipPath -Force
        Write-Info "Zip archive written to $finalZipPath"
    }

    $stopwatch.Stop()
    Write-Step ("Windows build ready in {0:N1}s: {1}" -f $stopwatch.Elapsed.TotalSeconds, $finalOutDir)

    # -------------------------------------------------------------------------
    # 7. Isolated dev profile reset & optional launch (-CleanProfile / -Run)
    # -------------------------------------------------------------------------
    if ($CleanProfile) {
        Write-Step "Cleaning isolated dev profile: $devProfileRoot"
        if (Test-Path -LiteralPath $devProfileRoot) {
            try {
                Remove-Item -LiteralPath $devProfileRoot -Recurse -Force
            } catch {
                throw (
                    "Failed to wipe isolated dev profile '$devProfileRoot': $($_.Exception.Message)`n" +
                    "Close any running local Edzet test window and try again."
                )
            }
        }
    }

    if ($Run) {
        Start-IsolatedEdzet `
            -ExePath (Join-Path $finalOutDir 'Edzet.exe') `
            -WorkingDir $finalOutDir `
            -ProfileRoot $devProfileRoot
    }
} finally {
    if (-not [string]::IsNullOrWhiteSpace($stageDir) -and (Test-Path -LiteralPath $stageDir)) {
        Remove-Item -LiteralPath $stageDir -Recurse -Force -ErrorAction SilentlyContinue
    }
    Pop-Location
}
