$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'env.ps1')
Add-Type -AssemblyName System.IO.Compression.FileSystem

Write-Host "=== [Item 15] Staging & Verifying Runtime Assets ==="
$global:LASTEXITCODE = 0
& (Join-Path $PSScriptRoot 'stage-runtime-assets.ps1')

$androidRoot = Join-Path $OmniRoot 'android'
$gradlew = Join-Path $androidRoot 'gradlew.bat'
$buildTools = Join-Path $AndroidSdk "build-tools\$($ToolchainManifest.android.buildTools)"
$apksigner = Join-Path $buildTools 'apksigner.bat'
$zipalign = Join-Path $buildTools 'zipalign.exe'
$adb = Join-Path $AndroidSdk 'platform-tools\adb.exe'
$outDir = Join-Path $OmniRoot 'dist\android'
New-Item -ItemType Directory -Force -Path $outDir | Out-Null

function Get-Elf64MinLoadAlign([byte[]]$Bytes) {
    if ($Bytes.Length -lt 64) { throw 'ELF file too short' }
    if ($Bytes[0] -ne 0x7F -or $Bytes[1] -ne 0x45 -or $Bytes[2] -ne 0x4C -or $Bytes[3] -ne 0x46) {
        throw 'Invalid ELF magic'
    }
    if ($Bytes[4] -ne 2) { throw "Expected ELF64 class (2), got $($Bytes[4])" }
    $phoff = [BitConverter]::ToUInt64($Bytes, 32)
    $phentsize = [BitConverter]::ToUInt16($Bytes, 54)
    $phnum = [BitConverter]::ToUInt16($Bytes, 56)
    $minAlign = [uint64]::MaxValue
    $loadCount = 0
    for ($i = 0; $i -lt $phnum; $i++) {
        $offset = [int]($phoff + [uint64]($i * $phentsize))
        $pType = [BitConverter]::ToUInt32($Bytes, $offset)
        if ($pType -eq 1) { # PT_LOAD
            $pAlign = [BitConverter]::ToUInt64($Bytes, $offset + 48)
            if ($pAlign -lt $minAlign) { $minAlign = $pAlign }
            $loadCount++
        }
    }
    if ($loadCount -eq 0) { throw 'No PT_LOAD segments found in ELF64 binary' }
    return $minAlign
}

function Verify-ApkArtifact([string]$ApkPath, [string]$AbiLabel, [bool]$RequireSignature = $true) {
    if ($RequireSignature) {
        & $apksigner verify --verbose $ApkPath | Out-Null
        if ($LASTEXITCODE -ne 0) { throw "apksigner verify failed for $ApkPath" }
    }

    & $zipalign -c -P 16 4 $ApkPath
    if ($LASTEXITCODE -ne 0) { throw "zipalign 16KiB page check failed for $ApkPath" }

    $soEntries = @()
    $zip = [System.IO.Compression.ZipFile]::OpenRead($ApkPath)
    try {
        foreach ($entry in $zip.Entries) {
            if ($entry.FullName -like "lib/$AbiLabel/*.so") {
                $ms = New-Object System.IO.MemoryStream
                $stream = $entry.Open()
                try {
                    $stream.CopyTo($ms)
                } finally {
                    $stream.Dispose()
                }
                $bytes = $ms.ToArray()
                $ms.Dispose()
                $minAlign = Get-Elf64MinLoadAlign -Bytes $bytes
                if ($minAlign -lt 16384) {
                    throw "ELF 16KiB alignment violation in $($entry.FullName): min PT_LOAD align = $minAlign"
                }
                $soEntries += [ordered]@{
                    entry            = $entry.FullName
                    compressedSize   = $entry.CompressedLength
                    uncompressedSize = $entry.Length
                    storedUncompressed = ($entry.CompressedLength -eq $entry.Length)
                    minLoadAlign     = $minAlign
                }
            }
        }
    } finally {
        $zip.Dispose()
    }
    if ($soEntries.Count -eq 0) {
        throw "No native libraries found under lib/$AbiLabel/ in $ApkPath"
    }
    return [ordered]@{
        abi       = $AbiLabel
        apkFile   = (Split-Path $ApkPath -Leaf)
        sha256    = (Get-FileHash -LiteralPath $ApkPath -Algorithm SHA256).Hash.ToLowerInvariant()
        sizeBytes = (Get-Item -LiteralPath $ApkPath).Length
        nativeLibs = $soEntries
    }
}

