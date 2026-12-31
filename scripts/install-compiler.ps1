<#
.SYNOPSIS
  Installs fccompile (unified dev CLI + Studio slot wrapper)
  built from this checkout.

.DESCRIPTION
  Builds compiler/cmd/fccompile with the local Go toolchain
  and installs it to -InstallDir (default
  %LOCALAPPDATA%\craftland-toolchain\bin), adding that directory
  to the user PATH. Writes an fcwrap.json template beside the
  binary (mode: serve) only if none exists yet.

  -Slot additionally installs fccompile INTO the Studio compiler
  slot (the directory Studio invokes fccompile.exe from; the
  binary auto-detects slot argv and runs the wrapper),
  backing the stock binary up to fccompile.stock.exe first.
  This is the dangerous publish-slot replacement: type REPLACE
  to confirm. Rollback: run with -Uninstall to restore, or copy
  fccompile.stock.exe back over fccompile.exe yourself.

  -Uninstall removes the installed binaries (and restores the
  stock slot binary if a backup exists).

.EXAMPLE
  powershell -ExecutionPolicy Bypass -File tools\install.ps1
  powershell -ExecutionPolicy Bypass -File tools\install.ps1 -Slot
#>
[CmdletBinding()]
param(
    [string]$InstallDir = (Join-Path $env:LOCALAPPDATA "craftland-toolchain\bin"),
    [string]$SlotDir = "",
    [switch]$Slot,
    [switch]$Uninstall
)

$ErrorActionPreference = "Stop"
$repoRoot = Split-Path -Parent $PSScriptRoot

function Resolve-StockReleaseDir {
    if ($env:CRAFTLAND_STOCK_RELEASE) { return $env:CRAFTLAND_STOCK_RELEASE }
    return Join-Path $env:LOCALAPPDATA "Programs\Craftland Studio\resources\LocalData\Utilities\UGCLanguage\release"
}

if ($Uninstall) {
    foreach ($name in @("fccompile.exe", "fcwrap.exe", "fcwrap.json")) {
        $p = Join-Path $InstallDir $name
        if (Test-Path $p) { Remove-Item $p; Write-Host "removed $p" }
    }
    if ($SlotDir -or $Slot) {
        $dir = if ($SlotDir) { $SlotDir } else { Resolve-StockReleaseDir }
        $backup = Join-Path $dir "fccompile.stock.exe"
        $slotExe = Join-Path $dir "fccompile.exe"
        if (Test-Path $backup) {
            Copy-Item $backup $slotExe -Force
            Write-Host "restored stock compiler at $slotExe"
        }
    }
    Write-Host "uninstall done (PATH entry left in place; remove $InstallDir from PATH manually if desired)"
    return
}

# --- build -----------------------------------------------------------
$stage = Join-Path ([IO.Path]::GetTempPath()) ("craftland-install-" + [guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Force $stage | Out-Null
try {
    Push-Location $repoRoot
    try {
        foreach ($bin in @("fccompile")) {
            Write-Host "building $bin ..."
            & go build -trimpath -o (Join-Path $stage "$bin.exe") "./compiler/cmd/$bin"
            if ($LASTEXITCODE -ne 0) { throw "go build $bin failed" }
        }
    } finally { Pop-Location }

    New-Item -ItemType Directory -Force $InstallDir | Out-Null
    foreach ($bin in @("fccompile")) {
        Copy-Item (Join-Path $stage "$bin.exe") (Join-Path $InstallDir "$bin.exe") -Force
        Write-Host "installed $InstallDir\$bin.exe"
    }

    # Config template beside the binaries (the exeDir/fcwrap.json
    # discovery slot). Never overwrite an existing config.
    $cfgPath = Join-Path $InstallDir "fcwrap.json"
    if (-not (Test-Path $cfgPath)) {
        $stockExe = Join-Path (Resolve-StockReleaseDir) "fccompile.exe"
        if (-not (Test-Path $stockExe)) { $stockExe = "" }
        $cfg = [ordered]@{
            mode               = "serve"
            stockExe           = $stockExe
            workers            = 0
            cacheEnabled       = $true
            cacheMaxAgeDays    = 14
            lockTimeoutSeconds = 600
            allowlist          = @()
            dangerousEnabled   = $false
        }
        ($cfg | ConvertTo-Json) | Set-Content -Path $cfgPath -Encoding UTF8
        Write-Host "wrote config template $cfgPath (mode: serve; edit stockExe/mode as needed)"
    } else {
        Write-Host "kept existing config $cfgPath"
    }

    # User PATH (idempotent).
    $userPath = [Environment]::GetEnvironmentVariable("PATH", "User")
    if (($userPath -split ";") -notcontains $InstallDir) {
        [Environment]::SetEnvironmentVariable("PATH", "$userPath;$InstallDir", "User")
        Write-Host "added $InstallDir to user PATH (restart terminal to pick it up)"
    }

    if ($Slot) {
        $dir = if ($SlotDir) { $SlotDir } else { Resolve-StockReleaseDir }
        $slotExe = Join-Path $dir "fccompile.exe"
        $backup = Join-Path $dir "fccompile.stock.exe"
        Write-Host ""
        Write-Host "WARNING: installing fccompile into the Studio compiler slot:" -ForegroundColor Yellow
        Write-Host "  slot:   $slotExe"
        Write-Host "  backup: $backup (created from current stock binary if absent)"
        Write-Host "Mode in fcwrap.json still decides routing (serve default = ours answers preview/editor debug builds with stock fallback; publish/build stay stock unless dangerous mode is unlocked in the project config + slot consent)."
        $confirm = Read-Host "Type REPLACE to continue"
        if ($confirm -ne "REPLACE") { Write-Host "aborted; bin install above is unaffected"; return }
        if ((Test-Path $slotExe) -and -not (Test-Path $backup)) {
            Copy-Item $slotExe $backup
            Write-Host "backed up stock compiler to $backup"
        }
        Copy-Item (Join-Path $InstallDir "fccompile.exe") $slotExe -Force
        Write-Host "installed fccompile into Studio slot. Rollback: scripts\install.ps1 -Uninstall -Slot"
    }

    Write-Host ""
    Write-Host "done. Quick checks:"
    Write-Host "  fccompile cache stats"
    Write-Host "  (per-project config overrides: .fcwrap.json in the project root)"
} finally {
    Remove-Item $stage -Recurse -Force -ErrorAction SilentlyContinue
}
