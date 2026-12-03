param(
    [ValidateSet('arm64-v8a', 'x86_64')]
    [string]$Abi = 'arm64-v8a'
)

$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'env.ps1')

$clang = Join-Path $AndroidSdk "ndk\$($ToolchainManifest.android.ndk)\toolchains\llvm\prebuilt\windows-x86_64\bin\clang.exe"
if (-not (Test-Path -LiteralPath $GoExe) -or -not (Test-Path -LiteralPath $clang)) {
    throw 'Pinned Go and Android NDK clang are required'
}

$target = if ($Abi -eq 'arm64-v8a') { 'aarch64-linux-android' } else { 'x86_64-linux-android' }
$architecture = if ($Abi -eq 'arm64-v8a') { 'arm64' } else { 'amd64' }
$output = Join-Path $OmniRoot "android\coreBridge\build\generated\jniLibs\$Abi"
New-Item -ItemType Directory -Path $output -Force | Out-Null

$patchedRoot = Join-Path $OmniRoot "android\coreBridge\build\patchedCore"
$moduleFile = & (Join-Path $PSScriptRoot 'prepare-patched-core.ps1') -ModuleCache $env:GOMODCACHE -OutputDirectory $patchedRoot

$prevGOOS = $env:GOOS
$prevGOARCH = $env:GOARCH
$prevCGO = $env:CGO_ENABLED
$prevCC = $env:CC

try {
    $env:GOOS = 'android'
    $env:GOARCH = $architecture
    $env:CGO_ENABLED = '1'
    $env:CC = "`"$clang`" --target=$target$($ToolchainManifest.android.minSdk)"

    $linkFlags = "-s -w -X github.com/metacubex/mihomo/constant.Version=v$($ToolchainManifest.mihomo.version) -extldflags=-Wl,-z,max-page-size=16384,-soname,libchaindesk_core.so"
    & $GoExe -C (Join-Path $OmniRoot 'core') build -modfile $moduleFile -p 2 -trimpath -mod=readonly -buildmode=c-shared -tags 'cmfa,with_gvisor' -ldflags $linkFlags -o (Join-Path $output 'libchaindesk_core.so') ./bridge
    if ($LASTEXITCODE -ne 0) {
        throw "Native Android Go core build failed with exit code $LASTEXITCODE"
    }
} finally {
    $env:GOOS = $prevGOOS
    $env:GOARCH = $prevGOARCH
    $env:CGO_ENABLED = $prevCGO
    $env:CC = $prevCC
}
