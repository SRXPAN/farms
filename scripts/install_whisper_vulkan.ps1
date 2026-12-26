#Requires -Version 5.1
<#
.SYNOPSIS
    Installs or verifies optional AMD whisper.cpp Vulkan binary and GGML model (MIT license).
.DESCRIPTION
    The model hash is pinned in config/models_manifest.json (whisper-cpp-ggml-small).
    Official whisper.cpp releases contain no Windows Vulkan build, so there is no default binary.
    Build whisper-cli.exe with -DGGML_VULKAN=1 into tools\whisper-cpp\, or pass both
    -BinaryUrl (a zip of one exact version) and -ExpectedBinarySha256. Without the hash
    nothing is downloaded and faster-whisper CPU int8 stays active.
#>
[CmdletBinding(SupportsShouldProcess)]
param(
    [switch]$VerifyOnly,
    [switch]$Download,
    [string]$Root = '',
    [string]$BinaryUrl = '',
    [string]$ExpectedBinarySha256 = '',
    [string]$ModelUrl = 'https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-small.bin'
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

if (-not $Root) {
    $Root = Split-Path -Parent $PSScriptRoot
}

$binDir = Join-Path $Root 'tools\whisper-cpp'
$modelRel = 'tools/models/whisper/ggml-small.bin'
$modelPath = Join-Path $Root ($modelRel -replace '/', '\')
$binPath = Join-Path $binDir 'whisper-cli.exe'
$manifestPath = Join-Path $Root 'config\models_manifest.json'

function Get-Sha256([string]$Path) {
    return (Get-FileHash -LiteralPath $Path -Algorithm SHA256).Hash.ToLowerInvariant()
}

function Test-Sha256Text([string]$Value) {
    return $Value -match '^[0-9a-fA-F]{64}$'
}

$manifest = Get-Content -LiteralPath $manifestPath -Raw -Encoding UTF8 | ConvertFrom-Json
$entry = @($manifest.models | Where-Object { $_.path -eq $modelRel })
$modelSha = if ($entry.Count -eq 1) { "$($entry[0].sha256)".ToLowerInvariant() } else { '' }
if (-not (Test-Sha256Text $modelSha)) {
    throw "REFUSED: no pinned sha256 for $modelRel in $manifestPath"
}

$hasBin = Test-Path -LiteralPath $binPath -PathType Leaf
$hasModel = Test-Path -LiteralPath $modelPath -PathType Leaf

Write-Output "whisper.cpp Vulkan status (license: MIT):"
Write-Output "  binary: $binPath -> $(if ($hasBin) { 'PRESENT' } else { 'MISSING (optional)' })"
Write-Output "  model:  $modelPath -> $(if ($hasModel) { 'PRESENT' } else { 'MISSING (optional)' })"

if ($hasModel) {
    $h = Get-Sha256 $modelPath
    if ($h -ne $modelSha) {
        throw "FAIL SHA256 ggml-small.bin: got $h expected $modelSha. The farm ignores this file; remove it and run -Download again."
    }
    Write-Output "  model SHA-256: OK ($h)"
}

if ($VerifyOnly -or -not $Download) {
    if (-not $hasBin -or -not $hasModel) {
        Write-Output "Default fallback active: faster-whisper CPU int8."
        Write-Output "Setup steps: Get-Help scripts\install_whisper_vulkan.ps1 -Full"
    }
    exit 0
}

if (-not $hasBin) {
    if (-not $BinaryUrl -or -not (Test-Sha256Text $ExpectedBinarySha256)) {
        throw "REFUSED: whisper.cpp publishes no Windows Vulkan build. Build whisper-cli.exe into $binDir, or pass -BinaryUrl and -ExpectedBinarySha256. Nothing was downloaded."
    }
    if ($BinaryUrl -match '/latest/') {
        throw "REFUSED: -BinaryUrl must name one exact version, not 'latest'."
    }
    if ($PSCmdlet.ShouldProcess($BinaryUrl, "Download whisper.cpp Vulkan zip -> $binDir")) {
        $tmp = Join-Path ([IO.Path]::GetTempPath()) ('farms-whisper-' + [Guid]::NewGuid().ToString('N'))
        New-Item -ItemType Directory -Path $tmp | Out-Null
        try {
            $zip = Join-Path $tmp 'whisper.zip'
            Invoke-WebRequest -Uri $BinaryUrl -OutFile $zip -UseBasicParsing
            $zh = Get-Sha256 $zip
            if ($zh -ne $ExpectedBinarySha256.ToLowerInvariant()) {
                throw "FAIL SHA256 binary zip: got $zh expected $ExpectedBinarySha256"
            }
            $stage = Join-Path $tmp 'extract'
            Expand-Archive -LiteralPath $zip -DestinationPath $stage
            $cli = Get-ChildItem -LiteralPath $stage -Recurse -File -Filter 'whisper-cli.exe' | Select-Object -First 1
            if (-not $cli) {
                throw 'whisper-cli.exe not found in the archive'
            }
            New-Item -ItemType Directory -Force -Path $binDir | Out-Null
            Get-ChildItem -LiteralPath $cli.DirectoryName -Force | Copy-Item -Destination $binDir -Recurse -Force
            Write-Output "  binary zip SHA-256: OK ($zh)"
        } finally {
            Remove-Item -LiteralPath $tmp -Recurse -Force -ErrorAction SilentlyContinue
        }
    }
}

if (-not $hasModel) {
    if ($PSCmdlet.ShouldProcess($ModelUrl, "Download ggml-small.bin -> $modelPath")) {
        New-Item -ItemType Directory -Force -Path (Split-Path -Parent $modelPath) | Out-Null
        $part = "$modelPath.part"
        try {
            Invoke-WebRequest -Uri $ModelUrl -OutFile $part -UseBasicParsing
            $mh = Get-Sha256 $part
            if ($mh -ne $modelSha) {
                throw "FAIL SHA256 model: got $mh expected $modelSha"
            }
            Move-Item -LiteralPath $part -Destination $modelPath
            Write-Output "  model SHA-256: OK ($mh)"
        } finally {
            if (Test-Path -LiteralPath $part) {
                Remove-Item -LiteralPath $part -Force
            }
        }
    }
}
if (-not $WhatIfPreference) {
    Write-Output "whisper.cpp Vulkan installation completed."
}
