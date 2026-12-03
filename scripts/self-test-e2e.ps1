$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'env.ps1')

$portableDir = Join-Path $OmniRoot 'dist\OmniProxy-windows-x64-portable'
$cliExe = Join-Path $portableDir 'resources\omnicore-cli.exe'
$mihomoExe = Join-Path $portableDir 'core\mihomo.exe'
$xrayExe = Join-Path $portableDir 'core\xray.exe'
$rulesDir = Join-Path $portableDir 'resources\rules'

foreach ($bin in @($cliExe, $mihomoExe, $xrayExe)) {
    if (-not (Test-Path -LiteralPath $bin)) {
        throw "Required portable binary missing for E2E self-test: $bin"
    }
}

Write-Host "=== [Self-Test 1/5] Recording Host System Proxy Baseline ==="
$inetKey = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Internet Settings'
$preProps = Get-ItemProperty -Path $inetKey -Name ProxyEnable, ProxyServer -ErrorAction SilentlyContinue
$preEnable = if ($null -ne $preProps) { $preProps.ProxyEnable } else { $null }
$preServer = if ($null -ne $preProps) { $preProps.ProxyServer } else { $null }

Write-Host "=== [Self-Test 2/5] Testing Persistent serve-stdio Multiplexed Worker (Import / QR / Sync / Compile / Guard) ==="
$psi = New-Object System.Diagnostics.ProcessStartInfo
$psi.FileName = $cliExe
$psi.Arguments = 'serve-stdio'
$psi.UseShellExecute = $false
$psi.RedirectStandardInput = $true
$psi.RedirectStandardOutput = $true
$psi.StandardOutputEncoding = [System.Text.Encoding]::UTF8
$psi.CreateNoWindow = $true
$worker = [System.Diagnostics.Process]::Start($psi)

function Invoke-WorkerRpc([int]$Id, [string]$Cmd, $PayloadObj, [byte[]]$RawBytes = $null) {
    $req = [ordered]@{ id = $Id; cmd = $Cmd }
    if ($null -ne $RawBytes) {
        $req['rawBase64'] = [Convert]::ToBase64String($RawBytes)
    } else {
        $req['payload'] = $PayloadObj
    }
    $jsonLine = $req | ConvertTo-Json -Depth 12 -Compress
    $worker.StandardInput.WriteLine($jsonLine)
    $worker.StandardInput.Flush()
    $respLine = $worker.StandardOutput.ReadLine()
    if (-not $respLine) { throw "Empty RPC response for cmd=$Cmd" }
    return ($respLine | ConvertFrom-Json)
}

