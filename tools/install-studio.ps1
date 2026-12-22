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
  $candidates = @(
    (Join-Path $env:LOCALAPPDATA "Programs\Craftland Studio\resources\LocalData\Utilities\UGCLanguage\release"),
    (Join-Path ${env:ProgramFiles} "Craftland Studio\resources\LocalData\Utilities\UGCLanguage\release"),
    (Join-Path ${env:ProgramFiles(x86)} "Craftland Studio\resources\LocalData\Utilities\UGCLanguage\release")
  ) | Where-Object { $_ -and (Test-Path $_) }
  if (-not $studioDir) {
    if ($candidates.Count -ge 1) {
      Write-Host "[info] Found Studio slot: $($candidates[0])"
      return $candidates[0]
    }
    $studioDir = Read-Host "Nhap duong dan thu muc Craftland Studio (vd: D:\Craftland Studio hoac C:\Program Files\Craftland Studio)"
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
  & go build -o "$From" ./cmd/fccompiler
  $buildCode = $LASTEXITCODE
  Pop-Location
  if ($buildCode -ne 0) { throw "go build failed (exit $buildCode). Kiem tra Go da cai dat chua (go version)." }
}

Write-Host "[install] Installing into: $slot"
Push-Location (Join-Path $repo "tools")
& go run ./cmd/crafttool install --from "$From" --slot "$slot"
$code = $LASTEXITCODE
Pop-Location
if ($code -ne 0) {
  Write-Host ""
  Write-Host "[error] install failed (exit $code)."
  Write-Host "Thu kiem tra:"
  Write-Host " - Chay PowerShell as Administrator (can quyen ghi vao Program Files/Craftland Studio)"
  Write-Host " - Duong dan slot dung chua: $slot"
  Write-Host " - Go da cai dat: go version"
  throw "install failed (exit $code)"
}

Write-Host ""
Write-Host "[ok] Done."
Write-Host "Cache mac dinh: $env:LOCALAPPDATA\craftland-toolchain\cache (override bang FC_CACHE_DIR)"
Write-Host "Kiem tra cache: go run ./tools/cmd/crafttool cache stats"
Write-Host "Rollback:       powershell -File tools/uninstall-studio.ps1 -SlotDir '$slot'"
