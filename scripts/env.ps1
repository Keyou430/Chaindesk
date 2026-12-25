# Portable Toolchain Environment Helper for OmniProxy
$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)

$OmniRoot = [System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot '..'))
$ToolchainManifest = Get-Content -LiteralPath (Join-Path $OmniRoot 'toolchain.json') -Encoding UTF8 -Raw | ConvertFrom-Json

# 已安装的工具链可以复用，下载、编译和临时文件应独立放到项目缓存中。
$ToolRoot = if ($env:OMNIPROXY_TOOLCHAIN_ROOT) { $env:OMNIPROXY_TOOLCHAIN_ROOT } else { Join-Path $env:USERPROFILE '.cache' }
$CacheRoot = if ($env:OMNIPROXY_CACHE_ROOT) { $env:OMNIPROXY_CACHE_ROOT } else { Join-Path $OmniRoot 'desktop\target\omni-cache' }
$DesktopTools = Join-Path $ToolRoot 'chaindesk\toolchains'
$AndroidTools = Join-Path $ToolRoot $ToolchainManifest.cacheName
$DesktopCache = Join-Path $CacheRoot 'desktop'
$AndroidCache = Join-Path $CacheRoot 'android'
$env:TEMP = Join-Path $CacheRoot 'tmp'
$env:TMP = $env:TEMP
New-Item -ItemType Directory -Force -Path $env:TEMP | Out-Null

$GoRoot = if ($env:GOROOT) { $env:GOROOT } else { Join-Path $AndroidTools "unpacked\go-$($ToolchainManifest.artifacts.go.version)\go" }
$GoExe = Join-Path $GoRoot 'bin\go.exe'
if (Test-Path -LiteralPath $GoExe) {
    $env:GOROOT = $GoRoot
} elseif (-not $env:GOROOT -and (Get-Command go.exe -ErrorAction SilentlyContinue)) {
    $GoExe = (Get-Command go.exe).Source
}
$JavaHome = if ($env:JAVA_HOME) { $env:JAVA_HOME } else { Join-Path $AndroidTools "unpacked\jdk-$($ToolchainManifest.artifacts.jdk.version)\$($ToolchainManifest.artifacts.jdk.directory)" }
$AndroidSdk = if ($env:ANDROID_HOME) { $env:ANDROID_HOME } elseif ($env:ANDROID_SDK_ROOT) { $env:ANDROID_SDK_ROOT } else { Join-Path $AndroidTools 'sdk' }
$NodeRoot = Join-Path $DesktopTools "node-v$($ToolchainManifest.nodeVersion)-win-x64"
$PnpmRoot = Join-Path $DesktopTools 'pnpm\node_modules\@pnpm\exe.win32-x64'
$RustupHome = Join-Path $DesktopTools 'rustup'

$env:GOTOOLCHAIN = 'local'
if (-not $env:GOPATH) { $env:GOPATH = Join-Path $AndroidCache 'go-path' }
if (-not $env:GOMODCACHE) { $env:GOMODCACHE = Join-Path $AndroidCache 'go-mod' }
if (-not $env:GOCACHE) { $env:GOCACHE = Join-Path $AndroidCache 'go-build' }
if (-not $env:GOTMPDIR) { $env:GOTMPDIR = $env:TEMP }

if (Test-Path -LiteralPath $JavaHome) { $env:JAVA_HOME = $JavaHome }
if (Test-Path -LiteralPath $AndroidSdk) { $env:ANDROID_HOME = $AndroidSdk }
if (-not $env:ANDROID_USER_HOME) { $env:ANDROID_USER_HOME = Join-Path $AndroidCache 'android-user' }
if (-not $env:GRADLE_USER_HOME) { $env:GRADLE_USER_HOME = Join-Path $AndroidCache 'gradle-cache' }

if (-not $env:CARGO_HOME) { $env:CARGO_HOME = Join-Path $DesktopCache 'cargo' }
if (-not $env:CARGO_TARGET_DIR) { $env:CARGO_TARGET_DIR = Join-Path $OmniRoot 'desktop\target' }
if (-not $env:RUSTUP_HOME -and (Test-Path -LiteralPath $RustupHome)) { $env:RUSTUP_HOME = $RustupHome }
if (-not $env:PNPM_HOME) { $env:PNPM_HOME = Join-Path $DesktopCache 'pnpm' }
if (-not $env:XDG_CACHE_HOME) { $env:XDG_CACHE_HOME = Join-Path $DesktopCache 'cache' }
if (-not $env:npm_config_cache) { $env:npm_config_cache = Join-Path $DesktopCache 'npm' }
$env:HUSKY = '0'

$prependPaths = @(
    (Join-Path $GoRoot 'bin'),
    (Join-Path $JavaHome 'bin'),
    $NodeRoot,
    $PnpmRoot,
    (Join-Path $env:CARGO_HOME 'bin'),
    (Join-Path $DesktopTools 'cargo\bin')
) | Where-Object { (Test-Path -LiteralPath $_) -and ($_ -notin ($env:PATH -split ';')) } | Select-Object -Unique

if ($prependPaths) { $env:PATH = ($prependPaths -join ';') + ';' + $env:PATH }
