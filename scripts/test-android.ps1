param(
    [ValidateSet('arm64-v8a', 'x86_64')]
    [string]$Abi = 'arm64-v8a'
)

$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'env.ps1')

$androidRoot = Join-Path $OmniRoot 'android'

Write-Host "=== Running Android Gradle Unit Tests, Lint & Debug APK Assembly ($Abi) ==="
& (Join-Path $androidRoot 'gradlew.bat') -p $androidRoot --no-daemon --offline "-PprobeAbi=$Abi" "-PdevelopmentVersionCode=12" :app:testDebugUnitTest :app:lintDebug :app:assembleDebug
if ($LASTEXITCODE -ne 0) {
    throw "Android Gradle verification failed with exit code $LASTEXITCODE"
}

$apkPath = Join-Path $androidRoot 'app\build\outputs\apk\debug\app-debug.apk'
$buildTools = Join-Path $AndroidSdk "build-tools\$($ToolchainManifest.android.buildTools)"

& (Join-Path $buildTools 'apksigner.bat') verify --verbose $apkPath
if ($LASTEXITCODE -ne 0) { throw 'APK signature verification failed' }

& (Join-Path $buildTools 'zipalign.exe') -c -P 16 4 $apkPath
if ($LASTEXITCODE -ne 0) { throw 'APK 16KiB alignment verification failed' }

$hash = (Get-FileHash -LiteralPath $apkPath -Algorithm SHA256).Hash.ToLowerInvariant()
Write-Host "Verified OmniProxy Android APK ($Abi): $apkPath (SHA256: $hash)"
