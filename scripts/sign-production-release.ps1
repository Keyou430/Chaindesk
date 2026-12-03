param(
    [switch]$GenerateLocalTestCredentials
)

$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'env.ps1')

$distRoot = Join-Path $OmniRoot 'dist'
$androidDist = Join-Path $distRoot 'android'
$buildTools = Join-Path $AndroidSdk "build-tools\$($ToolchainManifest.android.buildTools)"
$zipalign = Join-Path $buildTools 'zipalign.exe'
$apksigner = Join-Path $buildTools 'apksigner.bat'
$keytool = Join-Path $JavaHome 'bin\keytool.exe'

$unsignedApk = Join-Path $androidDist 'OmniProxy-arm64-v8a-release-unsigned.apk'
if (-not (Test-Path -LiteralPath $unsignedApk)) {
    throw "Unsigned R8 release APK not found at $unsignedApk. Run scripts/verify-android-matrix.ps1 first."
}

$ksPath = $env:OMNIPROXY_KEYSTORE_PATH
$ksPass = $env:OMNIPROXY_KEYSTORE_PASSWORD
$keyAlias = $env:OMNIPROXY_KEY_ALIAS
$keyPass = $env:OMNIPROXY_KEY_PASSWORD
$ephemeralDir = $null
$signingMode = 'PRODUCTION_EXTERNAL_KEYSTORE'

if ((-not $ksPath) -or (-not (Test-Path -LiteralPath $ksPath))) {
    if (-not $GenerateLocalTestCredentials) {
        throw 'OMNIPROXY_KEYSTORE_PATH is not set. Set production keystore env vars or pass -GenerateLocalTestCredentials for local installable testing.'
    }
    $signingMode = 'LOCAL_EPHEMERAL_TEST_KEYSTORE'
    $ephemeralDir = Join-Path $env:TEMP ("omniproxy-apk-sign-" + [guid]::NewGuid().ToString('N'))
    New-Item -ItemType Directory -Force -Path $ephemeralDir | Out-Null
    $ksPath = Join-Path $ephemeralDir 'local-release-test.jks'
    $ksPass = [guid]::NewGuid().ToString('N')
    $keyAlias = 'omniproxy-local'
    $keyPass = $ksPass

    Write-Host "=== Generating Ephemeral PKCS12 Keystore Outside Repository ($ephemeralDir) ==="
    & $keytool -genkeypair -noprompt `
        -keystore $ksPath `
        -storetype PKCS12 `
        -storepass $ksPass `
        -alias $keyAlias `
        -keyalg RSA `
        -keysize 3072 `
        -validity 3650 `
        -dname 'CN=OmniProxy Local Verification, O=OmniProxy, C=US' | Out-Null
    if ($LASTEXITCODE -ne 0) { throw 'keytool keystore generation failed' }
}

try {
    $alignedTmp = Join-Path $androidDist 'OmniProxy-arm64-v8a-release-aligned.tmp.apk'
    $signedOut = Join-Path $androidDist 'OmniProxy-arm64-v8a-release-signed.apk'

    Write-Host "=== Aligning R8 Release APK on 16 KiB ELF Page Boundary ==="
    & $zipalign -P 16 -f 4 $unsignedApk $alignedTmp
    if ($LASTEXITCODE -ne 0) { throw 'zipalign failed on release APK' }

    Write-Host "=== Signing Installable R8 Release APK (APK Signature Scheme v2 + v3) ==="
    & $apksigner sign `
        --ks $ksPath `
        --ks-pass "pass:$ksPass" `
        --ks-key-alias $keyAlias `
        --key-pass "pass:$keyPass" `
        --v1-signing-enabled false `
        --v2-signing-enabled true `
        --v3-signing-enabled true `
        --out $signedOut `
        $alignedTmp
    if ($LASTEXITCODE -ne 0) { throw 'apksigner sign failed' }
    Remove-Item -LiteralPath $alignedTmp -Force -ErrorAction SilentlyContinue

    & $apksigner verify --verbose $signedOut | Out-Null
    if ($LASTEXITCODE -ne 0) { throw 'apksigner verify failed on signed release APK' }

    & $zipalign -c -P 16 4 $signedOut
    if ($LASTEXITCODE -ne 0) { throw '16KiB zipalign check failed on signed release APK' }

    # Optional Windows Authenticode signing if OMNIPROXY_PFX_PATH is provided
    if ($env:OMNIPROXY_PFX_PATH -and (Test-Path -LiteralPath $env:OMNIPROXY_PFX_PATH)) {
        $signtool = Get-Command 'signtool.exe' -ErrorAction SilentlyContinue
        if ($signtool) {
            foreach ($pe in @(
                (Join-Path $distRoot 'OmniProxy-windows-x64-portable\OmniProxy.exe'),
                (Join-Path $distRoot 'OmniProxy-windows-x64-portable\resources\omnicore-cli.exe')
            )) {
                if (Test-Path -LiteralPath $pe) {
                    & $signtool.Source sign /fd SHA256 /f $env:OMNIPROXY_PFX_PATH /p $env:OMNIPROXY_PFX_PASSWORD $pe
                    if ($LASTEXITCODE -ne 0) { throw "Authenticode signing failed for $pe" }
                }
            }
        }
    }

    # Refresh Android & Top-level SHA256SUMS + Ed25519 .minisig signatures
    $sumLines = @()
    foreach ($file in Get-ChildItem -LiteralPath $androidDist -Filter '*.apk' | Sort-Object Name) {
        $h = (Get-FileHash -LiteralPath $file.FullName -Algorithm SHA256).Hash.ToLowerInvariant()
        $sumLines += "$h  $($file.Name)"
    }
    Set-Content -LiteralPath (Join-Path $androidDist 'SHA256SUMS.txt') -Value ($sumLines -join "`n") -Encoding UTF8

    & (Join-Path $PSScriptRoot 'create-compliance-bundle.ps1')
    & (Join-Path $PSScriptRoot 'sign-release-manifest.ps1')

    $signedHash = (Get-FileHash -LiteralPath $signedOut -Algorithm SHA256).Hash.ToLowerInvariant()
    $signedMiB = [math]::Round((Get-Item -LiteralPath $signedOut).Length / 1MB, 2)
    Write-Host "Installable R8 Release APK signed & verified ($signingMode): $signedOut ($signedMiB MiB, SHA256: $signedHash)"
} finally {
    if ($ephemeralDir -and (Test-Path -LiteralPath $ephemeralDir)) {
        Remove-Item -LiteralPath $ephemeralDir -Recurse -Force
    }
}
