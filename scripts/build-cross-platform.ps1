$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'env.ps1')

$patchedRoot = Join-Path $OmniRoot 'core\.build\patched-cross'
$moduleFile = & (Join-Path $PSScriptRoot 'prepare-patched-core.ps1') -ModuleCache $env:GOMODCACHE -OutputDirectory $patchedRoot

$outDir = Join-Path $OmniRoot 'dist\cross-platform'
if (Test-Path $outDir) { Remove-Item -Recurse -Force $outDir }
New-Item -ItemType Directory -Force -Path $outDir | Out-Null

$targets = @(
    @{ GOOS = 'windows'; GOARCH = 'amd64'; Ext = '.exe' },
    @{ GOOS = 'windows'; GOARCH = 'amd64'; Ext = '.exe'; Command = 'omniproxy-service' },
    @{ GOOS = 'darwin';  GOARCH = 'amd64'; Ext = '' },
    @{ GOOS = 'darwin';  GOARCH = 'arm64'; Ext = '' },
    @{ GOOS = 'linux';   GOARCH = 'amd64'; Ext = '' },
    @{ GOOS = 'linux';   GOARCH = 'arm64'; Ext = '' }
)

try {
    $sums = New-Object System.Collections.Generic.List[string]
    foreach ($t in $targets) {
        $command = if ($t.Command) { $t.Command } else { 'omnicore-cli' }
        $name = "$command-$($t.GOOS)-$($t.GOARCH)$($t.Ext)"
        $dest = Join-Path $outDir $name
        Write-Host "=== Cross-compiling $name (CGO_ENABLED=0) ==="
        $env:CGO_ENABLED = '0'
        $env:GOOS = $t.GOOS
        $env:GOARCH = $t.GOARCH
        & $GoExe -C (Join-Path $OmniRoot 'core') build -modfile $moduleFile -mod=readonly -trimpath -ldflags "-s -w" -o $dest "./cmd/$command"
        if ($LASTEXITCODE -ne 0) {
            throw "Cross-compilation failed for $($t.GOOS)/$($t.GOARCH)"
        }
        $hash = (Get-FileHash -LiteralPath $dest -Algorithm SHA256).Hash.ToLowerInvariant()
        $sizeMB = [math]::Round(((Get-Item -LiteralPath $dest).Length / 1MB), 2)
        Write-Host "  -> $name ($sizeMB MiB, SHA256: $hash)"
        $sums.Add("$hash  $name")
    }
    Remove-Item Env:\GOOS -ErrorAction SilentlyContinue
    Remove-Item Env:\GOARCH -ErrorAction SilentlyContinue
    Remove-Item Env:\CGO_ENABLED -ErrorAction SilentlyContinue

    $sumsPath = Join-Path $outDir 'SHA256SUMS.txt'
    [System.IO.File]::WriteAllLines($sumsPath, $sums, [System.Text.UTF8Encoding]::new($false))
    Write-Host "Wrote cross-platform manifest: $sumsPath"
} finally {
    Remove-Item Env:\GOOS -ErrorAction SilentlyContinue
    Remove-Item Env:\GOARCH -ErrorAction SilentlyContinue
    Remove-Item Env:\CGO_ENABLED -ErrorAction SilentlyContinue
    if (Test-Path $patchedRoot) {
        Remove-Item -Recurse -Force $patchedRoot -ErrorAction SilentlyContinue
    }
}
