param(
  [string]$StudioDir = $env:CRAFTLAND_STUDIO_DIR,
  [string]$SlotDir = "",
  [string]$From = "",
  [switch]$Build
)

$ErrorActionPreference = "Stop"
$repo = Split-Path -Parent $PSScriptRoot

function Resolve-SlotDir([string]$studioDir, [string]$slotDir) {
  if ($slotDir) { return $slotDir }
  $default = Join-Path $env:LOCALAPPDATA "Programs\Craftland Studio\resources\LocalData\Utilities\UGCLanguage\release"
  if (-not $studioDir) {
    if (Test-Path $default) {
      Write-Host "[install] Found default Studio slot: $default"
      return $default
    }
    $studioDir = Read-Host "Nhap duong dan thu muc Craftland Studio (vd: D:\Craftland Studio)"
  }
  if (-not $studioDir) { throw "Chua co duong dan Studio. Truyen -StudioDir hoac -SlotDir." }
  $candidate = Join-Path $studioDir "resources\LocalData\Utilities\UGCLanguage\release"
  if (Test-Path $candidate) { return $candidate }
  if (Test-Path $studioDir) { return $studioDir } # user passed slot dir directly
  throw "Khong tim thay slot compiler tai: $candidate"
}

$slot = Resolve-SlotDir -studioDir $StudioDir -slotDir $SlotDir
if (-not (Test-Path $slot)) { throw "Slot dir khong ton tai: $slot" }

if (-not $From) {
  $From = Join-Path $env:TEMP "craftland-fccompiler-install.exe"
  $Build = $true
}
if ($Build -or -not (Test-Path $From)) {
  Write-Host "[install] Building fccompiler..."
  Push-Location (Join-Path $repo "compiler")
  go build -o "$From" ./cmd/fccompiler
  if ($LASTEXITCODE -ne 0) { Pop-Location; throw "go build failed" }
  Pop-Location
}

Write-Host "[install] Installing into: $slot"
Push-Location (Join-Path $repo "tools")
go run ./cmd/crafttool install --from "$From" --slot "$slot"
$code = $LASTEXITCODE
Pop-Location
if ($code -ne 0) { throw "install failed" }

Write-Host ""
Write-Host "[ok] Done."
Write-Host "Cache mac dinh: $env:LOCALAPPDATA\craftland-toolchain\cache (override bang FC_CACHE_DIR)"
Write-Host "Kiem tra cache: go run ./tools/cmd/crafttool cache stats"
Write-Host "Rollback:       powershell -File tools/uninstall-studio.ps1 -SlotDir '$slot'"