# 1. arm64-v8a: Unit Tests + AndroidTest Kotlin Compile + TrafficProbe + Lint + Debug APK + R8 Shrunk Release APK
Write-Host "=== [1/3] Running Android arm64-v8a Full Gradle Suite (Debug + R8 Shrunk Release) ==="
& $gradlew -p $androidRoot --no-daemon --offline "-PprobeAbi=arm64-v8a" "-PdevelopmentVersionCode=12" `
    :app:testDebugUnitTest `
    :app:compileDebugAndroidTestKotlin `
    :trafficProbe:assembleDebug `
    :app:lintDebug `
    :app:assembleDebug `
    :app:assembleRelease
if ($LASTEXITCODE -ne 0) { throw "Gradle arm64-v8a verification failed with exit code $LASTEXITCODE" }

$arm64ApkSrc = Join-Path $androidRoot 'app\build\outputs\apk\debug\app-debug.apk'
$arm64ApkDst = Join-Path $outDir 'OmniProxy-arm64-v8a-debug.apk'
Copy-Item -LiteralPath $arm64ApkSrc -Destination $arm64ApkDst -Force
$arm64Report = Verify-ApkArtifact -ApkPath $arm64ApkDst -AbiLabel 'arm64-v8a' -RequireSignature $true

$relSignedSrc = Join-Path $androidRoot 'app\build\outputs\apk\release\app-release.apk'
$relUnsignedSrc = Join-Path $androidRoot 'app\build\outputs\apk\release\app-release-unsigned.apk'
if (Test-Path -LiteralPath $relSignedSrc) {
    $arm64RelDst = Join-Path $outDir 'OmniProxy-arm64-v8a-release.apk'
    Copy-Item -LiteralPath $relSignedSrc -Destination $arm64RelDst -Force
    $arm64ReleaseReport = Verify-ApkArtifact -ApkPath $arm64RelDst -AbiLabel 'arm64-v8a' -RequireSignature $true
} elseif (Test-Path -LiteralPath $relUnsignedSrc) {
    $arm64RelDst = Join-Path $outDir 'OmniProxy-arm64-v8a-release-unsigned.apk'
    Copy-Item -LiteralPath $relUnsignedSrc -Destination $arm64RelDst -Force
    $arm64ReleaseReport = Verify-ApkArtifact -ApkPath $arm64RelDst -AbiLabel 'arm64-v8a' -RequireSignature $false
} else {
    throw 'Expected R8 release APK not found under app/build/outputs/apk/release/'
}

$probeApkSrc = Join-Path $androidRoot 'trafficProbe\build\outputs\apk\debug\trafficProbe-debug.apk'
$probeApkDst = Join-Path $outDir 'OmniProxy-trafficProbe-debug.apk'
Copy-Item -LiteralPath $probeApkSrc -Destination $probeApkDst -Force

# 2. x86_64: Emulator ABI Debug APK + AndroidTest Instrumentation APK
Write-Host "=== [2/3] Running Android x86_64 Emulator ABI & AndroidTest APK Build ==="
& $gradlew -p $androidRoot --no-daemon --offline "-PprobeAbi=x86_64" "-PdevelopmentVersionCode=12" `
    :app:assembleDebug `
    :app:assembleDebugAndroidTest
if ($LASTEXITCODE -ne 0) { throw "Gradle x86_64 verification failed with exit code $LASTEXITCODE" }

$x64ApkSrc = Join-Path $androidRoot 'app\build\outputs\apk\debug\app-debug.apk'
$x64ApkDst = Join-Path $outDir 'OmniProxy-x86_64-debug.apk'
Copy-Item -LiteralPath $x64ApkSrc -Destination $x64ApkDst -Force
$x64Report = Verify-ApkArtifact -ApkPath $x64ApkDst -AbiLabel 'x86_64'

$testApkSrc = Join-Path $androidRoot 'app\build\outputs\apk\androidTest\debug\app-debug-androidTest.apk'
$testApkDst = Join-Path $outDir 'OmniProxy-x86_64-androidTest.apk'
Copy-Item -LiteralPath $testApkSrc -Destination $testApkDst -Force

# Restore arm64-v8a as default working build output so subsequent packaging sees arm64-v8a
Copy-Item -LiteralPath $arm64ApkDst -Destination $arm64ApkSrc -Force

# 3. Check ADB for connected physical device / running emulator
Write-Host "=== [3/3] Checking ADB Device Attachment for Connected Instrumentation ==="
$prevEap = $ErrorActionPreference
$ErrorActionPreference = 'Continue'
$adbOutput = & $adb devices -l 2>&1
$ErrorActionPreference = $prevEap
$onlineDevices = @()
foreach ($line in $adbOutput) {
    $text = [string]$line
    if ($text -and ($text -notmatch '^List of devices') -and ($text -notmatch '^\*') -and ($text -match '^\S+\s+device\b')) {
        $onlineDevices += $text.Trim()
    }
}

