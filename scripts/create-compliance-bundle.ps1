$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'env.ps1')
Add-Type -AssemblyName System.IO.Compression
Add-Type -AssemblyName System.IO.Compression.FileSystem

$distRoot = Join-Path $OmniRoot 'dist'
New-Item -ItemType Directory -Force -Path $distRoot | Out-Null

$bundleZip = Join-Path $distRoot 'OmniProxy-gplv3-corresponding-source.zip'
if (Test-Path -LiteralPath $bundleZip) {
    Remove-Item -LiteralPath $bundleZip -Force
}

Write-Host "=== Packaging Clean GPL-3.0 Corresponding Source Archive ==="
$excludedDirPatterns = @(
    '^\.git(\\|$)',
    '^dist(\\|$)',
    '^desktop\\node_modules(\\|$)',
    '^desktop\\dist(\\|$)',
    '^desktop\\target(\\|$)',
    '^desktop\\src-tauri\\target(\\|$)',
    '^desktop\\src-tauri\\core(\\|$)',
    '^desktop\\src-tauri\\resources\\rules(\\|$)',
    '^android\\\.gradle(\\|$)',
    '^android\\build(\\|$)',
    '^android\\app\\build(\\|$)',
    '^android\\app\\libs(\\|$)',
    '^android\\app\\src\\main\\jniLibs(\\|$)',
    '^android\\app\\src\\main\\assets\\rules(\\|$)',
    '^android\\coreBridge\\build(\\|$)',
    '^android\\coreBridge\\\.cxx(\\|$)',
    '^android\\trafficProbe\\build(\\|$)',
    '^core\\\.build(\\|$)'
)

$excludedFilePatterns = @(
    '\.(exe|dll|so|aar|apk|aab|keystore|jks|sec|bak|tmp|pdb)$',
    'local\.properties$'
)

$includedCount = 0
$fs = New-Object System.IO.FileStream($bundleZip, [System.IO.FileMode]::CreateNew)
$archive = New-Object System.IO.Compression.ZipArchive($fs, [System.IO.Compression.ZipArchiveMode]::Create, $false)
try {
    $allFiles = Get-ChildItem -LiteralPath $OmniRoot -Recurse -File | Sort-Object FullName
    foreach ($file in $allFiles) {
        $relWin = $file.FullName.Substring($OmniRoot.Length + 1)
        $skip = $false
        foreach ($pat in $excludedDirPatterns) {
            if ($relWin -match $pat) { $skip = $true; break }
        }
        if ($skip) { continue }
        foreach ($fpat in $excludedFilePatterns) {
            if ($relWin -match $fpat) { $skip = $true; break }
        }
        if ($skip) { continue }

        $entryName = 'OmniProxy/' + $relWin.Replace('\', '/')
        [System.IO.Compression.ZipFileExtensions]::CreateEntryFromFile(
            $archive,
            $file.FullName,
            $entryName,
            [System.IO.Compression.CompressionLevel]::Optimal
        ) | Out-Null
        $includedCount++
    }
} finally {
    $archive.Dispose()
    $fs.Dispose()
}

$zipHash = (Get-FileHash -LiteralPath $bundleZip -Algorithm SHA256).Hash.ToLowerInvariant()
$zipSize = (Get-Item -LiteralPath $bundleZip).Length
$topManifest = Join-Path $distRoot 'SHA256SUMS.txt'
$manifestLines = @("$zipHash  OmniProxy-gplv3-corresponding-source.zip")
foreach ($sub in @(
    'OmniProxy-windows-x64-portable.zip',
    'android\OmniProxy-arm64-v8a-debug.apk',
    'android\OmniProxy-arm64-v8a-release-unsigned.apk',
    'android\OmniProxy-arm64-v8a-release-signed.apk',
    'android\OmniProxy-arm64-v8a-release.apk',
    'android\OmniProxy-x86_64-debug.apk',
    'cross-platform\omnicore-cli-windows-amd64.exe',
    'cross-platform\omniproxy-service-windows-amd64.exe',
    'cross-platform\omnicore-cli-darwin-amd64',
    'cross-platform\omnicore-cli-darwin-arm64',
    'cross-platform\omnicore-cli-linux-amd64',
    'cross-platform\omnicore-cli-linux-arm64',
    'OmniProxy-windows-x64-portable\OmniProxy.exe'
)) {
    $p = Join-Path $distRoot $sub
    if (Test-Path -LiteralPath $p) {
        $h = (Get-FileHash -LiteralPath $p -Algorithm SHA256).Hash.ToLowerInvariant()
        $manifestLines += "$h  $($sub.Replace('\', '/'))"
    }
}
Set-Content -LiteralPath $topManifest -Value ($manifestLines -join "`n") -Encoding UTF8
Write-Host "Created GPL-3.0 Corresponding Source Archive: $bundleZip ($includedCount source files, $([math]::Round($zipSize / 1MB, 2)) MiB, SHA256: $zipHash)"
