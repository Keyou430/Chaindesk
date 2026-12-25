param(
    [switch]$RebuildWeb,
    [switch]$SkipCoreBuild,
    [string]$OutputDirectory
)

$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'env.ps1')

Write-Host "=== [Item 16] Staging Runtime Assets & Activating MSVC Environment ==="
$global:LASTEXITCODE = 0
& (Join-Path $PSScriptRoot 'stage-runtime-assets.ps1') -DesktopOnly

$vsWhere = Join-Path ${env:ProgramFiles(x86)} 'Microsoft Visual Studio\Installer\vswhere.exe'
$vsRoot = & $vsWhere -latest -products '*' -requires Microsoft.VisualStudio.Component.VC.Tools.x86.x64 -property installationPath
if (-not $vsRoot) { throw 'Microsoft C++ build tools are required' }
Import-Module (Join-Path $vsRoot 'Common7\Tools\Microsoft.VisualStudio.DevShell.dll')
$devArgs = '-arch=amd64 -host_arch=amd64'
if (Test-Path -Path (Join-Path $vsRoot 'VC\Tools\MSVC\14.44.*')) { $devArgs += ' -vcvars_ver=14.44' }
Enter-VsDevShell -VsInstallPath $vsRoot -SkipAutomaticLocation -DevCmdArguments $devArgs

$desktopDir = Join-Path $OmniRoot 'desktop'
$tauriDir = Join-Path $desktopDir 'src-tauri'
if (-not $OutputDirectory) { $OutputDirectory = Join-Path $OmniRoot 'dist' }
$OutputDirectory = [IO.Path]::GetFullPath($OutputDirectory)
New-Item -ItemType Directory -Force -Path $OutputDirectory | Out-Null

# 1. Ensure Frontend Production Bundle Exists
$webIndex = Join-Path $desktopDir 'dist\index.html'
if ($RebuildWeb -or (-not (Test-Path -LiteralPath $webIndex))) {
    Push-Location $desktopDir
    try {
        Write-Host "=== Building Frontend Production Assets ==="
        & pnpm run web:build
        if ($LASTEXITCODE -ne 0) { throw 'Frontend web:build failed' }
    } finally {
        Pop-Location
    }
}

# 2. Ensure omnicore-cli.exe and omniproxy-service.exe Are Present and Up-to-Date
$cliRes = Join-Path $tauriDir 'resources\omnicore-cli.exe'
$svcRes = Join-Path $tauriDir 'resources\omniproxy-service.exe'
if ($SkipCoreBuild -and ((-not (Test-Path -LiteralPath $cliRes -PathType Leaf)) -or (-not (Test-Path -LiteralPath $svcRes -PathType Leaf)))) {
    throw 'SkipCoreBuild requires both omnicore-cli.exe and omniproxy-service.exe in src-tauri/resources'
}
$coreSourceDirs = Get-ChildItem -Path (Join-Path $OmniRoot 'core') -Directory | Where-Object { $_.Name -ne '.build' }
$newestCoreFile = $coreSourceDirs | ForEach-Object {
    Get-ChildItem -Path $_.FullName -Recurse -File -Include *.go, pinned_domains.json
} | Sort-Object LastWriteTimeUtc -Descending | Select-Object -First 1
$needsCoreBuild = (-not (Test-Path -LiteralPath $cliRes)) -or (-not (Test-Path -LiteralPath $svcRes)) -or (
    (-not $SkipCoreBuild) -and $newestCoreFile -and (
        ((Get-Item -LiteralPath $cliRes).LastWriteTimeUtc -lt $newestCoreFile.LastWriteTimeUtc) -or
        ((Get-Item -LiteralPath $svcRes).LastWriteTimeUtc -lt $newestCoreFile.LastWriteTimeUtc)
    )
)
if ($needsCoreBuild) {
    Write-Host "=== Rebuilding omnicore-cli.exe and omniproxy-service.exe from latest Go core sources ==="
    & (Join-Path $PSScriptRoot 'test-omnicore.ps1')
}

