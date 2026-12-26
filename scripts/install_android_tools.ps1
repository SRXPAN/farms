#Requires -Version 5.1
<#
.SYNOPSIS
    Checks, verifies, and optionally installs official scrcpy, Android Platform-Tools and restic into tools/.
.DESCRIPTION
    Reads config/tools_manifest.json. By default checks existing binaries under tools/scrcpy/,
    tools/platform-tools/ and tools/restic/. Supports -VerifyOnly, -WhatIf, and -Download (with safe zip extraction
    and mandatory SHA-256 verification: a tool without a pinned sha256 is refused).
#>
[CmdletBinding(SupportsShouldProcess = $true)]
param(
    [string]$Root = '',
    [string]$Manifest = '',
    [switch]$VerifyOnly,
    [switch]$Download,
    [switch]$Force
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

if (-not $Root) {
    $Root = Split-Path -Parent $PSScriptRoot
}
if (-not $Manifest) {
    $Manifest = Join-Path $Root 'config\tools_manifest.json'
}
if (-not (Test-Path -LiteralPath $Manifest -PathType Leaf)) {
    throw "Tools manifest not found: $Manifest"
}

Add-Type -AssemblyName System.IO.Compression.FileSystem

function Get-ToolVersionLine {
    param([string]$ExePath, [string[]]$VersionArgs)
    try {
        $out = & $ExePath @VersionArgs 2>&1 | Select-Object -First 1
        if ($null -ne $out) {
            return ("$out").Trim()
        }
    } catch {
        return "version check failed: $($_.Exception.Message)"
    }
    return ''
}

function Expand-ZipSafely {
    param([string]$ZipPath, [string]$DestDir)
    if (Test-Path -LiteralPath $DestDir) {
        Remove-Item -LiteralPath $DestDir -Recurse -Force
    }
    New-Item -ItemType Directory -Path $DestDir -Force | Out-Null
    $fullDest = [IO.Path]::GetFullPath($DestDir)
    if (-not $fullDest.EndsWith([IO.Path]::DirectorySeparatorChar)) {
        $fullDest += [IO.Path]::DirectorySeparatorChar
    }
    $archive = [IO.Compression.ZipFile]::OpenRead($ZipPath)
    try {
        foreach ($entry in $archive.Entries) {
            if ([string]::IsNullOrEmpty($entry.Name)) {
                continue
            }
            $targetPath = [IO.Path]::GetFullPath((Join-Path $DestDir $entry.FullName))
            if (-not $targetPath.StartsWith($fullDest, [StringComparison]::OrdinalIgnoreCase)) {
                throw "Unsafe zip entry path rejected: $($entry.FullName)"
            }
            $parentDir = Split-Path -Parent $targetPath
            if (-not (Test-Path -LiteralPath $parentDir)) {
                New-Item -ItemType Directory -Path $parentDir -Force | Out-Null
            }
            [IO.Compression.ZipFileExtensions]::ExtractToFile($entry, $targetPath, $true)
        }
    } finally {
        $archive.Dispose()
    }
}

$data = Get-Content -LiteralPath $Manifest -Raw -Encoding UTF8 | ConvertFrom-Json
$ok = 0
$missing = 0
$failed = 0

foreach ($tool in $data.tools) {
    $exeRel = $tool.executable -replace '/', [IO.Path]::DirectorySeparatorChar
    $dirRel = $tool.install_dir -replace '/', [IO.Path]::DirectorySeparatorChar
    $exePath = Join-Path $Root $exeRel
    $installDir = Join-Path $Root $dirRel
    $verArgs = @($tool.version_args)

    if ((Test-Path -LiteralPath $exePath -PathType Leaf) -and (-not $Force -or $VerifyOnly -or -not $Download)) {
        $ver = Get-ToolVersionLine -ExePath $exePath -VersionArgs $verArgs
        Write-Output "OK      $($tool.id) [$($tool.license)] -> $exePath ($ver)"
        $ok++
        continue
    }

    if ($VerifyOnly -or -not $Download) {
        if ($tool.required) {
            Write-Output "FAIL    MISSING $($tool.id) ($($tool.executable))"
            $failed++
        } else {
            Write-Output "SKIP    MISSING $($tool.id) ($($tool.executable)) [run with -Download to install]"
            $missing++
        }
        continue
    }

    $expected = "$($tool.sha256)".Trim().ToLowerInvariant()
    if ($expected -notmatch '^[0-9a-f]{64}$') {
        Write-Output "FAIL    $($tool.id): no pinned sha256 in $Manifest; installation refused (see $($tool.checksum_url))"
        $failed++
        continue
    }

    $targetDesc = "$($tool.download_url) -> $installDir"
    if (-not $PSCmdlet.ShouldProcess($targetDesc, "Download and install $($tool.name)")) {
        continue
    }

    $tmpDir = Join-Path ([IO.Path]::GetTempPath()) ("farms-tool-" + $tool.id + "-" + [Guid]::NewGuid().ToString('N'))
    $zipPath = Join-Path $tmpDir "$($tool.id).zip"
    $stageDir = Join-Path $tmpDir 'extract'
    New-Item -ItemType Directory -Path $tmpDir -Force | Out-Null
    try {
        Write-Output "DOWN    $($tool.id): $($tool.download_url)"
        Invoke-WebRequest -Uri $tool.download_url -OutFile $zipPath -UseBasicParsing

        $hash = (Get-FileHash -LiteralPath $zipPath -Algorithm SHA256).Hash.ToLowerInvariant()
        Write-Output "SHA256  $($tool.id): $hash"

        if ($hash -ne $expected) {
            throw "SHA-256 mismatch for $($tool.id): got $hash expected $expected"
        }
        Write-Output "VERIFY  $($tool.id): SHA-256 matches manifest."

        Expand-ZipSafely -ZipPath $zipPath -DestDir $stageDir
        $topItems = @(Get-ChildItem -LiteralPath $stageDir)
        $sourceDir = $stageDir
        if ($topItems.Count -eq 1 -and $topItems[0].PSIsContainer) {
            $sourceDir = $topItems[0].FullName
        }

        if (Test-Path -LiteralPath $installDir) {
            Remove-Item -LiteralPath $installDir -Recurse -Force
        }
        New-Item -ItemType Directory -Path $installDir -Force | Out-Null
        Get-ChildItem -LiteralPath $sourceDir -Force | Move-Item -Destination $installDir -Force

        if (-not (Test-Path -LiteralPath $exePath -PathType Leaf)) {
            throw "Expected executable not found after extract: $exePath"
        }
        $ver = Get-ToolVersionLine -ExePath $exePath -VersionArgs $verArgs
        Write-Output "OK      INSTALLED $($tool.id) [$($tool.license)] -> $exePath ($ver)"
        $ok++
    } catch {
        Write-Output "FAIL    $($tool.id): $($_.Exception.Message)"
        $failed++
    } finally {
        if (Test-Path -LiteralPath $tmpDir) {
            Remove-Item -LiteralPath $tmpDir -Recurse -Force -ErrorAction SilentlyContinue
        }
    }
}

Write-Output "Summary: ok=$ok missing_optional=$missing failed=$failed"
if ($failed -gt 0) { exit 1 }
exit 0
