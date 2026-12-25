$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'env.ps1')

$patchedRoot = Join-Path $OmniRoot 'core\.build\patched'
$moduleFile = & (Join-Path $PSScriptRoot 'prepare-patched-core.ps1') -ModuleCache $env:GOMODCACHE -OutputDirectory $patchedRoot

try {
    Write-Host "=== Running OmniProxy Go Unified Core Tests ==="
    & $GoExe -C (Join-Path $OmniRoot 'core') test -modfile $moduleFile -mod=readonly -p 2 ./... -count=1
    if ($LASTEXITCODE -ne 0) { throw 'OmniProxy core tests failed' }

    Write-Host "=== Running go vet ==="
    & $GoExe -C (Join-Path $OmniRoot 'core') vet -modfile $moduleFile -mod=readonly -p 2 ./...
    if ($LASTEXITCODE -ne 0) { throw 'OmniProxy go vet failed' }

    Write-Host "=== Building omnicore-cli.exe for Desktop ==="
    $binOut = Join-Path $OmniRoot 'desktop\src-tauri\resources\omnicore-cli.exe'
    New-Item -ItemType Directory -Path (Split-Path $binOut -Parent) -Force | Out-Null
    & $GoExe -C (Join-Path $OmniRoot 'core') build -modfile $moduleFile -mod=readonly -trimpath -ldflags "-s -w" -o $binOut ./cmd/omnicore-cli
    if ($LASTEXITCODE -ne 0) { throw 'omnicore-cli build failed' }
    Write-Host "Built omnicore-cli.exe: $((Get-Item $binOut).Length) bytes"

    Write-Host "=== Building omniproxy-service.exe for Desktop ==="
    $svcBinOut = Join-Path $OmniRoot 'desktop\src-tauri\resources\omniproxy-service.exe'
    & $GoExe -C (Join-Path $OmniRoot 'core') build -modfile $moduleFile -mod=readonly -trimpath -ldflags "-s -w" -o $svcBinOut ./cmd/omniproxy-service
    if ($LASTEXITCODE -ne 0) { throw 'omniproxy-service build failed' }
    Write-Host "Built omniproxy-service.exe: $((Get-Item $svcBinOut).Length) bytes"
} finally {
    if (Test-Path $patchedRoot) {
        Remove-Item -Recurse -Force $patchedRoot -ErrorAction SilentlyContinue
    }
}
