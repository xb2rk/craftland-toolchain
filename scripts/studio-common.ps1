# Shared helpers for scripts/install.ps1 and scripts/uninstall.ps1.
# Dot-sourced by entrypoint scripts; do not execute directly.

Set-StrictMode -Version Latest
$ErrorActionPreference = "Stop"
if (Get-Variable -Name PSNativeCommandUseErrorActionPreference -ErrorAction SilentlyContinue) {
  $PSNativeCommandUseErrorActionPreference = $false
}

$script:ToolchainExit = @{
  Success      = 0
  General      = 1
  InvalidArgs  = 2
  Prerequisite = 3
  NotFound     = 4
}

function Write-Info([string]$Message) { Write-Host "[INFO] $Message" }
function Write-WarnLine([string]$Message) { Write-Host "[WARN] $Message" -ForegroundColor Yellow }
function Write-Err([string]$Message) { Write-Host "[ERROR] $Message" -ForegroundColor Red }

function New-ToolchainException([int]$Code, [string]$Message) {
  $ex = New-Object System.Exception($Message)
  $ex.Data["ExitCode"] = $Code
  return $ex
}

function Fail([int]$Code, [string]$Message) {
  throw (New-ToolchainException -Code $Code -Message $Message)
}

function Get-ToolchainExitCode([object]$ErrorRecord) {
  try {
    $code = $ErrorRecord.Exception.Data["ExitCode"]
    if ($null -ne $code) { return [int]$code }
  } catch {}
  return $script:ToolchainExit.General
}

function Test-PermissionDenied([object]$ErrorRecord) {
  $ex = $ErrorRecord.Exception
  while ($null -ne $ex) {
    if ($ex -is [System.UnauthorizedAccessException]) { return $true }
    $msg = [string]$ex.Message
    if ($msg -match '(?i)access is denied|permission|unauthorized|EPERM|operation not permitted') { return $true }
    $ex = $ex.InnerException
  }
  return $false
}

function Assert-Command([string]$Name) {
  if (-not (Get-Command $Name -ErrorAction SilentlyContinue)) {
    Fail $script:ToolchainExit.Prerequisite "Required command not found: $Name. Install it and ensure it is in PATH."
  }
}

function Resolve-RepoRoot() {
  return (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot "..")).Path
}

function Resolve-StudioDir([string]$Requested) {
  if ($Requested) {
    $resolved = $Requested.Trim().Trim('"').Trim("'")
    if (Test-Path -LiteralPath $resolved) { return (Resolve-Path -LiteralPath $resolved).Path }
    Fail $script:ToolchainExit.NotFound "Studio directory not found: $resolved"
  }

  $candidates = @(
    (Join-Path $env:LOCALAPPDATA "Programs\Craftland Studio"),
    (Join-Path ${env:ProgramFiles} "Craftland Studio"),
    (Join-Path ${env:ProgramFiles(x86)} "Craftland Studio")
  ) | Where-Object { $_ -and (Test-Path -LiteralPath $_) }

  $candidates = @($candidates)
  if ($candidates.Count -gt 0) {
    Write-Info "Detected Craftland Studio: $($candidates[0])"
    return $candidates[0]
  }

  Fail $script:ToolchainExit.NotFound "Could not detect Craftland Studio. Re-run with -StudioDir ""C:\Program Files\Craftland Studio""."
}

function Resolve-CompilerSlot([string]$Studio, [string]$Override) {
  if ($Override) {
    if (Test-Path -LiteralPath $Override) { return (Resolve-Path -LiteralPath $Override).Path }
    Fail $script:ToolchainExit.NotFound "Compiler slot directory not found: $Override"
  }
  $slot = Join-Path $Studio "resources\LocalData\Utilities\UGCLanguage\release"
  if (Test-Path -LiteralPath $slot) { return $slot }
  Fail $script:ToolchainExit.NotFound "Compiler slot not found: $slot. Pass -SlotDir if your Studio layout is different."
}

function Invoke-Native([string]$File, [string[]]$Arguments, [string]$WorkDir) {
  $display = "$File $($Arguments -join ' ')"
  Write-Info "Run: $display (cwd: $WorkDir)"
  Push-Location $WorkDir
  try {
    # Out-Host: keep native stdout on the host so a caller capturing this
    # function's return value does not also capture hundreds of log lines.
    & $File @Arguments | Out-Host
    $code = $LASTEXITCODE
  } finally {
    Pop-Location
  }
  if ($code -ne 0) {
    Fail $script:ToolchainExit.General "Command failed (exit $code): $display"
  }
}

