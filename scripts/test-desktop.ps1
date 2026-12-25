$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'env.ps1')

$desktopDir = Join-Path $OmniRoot 'desktop'

# Activate Visual Studio C++ Build Tools for Rust MSVC linking
$vsWhere = Join-Path ${env:ProgramFiles(x86)} 'Microsoft Visual Studio\Installer\vswhere.exe'
$vsRoot = & $vsWhere -latest -products '*' -requires Microsoft.VisualStudio.Component.VC.Tools.x86.x64 -property installationPath
if (-not $vsRoot) { throw 'Microsoft C++ build tools are required' }
Import-Module (Join-Path $vsRoot 'Common7\Tools\Microsoft.VisualStudio.DevShell.dll')
$devArgs = '-arch=amd64 -host_arch=amd64'
if (Test-Path -Path (Join-Path $vsRoot 'VC\Tools\MSVC\14.44.*')) { $devArgs += ' -vcvars_ver=14.44' }
Enter-VsDevShell -VsInstallPath $vsRoot -SkipAutomaticLocation -DevCmdArguments $devArgs

Push-Location $desktopDir
try {
    if (-not (Test-Path -LiteralPath (Join-Path $desktopDir 'node_modules'))) {
        Write-Host "=== Installing locked desktop dependencies ==="
        & pnpm install --prefer-offline --frozen-lockfile
        if ($LASTEXITCODE -ne 0) { throw 'Desktop dependency installation failed' }
    }

    Write-Host "=== Running Frontend Production Build (typecheck + vite build) & Vitest ==="
    & pnpm run web:build
    if ($LASTEXITCODE -ne 0) { throw 'Frontend web:build failed' }

    & pnpm exec vitest run src/pages/omni-studio.test.ts
    if ($LASTEXITCODE -ne 0) { throw 'Frontend vitest failed' }

    Write-Host "=== Running Frontend Architecture Gate ==="
    & pnpm run arch:check
    if ($LASTEXITCODE -ne 0) { throw 'Frontend arch:check failed' }

    Write-Host "=== Running Rust Cargo Check & Manifest-Linked Binary Tests ==="
    & cargo.exe check --manifest-path src-tauri/Cargo.toml --tests --locked
    if ($LASTEXITCODE -ne 0) { throw 'Rust cargo check --tests failed' }
    $wv2DllDir = Get-ChildItem -Path (Join-Path $env:CARGO_TARGET_DIR 'debug\build') -Filter 'WebView2Loader.dll' -Recurse -ErrorAction SilentlyContinue |
        Where-Object { $_.FullName -match '\\x64\\' } |
        Select-Object -First 1 -ExpandProperty DirectoryName
    if ($wv2DllDir) {
        $env:PATH = "$wv2DllDir;$env:PATH"
    }
    # Note: rfd common-controls-v6 requires the Win32 SxS manifest embedded by tauri-build into --bin targets
    & cargo.exe test --manifest-path src-tauri/Cargo.toml --bin clash-verge --locked
    if ($LASTEXITCODE -ne 0) { throw 'Rust binary manifest test failed' }
} finally {
    Pop-Location
}