$connectedStatus = 'NOT_RUN_NO_ATTACHED_DEVICE'
if ($onlineDevices.Count -gt 0) {
    Write-Host "Detected online Android device(s): $($onlineDevices -join '; ')"
    & $gradlew -p $androidRoot --no-daemon --offline "-PprobeAbi=arm64-v8a" "-PdevelopmentVersionCode=12" :app:connectedDebugAndroidTest
    if ($LASTEXITCODE -ne 0) { throw "connectedDebugAndroidTest failed with exit code $LASTEXITCODE" }
    $connectedStatus = 'PASSED'
} else {
    Write-Host "No physical Android device or running emulator attached via ADB; recording NOT_RUN_NO_ATTACHED_DEVICE."
}

$summary = [ordered]@{
    generatedAtUtc               = (Get-Date).ToUniversalTime().ToString('yyyy-MM-ddTHH:mm:ssZ')
    jvmUnitTests                 = 'PASSED'
    androidTestKotlinCompile     = 'PASSED'
    trafficProbeApkBuild         = 'PASSED'
    androidLintDebug             = 'PASSED'
    r8ReleaseMinifyShrink        = 'PASSED'
    apkSignatureVerify           = 'PASSED'
    zipalign16KiBVerify          = 'PASSED'
    elfLoadSegment16KiBVerify    = 'PASSED'
    connectedInstrumentation     = $connectedStatus
    attachedDevices              = $onlineDevices
    artifacts                    = @($arm64Report, $arm64ReleaseReport, $x64Report)
}

$jsonPath = Join-Path $outDir 'ANDROID_MATRIX_REPORT.json'
$summary | ConvertTo-Json -Depth 8 | Set-Content -LiteralPath $jsonPath -Encoding UTF8

$sumLines = @()
foreach ($file in Get-ChildItem -LiteralPath $outDir -Filter '*.apk' | Sort-Object Name) {
    $h = (Get-FileHash -LiteralPath $file.FullName -Algorithm SHA256).Hash.ToLowerInvariant()
    $sumLines += "$h  $($file.Name)"
}
Set-Content -LiteralPath (Join-Path $outDir 'SHA256SUMS.txt') -Value ($sumLines -join "`n") -Encoding UTF8

$mdLines = @(
    '# OmniProxy Android Multi-ABI Verification Report',
    '',
    "- Generated (UTC): ``$($summary.generatedAtUtc)``",
    "- JVM Unit Tests (``:app:testDebugUnitTest``): **$($summary.jvmUnitTests)**",
    "- AndroidTest Instrumentation Compile (``:app:compileDebugAndroidTestKotlin`` & ``assembleDebugAndroidTest``): **$($summary.androidTestKotlinCompile)**",
    "- Companion TrafficProbe Build (``:trafficProbe:assembleDebug``): **$($summary.trafficProbeApkBuild)**",
    "- Android Lint (``:app:lintDebug``): **$($summary.androidLintDebug)**",
    "- APK v2/v3 Signature & ``zipalign -c -P 16 4``: **$($summary.zipalign16KiBVerify)**",
    "- ELF64 ``PT_LOAD`` >= 16 KiB (``0x4000``) Alignment: **$($summary.elfLoadSegment16KiBVerify)**",
    "- Connected Device Instrumentation: **$($summary.connectedInstrumentation)**",
    '',
    '## Verified Artifacts',
    '',
    "| ABI | APK | Size (Bytes) | SHA-256 | Native Libraries Verified (`>=16384` align) |",
    '| --- | --- | ---: | --- | --- |',
    "| ``arm64-v8a (debug)`` | ``$($arm64Report.apkFile)`` | $($arm64Report.sizeBytes) | ``$($arm64Report.sha256)`` | $($arm64Report.nativeLibs.Count) (``$(($arm64Report.nativeLibs | ForEach-Object { Split-Path $_.entry -Leaf }) -join ', ')``) |",
    "| ``arm64-v8a (R8 release)`` | ``$($arm64ReleaseReport.apkFile)`` | $($arm64ReleaseReport.sizeBytes) | ``$($arm64ReleaseReport.sha256)`` | $($arm64ReleaseReport.nativeLibs.Count) (``$(($arm64ReleaseReport.nativeLibs | ForEach-Object { Split-Path $_.entry -Leaf }) -join ', ')``) |",
    "| ``x86_64`` | ``$($x64Report.apkFile)`` | $($x64Report.sizeBytes) | ``$($x64Report.sha256)`` | $($x64Report.nativeLibs.Count) (``$(($x64Report.nativeLibs | ForEach-Object { Split-Path $_.entry -Leaf }) -join ', ')``) |"
)
Set-Content -LiteralPath (Join-Path $outDir 'ANDROID_MATRIX_REPORT.md') -Value ($mdLines -join "`n") -Encoding UTF8
Write-Host "Android multi-ABI matrix verification complete: $jsonPath"