function Get-FileSha256Lower([string]$Path) {
  try {
    return (Get-FileHash -LiteralPath $Path -Algorithm SHA256).Hash.ToLowerInvariant()
  } catch {
    # Fallback for shells where Get-FileHash is unavailable/broken.
    $sha = [System.Security.Cryptography.SHA256]::Create()
    try {
      $stream = [System.IO.File]::OpenRead($Path)
      try { $bytes = $sha.ComputeHash($stream) }
      finally { $stream.Dispose() }
      return ([System.BitConverter]::ToString($bytes) -replace '-', '').ToLowerInvariant()
    } finally { $sha.Dispose() }
  }
}

function Get-StockHashesPath([string]$RepoRoot) {
  return Join-Path $RepoRoot "tools\stock-hashes.json"
}

function Get-ExpectedAppAsarHash([string]$RepoRoot) {
  $path = Get-StockHashesPath $RepoRoot
  if (-not (Test-Path -LiteralPath $path)) {
    Fail $script:ToolchainExit.NotFound "Stock hash manifest not found: $path"
  }
  try {
    $manifest = Get-Content -LiteralPath $path -Raw | ConvertFrom-Json
  } catch {
    Fail $script:ToolchainExit.InvalidArgs "Stock hash manifest is not valid JSON: $path. $($_.Exception.Message)"
  }
  $hash = [string]$manifest.appAsar.sha256
  if (-not $hash) {
    Fail $script:ToolchainExit.InvalidArgs "Stock hash manifest missing appAsar.sha256: $path"
  }
  $hash = $hash.Trim().ToLowerInvariant()
  if ($hash -notmatch '^[0-9a-f]{64}$') {
    Fail $script:ToolchainExit.InvalidArgs "Stock hash manifest has invalid appAsar.sha256 (expected 64-char hex): $path"
  }
  return $hash
}

function Get-AsarPaths([string]$Studio) {
  $resources = Join-Path $Studio "resources"
  return @{
    Resources = $resources
    Target    = (Join-Path $resources "app.asar")
    Backup    = (Join-Path $resources "app.real.asar")
  }
}

function Resolve-StockAsarBackup([string]$RepoRoot, [string]$Studio) {
  $paths = Get-AsarPaths $Studio
  $target = [string]$paths.Target
  $backup = [string]$paths.Backup
  $expected = Get-ExpectedAppAsarHash $RepoRoot

  Write-Info "Expected stock app.asar SHA256: $expected"

  if (Test-Path -LiteralPath $backup) {
    $backupHash = Get-FileSha256Lower $backup
    Write-Info "Stock backup: $backup"
    Write-Info "Stock backup SHA256: $backupHash"
    if ($backupHash -ne $expected) {
      Fail $script:ToolchainExit.InvalidArgs "Stock backup hash mismatch: expected $expected, got $backupHash. Refusing to use a non-matching app.real.asar. Replace it with the original unmodified Studio app.asar (stock), then retry."
    }
    return @{ Paths = $paths; Stock = $backup; ExpectedHash = $expected; BackupCreated = $false }
  }

  if (-not (Test-Path -LiteralPath $target)) {
    Fail $script:ToolchainExit.NotFound "Stock backup not found: $backup. Target app.asar also not found: $target. Place the original unmodified Studio app.asar as app.real.asar (SHA256 $expected), then retry."
  }

  $targetHash = Get-FileSha256Lower $target
  Write-Info "Current app.asar: $target"
  Write-Info "Current app.asar SHA256: $targetHash"
  if ($targetHash -ne $expected) {
    Fail $script:ToolchainExit.InvalidArgs "Stock backup not found ($backup) and current app.asar is not the known stock. Expected SHA256 $expected, got $targetHash. Refusing to auto-backup an unknown/modified app.asar. Restore the original unmodified Studio app.asar, or place it as app.real.asar, then retry."
  }

  Copy-Item -LiteralPath $target -Destination $backup -Force
  $backupHash = Get-FileSha256Lower $backup
  if ($backupHash -ne $expected) {
    Fail $script:ToolchainExit.General "Auto-backup verification failed: $backup hash $backupHash does not match expected $expected."
  }
  Write-Info "Stock backup created: $backup (from verified stock app.asar)"
  return @{ Paths = $paths; Stock = $backup; ExpectedHash = $expected; BackupCreated = $true }
}