# 3. Build Windows-Optimized Thin-LTO + CETCOMPAT Stripped Desktop Binary
Push-Location $desktopDir
$priorRustFlags = $env:CARGO_ENCODED_RUSTFLAGS
try {
    # 崩溃信息中的依赖路径也会写入发布程序，避免带出构建机用户名。
    $flags = if ($priorRustFlags) { $priorRustFlags.Split([char]31) } else { $env:RUSTFLAGS -split '\s+' }
    $flags = @($flags | Where-Object { $_ }) + @(
        "--remap-path-prefix=$env:CARGO_HOME=/cargo",
        "--remap-path-prefix=$OmniRoot=/omniproxy"
    )
    $env:CARGO_ENCODED_RUSTFLAGS = $flags -join [char]31
    Write-Host "=== Building OmniProxy Desktop Portable Binary (win-release ThinLTO + CETCOMPAT + Stripped) ==="
    & cargo.exe build --manifest-path src-tauri/Cargo.toml --bin clash-verge --profile win-release --locked
    if ($LASTEXITCODE -ne 0) { throw 'Cargo win-release portable binary build failed' }
} finally {
    $env:CARGO_ENCODED_RUSTFLAGS = $priorRustFlags
    Pop-Location
}

$builtExe = Join-Path $env:CARGO_TARGET_DIR 'win-release\clash-verge.exe'
if (-not (Test-Path -LiteralPath $builtExe)) {
    throw "Expected compiled binary missing: $builtExe"
}

# 4. Assemble Clean Portable Layout in Isolated Staging Dir (safe even while live OmniProxy.exe is running)
$livePortableDir = Join-Path $OutputDirectory 'OmniProxy-windows-x64-portable'
$stagingRoot = Join-Path $env:TEMP ("omniproxy-portable-stage-" + [guid]::NewGuid().ToString('N'))
$portableDir = Join-Path $stagingRoot 'OmniProxy-windows-x64-portable'
New-Item -ItemType Directory -Force -Path `
    $portableDir, `
    (Join-Path $portableDir 'core'), `
    (Join-Path $portableDir 'resources'), `
    (Join-Path $portableDir 'resources\rules') | Out-Null

$omniExe = Join-Path $portableDir 'OmniProxy.exe'
Copy-Item -LiteralPath $builtExe -Destination $omniExe -Force

$wv2Dll = Get-ChildItem -Path (Join-Path $env:CARGO_TARGET_DIR 'win-release\build') -Filter 'WebView2Loader.dll' -Recurse -ErrorAction SilentlyContinue |
    Where-Object { $_.FullName -match '\\x64\\' } |
    Select-Object -First 1
if (-not $wv2Dll) {
    $wv2Dll = Get-ChildItem -Path (Join-Path $env:CARGO_TARGET_DIR 'debug\build') -Filter 'WebView2Loader.dll' -Recurse -ErrorAction SilentlyContinue |
        Where-Object { $_.FullName -match '\\x64\\' } |
        Select-Object -First 1
}
if ($wv2Dll) {
    Copy-Item -LiteralPath $wv2Dll.FullName -Destination (Join-Path $portableDir 'WebView2Loader.dll') -Force
}

Copy-Item -LiteralPath (Join-Path $tauriDir 'core\mihomo.exe') -Destination (Join-Path $portableDir 'core\mihomo.exe') -Force
Copy-Item -LiteralPath (Join-Path $tauriDir 'core\xray.exe') -Destination (Join-Path $portableDir 'core\xray.exe') -Force
Copy-Item -LiteralPath $cliRes -Destination (Join-Path $portableDir 'resources\omnicore-cli.exe') -Force
Copy-Item -LiteralPath $svcRes -Destination (Join-Path $portableDir 'resources\omniproxy-service.exe') -Force
Copy-Item -LiteralPath (Join-Path $tauriDir 'resources\xray.exe') -Destination (Join-Path $portableDir 'resources\xray.exe') -Force
Copy-Item -LiteralPath (Join-Path $tauriDir 'resources\wintun.dll') -Destination (Join-Path $portableDir 'resources\wintun.dll') -Force
Copy-Item -LiteralPath (Join-Path $tauriDir 'resources\rules\geoip.dat') -Destination (Join-Path $portableDir 'resources\rules\geoip.dat') -Force
Copy-Item -LiteralPath (Join-Path $tauriDir 'resources\rules\geosite.dat') -Destination (Join-Path $portableDir 'resources\rules\geosite.dat') -Force

