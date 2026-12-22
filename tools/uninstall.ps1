<#
.SYNOPSIS
  Uninstalls Craftland Toolchain (restores stock compiler and app.asar backup).

.PARAMETER StudioDir
  Craftland Studio install directory. Auto-detected when omitted.
  Env: CRAFTLAND_STUDIO_DIR

.PARAMETER SlotDir
  Compiler slot directory override (advanced).

.PARAMETER SkipCompiler
  Skip compiler restore.

.PARAMETER SkipAsar
  Skip app.asar restore.

.EXAMPLE
  pwsh -ExecutionPolicy Bypass -File .\tools\uninstall.ps1 -StudioDir "C:\Program Files\Craftland Studio"
#>
[CmdletBinding()]
param(
  [string]$StudioDir = $env:CRAFTLAND_STUDIO_DIR,
  [string]$SlotDir = "",
  [switch]$SkipCompiler,
  [switch]$SkipAsar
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

function Restore-Compiler([string]$RepoRoot, [string]$Slot) {
  Assert-Command "go"
  Invoke-Native "go" @("run", "./cmd/crafttool", "uninstall", "--slot", $Slot) (Join-Path $RepoRoot "tools")
  Write-Info "Stock compiler restored in: $Slot"
}

function Restore-Asar([string]$Studio) {
  $resources = Join-Path $Studio "resources"
  $target = Join-Path $resources "app.asar"
  $backup = Join-Path $resources "app.asar.bak"
  if (-not (Test-Path -LiteralPath $backup)) {
    Write-Warn "No app.asar backup found: $backup (skipped)."
    return
  }
  Copy-Item -LiteralPath $backup -Destination $target -Force
  Write-Info "app.asar restored from backup: $backup"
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
    Restore-Compiler $repoRoot $slot
  } catch {
    Write-Err $_.Exception.Message
    Write-Err "If this is a file-permission error and Studio is under Program Files, rerun PowerShell as Administrator."
    exit $Exit.General
  }
}

if (-not $SkipAsar) {
  try {
    Restore-Asar $studio
  } catch {
    Write-Err $_.Exception.Message
    Write-Err "If this is a file-permission error and Studio is under Program Files, rerun PowerShell as Administrator."
    exit $Exit.General
  }
}

Write-Info "Uninstall completed successfully."
exit $Exit.Success
