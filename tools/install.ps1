<#
.SYNOPSIS
  Installs Craftland Toolchain (compiler + app.asar) into Craftland Studio.

.DESCRIPTION
  Compiler install is delegated to `crafttool install`, which backs up stock
  compiler binaries once (*.real.exe) before swapping in the toolchain build.

  app.asar install is hash-guarded:
  - uses resources\app.real.asar as trusted stock backup
  - if app.real.asar is missing but app.asar is a verified stock hash, auto-creates app.real.asar
  - refuses to auto-backup/patch from an unknown or modified app.asar
  - builds a patched candidate from the verified stock, then applies it (unless -NoApplyAsar)

  Stock hash source of truth: tools/stock-hashes.json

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
  pwsh -ExecutionPolicy Bypass -File .\tools\install.ps1

.EXAMPLE
  pwsh -ExecutionPolicy Bypass -File .\tools\install.ps1 -StudioDir "C:\Program Files\Craftland Studio" -NoApplyAsar
#>
[CmdletBinding()]
param(
  [string]$StudioDir = $env:CRAFTLAND_STUDIO_DIR,
  [string]$SlotDir = "",
  [switch]$SkipCompiler,
  [switch]$SkipAsar,
  [switch]$NoApplyAsar
)

. (Join-Path $PSScriptRoot "studio-common.ps1")
Invoke-ToolchainMain -Action install -StudioDir $StudioDir -SlotDir $SlotDir -SkipCompiler:$SkipCompiler -SkipAsar:$SkipAsar -NoApplyAsar:$NoApplyAsar