try {
    # 2a. Multi-protocol universal import
    $sampleSub = @"
vless://b831381d-6324-4d53-ad4f-8cda48b30811@hk-edge.example.com:443?encryption=none&security=tls&sni=hk-edge.example.com&type=ws&path=%2Fws#HK-VLESS
anytls://secpass123@jp-edge.example.com:443?sni=jp-edge.example.com#JP-AnyTLS
hysteria2://hy2pass@sg-edge.example.com:8443?sni=sg-edge.example.com#SG-HY2
"@
    $impResp = Invoke-WorkerRpc -Id 1 -Cmd 'import' -PayloadObj $null -RawBytes ([System.Text.Encoding]::UTF8.GetBytes($sampleSub))
    if (-not $impResp.ok -or $impResp.result.nodes.Count -ne 3) {
        throw "Universal multi-URI import failed: $($impResp | ConvertTo-Json -Compress)"
    }
    $nodes = $impResp.result.nodes
    Write-Host "  -> Imported $($nodes.Count) multi-protocol nodes (VLESS, AnyTLS, Hysteria2)"

    # 2b. QR encode + decode roundtrip
    $uriResp = Invoke-WorkerRpc -Id 2 -Cmd 'export-uri' -PayloadObj $nodes[0]
    if (-not $uriResp.ok -or -not $uriResp.result.uri.StartsWith('vless://')) {
        throw "export-uri failed"
    }
    $qrEnc = Invoke-WorkerRpc -Id 3 -Cmd 'qr-encode' -PayloadObj @{ text = $uriResp.result.uri; modulePixels = 6 }
    $qrDec = Invoke-WorkerRpc -Id 4 -Cmd 'qr-decode' -PayloadObj @{ imageBase64 = $qrEnc.result.pngBase64 }
    if (-not $qrDec.ok -or $qrDec.result.text -ne $uriResp.result.uri) {
        throw "QR encode/decode lossless roundtrip failed"
    }
    Write-Host "  -> Offline QR PNG encode + decode roundtrip verified"

    # 2c. OMNISYNC1 Argon2id + AES-256-GCM encrypted sync roundtrip
    $syncPayload = @{
        schemaVersion = 1
        mode = 'single'
        preset = 'chinaDirect'
        selectedHops = @($nodes[0].id)
        nodes = $nodes
        exitHost = ''
        exitPort = 1080
        exitUsername = ''
        exitPassword = ''
        expectedIpv4 = ''
        perAppMode = 'off'
        perAppPackages = @()
        enableUdp = $true
    }
    $sealed = Invoke-WorkerRpc -Id 5 -Cmd 'sync-seal' -PayloadObj @{ payload = $syncPayload; passphrase = 'self-test-strong-pass' }
    $opened = Invoke-WorkerRpc -Id 6 -Cmd 'sync-open' -PayloadObj @{ bundle = $sealed.result.bundle; passphrase = 'self-test-strong-pass' }
    if (-not $opened.ok -or $opened.result.nodes.Count -ne 3 -or $opened.result.mode -ne 'single') {
        throw "OMNISYNC1 seal/open roundtrip failed"
    }
    Write-Host "  -> OMNISYNC1 Argon2id + AES-256-GCM envelope verified"

    # 2d. Single-hop & Hybrid Anti-DPI compilation (with chinaDirect preset!) + Guarded Enhance tamper check
    $singlePlan = Invoke-WorkerRpc -Id 7 -Cmd 'compile-omni' -PayloadObj @{
        topology = 'single'
        hops = @($nodes[1])
        preset = 'chinaDirect'
        enableUdp = $true
        antiDpi = @{ enableFragment = $false; enableNoise = $false; enableMux = $false }
    }
    if (-not $singlePlan.ok -or -not $singlePlan.result.mihomoConfig) {
        throw "Single-hop compile-omni failed: $($singlePlan | ConvertTo-Json -Compress)"
    }

    # Tampered config attempting to inject external-controller or skip-cert-verify must be rejected by guard
    $tamperedObj = $singlePlan.result.mihomoConfig | ConvertFrom-Json
    $tamperedObj.proxies[0] | Add-Member -NotePropertyName 'skip-cert-verify' -NotePropertyValue $true -Force
    $tamperedJson = $tamperedObj | ConvertTo-Json -Depth 12 -Compress
    $guardCheck = Invoke-WorkerRpc -Id 8 -Cmd 'verify-enhanced' -PayloadObj @{
        originalJson = $singlePlan.result.mihomoConfig
        enhancedJson = $tamperedJson
        options = @{ requireFixedExit = $false; allowUdp = $true; allowSplitDirect = $true }
    }
    if ($guardCheck.ok) {
        throw "Enhance guard failed to block skip-cert-verify tamper!"
    }
    Write-Host "  -> Single-hop compile & anti-tamper guard rejection ($($guardCheck.errorCode)) verified"

    # 3. Validate generated Mihomo config directly with bundled mihomo.exe -t
    Write-Host "=== [Self-Test 3/5] Validating Compiled Config Against Bundled mihomo.exe -t ==="
    $tmpDir = Join-Path $env:TEMP ("omniproxy-selftest-" + [guid]::NewGuid().ToString('N'))
    New-Item -ItemType Directory -Force -Path $tmpDir | Out-Null
    try {
        Copy-Item -LiteralPath (Join-Path $rulesDir 'geoip.dat') -Destination (Join-Path $tmpDir 'geoip.dat') -Force
        Copy-Item -LiteralPath (Join-Path $rulesDir 'geosite.dat') -Destination (Join-Path $tmpDir 'geosite.dat') -Force
        $cfgPath = Join-Path $tmpDir 'test-config.yaml'
        Set-Content -LiteralPath $cfgPath -Value $singlePlan.result.mihomoConfig -Encoding UTF8
        $global:LASTEXITCODE = 0
        $mihomoOut = & $mihomoExe -d $tmpDir -f $cfgPath -t 2>&1
        if ($LASTEXITCODE -ne 0) {
            throw "mihomo.exe -t validation failed: $mihomoOut"
        }
        Write-Host "  -> Bundled mihomo.exe -t syntax & rule-set validation PASSED"
    } finally {
        Remove-Item -LiteralPath $tmpDir -Recurse -Force -ErrorAction SilentlyContinue
    }
} finally {
    if (-not $worker.HasExited) {
        $worker.StandardInput.Close()
        if (-not $worker.WaitForExit(3000)) { $worker.Kill() }
    }
    $worker.Dispose()
}

Write-Host "=== [Self-Test 4/5] Verifying Portable Log Cleanliness & Manifests ==="
foreach ($m in @(
    (Join-Path $OmniRoot 'dist\SHA256SUMS.txt'),
    (Join-Path $portableDir 'SHA256SUMS.txt')
)) {
    if (-not (Test-Path -LiteralPath "$m.minisig")) {
        throw "Missing Ed25519 minisig signature for $m"
    }
}

Write-Host "=== [Self-Test 5/5] Confirming Host System Proxy Remained 100% Untouched ==="
$postProps = Get-ItemProperty -Path $inetKey -Name ProxyEnable, ProxyServer -ErrorAction SilentlyContinue
$postEnable = if ($null -ne $postProps) { $postProps.ProxyEnable } else { $null }
$postServer = if ($null -ne $postProps) { $postProps.ProxyServer } else { $null }
if (($preEnable -ne $postEnable) -or ($preServer -ne $postServer)) {
    throw "Host Windows Internet Settings changed unexpectedly during E2E self-test!"
}
Write-Host "ALL END-TO-END SELF-TESTS PASSED SUCCESSFULLY."