foreach ($doc in @('LICENSE', 'THIRD_PARTY_NOTICES.md', 'README.md')) {
    $docSrc = Join-Path $OmniRoot $doc
    if (Test-Path -LiteralPath $docSrc) {
        Copy-Item -LiteralPath $docSrc -Destination (Join-Path $portableDir $doc) -Force
    }
}

$recoverScript = "@echo off`r`n`"%~dp0OmniProxy.exe`" --recover-proxy`r`n"
Set-Content -LiteralPath (Join-Path $portableDir 'Recover-SystemProxy.cmd') -Value $recoverScript -Encoding ASCII

# Verify SHA-256 of pinned assets inside portable folder
$manifest = Get-Content -LiteralPath (Join-Path $OmniRoot 'runtime-assets.json') -Encoding UTF8 -Raw | ConvertFrom-Json
$pinChecks = @(
    @{ Path = (Join-Path $portableDir 'core\mihomo.exe'); Expected = $manifest.mihomo.windowsAmd64Sha256 },
    @{ Path = (Join-Path $portableDir 'core\xray.exe'); Expected = $manifest.xray.windowsAmd64ExeSha256 },
    @{ Path = (Join-Path $portableDir 'resources\xray.exe'); Expected = $manifest.xray.windowsAmd64ExeSha256 },
    @{ Path = (Join-Path $portableDir 'resources\wintun.dll'); Expected = $manifest.xray.wintunDllSha256 },
    @{ Path = (Join-Path $portableDir 'resources\rules\geoip.dat'); Expected = $manifest.rules.geoipSha256 },
    @{ Path = (Join-Path $portableDir 'resources\rules\geosite.dat'); Expected = $manifest.rules.geositeSha256 }
)
foreach ($chk in $pinChecks) {
    $actual = (Get-FileHash -LiteralPath $chk.Path -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($actual -ne $chk.Expected.ToLowerInvariant()) {
        throw "Portable asset hash mismatch for $($chk.Path): expected $($chk.Expected), got $actual"
    }
}

# 5. PE Static Import Audit via dumpbin.exe /imports
Write-Host "=== Running PE Static Import Table Audit (dumpbin /imports) ==="
$dumpbinCmd = Get-Command 'dumpbin.exe' -ErrorAction Stop
$auditLog = @()
$auditedBinaries = @()
foreach ($binRel in @('OmniProxy.exe', 'resources\omnicore-cli.exe', 'resources\omniproxy-service.exe', 'core\mihomo.exe', 'core\xray.exe')) {
    $binPath = Join-Path $portableDir $binRel
    $rawDump = & $dumpbinCmd.Source /imports $binPath
    if ($LASTEXITCODE -ne 0) { throw "dumpbin /imports failed on $binPath" }
    $auditLog += "================================================================="
    $auditLog += "TARGET: $binRel"
    $auditLog += "================================================================="
    $auditLog += ($rawDump | ForEach-Object { $_.Replace($binPath, $binRel) })

    $dlls = @()
    foreach ($line in $rawDump) {
        if ([string]$line -match '^\s{4}([A-Za-z0-9_\-\.]+\.[Dd][Ll][Ll])\s*$') {
            $dllName = $Matches[1]
            if ($dlls -notcontains $dllName) {
                $dlls += $dllName
            }
        }
    }

    foreach ($dll in $dlls) {
        if ($dll -match '^(msvcp140d|vcruntime140d|vcruntime140_1d|ucrtbased)\.dll$') {
            throw "Debug CRT dependency forbidden in portable release binary ($binRel -> $dll)"
        }
        $inSystem32 = Test-Path -LiteralPath (Join-Path $env:SystemRoot "System32\$dll")
        $isApiSet = ($dll -match '^(api-ms-win-|ext-ms-win-)')
        $inPortableRoot = Test-Path -LiteralPath (Join-Path $portableDir $dll)
        if ((-not $inSystem32) -and (-not $isApiSet) -and (-not $inPortableRoot)) {
            throw "Unresolved external DLL dependency in ${binRel}: $dll"
        }
    }
    $auditedBinaries += [ordered]@{
        binary       = $binRel
        importedDlls = $dlls
    }
}
$auditReportPath = Join-Path $portableDir 'PE_IMPORT_AUDIT.txt'
Set-Content -LiteralPath $auditReportPath -Value ($auditLog -join "`r`n") -Encoding UTF8

# 5b. PE Security Mitigations Audit (dumpbin /headers: High-Entropy ASLR, DEP/NX, CET Shadow Stack)
Write-Host "=== Auditing Windows PE Hardware Security Mitigations (dumpbin /headers) ==="
$hdrDump = (& $dumpbinCmd.Source /headers $omniExe) -join "`n"
foreach ($requiredMitigation in @('High Entropy Virtual Addresses', 'Dynamic base', 'NX compatible', 'CET compatible')) {
    if ($hdrDump -notmatch [regex]::Escape($requiredMitigation)) {
        throw "Missing required Windows PE security mitigation in OmniProxy.exe: $requiredMitigation"
    }
}

