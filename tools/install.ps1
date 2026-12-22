<#
.SYNOPSIS
  Installs Craftland Toolchain (compiler + app.asar) into Craftland Studio.

.PARAMETER StudioDir
  Craftland Studio install directory. Auto-detected when omitted.
  Env: CRAFTLAND_STUDIO_DIR

.PARAMETER SlotDir
  Compiler slot directory override (advanced).

.PARAMETER SkipCompiler
  Skip compiler installation.

.PARAMETER SkipAsar
  Skip app.asar build/apply.

.PARAMETER NoApplyAsar
  Build app.asar candidate only; do not copy it into Studio.

.EXAMPLE
  pwsh -ExecutionPolicy Bypass -File .\tools\install.ps1 -StudioDir "C:\Program Files\Craftland Studio"
#>
[CmdletBinding()]
param(
  [string]$StudioDir = $env:CRAFTLAND_STUDIO_DIR,
  [string]$SlotDir = "",
  [switch]$SkipCompiler,
  [switch]$SkipAsar,
  [switch]$NoApplyAsar
)

Set-StrictMode -Version Latest
$ErrorActionPreference = "Stop"
if (Get-Variable -Name PSNativeCommandUseErrorActionPreference -ErrorAction SilentlyContinue) {
  $PSNativeCommandUseErrorActionPreference = $false
}

$Exit = @{
  Success      = 0
  General      = 1
  InvalidArgs  = 2
  Prerequisite = 3
  NotFound     = 4
}

function Write-Info([string]$Message) { Write-Host "[INFO] $Message" }
function Write-Warn([string]$Message) { Write-Warning $Message }
function Write-Err([string]$Message)  { Write-Host "[ERROR] $Message" -ForegroundColor Red }

function Fail([int]$Code, [string]$Message) {
  Write-Err $Message
  exit $Code
}

function Assert-Command([string]$Name) {
  if (-not (Get-Command $Name -ErrorAction SilentlyContinue)) {
    Fail $Exit.Prerequisite "Required command not found: $Name. Install it and ensure it is in PATH."
  }
}

function Resolve-StudioDir([string]$Requested) {
  if ($Requested) {
    $resolved = $Requested.Trim().Trim('"').Trim("'")
    if (Test-Path -LiteralPath $resolved) { return (Resolve-Path -LiteralPath $resolved).Path }
    Fail $Exit.NotFound "Studio directory not found: $resolved"
  }

  $candidates = @(
    (Join-Path $env:LOCALAPPDATA "Programs\\Craftland Studio"),
    (Join-Path ${env:ProgramFiles} "Craftland Studio"),
    (Join-Path ${env:ProgramFiles(x86)} "Craftland Studio")
  ) | Where-Object { $_ -and (Test-Path -LiteralPath $_) }
  $candidates = @($candidates)

  if ($candidates.Count -gt 0) {
    Write-Info "Detected Craftland Studio: $($candidates[0])"
    return $candidates[0]
  }

  Fail $Exit.NotFound "Could not detect Craftland Studio. Re-run with -StudioDir ""C:\Program Files\Craftland Studio""."
}

function Resolve-CompilerSlot([string]$Studio, [string]$Override) {
  if ($Override) {
    if (Test-Path -LiteralPath $Override) { return (Resolve-Path -LiteralPath $Override).Path }
    Fail $Exit.NotFound "Compiler slot directory not found: $Override"
  }
  $slot = Join-Path $Studio "resources\LocalData\Utilities\UGCLanguage\release"
  if (Test-Path -LiteralPath $slot) { return $slot }
  Fail $Exit.NotFound "Compiler slot not found: $slot. Pass -SlotDir if your Studio layout is different."
}

function Invoke-Native([string]$File, [string[]]$Arguments, [string]$WorkDir) {
  $display = "$File $($Arguments -join ' ')"
  Write-Info "Run: $display"
  Push-Location $WorkDir
  try {
    & $File @Arguments
    $code = $LASTEXITCODE
  } finally {
    Pop-Location
  }
  if ($code -ne 0) {
    Fail $Exit.General "Command failed (exit $code): $display"
  }
}

function Install-Compiler([string]$RepoRoot, [string]$Slot) {
  Assert-Command "go"
  $tempExe = Join-Path $env:TEMP "craftland-fccompiler.exe"
  Invoke-Native "go" @("build", "-o", $tempExe, "./cmd/fccompiler") (Join-Path $RepoRoot "compiler")
  Invoke-Native "go" @("run", "./cmd/crafttool", "install", "--from", $tempExe, "--slot", $Slot) (Join-Path $RepoRoot "tools")
  Write-Info "Compiler installed to: $Slot"
}

