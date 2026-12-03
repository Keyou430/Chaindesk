# Portable Toolchain Environment Helper for OmniProxy
$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)

$OmniRoot = [System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot '..'))
$DesktopCache = Join-Path $env:USERPROFILE '.cache\chaindesk'
$AndroidCache = Join-Path $env:USERPROFILE '.cache\chaindesk-android'
$ToolchainManifest = Get-Content -LiteralPath (Join-Path $OmniRoot 'toolchain.json') -Encoding UTF8 -Raw | ConvertFrom-Json

$GoRoot = Join-Path $AndroidCache "unpacked\go-$($ToolchainManifest.artifacts.go.version)\go"
$GoExe = Join-Path $GoRoot 'bin\go.exe'
$JavaHome = Join-Path $AndroidCache "unpacked\jdk-$($ToolchainManifest.artifacts.jdk.version)\$($ToolchainManifest.artifacts.jdk.directory)"
$AndroidSdk = Join-Path $AndroidCache 'sdk'
$NodeRoot = Join-Path $DesktopCache 'toolchains\node-v26.13.0-win-x64'
$PnpmRoot = Join-Path $DesktopCache 'toolchains\pnpm\node_modules\@pnpm\exe.win32-x64'
$CargoHome = Join-Path $DesktopCache 'toolchains\cargo'
$RustupHome = Join-Path $DesktopCache 'toolchains\rustup'

$env:GOTOOLCHAIN = 'local'
$env:GOROOT = $GoRoot
$env:GOPATH = Join-Path $AndroidCache 'go-path'
$env:GOMODCACHE = Join-Path $AndroidCache 'go-mod'
$env:GOCACHE = Join-Path $AndroidCache 'go-build'

$env:JAVA_HOME = $JavaHome
$env:ANDROID_HOME = $AndroidSdk
$env:ANDROID_USER_HOME = Join-Path $AndroidCache 'android-user'
$env:GRADLE_USER_HOME = Join-Path $AndroidCache 'gradle-cache'

$env:CARGO_HOME = $CargoHome
$env:RUSTUP_HOME = $RustupHome
$env:HUSKY = '0'

$prependPaths = @(
    (Join-Path $GoRoot 'bin'),
    (Join-Path $JavaHome 'bin'),
    $NodeRoot,
    $PnpmRoot,
    (Join-Path $CargoHome 'bin')
) | Where-Object { Test-Path -LiteralPath $_ }

$env:PATH = ($prependPaths -join ';') + ';' + $env:PATH
