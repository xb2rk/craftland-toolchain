param(
    [Parameter(Mandatory)][string]$Wrapper,
    [Parameter(Mandatory)][string]$Stock,
    [Parameter(Mandatory)][string]$Snapshot,
    [Parameter(Mandatory)][string]$EditFile,
    [Parameter(Mandatory)][string]$Evidence,
    [switch]$DebugCompile,
    [switch]$CacheDrill,
    [switch]$Concurrency
)

$ErrorActionPreference = 'Stop'
$Wrapper = (Resolve-Path -LiteralPath $Wrapper).Path
$Stock = (Resolve-Path -LiteralPath $Stock).Path
$Snapshot = (Resolve-Path -LiteralPath $Snapshot).Path
$Evidence = (New-Item -ItemType Directory -Path $Evidence -Force).FullName
$workspace = Join-Path ([System.IO.Path]::GetTempPath()) ('ob56-shadow-' + [Guid]::NewGuid().ToString('N'))
$project = New-Item -ItemType Directory -Path (Join-Path $workspace (Split-Path $Snapshot -Leaf))
$editor = New-Item -ItemType Directory -Path (Join-Path $project.FullName 'Temp/UGCLanguage/editorGen')
Copy-Item -LiteralPath (Join-Path $Snapshot 'Assets') -Destination $project.FullName -Recurse
Get-ChildItem -LiteralPath (Join-Path $Snapshot 'EditorGen') | Copy-Item -Destination $editor.FullName -Recurse
$env:FC_WRAPPER_STOCK = $Stock
$env:FC_WRAPPER_MODE = 'shadow'
$env:FC_WRAPPER_ALLOWLIST = $project.FullName
$env:FC_WRAPPER_WORKERS = '4'
$env:FC_WRAPPER_PROFILE = '1'
$env:FC_COMPILER_PROFILE = '1'
$env:FCC_BUILD_KIND = 'preview'
$env:FC_CACHE_DIR = Join-Path $workspace 'shadow-cache'
$env:FC_WRAPPER_TELEMETRY = Join-Path $Evidence 'telemetry.jsonl'
$env:FC_WRAPPER_SHADOW_LOG = Join-Path $Evidence 'shadow.jsonl'
if (Test-Path -LiteralPath $env:FC_WRAPPER_TELEMETRY) {
    throw 'Use a fresh evidence directory for each shadow drill.'
}
Remove-Item Env:FC_WRAPPER_ROLLBACK -ErrorAction SilentlyContinue

function Start-Compile([string]$Label, [string]$Output) {
    $arguments = @('-i', 'Assets', '-o', $Output, '-e', 'Temp/UGCLanguage/editorGen',
        '-s', 'Temp/UGCLanguage/editorGen/EditorGenSymbol.json', '-g', '-bnd', '-----------boundary-----------')
    if ($DebugCompile) { $arguments += '-d' }
    $options = @{
        FilePath = $Wrapper
        ArgumentList = $arguments
        WorkingDirectory = $project.FullName
        PassThru = $true
        WindowStyle = 'Hidden'
        RedirectStandardOutput = Join-Path $Evidence "$Label.stdout.log"
        RedirectStandardError = Join-Path $Evidence "$Label.stderr.log"
    }
    Start-Process @options
}

function Assert-Compile([string]$Label, $Process, [string]$Output, [string]$Reason, [bool]$Hit) {
    $peak = 0L
    do {
        $Process.Refresh()
        if ($Process.HasExited) { break }
        $peak = [Math]::Max($peak, $Process.PeakWorkingSet64)
    } while (-not $Process.WaitForExit(100))
    if ($Process.ExitCode -ne 0) { throw "$Label exit $($Process.ExitCode)" }
    $event = Get-Content -LiteralPath $env:FC_WRAPPER_TELEMETRY -Tail 1 | ConvertFrom-Json
    if ($event.reason -ne $Reason -or $event.cacheHit -ne $Hit -or $event.exit -ne 0) {
        throw "$Label unexpected telemetry $($event | ConvertTo-Json -Compress)"
    }
    if ($CacheDrill -and $event.warning) {
        throw "$Label wrapper reported a warning: $($event.warning)"
    }
    $outputPath = Join-Path $project.FullName $Output
    if (!(Test-Path -LiteralPath (Join-Path $outputPath 'ScriptManifest.json'))) {
        throw "$Label missing stock output"
    }
    [ordered]@{
        label = $Label
        elapsedMs = $event.elapsedMs
        peakWrapperMiB = [Math]::Round($peak / 1MB, 1)
        identityKey = $event.identityKey
        reason = $event.reason
        route = $event.route
        cacheHit = $event.cacheHit
        outputFiles = @(Get-ChildItem -LiteralPath $outputPath -File).Count
    } | ConvertTo-Json -Compress | Add-Content -LiteralPath (Join-Path $Evidence 'drill.jsonl')
    $event
}

