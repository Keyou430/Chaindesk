param(
    [Parameter(Mandatory=$true)][string]$ModuleCache,
    [Parameter(Mandatory=$true)][string]$OutputDirectory
)

$ErrorActionPreference = 'Stop'
$OmniRoot = Split-Path $PSScriptRoot -Parent
$patches = Get-Content -LiteralPath (Join-Path $OmniRoot 'core/patches/android-a0.json') -Encoding UTF8 -Raw | ConvertFrom-Json
# 新缓存还没有补丁源文件时，仅拉取清单指定的模块版本，后续仍逐个校验源文件。
$missingModules = @($patches.files | Where-Object {
    -not (Test-Path -LiteralPath (Join-Path $ModuleCache $_.modulePath) -PathType Leaf)
} | ForEach-Object {
    if ($_.modulePath -notmatch '^(.+@[^/]+)/') { throw 'Invalid pinned module path' }
    $Matches[1]
} | Sort-Object -Unique)
if ($missingModules.Count) {
    $priorCache = $env:GOMODCACHE
    try {
        $env:GOMODCACHE = $ModuleCache
        & go -C (Join-Path $OmniRoot 'core') mod download @missingModules
        if ($LASTEXITCODE) { throw 'Failed to download pinned Go patch sources' }
    } finally {
        $env:GOMODCACHE = $priorCache
    }
}
New-Item -ItemType Directory -Path $OutputDirectory -Force | Out-Null
$sourceRoot = Join-Path $OutputDirectory ([guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $sourceRoot | Out-Null
$modules = @{}
foreach ($patch in $patches.files) {
    $source = Join-Path $ModuleCache $patch.modulePath
    if ((Get-FileHash -LiteralPath $source -Algorithm SHA256).Hash.ToLowerInvariant() -ne $patch.sourceSha256) {
        throw "Pinned source mismatch for $($patch.modulePath)"
    }
    $content = [IO.File]::ReadAllText($source, [Text.Encoding]::UTF8)
    foreach ($edit in $patch.edits) {
        if ([regex]::Matches($content, [regex]::Escape($edit.before)).Count -ne 1) { throw "Patch context is not unique: $($patch.modulePath)" }
        $content = $content.Replace($edit.before, $edit.after)
    }
    if ($patch.modulePath -notmatch '^(.+@[^/]+)/(.+)$') { throw 'Invalid pinned module path' }
    $moduleVersion = $Matches[1]
    $relativeFile = $Matches[2]
    if (-not $modules.ContainsKey($moduleVersion)) {
        $moduleTarget = Join-Path $sourceRoot ($moduleVersion.Split('/')[-1])
        Copy-Item -LiteralPath (Join-Path $ModuleCache $moduleVersion) -Destination $moduleTarget -Recurse
        $modules[$moduleVersion] = $moduleTarget
    }
    $target = Join-Path $modules[$moduleVersion] $relativeFile
    [IO.File]::SetAttributes($target, ([IO.File]::GetAttributes($target) -band (-bnot [IO.FileAttributes]::ReadOnly)))
    [IO.File]::WriteAllText($target, $content, [Text.UTF8Encoding]::new($false))
}
$moduleFile = Join-Path $sourceRoot 'go.mod'
$moduleText = Get-Content -LiteralPath (Join-Path $OmniRoot 'core/go.mod') -Encoding UTF8 -Raw
$corePrefix = (Join-Path $OmniRoot 'core').Replace('\', '/') + '/'
foreach ($moduleVersion in $modules.Keys) {
    $moduleName = $moduleVersion.Substring(0, $moduleVersion.IndexOf('@'))
    $modulePath = $modules[$moduleVersion].Replace('\', '/')
    # Go 的 -trimpath 不会清除 replace 元数据。模块内补丁用相对于 core 的路径。
    if ($modulePath.StartsWith($corePrefix, [StringComparison]::Ordinal)) {
        $modulePath = './' + $modulePath.Substring($corePrefix.Length)
    }
    $moduleText += "`nreplace $moduleName => `"$modulePath`"`n"
}
[IO.File]::WriteAllText($moduleFile, $moduleText, [Text.UTF8Encoding]::new($false))
Copy-Item -LiteralPath (Join-Path $OmniRoot 'core/go.sum') -Destination (Join-Path $sourceRoot 'go.sum')
Write-Output $moduleFile
