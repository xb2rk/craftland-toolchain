<#
.SYNOPSIS
  Phase 11.2 observatory: watch a project's editorGen output directory and
  log every content change (file, size, SHA-256 prefix, mtime) as JSONL to
  %TEMP%\fc11-editorgen-watch.jsonl. Polls every 250ms.

  EditorGen is deleted and regenerated on every compile by stock
  CompileInternal, so this log shows exactly when files appear/change/
  vanish during an editor session. Join with fc-compile-dedupe.log,
  fc11-observatory.jsonl (trial timing spec) and fcwrap-telemetry.jsonl
  using scripts\p11-join-observatory.py.

.EXAMPLE
  pwsh -File scripts\p11-editorgen-watch.ps1
  pwsh -File scripts\p11-editorgen-watch.ps1 -ProjectRoot "D:\Craftland Projects\DigAPet"
#>
[CmdletBinding()]
param(
  [string]$ProjectRoot = "D:\Craftland Projects\PlantsVsZombiesFCC",
  [int]$IntervalMs = 250
)

$ErrorActionPreference = "Continue"
$genDir = Join-Path $ProjectRoot "Temp\UGCLanguage\editorGen"
$log = Join-Path $env:TEMP "fc11-editorgen-watch.jsonl"

function Snapshot {
  $state = @{}
  if (Test-Path -LiteralPath $genDir) {
    foreach ($f in Get-ChildItem -LiteralPath $genDir -File -ErrorAction SilentlyContinue) {
      $hash = ""
      try { $hash = (Get-FileHash -LiteralPath $f.FullName -Algorithm SHA256 -ErrorAction Stop).Hash.Substring(0, 16) } catch { $hash = "unreadable" }
      $state[$f.Name] = "$($f.Length)/$hash/$($f.LastWriteTime.ToString('o'))"
    }
  }
  return $state
}

$prev = Snapshot
Add-Content -Path $log -Value (@{ ts = (Get-Date -Format o); event = "start"; dir = $genDir; files = $prev } | ConvertTo-Json -Compress)
Write-Host "watching $genDir -> $log"
while ($true) {
  Start-Sleep -Milliseconds $IntervalMs
  $cur = Snapshot
  $changed = @()
  foreach ($k in ($cur.Keys + $prev.Keys | Select-Object -Unique)) {
    if ($cur[$k] -ne $prev[$k]) { $changed += $k }
  }
  if ($changed.Count -gt 0) {
    $rec = @{ ts = (Get-Date -Format o); event = "change"; files = $changed; state = $cur }
    Add-Content -Path $log -Value ($rec | ConvertTo-Json -Compress -Depth 4)
    $prev = $cur
  }
}