function Invoke-CompilerInstall([string]$RepoRoot, [string]$Slot) {
  Assert-Command "go"
  $tempExe = Join-Path $env:TEMP "craftland-fccompile.exe"
  try {
    $versionFile = Join-Path $RepoRoot "VERSION"
    $version = if (Test-Path -LiteralPath $versionFile) { (Get-Content -LiteralPath $versionFile -TotalCount 1).Trim() } else { "dev" }
    if (-not $version) { $version = "dev" }
    Invoke-Native "go" @("build", "-trimpath", "-ldflags", "-X craftland/compiler/internal/studiowrap.Version=$version", "-o", $tempExe, "./cmd/fccompile") (Join-Path $RepoRoot "compiler")
    Invoke-Native "go" @("run", "./cmd/crafttool", "install", "--from", $tempExe, "--slot", $Slot) (Join-Path $RepoRoot "tools")
    Write-Info "Compiler installed to: $Slot"
  } finally {
    if (Test-Path -LiteralPath $tempExe) {
      Remove-Item -LiteralPath $tempExe -Force -ErrorAction SilentlyContinue
    }
  }
}

function Invoke-CompilerRestore([string]$RepoRoot, [string]$Slot) {
  Assert-Command "go"
  Invoke-Native "go" @("run", "./cmd/crafttool", "uninstall", "--slot", $Slot) (Join-Path $RepoRoot "tools")
  Write-Info "Stock compiler restored in: $Slot"
}

function Invoke-AsarInstall([string]$RepoRoot, [string]$Studio, [bool]$Apply) {
  Assert-Command "node"
  Assert-Command "npm"

  $asarDir = Join-Path (Join-Path $RepoRoot "asar") "v2"
  $distDir = Join-Path $RepoRoot "dist"
  $candidate = Join-Path $distDir "app.patched.asar"

  $resolved = Resolve-StockAsarBackup -RepoRoot $RepoRoot -Studio $Studio
  $paths = $resolved.Paths
  $stock = [string]$resolved.Stock
  $target = [string]$paths.Target

  if ($Apply -and -not (Test-Path -LiteralPath $target)) {
    Write-WarnLine "Target app.asar not found: $target. It will be created from the patched candidate."
  }

  New-Item -ItemType Directory -Force -Path $distDir | Out-Null

  # npm 12 throws EALLOWSCRIPTS on cli/env allow-scripts in project installs
  # before it ever reads package.json#allowScripts. `npm run install:studio`
  # leaks the user config value as npm_config_allow_scripts into this process,
  # so drop it for child npm processes. The project policy itself lives in
  # asar/v2/package.json#allowScripts (all deps false: no lifecycle scripts).
  Remove-Item Env:npm_config_allow_scripts -ErrorAction SilentlyContinue

  if (-not (Test-Path -LiteralPath (Join-Path $asarDir "node_modules"))) {
    # --ignore-scripts: asar deps (typescript/@types/node) have no lifecycle scripts.
    Invoke-Native "npm" @("ci", "--ignore-scripts") $asarDir
  } else {
    Write-Info "asar/node_modules exists; skipping npm ci"
  }

  Invoke-Native "npm" @("run", "build") $asarDir
  Invoke-Native "node" @("dist/src/cli.js", "build", "--stock", $stock, "--catalog", "catalog", "--out", $candidate, "--strict") $asarDir

  if (-not (Test-Path -LiteralPath $candidate)) {
    Fail $script:ToolchainExit.General "Expected candidate was not produced: $candidate"
  }
  $candidateHash = Get-FileSha256Lower $candidate
  Write-Info "app.asar candidate: $candidate"
  Write-Info "app.asar candidate SHA256: $candidateHash"

  if (-not $Apply) {
    Write-Info "Apply skipped (-NoApplyAsar)."
    return @{ Applied = $false; Candidate = $candidate; CandidateHash = $candidateHash; Stock = $stock }
  }

  Copy-Item -LiteralPath $candidate -Destination $target -Force
  $appliedHash = Get-FileSha256Lower $target
  Write-Info "app.asar applied: $target"
  Write-Info "app.asar applied SHA256: $appliedHash"
  if ($appliedHash -ne $candidateHash) {
    Fail $script:ToolchainExit.General "Applied app.asar hash mismatch: expected candidate $candidateHash, got $appliedHash."
  }
  Invoke-PatchmodsSync -RepoRoot $RepoRoot -Studio $Studio
  return @{ Applied = $true; Candidate = $candidate; CandidateHash = $candidateHash; Stock = $stock; Target = $target; TargetHash = $appliedHash }
}

