param(
  [string]$StudioDir = $env:CRAFTLAND_STUDIO_DIR,
  [string]$SlotDir = "",
  [switch]$SkipCompiler,
  [switch]$SkipAsar,
  [switch]$ApplyAsar,
  [switch]$Uninstall
)

$ErrorActionPreference = "Stop"
$repo = Split-Path -Parent $PSScriptRoot

function Resolve-StudioRoot([string]$studioDir) {
  if ($studioDir) { return $studioDir }
  $candidates = @(
    (Join-Path $env:LOCALAPPDATA "Programs\Craftland Studio"),
    (Join-Path ${env:ProgramFiles} "Craftland Studio"),
    (Join-Path ${env:ProgramFiles(x86)} "Craftland Studio")
  ) | Where-Object { $_ -and (Test-Path $_) }
  if ($candidates.Count -ge 1) { return $candidates[0] }
  return (Read-Host "Nhap duong dan thu muc Craftland Studio (vd: C:\Program Files\Craftland Studio)")
}

$studio = Resolve-StudioRoot -studioDir $StudioDir
if (-not (Test-Path $studio)) { throw "Khong tim thay Craftland Studio: $studio" }
Write-Host "[setup] Studio: $studio"

if ($Uninstall) {
  if (-not $SkipCompiler) {
    Write-Host "[setup] Uninstalling compiler..."
    $uninstaller = Join-Path $PSScriptRoot "uninstall-studio.ps1"
    if ($SlotDir) { & $uninstaller -StudioDir $studio -SlotDir $SlotDir } else { & $uninstaller -StudioDir $studio }
    if ($LASTEXITCODE -ne 0) { throw "compiler uninstall failed" }
  }
  if (-not $SkipAsar) {
    $target = Join-Path $studio "resources\app.asar"
    $bak = Join-Path $studio "resources\app.asar.bak"
    if (Test-Path $bak) {
      Copy-Item $bak $target -Force
      Write-Host "[setup] Restored app.asar from backup: $bak"
    } else {
      Write-Host "[setup] No app.asar.bak found, skip asar restore."
    }
  }
  Write-Host "[ok] Uninstall done."
  exit 0
}

if (-not $SkipCompiler) {
  Write-Host "[setup] Installing compiler..."
  $installer = Join-Path $PSScriptRoot "install-studio.ps1"
  if ($SlotDir) {
    & $installer -StudioDir $studio -SlotDir $SlotDir
  } else {
    & $installer -StudioDir $studio
  }
  if ($LASTEXITCODE -ne 0) { throw "compiler install failed" }
}

if (-not $SkipAsar) {
  $stock = Join-Path $studio "resources\app.asar.stock-50f8678c"
  if (-not (Test-Path $stock)) { $stock = Join-Path $studio "resources\app.asar" }
  if (-not (Test-Path $stock)) { throw "Khong tim thay app.asar stock: $stock" }
  $specsOut = Join-Path $repo "dist\_specs"
  $candidate = Join-Path $repo "dist\app.patched.asar"

  Push-Location (Join-Path $repo "asar")
  if (-not (Test-Path "node_modules")) { npm ci; if ($LASTEXITCODE -ne 0) { Pop-Location; throw "npm ci failed" } }
  npm run build
  if ($LASTEXITCODE -ne 0) { Pop-Location; throw "asar build failed" }
  node dist/src/cli.js specs stage --specs specs --out $specsOut
  if ($LASTEXITCODE -ne 0) { Pop-Location; throw "specs stage failed" }
  node dist/src/cli.js build --stock "$stock" --specs $specsOut --out $candidate --strict-anchors --strict-dupes --strict-signatures
  if ($LASTEXITCODE -ne 0) { Pop-Location; throw "asar build failed" }
  Pop-Location

  $target = Join-Path $studio "resources\app.asar"
  if ($ApplyAsar) {
    $bak = Join-Path $studio "resources\app.asar.bak"
    if ((Test-Path $target) -and -not (Test-Path $bak)) {
      Copy-Item $target $bak -Force
      Write-Host "[setup] Backup: $bak"
    }
    Copy-Item $candidate $target -Force
    Write-Host "[setup] Applied app.asar -> $target"
  } else {
    Write-Host "[setup] Candidate ready: $candidate"
    Write-Host "[setup] Chua apply. De apply tu dong them -ApplyAsar, hoac copy tay:"
    Write-Host "  Copy-Item '$candidate' '$target' -Force"
  }
}

Write-Host "[ok] Setup done."