$cold = Assert-Compile 'cold' (Start-Compile 'cold' 'compiled-cold') 'compiled-cold' 'shadow-equal' $false
$hit = Assert-Compile 'hit' (Start-Compile 'hit' 'compiled-hit') 'compiled-hit' 'shadow-equal' $true
if ($cold.identityKey -ne $hit.identityKey) { throw 'HIT changed identity' }

$assets = Join-Path $project.FullName 'Assets'
$body = (Resolve-Path -LiteralPath (Join-Path $assets $EditFile)).Path
$relative = [IO.Path]::GetRelativePath($assets, $body)
if ($relative -eq '..' -or $relative.StartsWith('..' + [IO.Path]::DirectorySeparatorChar) -or [IO.Path]::IsPathRooted($relative)) {
    throw 'EditFile must point to a file inside the copied Assets directory.'
}
$source = [IO.File]::ReadAllText($body)
$open = [regex]::Match($source, '(?m)^[ \t]*(?:local )?func [^\r\n]+\{(?=[ \t]*\r?$)')
if (!$open.Success) { throw "No function body in $EditFile" }
[IO.File]::WriteAllText($body, $source.Insert($open.Index + $open.Length, ' var __OB56ShadowEdit int = 7;'))
$warm = Assert-Compile 'warm-edit' (Start-Compile 'warm-edit' 'compiled-warm') 'compiled-warm' 'shadow-equal' $false
if ($warm.identityKey -eq $hit.identityKey) { throw 'Logic edit reused prior identity' }
$profile = Get-Content -LiteralPath (Join-Path $Evidence 'warm-edit.stderr.log') |
    Where-Object { $_.StartsWith('fc-compiler-profile ') } |
    ForEach-Object { $_.Substring('fc-compiler-profile '.Length) | ConvertFrom-Json }
if ($profile.counts.parseCacheMiss -ne 1 -or $profile.counts.graphCacheMisses -ne 1 -or $profile.counts.graphCacheHits -lt 1) {
    throw "Warm edit did not recompile one graph: $($profile.counts | ConvertTo-Json -Compress)"
}

$activeIdentity = $warm.identityKey
if (!$CacheDrill) {
    $symbol = Join-Path $editor.FullName 'EditorGenSymbol.json'
    $symbolText = [IO.File]::ReadAllText($symbol)
    $seed = [regex]::Match($symbolText, '"UIDSeed"\s*:\s*(\d+)').Groups[1]
    if (!$seed.Success) { throw 'EditorGen UIDSeed missing' }
    [IO.File]::WriteAllText($symbol, $symbolText.Remove($seed.Index, $seed.Length).Insert($seed.Index, [string]([long]$seed.Value + 1)))
    $regen = Assert-Compile 'editorgen' (Start-Compile 'editorgen' 'compiled-regen') 'compiled-regen' 'shadow-equal' $false
    if ($regen.identityKey -eq $warm.identityKey) { throw 'EditorGen change reused prior identity' }
    $activeIdentity = $regen.identityKey
}

if ($Concurrency) {
    $first = Start-Compile 'concurrent-a' 'compiled-concurrent'
    $second = Start-Compile 'concurrent-b' 'compiled-concurrent'
    $null = Assert-Compile 'concurrent-a' $first 'compiled-concurrent' 'shadow-equal' $true
    $null = Assert-Compile 'concurrent-b' $second 'compiled-concurrent' 'shadow-equal' $true
    $pair = @(Get-Content -LiteralPath $env:FC_WRAPPER_TELEMETRY -Tail 2 | ConvertFrom-Json)
    if (@($pair | Where-Object { $_.reason -eq 'shadow-equal' -and $_.cacheHit -and $_.identityKey -eq $activeIdentity }).Count -ne 2) {
        throw 'Concurrent shadow builds did not both use the verified generation'
    }
}

$env:FC_CACHE_DIR = Join-Path $workspace 'rollback-cache'
$env:FC_WRAPPER_ROLLBACK = '1'
$null = Assert-Compile 'rollback' (Start-Compile 'rollback' 'compiled-rollback') 'compiled-rollback' 'rollback' $false
Remove-Item Env:FC_WRAPPER_ROLLBACK
if (!$CacheDrill) {
    $env:FCC_BUILD_KIND = 'publish'
    $null = Assert-Compile 'publish-route' (Start-Compile 'publish-route' 'compiled-publish') 'compiled-publish' 'publish-direct' $false
}
if (Test-Path -LiteralPath $env:FC_CACHE_DIR) { throw 'Stock direct created the rollback cache' }
Get-Content -LiteralPath (Join-Path $Evidence 'drill.jsonl')