function Invoke-PatchmodsSync([string]$RepoRoot, [string]$Studio) {
  # Phase 11.6: the _patchmods runtime is a separate deployable from
  # app.asar (loader snippets in the candidate load modules from
  # LocalData/Utilities/_patchmods at editor startup). Installing
  # only app.asar silently left a stale runtime behind (found in
  # the 11.5 audit: installed copy dated 2026-12-25). Sync runs the
  # v1 loader-sync (hash-verifying, never deletes) with --allow-live
  # because this installer is the explicit consent gate; moving
  # sync ownership into crafttool is tracked under Tools
  # consolidation in docs/ROADMAP.md.
  $v1Dir = Join-Path $RepoRoot "asar\v1"
  $cli = Join-Path $v1Dir "dist\src\cli.js"
  if (-not (Test-Path -LiteralPath $cli)) {
    # Fresh checkouts ship no v1 dist; build it the same way the
    # v2 path above bootstraps itself (--ignore-scripts: no
    # lifecycle scripts in either package's allowScripts policy).
    Write-Info "Patchmods sync CLI missing ($cli); building asar/v1 first."
    Assert-Command "npm"
    Remove-Item Env:npm_config_allow_scripts -ErrorAction SilentlyContinue
    if (-not (Test-Path -LiteralPath (Join-Path $v1Dir "node_modules"))) {
      Invoke-Native "npm" @("ci", "--ignore-scripts") $v1Dir
    }
    Invoke-Native "npm" @("run", "build") $v1Dir
    if (-not (Test-Path -LiteralPath $cli)) {
      Fail $script:ToolchainExit.Prerequisite "Patchmods sync CLI still not found after v1 build: $cli."
    }
  }
  $dest = Join-Path $Studio "resources\LocalData\Utilities\_patchmods"
  Invoke-Native "node" @("asar/v1/dist/src/cli.js", "loader", "sync", "--source", "asar/v2/dist/runtime", "--dest", $dest, "--allow-live", "--apply") $RepoRoot
  $srcModule = Join-Path $RepoRoot "asar\v2\dist\runtime\modules\compile-dedupe.js"
  $dstModule = Join-Path $dest "modules\compile-dedupe.js"
  if ((Test-Path -LiteralPath $srcModule) -and (Test-Path -LiteralPath $dstModule)) {
    $srcHash = Get-FileSha256Lower $srcModule
    $dstHash = Get-FileSha256Lower $dstModule
    if ($srcHash -ne $dstHash) {
      Fail $script:ToolchainExit.General "Patchmods verify failed: compile-dedupe.js hash mismatch (source $srcHash, destination $dstHash)."
    }
    Write-Info "Patchmods runtime synced + verified: $dest"
  }
}

function Invoke-AsarRestore([string]$RepoRoot, [string]$Studio) {
  $paths = Get-AsarPaths $Studio
  $backup = [string]$paths.Backup
  $target = [string]$paths.Target
  $expected = Get-ExpectedAppAsarHash $RepoRoot

  if (-not (Test-Path -LiteralPath $backup)) {
    Fail $script:ToolchainExit.NotFound "Stock backup not found: $backup. Cannot restore app.asar. Place the original unmodified Studio app.asar as app.real.asar (SHA256 $expected), then retry."
  }

  $backupHash = Get-FileSha256Lower $backup
  Write-Info "Stock backup: $backup"
  Write-Info "Stock backup SHA256: $backupHash"
  if ($backupHash -ne $expected) {
    Fail $script:ToolchainExit.InvalidArgs "Stock backup hash mismatch: expected $expected, got $backupHash. Refusing to restore a non-matching app.real.asar."
  }

  Copy-Item -LiteralPath $backup -Destination $target -Force
  $restoredHash = Get-FileSha256Lower $target
  if ($restoredHash -ne $expected) {
    Fail $script:ToolchainExit.General "Restore verification failed: $target hash $restoredHash does not match expected $expected."
  }
  Write-Info "app.asar restored: $target"
  Write-Info "app.asar restored SHA256: $restoredHash"
  return @{ Restored = $true; Target = $target; TargetHash = $restoredHash; Backup = $backup }
}

