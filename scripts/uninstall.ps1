<#
.SYNOPSIS
  Uninstalls Craftland Toolchain (restores stock compiler and/or stock app.asar).

.DESCRIPTION
  Compiler restore is delegated to `crafttool uninstall`, which restores stock
  compiler binaries from the one-time *.real.exe backups.

  app.asar restore is hash-guarded:
  - requires resources\app.real.asar
  - verifies app.real.asar SHA256 against tools/stock-hashes.json before restore
  - copies verified stock backup back to resources\app.asar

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
  pwsh -ExecutionPolicy Bypass -File .\tools\uninstall.ps1

.EXAMPLE
  pwsh -ExecutionPolicy Bypass -File .\tools\uninstall.ps1 -StudioDir "C:\Program Files\Craftland Studio" -SkipCompiler
#>
[CmdletBinding()]
param(
  [string]$StudioDir = $env:CRAFTLAND_STUDIO_DIR,
  [string]$SlotDir = "",
  [switch]$SkipCompiler,
  [switch]$SkipAsar
)

. (Join-Path $PSScriptRoot "studio-common.ps1")
Invoke-ToolchainMain -Action uninstall -StudioDir $StudioDir -SlotDir $SlotDir -SkipCompiler:$SkipCompiler -SkipAsar:$SkipAsar