function Install-Asar([string]$RepoRoot, [string]$Studio, [bool]$Apply) {
  Assert-Command "node"
  Assert-Command "npm"

  $asarDir = Join-Path $RepoRoot "asar"
  $distDir = Join-Path $RepoRoot "dist"
  $specsOut = Join-Path $distDir "_specs"
  $candidate = Join-Path $distDir "app.patched.asar"
  $resources = Join-Path $Studio "resources"
  $target = Join-Path $resources "app.asar"
  $backup = Join-Path $resources "app.asar.bak"

  # Stock source priority: explicit known stock > app.real.asar > our backup > live app.asar.
  # Prefer a candidate whose SHA256 starts with 50f8678c (the verified baseline).
  $stockCandidates = @(
    @(
      (Join-Path $resources "app.asar.stock-50f8678c"),
      (Join-Path $resources "app.real.asar"),
      $backup,
      $target
    ) | Where-Object { Test-Path -LiteralPath $_ }
  )

  if ($stockCandidates.Count -eq 0) {
    Fail $Exit.NotFound "Stock app.asar not found in: $resources"
  }

  $stock = $null
  foreach ($candidate in @($stockCandidates)) {
    $candidateHash = (Get-FileHash -LiteralPath $candidate -Algorithm SHA256).Hash.ToLower()
    if ($candidateHash.StartsWith("50f8678c")) {
      $stock = $candidate
      $stockHash = $candidateHash
      break
    }
  }
  if (-not $stock) {
    $stock = $stockCandidates[0]
    $stockHash = (Get-FileHash -LiteralPath $stock -Algorithm SHA256).Hash.ToLower()
  }

  # Preserve the original stock before any apply, so reinstalls can rebuild from it.
  if ($stock -eq $target -and -not (Test-Path -LiteralPath $backup)) {
    Copy-Item -LiteralPath $target -Destination $backup -Force
    Write-Info "Stock backup created: $backup"
  }

  Write-Info "Stock source: $stock"
  Write-Info "Stock SHA256: $stockHash"
  if (-not $stockHash.StartsWith("50f8678c")) {
    Write-Warn "Stock hash does not start with 50f8678c (the stock this spec set was verified against)."
    Write-Warn "If build fails with signature mismatches, your Craftland Studio version may differ from the supported version, or the stock file is not the original."
  }

  New-Item -ItemType Directory -Force -Path $distDir | Out-Null

  if (-not (Test-Path -LiteralPath (Join-Path $asarDir "node_modules"))) {
    Invoke-Native "npm" @("ci") $asarDir
  }
  Invoke-Native "npm" @("run", "build") $asarDir
  Invoke-Native "node" @("dist/src/cli.js", "specs", "stage", "--specs", "specs", "--out", $specsOut) $asarDir
  Invoke-Native "node" @("dist/src/cli.js", "build", "--stock", $stock, "--specs", $specsOut, "--out", $candidate, "--strict-anchors", "--strict-dupes", "--strict-signatures") $asarDir

  if (-not $Apply) {
    Write-Info "app.asar candidate built: $candidate"
    Write-Info "Apply skipped (-NoApplyAsar)."
    return
  }

  if (-not (Test-Path -LiteralPath $target)) { Fail $Exit.NotFound "Target app.asar not found: $target" }
  if (-not (Test-Path -LiteralPath $backup)) {
    # Should not happen (backup is created above), but keep as a safety net.
    Copy-Item -LiteralPath $target -Destination $backup -Force
    Write-Info "Backup created: $backup"
  } else {
    Write-Info "Backup exists: $backup"
  }
  Copy-Item -LiteralPath $candidate -Destination $target -Force
  Write-Info "app.asar applied: $target"
}

$repoRoot = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot "..")).Path

if ($SkipCompiler -and $SkipAsar) {
  Fail $Exit.InvalidArgs "Nothing to do: both -SkipCompiler and -SkipAsar were set."
}

$studio = Resolve-StudioDir $StudioDir
Write-Info "Studio directory: $studio"

if (-not $SkipCompiler) {
  $slot = Resolve-CompilerSlot $studio $SlotDir
  Write-Info "Compiler slot: $slot"
  try {
    Install-Compiler $repoRoot $slot
  } catch {
    Write-Err $_.Exception.Message
    Write-Err "If this is a file-permission error and Studio is under Program Files, rerun PowerShell as Administrator."
    exit $Exit.General
  }
}

if (-not $SkipAsar) {
  try {
    Install-Asar $repoRoot $studio (-not $NoApplyAsar)
  } catch {
    Write-Err $_.Exception.Message
    Write-Err "If this is a file-permission error and Studio is under Program Files, rerun PowerShell as Administrator."
    exit $Exit.General
  }
}

Write-Info "Install completed successfully."
exit $Exit.Success