function Write-Preflight([string]$Action, [string]$RepoRoot, [string]$Studio, [string]$Slot, [bool]$DoCompiler, [bool]$DoAsar, [bool]$ApplyAsar) {
  Write-Info "Action: $Action"
  Write-Info "Repo root: $RepoRoot"
  Write-Info "Studio dir: $Studio"
  if ($DoCompiler) { Write-Info "Compiler slot: $Slot" } else { Write-Info "Compiler: skipped" }
  if ($DoAsar) {
    $paths = Get-AsarPaths $Studio
    Write-Info "app.asar target: $($paths.Target)"
    Write-Info "app.asar backup: $($paths.Backup)"
    if ($Action -eq "install") {
      if ($ApplyAsar) { Write-Info "app.asar mode: build + apply" } else { Write-Info "app.asar mode: build only (-NoApplyAsar)" }
    } else {
      Write-Info "app.asar mode: restore from backup"
    }
  } else {
    Write-Info "app.asar: skipped"
  }
}

function Invoke-ToolchainMain {
  param(
    [Parameter(Mandatory = $true)][ValidateSet("install", "uninstall")][string]$Action,
    [string]$StudioDir = $env:CRAFTLAND_STUDIO_DIR,
    [string]$SlotDir = "",
    [switch]$SkipCompiler,
    [switch]$SkipAsar,
    [switch]$NoApplyAsar
  )

  $repoRoot = Resolve-RepoRoot
  if ($SkipCompiler -and $SkipAsar) {
    Fail $script:ToolchainExit.InvalidArgs "Nothing to do: both -SkipCompiler and -SkipAsar were set."
  }

  $studio = Resolve-StudioDir $StudioDir
  $slot = ""
  if (-not $SkipCompiler) {
    $slot = Resolve-CompilerSlot $studio $SlotDir
  }

  $applyAsar = -not $NoApplyAsar
  Write-Preflight -Action $Action -RepoRoot $repoRoot -Studio $studio -Slot $slot -DoCompiler (-not $SkipCompiler) -DoAsar (-not $SkipAsar) -ApplyAsar $applyAsar

  $summary = @()

  if (-not $SkipCompiler) {
    try {
      if ($Action -eq "install") {
        Invoke-CompilerInstall -RepoRoot $repoRoot -Slot $slot
        $summary += "compiler: installed"
      } else {
        Invoke-CompilerRestore -RepoRoot $repoRoot -Slot $slot
        $summary += "compiler: restored"
      }
    } catch {
      $code = Get-ToolchainExitCode $_
      Write-Err $_.Exception.Message
      if (Test-PermissionDenied $_) {
        Write-Err "Permission denied. If Studio is under Program Files, rerun PowerShell as Administrator."
      }
      exit $code
    }
  } else {
    $summary += "compiler: skipped"
  }

  if (-not $SkipAsar) {
    try {
      if ($Action -eq "install") {
        $result = Invoke-AsarInstall -RepoRoot $repoRoot -Studio $studio -Apply $applyAsar
        if ($result.Applied) { $summary += "app.asar: built+applied" } else { $summary += "app.asar: built (not applied)" }
      } else {
        $null = Invoke-AsarRestore -RepoRoot $repoRoot -Studio $studio
        $summary += "app.asar: restored"
      }
    } catch {
      $code = Get-ToolchainExitCode $_
      Write-Err $_.Exception.Message
      if (Test-PermissionDenied $_) {
        Write-Err "Permission denied. If Studio is under Program Files, rerun PowerShell as Administrator."
      }
      exit $code
    }
  } else {
    $summary += "app.asar: skipped"
  }

  Write-Info "Summary: $($summary -join '; ')"
  if ($Action -eq "install") { Write-Info "Install completed successfully." } else { Write-Info "Uninstall completed successfully." }
  exit $script:ToolchainExit.Success
}


