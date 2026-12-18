param(
    [Parameter(Mandatory = $true)]
    [string]$Version,

    [string]$Notes = "常规功能改进与问题修复。",

    [string]$Repo = "jlllaaa/PixelScope",

    [switch]$SkipUpload
)

$ErrorActionPreference = "Stop"

$root = Split-Path -Parent $PSScriptRoot
$winDir = Join-Path $root "overlay\windows"
$distDir = Join-Path $root "dist"
$tag = $Version.Replace(".", "")
$stageDir = Join-Path $distDir "staging-$tag"
$assetBase = Join-Path $distDir "PixelScope-Windows-x64-BUI-20261205-preview-4"

$go = "C:\Program Files\Go\bin\go.exe"
$iscc = "$env:LOCALAPPDATA\Programs\Inno Setup 6\ISCC.exe"
$gh = "C:\Program Files\GitHub CLI\gh.exe"

if (-not (Test-Path $go)) { throw "Go not found at $go" }
if (-not (Test-Path $iscc)) { throw "Inno Setup ISCC not found at $iscc" }

Write-Host "[1/5] Preparing staging directory: $stageDir"
New-Item -ItemType Directory -Force -Path $stageDir | Out-Null
Copy-Item "$assetBase\bui_kit.dll" "$stageDir\bui_kit.dll" -Force
Copy-Item "$assetBase\README.md" "$stageDir\README.md" -Force
Copy-Item "$assetBase\licenses" "$stageDir\licenses" -Recurse -Force

Write-Host "[2/5] Building PixelScope-Float.exe (v$Version)..."
Push-Location $winDir
try {
    $env:GOOS = "windows"
    $env:GOARCH = "amd64"
    $env:CGO_ENABLED = "0"
    & $go build -trimpath -ldflags="-s -w -H=windowsgui -X main.appVersion=$Version" -o "$stageDir\PixelScope-Float.exe" .
    if ($LASTEXITCODE -ne 0) { throw "go build failed with code $LASTEXITCODE" }
} finally {
    Pop-Location
}

Write-Host "[3/5] Packaging Inno Setup installer & ZIP..."
$iss = Join-Path $winDir "PixelScope.iss"
& $iscc "/DAppVersion=$Version" "/DOutputTag=$tag" "/DStageDir=$stageDir" $iss
if ($LASTEXITCODE -ne 0) { throw "ISCC failed with code $LASTEXITCODE" }

$exePath = Join-Path $distDir "PixelScope-Setup-x64-$tag.exe"
$zipPath = Join-Path $distDir "PixelScope-Setup-x64-$tag.zip"
if (Test-Path $zipPath) { Remove-Item $zipPath -Force }
Compress-Archive -Path $exePath -DestinationPath $zipPath -CompressionLevel Optimal

Write-Host "[4/5] Generating latest.json with SHA256..."
$sha256 = (Get-FileHash -Algorithm SHA256 -Path $exePath).Hash.ToLowerInvariant()
$exeName = Split-Path -Leaf $exePath
$manifest = [ordered]@{
    version = $Version
    notes   = $Notes
    url     = "https://github.com/$Repo/releases/download/v$Version/$exeName"
    sha256  = $sha256
}
$manifestJson = $manifest | ConvertTo-Json -Depth 4
$manifestPath = Join-Path $distDir "latest.json"
[System.IO.File]::WriteAllText($manifestPath, $manifestJson + "`n", [System.Text.UTF8Encoding]::new($false))

Write-Host "  EXE:    $exePath"
Write-Host "  ZIP:    $zipPath"
Write-Host "  SHA256: $sha256"

if ($SkipUpload) {
    Write-Host "[5/5] SkipUpload set; done."
    exit 0
}

if (-not (Test-Path $gh)) { throw "GitHub CLI not found at $gh" }
Write-Host "[5/5] Publishing GitHub Release v$Version to $Repo..."
$releaseTag = "v$Version"
$prevEAP = $ErrorActionPreference
$ErrorActionPreference = "Continue"
& $gh release view $releaseTag --repo $Repo 2>&1 | Out-Null
$exists = ($LASTEXITCODE -eq 0)
$ErrorActionPreference = $prevEAP
if ($exists) {
    & $gh release upload $releaseTag $exePath $manifestPath --repo $Repo --clobber
    if ($LASTEXITCODE -ne 0) { throw "gh release upload failed" }
    & $gh release edit $releaseTag --repo $Repo --title "PixelScope v$Version" --notes $Notes --latest
    if ($LASTEXITCODE -ne 0) { throw "gh release edit failed" }
} else {
    & $gh release create $releaseTag $exePath $manifestPath --repo $Repo --title "PixelScope v$Version" --notes $Notes --latest
    if ($LASTEXITCODE -ne 0) { throw "gh release create failed" }
}

Write-Host "Published: https://github.com/$Repo/releases/tag/$releaseTag"