# 5c. Benchmark Persistent serve-stdio Worker vs Cold One-Shot CreateProcessW on Windows
Write-Host "=== Benchmarking Persistent serve-stdio Worker vs One-Shot CreateProcessW ==="
$portableCliPath = Join-Path $portableDir 'resources\omnicore-cli.exe'
$oneshotSw = [System.Diagnostics.Stopwatch]::StartNew()
$oneshotIters = 5
for ($i = 0; $i -lt $oneshotIters; $i++) {
    $psi1 = New-Object System.Diagnostics.ProcessStartInfo
    $psi1.FileName = $portableCliPath
    $psi1.Arguments = 'ping-worker'
    $psi1.UseShellExecute = $false
    $psi1.RedirectStandardInput = $true
    $psi1.RedirectStandardOutput = $true
    $psi1.CreateNoWindow = $true
    $p1 = [System.Diagnostics.Process]::Start($psi1)
    $p1.StandardInput.Write('{}')
    $p1.StandardInput.Close()
    $null = $p1.StandardOutput.ReadToEnd()
    $p1.WaitForExit(5000) | Out-Null
    $p1.Dispose()
}
$oneshotSw.Stop()
$oneshotAvgMs = [math]::Round($oneshotSw.Elapsed.TotalMilliseconds / $oneshotIters, 2)

