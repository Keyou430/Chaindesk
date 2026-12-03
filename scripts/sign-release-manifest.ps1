$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'env.ps1')

$distRoot = Join-Path $OmniRoot 'dist'
New-Item -ItemType Directory -Force -Path $distRoot | Out-Null

# 1. Build omnisign.exe from Go Unified Core
$omnisignExe = Join-Path $distRoot 'omnisign.exe'
Write-Host "=== Building omnisign.exe (Ed25519 Minisign Manifest Tool) ==="
& $GoExe -C (Join-Path $OmniRoot 'core') build -mod=readonly -trimpath -ldflags "-s -w" -o $omnisignExe ./cmd/omnisign
if ($LASTEXITCODE -ne 0) { throw 'Failed building omnisign.exe' }

# 2. Determine signing keypair (external production env vars if provided, else ephemeral local self-test keypair outside repo)
$pubPath = $env:OMNIPROXY_MINISIGN_PUB
$secPath = $env:OMNIPROXY_MINISIGN_SEC_FILE
$keyMode = 'PRODUCTION_EXTERNAL_KEY'
$ephemeralDir = $null

if ((-not $pubPath) -or ((-not $secPath) -and (-not $env:OMNIPROXY_MINISIGN_SEC))) {
    $keyMode = 'LOCAL_EPHEMERAL_VERIFICATION_KEY'
    $ephemeralDir = Join-Path $env:TEMP ("omniproxy-ephemeral-sign-" + [guid]::NewGuid().ToString('N'))
    New-Item -ItemType Directory -Force -Path $ephemeralDir | Out-Null
    $pubPath = Join-Path $distRoot 'omniproxy-ephemeral-verify.pub'
    $secPath = Join-Path $ephemeralDir 'omniproxy-ephemeral.sec'
    & $omnisignExe keygen -pub $pubPath -sec $secPath -comment 'OmniProxy Local Verification Key (Non-Production)'
    if ($LASTEXITCODE -ne 0) { throw 'omnisign keygen failed' }
}

try {
    # 3. Sign and immediately verify every SHA256SUMS.txt under dist/
    $manifests = Get-ChildItem -LiteralPath $distRoot -Filter 'SHA256SUMS.txt' -Recurse -File | Sort-Object FullName
    if ($manifests.Count -eq 0) {
        throw "No SHA256SUMS.txt manifests found under $distRoot"
    }

    $signedList = @()
    foreach ($m in $manifests) {
        $sigOut = "$($m.FullName).minisig"
        if ($secPath) {
            & $omnisignExe sign -sec $secPath -in $m.FullName -out $sigOut
        } else {
            & $omnisignExe sign -in $m.FullName -out $sigOut
        }
        if ($LASTEXITCODE -ne 0) { throw "omnisign sign failed for $($m.FullName)" }

        & $omnisignExe verify -pub $pubPath -in $m.FullName -sig $sigOut
        if ($LASTEXITCODE -ne 0) { throw "omnisign verify failed for $($m.FullName)" }

        $signedList += [ordered]@{
            manifest       = $m.FullName.Substring($OmniRoot.Length + 1).Replace('\', '/')
            signature      = $sigOut.Substring($OmniRoot.Length + 1).Replace('\', '/')
            manifestSha256 = (Get-FileHash -LiteralPath $m.FullName -Algorithm SHA256).Hash.ToLowerInvariant()
        }
    }

    $signReport = [ordered]@{
        generatedAtUtc = (Get-Date).ToUniversalTime().ToString('yyyy-MM-ddTHH:mm:ssZ')
        keyMode        = $keyMode
        publicKeyFile  = $pubPath.Substring($OmniRoot.Length + 1).Replace('\', '/')
        signedManifests = $signedList
    }
    $signReport | ConvertTo-Json -Depth 6 | Set-Content -LiteralPath (Join-Path $distRoot 'SIGNING_REPORT.json') -Encoding UTF8
    Write-Host "Signed and verified $($signedList.Count) release manifest(s) ($keyMode)."
} finally {
    if ($ephemeralDir -and (Test-Path -LiteralPath $ephemeralDir)) {
        Remove-Item -LiteralPath $ephemeralDir -Recurse -Force
    }
}
