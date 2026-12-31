<#
.SYNOPSIS
  Phase 11.3 regen matrix: snapshot EditorGenSymbol.json every time its
  content changes. Polls every 250ms; when a new SHA-256 appears and the
  file is stable across two consecutive polls (not mid-write), copies it to
  %TEMP%\fc11-symsnaps\<yyyyMMdd-HHmmss>-<hash8>.json and appends one JSONL
  line to %TEMP%\fc11-symsnaps\index.jsonl.

  Whole-file hashes alone cannot say WHAT churns between regens; the
  snapshots feed scripts\p11-symbol-diff.py, which classifies differing
  leaves (random registration/UID suffixes vs numeric IDs vs ordering vs
  real semantic changes).

.EXAMPLE
  pwsh -File scripts\p11-symbol-watch.ps1
  pwsh -File scripts\p11-symbol-watch.ps1 -ProjectRoot "D:\Craftland Projects\DigAPet"
#>
[CmdletBinding()]
param(
  [string]$ProjectRoot = "D:\Craftland Projects\PlantsVsZombiesFCC",
  [int]$IntervalMs = 250
)

$ErrorActionPreference = "Continue"
$symPath = Join-Path $ProjectRoot "Temp\UGCLanguage\editorGen\EditorGenSymbol.json"
$snapDir = Join-Path $env:TEMP "fc11-symsnaps"
New-Item -ItemType Directory -Force -Path $snapDir | Out-Null
$index = Join-Path $snapDir "index.jsonl"

function HashOf($p) {
  try { return (Get-FileHash -LiteralPath $p -Algorithm SHA256 -ErrorAction Stop).Hash } catch { return $null }
}

$seen = @{}
$prevHash = $null
$prevStable = $null
Write-Host "symbol watcher: $symPath -> $snapDir"
while ($true) {
  Start-Sleep -Milliseconds $IntervalMs
  $h = HashOf $symPath
  if ($null -eq $h) { continue }
  if ($h -eq $prevHash) {
    # second consecutive poll with same hash: file settled, snapshot once
    if (-not $seen.ContainsKey($h)) {
      $seen[$h] = $true
      $stamp = Get-Date -Format "yyyyMMdd-HHmmss"
      $name = "$stamp-$($h.Substring(0,8)).json"
      try {
        Copy-Item -LiteralPath $symPath -Destination (Join-Path $snapDir $name) -Force -ErrorAction Stop
        $rec = @{ ts = (Get-Date -Format o); hash = $h; file = $name; bytes = (Get-Item -LiteralPath $symPath).Length }
        Add-Content -Path $index -Value ($rec | ConvertTo-Json -Compress)
        Write-Host "snapshot $name"
      } catch { }
    }
    $prevStable = $h
  }
  $prevHash = $h
}
