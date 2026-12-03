$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'env.ps1')
Add-Type -AssemblyName System.IO.Compression.FileSystem

$manifest = Get-Content -LiteralPath (Join-Path $OmniRoot 'runtime-assets.json') -Encoding UTF8 -Raw | ConvertFrom-Json
$cacheDir = Join-Path $DesktopCache 'artifacts'
New-Item -ItemType Directory -Force -Path $cacheDir | Out-Null

function Assert-Sha256([string]$Path, [string]$Expected) {
    if (-not (Test-Path -LiteralPath $Path)) {
        throw "Missing required asset: $Path"
    }
    $actual = (Get-FileHash -LiteralPath $Path -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($actual -ne $Expected.ToLowerInvariant()) {
        throw "SHA256 mismatch for ${Path}: expected $Expected, got $actual"
    }
}

function Ensure-CachedDownload([string]$CachePath, [string]$Url, [string]$ExpectedSha256) {
    if (-not (Test-Path -LiteralPath $CachePath)) {
        Write-Host "Downloading verified artifact: $Url"
        Invoke-WebRequest -Uri $Url -OutFile $CachePath -UseBasicParsing
    }
    Assert-Sha256 -Path $CachePath -Expected $ExpectedSha256
}

# 1. Stage Windows Desktop Assets (mihomo.exe, xray.exe, wintun.dll, geoip.dat, geosite.dat)
$desktopTauri = Join-Path $OmniRoot 'desktop\src-tauri'
$desktopCoreDir = Join-Path $desktopTauri 'core'
$desktopResDir = Join-Path $desktopTauri 'resources'
$desktopRulesDir = Join-Path $desktopResDir 'rules'
New-Item -ItemType Directory -Force -Path $desktopCoreDir, $desktopResDir, $desktopRulesDir | Out-Null

$mihomoZip = Join-Path $cacheDir $manifest.mihomo.archiveName
$mihomoOut = Join-Path $desktopCoreDir 'mihomo.exe'
if (-not (Test-Path -LiteralPath $mihomoOut)) {
    $tmpM = Join-Path $env:TEMP ("omni-mihomo-" + [guid]::NewGuid().ToString('N'))
    [System.IO.Compression.ZipFile]::ExtractToDirectory($mihomoZip, $tmpM)
    $exe = Get-ChildItem -Path $tmpM -Filter '*.exe' -Recurse | Select-Object -First 1
    Copy-Item -LiteralPath $exe.FullName -Destination $mihomoOut -Force
    Remove-Item -Recurse -Force $tmpM
}
Assert-Sha256 -Path $mihomoOut -Expected $manifest.mihomo.windowsAmd64Sha256

$xrayWinZip = Join-Path $cacheDir "Xray-windows-64-v$($manifest.xray.version).zip"
Ensure-CachedDownload -CachePath $xrayWinZip -Url $manifest.xray.windowsAmd64ZipUrl -ExpectedSha256 $manifest.xray.windowsAmd64ZipSha256

$xrayWinRes = Join-Path $desktopResDir 'xray.exe'
$xrayWinCore = Join-Path $desktopCoreDir 'xray.exe'
$wintunRes = Join-Path $desktopResDir 'wintun.dll'
if ((-not (Test-Path -LiteralPath $xrayWinRes)) -or (-not (Test-Path -LiteralPath $wintunRes))) {
    $tmpX = Join-Path $env:TEMP ("omni-xray-win-" + [guid]::NewGuid().ToString('N'))
    [System.IO.Compression.ZipFile]::ExtractToDirectory($xrayWinZip, $tmpX)
    Copy-Item -LiteralPath (Join-Path $tmpX 'xray.exe') -Destination $xrayWinRes -Force
    Copy-Item -LiteralPath (Join-Path $tmpX 'wintun.dll') -Destination $wintunRes -Force
    Remove-Item -Recurse -Force $tmpX
}
Assert-Sha256 -Path $xrayWinRes -Expected $manifest.xray.windowsAmd64ExeSha256
Assert-Sha256 -Path $wintunRes -Expected $manifest.xray.wintunDllSha256
Copy-Item -LiteralPath $xrayWinRes -Destination $xrayWinCore -Force
Assert-Sha256 -Path $xrayWinCore -Expected $manifest.xray.windowsAmd64ExeSha256

$geoipSrc = Join-Path $cacheDir 'geoip.dat'
$geositeSrc = Join-Path $cacheDir 'geosite.dat'
Assert-Sha256 -Path $geoipSrc -Expected $manifest.rules.geoipSha256
Assert-Sha256 -Path $geositeSrc -Expected $manifest.rules.geositeSha256
Copy-Item -LiteralPath $geoipSrc -Destination (Join-Path $desktopRulesDir 'geoip.dat') -Force
Copy-Item -LiteralPath $geositeSrc -Destination (Join-Path $desktopRulesDir 'geosite.dat') -Force

# 2. Stage Android Assets (hev-socks5-tunnel.aar, libxray_exec.so for arm64-v8a, rule assets)
$androidLibs = Join-Path $OmniRoot 'android\app\libs'
$androidArm64Jni = Join-Path $OmniRoot 'android\app\src\main\jniLibs\arm64-v8a'
$androidAssetsRules = Join-Path $OmniRoot 'android\app\src\main\assets\rules'
New-Item -ItemType Directory -Force -Path $androidLibs, $androidArm64Jni, $androidAssetsRules | Out-Null

$hevCache = Join-Path $cacheDir "hev-socks5-tunnel-$($manifest.hevSocks5Tunnel.version).aar"
Ensure-CachedDownload -CachePath $hevCache -Url $manifest.hevSocks5Tunnel.aarUrl -ExpectedSha256 $manifest.hevSocks5Tunnel.aarSha256
$hevDest = Join-Path $androidLibs 'hev-socks5-tunnel.aar'
Copy-Item -LiteralPath $hevCache -Destination $hevDest -Force
Assert-Sha256 -Path $hevDest -Expected $manifest.hevSocks5Tunnel.aarSha256

$xrayAndZip = Join-Path $cacheDir "Xray-android-arm64-v8a-v$($manifest.xray.version).zip"
Ensure-CachedDownload -CachePath $xrayAndZip -Url $manifest.xray.androidArm64ZipUrl -ExpectedSha256 $manifest.xray.androidArm64ZipSha256
$xrayAndDest = Join-Path $androidArm64Jni 'libxray_exec.so'
if (-not (Test-Path -LiteralPath $xrayAndDest)) {
    $tmpXA = Join-Path $env:TEMP ("omni-xray-and-" + [guid]::NewGuid().ToString('N'))
    [System.IO.Compression.ZipFile]::ExtractToDirectory($xrayAndZip, $tmpXA)
    Copy-Item -LiteralPath (Join-Path $tmpXA 'xray') -Destination $xrayAndDest -Force
    Remove-Item -Recurse -Force $tmpXA
}
Assert-Sha256 -Path $xrayAndDest -Expected $manifest.xray.androidArm64BinSha256

$androidRulesCache = Join-Path $AndroidCache "rules\$($manifest.rules.androidRuleDir)"
$andGeoip = Join-Path $androidRulesCache 'geoip.dat'
$andGeosite = Join-Path $androidRulesCache 'geosite.dat'
Assert-Sha256 -Path $andGeoip -Expected $manifest.rules.androidGeoipSha256
Assert-Sha256 -Path $andGeosite -Expected $manifest.rules.androidGeositeSha256
Copy-Item -LiteralPath $andGeoip -Destination (Join-Path $androidAssetsRules 'geoip.dat') -Force
Copy-Item -LiteralPath $andGeosite -Destination (Join-Path $androidAssetsRules 'geosite.dat') -Force

Write-Host "All runtime assets staged and SHA-256 verified successfully."