$psiW = New-Object System.Diagnostics.ProcessStartInfo
$psiW.FileName = $portableCliPath
$psiW.Arguments = 'serve-stdio'
$psiW.UseShellExecute = $false
$psiW.RedirectStandardInput = $true
$psiW.RedirectStandardOutput = $true
$psiW.CreateNoWindow = $true
$procW = [System.Diagnostics.Process]::Start($psiW)
try {
    # Warm-up call
    $procW.StandardInput.WriteLine('{"id":1,"cmd":"ping-worker","payload":{}}')
    $procW.StandardInput.Flush()
    $null = $procW.StandardOutput.ReadLine()

    $workerIters = 20
    $workerSw = [System.Diagnostics.Stopwatch]::StartNew()
    for ($j = 2; $j -lt (2 + $workerIters); $j++) {
        $procW.StandardInput.WriteLine("{`"id`":$j,`"cmd`":`"ping-worker`",`"payload`":{}}")
        $procW.StandardInput.Flush()
        $respLine = $procW.StandardOutput.ReadLine()
        if (-not $respLine -or ($respLine -notmatch '"ok":true')) {
            throw "Unexpected serve-stdio response: $respLine"
        }
    }
    $workerSw.Stop()
    $workerAvgMs = [math]::Round($workerSw.Elapsed.TotalMilliseconds / $workerIters, 3)
} finally {
    if (-not $procW.HasExited) {
        $procW.StandardInput.Close()
        if (-not $procW.WaitForExit(2000)) { $procW.Kill() }
    }
    $procW.Dispose()
}
$speedupFactor = if ($workerAvgMs -gt 0) { [math]::Round($oneshotAvgMs / $workerAvgMs, 1) } else { 999.0 }
Write-Host ("  -> One-Shot CreateProcessW Avg: {0} ms | Persistent serve-stdio Avg: {1} ms ({2}x faster)" -f $oneshotAvgMs, $workerAvgMs, $speedupFactor)

# 6. Automated Loopback Bridge + Process Teardown + Host Proxy Isolation Smoke Test
Write-Host "=== Running Dual-Core Loopback Bridge & Zero-Orphan Teardown Smoke Test ==="
$inetKey = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Internet Settings'
$preProxyProps = Get-ItemProperty -Path $inetKey -Name ProxyEnable, ProxyServer -ErrorAction SilentlyContinue
$preProxyEnable = if ($null -ne $preProxyProps) { $preProxyProps.ProxyEnable } else { $null }
$preProxyServer = if ($null -ne $preProxyProps) { $preProxyProps.ProxyServer } else { $null }

$listener = New-Object System.Net.Sockets.TcpListener([System.Net.IPAddress]::Loopback, 0)
$listener.Start()
$ephemeralPort = ([System.Net.IPEndPoint]$listener.LocalEndpoint).Port
$listener.Stop()

$bridgeUser = 'omni_smoke_u'
$bridgePass = [guid]::NewGuid().ToString('N')
$compileReq = @{
    hops = @(
        @{
            id       = 'smoke-hop-1'
            name     = 'SmokeVless'
            protocol = 'vless'
            server   = '127.0.0.1'
            port     = 44399
            options  = @{
                uuid = 'b831381d-6324-4d53-ad4f-8cda48b30811'
                tls  = $true
                servername = 'example.com'
            }
            rejection = ''
        }
    )
    port     = $ephemeralPort
    username = $bridgeUser
    password = $bridgePass
} | ConvertTo-Json -Depth 8 -Compress

$cliPsi = New-Object System.Diagnostics.ProcessStartInfo
$cliPsi.FileName = (Join-Path $portableDir 'resources\omnicore-cli.exe')
$cliPsi.Arguments = 'compile-xray'
$cliPsi.UseShellExecute = $false
$cliPsi.RedirectStandardInput = $true
$cliPsi.RedirectStandardOutput = $true
$cliPsi.RedirectStandardError = $true
$cliPsi.CreateNoWindow = $true
$cliProc = [System.Diagnostics.Process]::Start($cliPsi)
$cliProc.StandardInput.Write($compileReq)
$cliProc.StandardInput.Close()
$cliStdout = $cliProc.StandardOutput.ReadToEnd()
$cliProc.WaitForExit(10000) | Out-Null
if ($cliProc.ExitCode -ne 0) { throw "Portable omnicore-cli compile-xray failed: $cliStdout" }
$compiledXray = ($cliStdout | ConvertFrom-Json).config
if (-not $compiledXray) { throw "compile-xray returned empty config: $cliStdout" }

$xrayPsi = New-Object System.Diagnostics.ProcessStartInfo
$xrayPsi.FileName = (Join-Path $portableDir 'core\xray.exe')
$xrayPsi.Arguments = 'run -c stdin:'
$xrayPsi.UseShellExecute = $false
$xrayPsi.RedirectStandardInput = $true
$xrayPsi.RedirectStandardOutput = $true
$xrayPsi.RedirectStandardError = $true
$xrayPsi.CreateNoWindow = $true
$xrayPsi.EnvironmentVariables['xray.location.asset'] = (Join-Path $portableDir 'resources\rules')

$xrayProc = [System.Diagnostics.Process]::Start($xrayPsi)
$xrayPid = $xrayProc.Id
$handshakePassed = $false
try {
    $xrayProc.StandardInput.Write($compiledXray)
    $xrayProc.StandardInput.Close()

    $deadline = [DateTime]::UtcNow.AddSeconds(5)
    while ([DateTime]::UtcNow -lt $deadline) {
        if ($xrayProc.HasExited) {
            throw "Portable xray.exe exited prematurely with code $($xrayProc.ExitCode)"
        }
        $tcp = New-Object System.Net.Sockets.TcpClient
        try {
            $tcp.Connect('127.0.0.1', $ephemeralPort)
            $ns = $tcp.GetStream()
            $ns.ReadTimeout = 1000
            $ns.WriteTimeout = 1000
            $ns.Write([byte[]]@(0x05, 0x01, 0x02), 0, 3)
            $mReply = New-Object byte[] 2
            $read1 = $ns.Read($mReply, 0, 2)
            if ($read1 -eq 2 -and $mReply[0] -eq 0x05 -and $mReply[1] -eq 0x02) {
                $uBytes = [System.Text.Encoding]::ASCII.GetBytes($bridgeUser)
                $pBytes = [System.Text.Encoding]::ASCII.GetBytes($bridgePass)
                $authPkt = New-Object System.Collections.Generic.List[byte]
                $authPkt.Add(0x01)
                $authPkt.Add([byte]$uBytes.Length)
                $authPkt.AddRange($uBytes)
                $authPkt.Add([byte]$pBytes.Length)
                $authPkt.AddRange($pBytes)
                $arr = $authPkt.ToArray()
                $ns.Write($arr, 0, $arr.Length)
                $aReply = New-Object byte[] 2
                $read2 = $ns.Read($aReply, 0, 2)
                if ($read2 -eq 2 -and $aReply[0] -eq 0x01 -and $aReply[1] -eq 0x00) {
                    $handshakePassed = $true
                    break
                }
            }
        } catch {
            Start-Sleep -Milliseconds 60
        } finally {
            $tcp.Close()
        }
    }
    if (-not $handshakePassed) {
        throw 'Authenticated RFC1929 SOCKS5 loopback handshake did not succeed within 5s'
    }
} finally {
    if (-not $xrayProc.HasExited) {
        $xrayProc.Kill()
        $xrayProc.WaitForExit(5000) | Out-Null
    }
    $xrayProc.Dispose()
}

Start-Sleep -Milliseconds 150
if (Get-Process -Id $xrayPid -ErrorAction SilentlyContinue) {
    throw "Orphan xray.exe process survived teardown (PID: $xrayPid)"
}

$postProxyProps = Get-ItemProperty -Path $inetKey -Name ProxyEnable, ProxyServer -ErrorAction SilentlyContinue
$postProxyEnable = if ($null -ne $postProxyProps) { $postProxyProps.ProxyEnable } else { $null }
$postProxyServer = if ($null -ne $postProxyProps) { $postProxyProps.ProxyServer } else { $null }
if (($preProxyEnable -ne $postProxyEnable) -or ($preProxyServer -ne $postProxyServer)) {
    throw 'Host Windows Internet Settings proxy state changed unexpectedly during loopback smoke test'
}

$omniExeSizeMiB = [math]::Round((Get-Item -LiteralPath $omniExe).Length / 1MB, 2)
$smokeSummary = [ordered]@{
    generatedAtUtc            = (Get-Date).ToUniversalTime().ToString('yyyy-MM-ddTHH:mm:ssZ')
    portableDirectory         = (Split-Path -Leaf $livePortableDir)
    omniProxyExeSizeMiB       = $omniExeSizeMiB
    peImportAudit             = 'PASSED'
    peSecurityMitigations     = @('High Entropy Virtual Addresses', 'Dynamic base', 'NX compatible', 'CET compatible')
    debugCrtDependencies      = 0
    unresolvedExternalDlls    = 0
    ipcOneshotAvgMs           = $oneshotAvgMs
    ipcPersistentWorkerAvgMs  = $workerAvgMs
    ipcSpeedupFactor          = $speedupFactor
    loopbackRfc1929Handshake  = 'PASSED'
    orphanSidecarAfterStop    = 0
    hostSystemProxyUntouched  = $true
    auditedBinaries           = $auditedBinaries
}
$smokeSummary | ConvertTo-Json -Depth 6 | Set-Content -LiteralPath (Join-Path $portableDir 'SMOKE_AND_AUDIT_REPORT.json') -Encoding UTF8

# 7. Write SHA256SUMS.txt for all portable files
$portableFiles = Get-ChildItem -LiteralPath $portableDir -Recurse -File |
    Where-Object { $_.Name -ne 'SHA256SUMS.txt' -and $_.Name -ne 'SHA256SUMS.txt.minisig' } |
    Sort-Object FullName
$hashLines = @()
foreach ($f in $portableFiles) {
    $rel = $f.FullName.Substring($portableDir.Length + 1).Replace('\', '/')
    $h = (Get-FileHash -LiteralPath $f.FullName -Algorithm SHA256).Hash.ToLowerInvariant()
    $hashLines += "$h  $rel"
}
$sumsPath = Join-Path $portableDir 'SHA256SUMS.txt'
Set-Content -LiteralPath $sumsPath -Value ($hashLines -join "`n") -Encoding UTF8

# 8. Compress Standard Distribution Archive (OmniProxy-windows-x64-portable.zip)
Add-Type -AssemblyName System.IO.Compression.FileSystem
$portableZip = Join-Path $OutputDirectory 'OmniProxy-windows-x64-portable.zip'
if (Test-Path -LiteralPath $portableZip) {
    Remove-Item -LiteralPath $portableZip -Force
}
[System.IO.Compression.ZipFile]::CreateFromDirectory(
    $portableDir,
    $portableZip,
    [System.IO.Compression.CompressionLevel]::Optimal,
    $true
)

# 9. Sync Staged Files to Live dist\OmniProxy-windows-x64-portable Without Disrupting Running Tunnel
try {
    New-Item -ItemType Directory -Force -Path `
        $livePortableDir, `
        (Join-Path $livePortableDir 'core'), `
        (Join-Path $livePortableDir 'resources'), `
        (Join-Path $livePortableDir 'resources\rules') | Out-Null
    Get-ChildItem -LiteralPath $livePortableDir -Filter '*.prev.exe' -ErrorAction SilentlyContinue | ForEach-Object {
        Remove-Item -LiteralPath $_.FullName -Force -ErrorAction SilentlyContinue
    }
    $staleMinisig = Join-Path $livePortableDir 'SHA256SUMS.txt.minisig'
    if ((-not (Test-Path -LiteralPath (Join-Path $portableDir 'SHA256SUMS.txt.minisig'))) -and (Test-Path -LiteralPath $staleMinisig)) {
        Remove-Item -LiteralPath $staleMinisig -Force -ErrorAction SilentlyContinue
    }
    foreach ($sf in (Get-ChildItem -LiteralPath $portableDir -Recurse -File)) {
        $rel = $sf.FullName.Substring($portableDir.Length + 1)
        $dst = Join-Path $livePortableDir $rel
        $dstParent = Split-Path -Parent $dst
        if (-not (Test-Path -LiteralPath $dstParent)) {
            New-Item -ItemType Directory -Force -Path $dstParent | Out-Null
        }
        if (Test-Path -LiteralPath $dst) {
            $srcHash = (Get-FileHash -LiteralPath $sf.FullName -Algorithm SHA256).Hash
            $dstHash = (Get-FileHash -LiteralPath $dst -Algorithm SHA256).Hash
            if ($srcHash -eq $dstHash) {
                continue
            }
        }
        try {
            Copy-Item -LiteralPath $sf.FullName -Destination $dst -Force -ErrorAction Stop
        } catch {
            $prevPath = "$dst.prev.exe"
            Move-Item -LiteralPath $dst -Destination $prevPath -Force -ErrorAction SilentlyContinue
            Copy-Item -LiteralPath $sf.FullName -Destination $dst -Force
        }
    }
} finally {
    if (Test-Path -LiteralPath $stagingRoot) {
        Remove-Item -LiteralPath $stagingRoot -Recurse -Force -ErrorAction SilentlyContinue
    }
}

$zipSizeMiB = [math]::Round((Get-Item -LiteralPath $portableZip).Length / 1MB, 2)
Write-Host "Portable Desktop package & ZIP archive verified: $portableZip ($zipSizeMiB MiB)"
