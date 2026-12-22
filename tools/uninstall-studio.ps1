param(
  [string]$StudioDir = $env:CRAFTLAND_STUDIO_DIR,
  [string]$SlotDir = ""
)

$ErrorActionPreference = "Stop"
$repo = Split-Path -Parent $PSScriptRoot

function Resolve-SlotDir([string]$studioDir, [string]$slotDir) {
  if ($slotDir) { return $slotDir }
  $default = Join-Path $env:LOCALAPPDATA "Programs\Craftland Studio\resources\LocalData\Utilities\UGCLanguage\release"
  if (-not $studioDir) {
    if (Test-Path $default) { return $default }
    $studioDir = Read-Host "Nhap duong dan thu muc Craftland Studio (vd: D:\Craftland Studio)"
  }
  if (-not $studioDir) { throw "Chua co duong dan Studio. Truyen -StudioDir hoac -SlotDir." }
  $candidate = Join-Path $studioDir "resources\LocalData\Utilities\UGCLanguage\release"
  if (Test-Path $candidate) { return $candidate }
  if (Test-Path $studioDir) { return $studioDir }
  throw "Khong tim thay slot compiler tai: $candidate"
}

$slot = Resolve-SlotDir -studioDir $StudioDir -slotDir $SlotDir
Push-Location (Join-Path $repo "tools")
& go run ./cmd/crafttool uninstall --slot "$slot"
$code = $LASTEXITCODE
Pop-Location
if ($code -ne 0) {
  Write-Host "[error] uninstall failed (exit $code). Neu slot nam trong Program Files, hay chay PowerShell as Administrator."
  throw "uninstall failed (exit $code)"
}
Write-Host "[ok] Restored stock compiler."
